package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"douyin/internal/hg"
	livepkg "douyin/internal/live"
)

// cliKind discriminates what a parsed command line asks MyDouyin to do.
type cliKind uint8

const (
	cliKindNone cliKind = iota
	cliKindHelp
	cliKindVersion
	cliKindMode
	cliKindHubSearch
	cliKindControl
)

// cliControl identifies a background playback control command.
type cliControl uint8

const (
	cliControlToggle cliControl = iota + 1
	cliControlPause
	cliControlNext
	cliControlPrev
	cliControlMute
)

// CLICommand is the validated domain command parsed from os.Args[1:].
type CLICommand struct {
	Kind         cliKind
	Mode         appMode
	Query        string
	SearchOnly   bool // hg: -s / --search opens results without auto-playing
	Episode      int  // hg: -e / --ep N (1-based); 0 uses history resume or episode 1
	Control      cliControl
}

// cliState holds per-app runtime state for CLI dispatch.
type cliState struct {
	hgPlayGen    int
	bringToFront func() // test hook; nil uses the real window/tray restore
}

// cliInbox buffers OnSecondInstance deliveries that arrive before WhenReady
// creates the window, then forwards later ones onto the UI thread.
type cliInbox struct {
	mu      sync.Mutex
	app     *app
	pending [][]string
}

func (q *cliInbox) push(args []string) {
	cp := append([]string(nil), args...)
	q.mu.Lock()
	a := q.app
	if a == nil {
		q.pending = append(q.pending, cp)
		q.mu.Unlock()
		return
	}
	q.mu.Unlock()
	a.post(func() {
		a.handleSecondInstance(cp)
	})
}

func (q *cliInbox) attach(a *app) {
	q.mu.Lock()
	q.app = a
	queued := q.pending
	q.pending = nil
	q.mu.Unlock()
	for _, args := range queued {
		a.handleSecondInstance(args)
	}
}

// VersionString returns the terminal-friendly JuStream version line.
func VersionString() string {
	v := strings.TrimSpace(mygo.App.Version())
	if v == "" {
		return fmt.Sprintf("JuStream dev (%s/%s)", runtime.GOOS, runtime.GOARCH)
	}
	if !strings.HasPrefix(v, "v") && !strings.HasPrefix(v, "V") {
		v = "v" + v
	}
	return fmt.Sprintf("JuStream %s (%s/%s)", v, runtime.GOOS, runtime.GOARCH)
}

// CLIUsage returns the concise CLI help text printed by -h/--help/help.
func CLIUsage() string {
	return strings.TrimSpace(`JuStream 命令行用法

用法:
  JuStream [命令] [选项] [关键词...]（兼容 mydouyin 命令名）

模式与搜索（冷启动或唤起运行中的实例）:
  JuStream hg [关键词...]            切到红果短剧；带关键词时自动搜索并直接开播（默认续播/第 1 集）
    -s, --search                     仅打开红果搜索结果页，不自动开播
    -e, --ep <N>                     指定播放第 N 集（1 起算）
  JuStream dy [关键词...]            切到抖音并搜索（支持别名 douyin、/dy）
  JuStream bili [关键词|BV号|链接]    切到 B 站搜索或直开视频/链接（支持别名 bilibili、/bili）
  JuStream rr [关键词...]            切到人人视频并搜索（支持别名 renren、/rr）
  JuStream tv [关键词...]            切到 MyTV 并搜索（支持别名 mytv、tvbox、/tv）
  JuStream fq [关键词...]            切到番茄小说并搜索（支持别名 fanqie、/fq）
  JuStream live [关键词|直播间链接]   切到直播搜索或直开直播间（支持别名 mylive、/live）
  JuStream xm [关键词...]            切到喜马拉雅并搜索（支持别名 ximalaya、xmly、/xm）
  JuStream --mode <频道> [词...]      按频道 ID / 别名打开并搜索
  JuStream search <关键词...>        打开引力场跨平台全局搜索（别名 hub）

后台播放控制（不抢窗口焦点）:
  JuStream toggle                    播放 / 暂停切换
  JuStream pause                     暂停当前播放
  JuStream next                      下一条视频 / 下一集
  JuStream prev                      上一条视频 / 上一集
  JuStream mute                      静音 / 取消静音

其他:
  JuStream -h, --help, help          显示此帮助信息
  JuStream -v, --version, version    显示版本号

常用示例:
  JuStream hg 龙王赘婿
  JuStream hg --ep 5 龙王赘婿
  JuStream hg -s 龙王赘婿
  JuStream bili BV1xx411c7mD
  JuStream search 凡人修仙传
  JuStream pause

macOS 终端快捷方式（任选其一）:
  ln -sf /Applications/JuStream.app/Contents/MacOS/JuStream /usr/local/bin/justream
  alias justream='/Applications/JuStream.app/Contents/MacOS/JuStream'`) + "\n"
}

// RunCLI handles terminal-only subcommands and rejects invalid CLI invocations
// before the GUI or single-instance lock starts. When handled is false, main
// should continue to app.Run().
func RunCLI(args []string, stdout, stderr io.Writer) (exitCode int, handled bool) {
	cmd, err := ParseCLI(args)
	if err != nil {
		fmt.Fprintf(stderr, "JuStream: %v\n", err)
		fmt.Fprintln(stderr, "运行 \"JuStream --help\" 查看可用命令")
		return 2, true
	}
	switch cmd.Kind {
	case cliKindHelp:
		fmt.Fprint(stdout, CLIUsage())
		return 0, true
	case cliKindVersion:
		fmt.Fprintln(stdout, VersionString())
		return 0, true
	default:
		return 0, false
	}
}

// ParseCLI parses os.Args[1:] into a validated CLICommand while quietly
// dropping OS launcher noise (macOS -psn_*, -NS*, -Apple*, Go -test.*) and
// internal update-relaunch flags (--resume=...).
func ParseCLI(args []string) (CLICommand, error) {
	clean := filterSystemArgs(args)
	if len(clean) == 0 {
		return CLICommand{Kind: cliKindNone}, nil
	}
	sub := clean[0]
	rest := clean[1:]
	lower := strings.ToLower(sub)

	switch lower {
	case "-h", "--help", "help":
		return CLICommand{Kind: cliKindHelp}, nil
	case "-v", "--version", "version":
		return CLICommand{Kind: cliKindVersion}, nil
	case "-m", "--mode":
		if len(rest) == 0 || strings.TrimSpace(rest[0]) == "" {
			return CLICommand{}, errors.New("--mode 需要指定频道名称")
		}
		if rest[0] == "-h" || rest[0] == "--help" {
			return CLICommand{Kind: cliKindHelp}, nil
		}
		mode, ok := parseCLIMode(strings.ToLower(strings.TrimSpace(rest[0])))
		if !ok {
			return CLICommand{}, fmt.Errorf("未知频道: %s", rest[0])
		}
		return parseCLIModeArgs(mode, rest[1:])
	}
	if rawMode, ok := strings.CutPrefix(sub, "--mode="); ok {
		rawMode = strings.TrimSpace(rawMode)
		if rawMode == "" {
			return CLICommand{}, errors.New("--mode 需要指定频道名称")
		}
		mode, ok := parseCLIMode(strings.ToLower(rawMode))
		if !ok {
			return CLICommand{}, fmt.Errorf("未知频道: %s", rawMode)
		}
		return parseCLIModeArgs(mode, rest)
	}
	if rawMode, ok := strings.CutPrefix(sub, "-m="); ok {
		rawMode = strings.TrimSpace(rawMode)
		if rawMode == "" {
			return CLICommand{}, errors.New("-m 需要指定频道名称")
		}
		mode, ok := parseCLIMode(strings.ToLower(rawMode))
		if !ok {
			return CLICommand{}, fmt.Errorf("未知频道: %s", rawMode)
		}
		return parseCLIModeArgs(mode, rest)
	}
	if ctrl, ok := parseCLIControl(lower); ok {
		return parseCLIControlArgs(ctrl, rest)
	}
	if lower == "search" || lower == "/search" || lower == "hub" || lower == "/hub" {
		return parseCLIHubSearchArgs(rest)
	}
	if mode, ok := parseCLIMode(lower); ok {
		return parseCLIModeArgs(mode, rest)
	}

	if strings.HasPrefix(sub, "-") {
		return CLICommand{}, fmt.Errorf("未知选项: %s", sub)
	}
	return CLICommand{}, fmt.Errorf("未知命令: %s", sub)
}

func filterSystemArgs(args []string) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "" {
			continue
		}
		if strings.HasPrefix(arg, "-psn_") ||
			strings.HasPrefix(arg, "-test.") ||
			strings.HasPrefix(arg, resumeFlag) {
			continue
		}
		// macOS LaunchServices / AppKit injects paired defaults such as
		// -NSDocumentRevisionsDebugMode YES or -AppleLanguages (zh-Hans).
		if strings.HasPrefix(arg, "-NS") || strings.HasPrefix(arg, "-Apple") {
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
			}
			continue
		}
		out = append(out, arg)
	}
	return out
}

func parseCLIMode(token string) (appMode, bool) {
	key := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(token, "/")))
	if key == "" {
		return modeDouyin, false
	}
	switch key {
	case "hg", "hongguo", "红果":
		return modeHongguo, true
	case "dy", "douyin", "mydouyin", "抖音":
		return modeDouyin, true
	case "bili", "bilibili", "b站":
		return modeBili, true
	case "rr", "renren", "rrtv", "rrsp", "人人":
		return modeRenren, true
	case "tv", "mytv", "tvbox":
		return modeTVBox, true
	case "fq", "fanqie", "novel", "myfanqie", "番茄":
		return modeFanqie, true
	case "live", "mylive", "livehub", "直播":
		return modeLive, true
	case "xm", "xmly", "ximalaya", "myximalaya", "喜马拉雅":
		return modeXimalaya, true
	}
	return modeDouyin, false
}

func parseCLIControl(token string) (cliControl, bool) {
	switch strings.TrimPrefix(token, "/") {
	case "toggle", "playpause", "play-pause":
		return cliControlToggle, true
	case "pause":
		return cliControlPause, true
	case "next":
		return cliControlNext, true
	case "prev", "previous":
		return cliControlPrev, true
	case "mute":
		return cliControlMute, true
	default:
		return 0, false
	}
}

func parseCLIControlArgs(ctrl cliControl, rest []string) (CLICommand, error) {
	for _, tok := range rest {
		if tok == "-h" || tok == "--help" {
			return CLICommand{Kind: cliKindHelp}, nil
		}
		return CLICommand{}, fmt.Errorf("播放控制命令不接受额外参数: %s", tok)
	}
	return CLICommand{Kind: cliKindControl, Control: ctrl}, nil
}

func parseCLIHubSearchArgs(rest []string) (CLICommand, error) {
	var words []string
	afterDash := false
	for _, tok := range rest {
		if !afterDash {
			if tok == "--" {
				afterDash = true
				continue
			}
			if tok == "-h" || tok == "--help" {
				return CLICommand{Kind: cliKindHelp}, nil
			}
			if strings.HasPrefix(tok, "-") {
				return CLICommand{}, fmt.Errorf("未知选项: %s（若关键词以 - 开头，请放在 -- 之后）", tok)
			}
		}
		words = append(words, tok)
	}
	q := strings.TrimSpace(strings.Join(words, " "))
	if q == "" {
		return CLICommand{}, errors.New("search 需要提供搜索关键词")
	}
	return CLICommand{Kind: cliKindHubSearch, Query: q}, nil
}

func parseCLIModeArgs(mode appMode, rest []string) (CLICommand, error) {
	cmd := CLICommand{Kind: cliKindMode, Mode: mode}
	var words []string
	afterDash := false
	for i := 0; i < len(rest); i++ {
		tok := rest[i]
		if !afterDash {
			if tok == "--" {
				afterDash = true
				continue
			}
			if tok == "-h" || tok == "--help" {
				return CLICommand{Kind: cliKindHelp}, nil
			}
			if mode == modeHongguo {
				if tok == "-s" || tok == "--search" {
					cmd.SearchOnly = true
					continue
				}
				if tok == "-e" || tok == "--ep" {
					if i+1 >= len(rest) {
						return CLICommand{}, fmt.Errorf("%s 需要指定集数（如 --ep 3）", tok)
					}
					i++
					ep, err := parsePositiveEp(rest[i])
					if err != nil {
						return CLICommand{}, err
					}
					cmd.Episode = ep
					continue
				}
				if raw, ok := strings.CutPrefix(tok, "--ep="); ok {
					ep, err := parsePositiveEp(raw)
					if err != nil {
						return CLICommand{}, err
					}
					cmd.Episode = ep
					continue
				}
				if raw, ok := strings.CutPrefix(tok, "-e="); ok {
					ep, err := parsePositiveEp(raw)
					if err != nil {
						return CLICommand{}, err
					}
					cmd.Episode = ep
					continue
				}
			}
			if strings.HasPrefix(tok, "-") {
				return CLICommand{}, fmt.Errorf("未知选项: %s（若关键词以 - 开头，请放在 -- 之后）", tok)
			}
		}
		words = append(words, tok)
	}
	cmd.Query = strings.TrimSpace(strings.Join(words, " "))
	if cmd.Episode > 0 && cmd.Query == "" {
		return CLICommand{}, errors.New("--ep 需要配合剧名关键词使用")
	}
	return cmd, nil
}

func stripSecondInstanceProgramArg(args []string) []string {
	if len(args) == 0 {
		return args
	}
	first := strings.TrimSpace(args[0])
	if !strings.ContainsAny(first, `/\`) && !strings.HasSuffix(strings.ToLower(first), ".exe") {
		return args
	}
	name := first
	if idx := strings.LastIndexAny(first, `/\`); idx >= 0 {
		name = first[idx+1:]
	}
	base := strings.ToLower(strings.TrimSuffix(name, ".exe"))
	if base == "justream" || base == "mydouyin" || base == "douyin" {
		return args[1:]
	}
	return args
}

func parsePositiveEp(raw string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("集数必须为正整数: %q", raw)
	}
	return n, nil
}

// applyLaunchCLI runs any CLI command passed to a cold-started instance after
// WhenReady initializes the window and default mode.
func (a *app) applyLaunchCLI(args []string) {
	cmd, err := ParseCLI(args)
	if err != nil {
		log.Printf("cli: ignore launch args %q: %v", args, err)
		return
	}
	if cmd.Kind == cliKindNone {
		return
	}
	a.executeCLI(cmd, false)
}

// handleSecondInstance runs arguments forwarded from a second process over
// mygo's single-instance socket.
func (a *app) handleSecondInstance(args []string) {
	args = stripSecondInstanceProgramArg(args)
	cmd, err := ParseCLI(args)
	if err != nil {
		log.Printf("cli: ignore second-instance args %q: %v", args, err)
		return
	}
	if cmd.Kind == cliKindNone {
		a.resumeLaunch(args)
		a.cliBringToFront()
		return
	}
	a.executeCLI(cmd, true)
}

func (a *app) executeCLI(cmd CLICommand, fromSecondInstance bool) {
	switch cmd.Kind {
	case cliKindMode:
		if fromSecondInstance {
			a.cliBringToFront()
		}
		a.cliRunMode(cmd)
		a.redraw()
	case cliKindHubSearch:
		if fromSecondInstance {
			a.cliBringToFront()
		}
		a.openHubSearch(cmd.Query)
		a.redraw()
	case cliKindControl:
		// Control commands intentionally avoid bringing the window to front so
		// terminal coding stays uninterrupted.
		a.cliRunControl(cmd.Control)
		a.redraw()
	}
}

func (a *app) cliBringToFront() {
	if a.cli.bringToFront != nil {
		a.cli.bringToFront()
		return
	}
	if a.win == nil {
		return
	}
	if a.inTray || a.bossHidden {
		a.showFromTray()
		mygo.App.Focus()
		a.win.Invalidate()
		return
	}
	if a.win.IsMinimized() {
		a.win.Restore()
	}
	a.win.Show()
	mygo.App.Focus()
	a.win.Focus()
	a.win.Invalidate()
}

func (a *app) cliRunMode(cmd CLICommand) {
	a.hubUI.open = false
	if a.mode != cmd.Mode {
		a.switchMode(cmd.Mode)
	}
	switch cmd.Mode {
	case modeHongguo:
		a.cliRunHongguo(cmd)
	case modeDouyin:
		if cmd.Query != "" {
			a.search(cmd.Query)
		}
	case modeBili:
		if cmd.Query != "" {
			a.biliSearch(cmd.Query)
		}
	case modeRenren:
		if cmd.Query != "" {
			a.rrSearch(cmd.Query)
		}
	case modeTVBox:
		if cmd.Query != "" {
			a.tvSearch(cmd.Query)
		}
	case modeFanqie:
		if cmd.Query != "" {
			a.fqSearch(cmd.Query)
		}
	case modeLive:
		if cmd.Query != "" {
			if parsed := livepkg.ParseInput(cmd.Query, ""); parsed.OK || parsed.NeedsShortResolve {
				a.liveHubSearchNative(cmd.Query)
			} else {
				a.liveRunSearch(cmd.Query)
			}
		}
	case modeXimalaya:
		if cmd.Query != "" {
			a.xmSearch(cmd.Query)
		}
	}
}

func (a *app) cliRunHongguo(cmd CLICommand) {
	h := a.ensureHG()
	if cmd.Query == "" {
		return
	}
	a.cli.hgPlayGen++
	gen := a.cli.hgPlayGen
	if top := h.top(); top != nil && top.kind == hgPagePlayer {
		a.hgPop()
	}
	a.hgSearch(cmd.Query)
	if cmd.SearchOnly {
		return
	}
	searchPage := h.top()
	if searchPage == nil || searchPage.kind != hgPageSearch {
		return
	}
	a.cliHGAutoPlay(h, searchPage, cmd.Query, cmd.Episode, gen)
}

func (a *app) cliHGAutoPlay(h *hgApp, searchPage *hgPage, query string, ep int, gen int) {
	if h == nil || searchPage == nil {
		return
	}
	svc := h.svc
	// Reuse already loaded search results when the same query is on top.
	if searchPage.search != nil {
		if list := searchPage.search.active(); list != nil && list.loaded && len(list.items) > 0 {
			first := list.items[0]
			if ep <= 0 || svc == nil || first.ID == "" {
				a.hgOpenPlayer(first, nil, 0)
				return
			}
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), hgRequestTimeout)
				eps, err := svc.ListEpisodes(ctx, first.ID)
				cancel()
				a.post(func() {
					if a.cli.hgPlayGen != gen || a.mode != modeHongguo || a.hg != h || h.top() != searchPage {
						return
					}
					if err == nil && len(eps) > 0 {
						a.hgOpenPlayer(first, eps, ep-1)
					} else {
						a.hgOpenPlayer(first, nil, 0)
					}
					a.redraw()
				})
			}()
			return
		}
	}
	if svc == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), hgRequestTimeout)
		defer cancel()
		page, err := svc.Search(ctx, query, "", hg.SearchAll)
		if err != nil || len(page.Items) == 0 {
			return
		}
		first := page.Items[0]
		var eps []hg.Episode
		if ep > 0 && first.ID != "" {
			if list, err := svc.ListEpisodes(ctx, first.ID); err == nil && len(list) > 0 {
				eps = list
			}
		}
		a.post(func() {
			if a.cli.hgPlayGen != gen || a.mode != modeHongguo || a.hg != h || h.top() != searchPage {
				return
			}
			if ep > 0 && len(eps) > 0 {
				a.hgOpenPlayer(first, eps, ep-1)
			} else {
				a.hgOpenPlayer(first, nil, 0)
			}
			a.redraw()
		})
	}()
}

func (a *app) cliRunControl(ctrl cliControl) {
	switch ctrl {
	case cliControlToggle:
		if toggle := a.playPause(false, false); toggle != nil {
			toggle()
		}
	case cliControlPause:
		a.cliPause()
	case cliControlNext:
		a.cliStep(1)
	case cliControlPrev:
		a.cliStep(-1)
	case cliControlMute:
		a.cliMute()
	}
}

func (a *app) cliPause() {
	if a.pausePlayback() != nil {
		return
	}
	if a.mode == modeLive && a.livePlaying() && a.ml != nil {
		slotIdx := a.ml.focusedPlaySlot()
		if slotIdx >= 0 && slotIdx < len(a.ml.cells) && !a.ml.cells[slotIdx].paused {
			a.liveToggleCellPlay(slotIdx)
		}
	}
}

func (a *app) cliStep(delta int) {
	switch {
	case a.isShortVideo():
		if p := a.cur(); p != nil && p.plays() {
			a.stepVideo(p, delta, a.clockNow())
		}
	case a.hgPlaying():
		a.hg.player.lastNav = time.Time{}
		a.hgStepEpisode(delta)
	case a.biliPlaying():
		a.biliStepPart(delta)
	case a.rrPlaying():
		a.rrStepEpisode(delta)
	case a.tvPlaying():
		a.tvStepEpisode(delta)
	case a.mode == modeLive && a.livePlaying():
		a.liveStepPip(delta)
	case a.mode == modeXimalaya && a.xmPlaying():
		a.xmStepTrack(delta)
	}
}

func (a *app) cliMute() {
	if a.mode == modeLive && a.livePlaying() {
		a.liveToggleFocusedMute()
		return
	}
	a.setVolume(a.volume, !a.muted)
}
