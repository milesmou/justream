// Package app is JuStream's desktop window and the shared playback services
// behind its Hongguo, Bilibili, Renren, TVBox and live modes.
package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"

	"math"
	"net"

	"os"
	"path/filepath"
	"runtime"
	"slices"

	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"

	"douyin/internal/atomicfile"
	"douyin/internal/bili"

	"douyin/internal/hg"
	"douyin/internal/hub"
	"douyin/internal/live/livehub"
	"douyin/internal/media"
	"douyin/internal/rr"
	"douyin/internal/tvbox"
)

// players are what plays a video once it is opened: vp shows it, ap plays
// its sound if it has any, dec decodes a file, live a stream.
type players struct {
	file *media.File
	vp   videoPlayer
	ap   *audio.Player // nil when the clip has no audio, and for a stream, whose sound live plays
	dec  *paced        // vp's decoder for a file, whose clock stands in for a missing audio's
	live *media.Live   // AVPlayer for a streamed video or live room
	// stream is which of liveCandidates a live room plays, more whether
	// others are left after it.
	stream int
	more   bool
	// shownErr is the error the screen last showed for this load, logged once
	// (logShown).
	shownErr string
}

// close stops and lets go of whatever of pl there is.
func (pl players) close() {
	// Next may be waiting on a paused stream; stop it before VideoPlayer waits for it.
	if pl.live != nil {
		pl.live.Close()
	}
	if pl.vp != nil {
		pl.vp.Close() // closes its decoder, a stream with it
	}
	if pl.ap != nil {
		pl.ap.Close()
	}
	if pl.file != nil {
		pl.file.Close()
	}
}

// paced is a video's decoder whose frames last as long as the speed says:
// their own time divided by it. It counts the video's time it has decoded,
// a clock where the video has no sound to give one. It moves to another
// time as the player plays it again: asked to (seek), it says the video
// ended, which a looping player answers with Rewind, and Rewind goes there.
type paced struct {
	*media.VideoDecoder
	speed *atomic.Uint64 // the float64 bits, read on the player's goroutine
	done  atomic.Int64   // the video's time decoded, at its own speed
	to    atomic.Int64   // where to go, plus one; 0 for nowhere
}

// seek has the player go on from t, a few frames on.
func (p *paced) seek(t time.Duration) { p.to.Store(int64(t) + 1) }

func (p *paced) Next() (ui.VideoFrame, error) {
	if p.to.Load() != 0 {
		return ui.VideoFrame{}, io.EOF
	}
	f, err := p.VideoDecoder.Next()
	p.done.Add(int64(f.Duration))
	if s := math.Float64frombits(p.speed.Load()); s > 0 {
		f.Duration = time.Duration(float64(f.Duration) / s)
	}
	return f, err
}

func (p *paced) Rewind() error {
	if to := p.to.Swap(0); to != 0 {
		at := time.Duration(to - 1)
		p.done.Store(int64(at))
		if dec, ok := any(p.VideoDecoder).(interface {
			Seek(time.Duration) (time.Duration, error)
		}); ok {
			_, err := dec.Seek(at)
			return err
		}
		return p.VideoDecoder.RewindTo(at)
	}
	p.done.Store(0)
	return p.VideoDecoder.Rewind()
}

var speeds = []float64{3, 2.5, 2, 1.75, 1.5, 1.25, 1, 0.75}

const (
	ahead               = 2 // fetch another page before reaching the end of the list
	maxEmptySkipBatches = 4 // consecutive batches all skipped (live rooms, ads) before auto-refetch pauses
)

// stageHUD tracks auto-hide state for the video stage overlays (controls,
// caption, rail, top back button) and cursor. Overlays show once when the
// stage first opens (unless 清屏 is active); after that, switching videos does
// not wake the HUD in 沉浸播放 so manual switches and auto-next stay
// unobstructed until the pointer moves or the HUD is pinned (#247, #544),
// unless 切换视频时显示文案 asks for the new caption (#765).
type stageHUD struct {
	opened         bool
	wake           bool // the next frame shows the HUD from its own clock: a switch with 切换视频时显示文案 on (#765)
	activeAt       time.Time
	pointerX       float32
	pointerY       float32
	wasOver        bool
	overlayHovered bool
}

// want updates stage pointer activity and reports whether the HUD should be
// visible and how long until it should auto-hide.
func (h *stageHUD) want(now time.Time, px, py float32, over, pinned, clear bool) (show bool, hideIn time.Duration) {
	if !h.opened {
		h.opened = true
		if !clear {
			h.activeAt = now
		}
	}
	if h.wake {
		h.wake = false
		if !clear {
			h.activeAt = now
		}
	}
	switch {
	case over && (!h.wasOver || px != h.pointerX || py != h.pointerY):
		h.activeAt = now
		h.pointerX, h.pointerY = px, py
	case !over && h.wasOver:
		h.activeAt = time.Time{}
	}
	h.wasOver = over
	if pinned {
		return true, 0
	}
	if h.activeAt.IsZero() {
		return false, 0
	}
	elapsed := now.Sub(h.activeAt)
	if elapsed < controlsHideAfter {
		return true, controlsHideAfter - elapsed
	}
	return false, 0
}

// setClear switches 清屏 (#247): hides captions, rail, and danmaku (unless
// kept there, clearDanmaku, #902), and drops the idle controls timer so
// enabling it via J or settings immediately leaves only the video (while
// hovering the bottom bar or pausing still shows it).
func (a *app) setClear(on bool) {
	a.clear = on
	if on {
		a.barMoreOpen = false
		a.chaptersOpen = false
		a.scaleOpen = false
		a.stageHUD.activeAt = time.Time{}
	}
}

// syncWindowButtons hides the window's minimize, maximize and close buttons
// until the pointer comes over them while a player shows picture-only, in
// 清屏 (#350): as the cursor hides over the still picture, or leaves the
// corner, so do they. Only Windows draws them itself; elsewhere mygo leaves
// the system's.
func (a *app) syncWindowButtons() {
	hide := a.clear && a.clearStage
	if a.buttonsHide == hide {
		return
	}
	a.buttonsHide = hide
}

// app is read and changed on the main thread: by the view, and by goroutines through post.
type app struct {
	biliSidebar         dockLayout
	localFiles          localFileServer
	win                 *mygo.Window
	mainVideo, pipVideo nativeSurface
	videoRotation       videoRotation
	captureMu           sync.Mutex
	dir                 string
	cacheDir            string // persistent cache root (empty in tests unless explicitly configured)
	query               string // the search box every mode shows, one text for all
	paused              bool
	lastNav             time.Time
	slide               *slide    // the step to the video shown, sliding in over the last, or nil
	slides              int       // steps so far, each slide's own
	swipeAt             time.Time // the last trackpad scroll of the swipe on the stage
	picViewer           picViewer

	searchBox      ui.Handle
	portableSwitch portableSwitch
	toast          string    // a message to show once
	indicator      indicator // the speed or volume a key set, in the stage's middle (#26)
	// saveToasts are a download's progress and outcome, each changing the
	// toast of its ID in place, for the view to flush (#57, #1246).
	saveToasts []ui.Toast
	// saveProgress holds active in-flight download progress pills (Timeout < 0)
	// updated in place without restarting mygo's AddToast fade-in (#1246).
	saveProgress []saveProgressToast

	orbit       orbitState // 引力场 state (orbit.go)
	winBg       string     // the window's background color, as last set (view)
	clearStage  bool       // a player showed in this frame, which 清屏 leaves picture-only (view, #350)
	buttonsHide bool       // the window's buttons hide until hovered, as last set (syncWindowButtons)
	img         *images    // covers and avatars
	dmShapes    danmakuShapeCache
	biliLinks   map[string][]bili.CommentSegment

	// A slideshow's or live view's clock; a test can put its own.
	now       func() time.Time
	appActive func() bool // whether the app is the active one: mygo's, a test's own

	stopSuggest func() // cancels the shared search box's timer and pending result

	speeds         [modeCount]float64 // each mode's own speed (#217); 0 plays at 1x
	defaultSpeeds  [modeCount]float64 // per-mode global default speed (#576); 0 remembers last speed
	speedStep      float64            // 调速步进, one of speedSteps; 0 for the default
	volumeStepPct  int                // 音量步进 in percent; 0 defaults to 10
	keys           keyBindings        // every action's keys (shortcuts.go); zero for the defaults
	keyOverrides   map[string]string
	keyRec         *keyRecording      // 快捷键 waiting for a key, nil otherwise
	speedBits      atomic.Uint64      // speed for the decoders
	speedDue       time.Time          // when the speed the keys set reaches the players; zero once it has
	fwd            forward            // → held down (shortcuts.go)
	keyAt          keyTimes           // when each action's keys last ran it, for onKey's repeats (#1042)
	autoNext       bool               // 连播: the next video once one ends, rather than again
	reverseNext    bool               // 倒序连播: in an author's works or a 合集, 连播 goes up the list (#229)
	blurAction     string             // 切走窗口时, one of blurActions (#220)
	biliRight      [2]biliRightAction // a right click and a right double click on MyBili's picture (#361)
	biliRightGen   int                // a right click waiting to see whether a second follows
	blurAutoPause  bool               // streams opening while away must also start paused
	blurResume     func()             // plays on what leaving the app paused, as it comes back
	blurClick      blurResumeClick    // absorbs the window-activating click after cameBack auto-resumes (#510)
	blurPip        bool               // 小窗 opened as the app was left, closed as it comes back
	allowAdSources bool               // 允许含水印广告的源（默认关闭）
	loudnessNorm   bool               // 音量均衡: level every stream's loudness
	comp           companionSvc       // 客厅伴侣服务 (companion.go)
	dmOff          bool               // bullet comments hidden in a mode whose 弹 was never toggled: the one 弹 of before #771
	dmOffBy        map[string]bool    // each mode's own 弹, by appMode.String (#771)
	dmStyle        danmakuStyle       // bullet-comment speed, font size, stroke, opacity
	dmFont         string             // the family bullet comments are shaped in: the interface's, as themeFont last gave it (#1480)
	dmMergeOff     bool               // repeats each shown, rather than folded into one as 来了×12
	dmMergeText    bool               // a folded one's count as 来了(12) in its own white, not a pill (#349)
	dmOverBars     bool               // comments fly from the stage's top, over the black bar above a wide picture (#349)
	dmBlock        []string           // words whose bullet comments are not shown, kept on this computer
	dmBlockLower   []string           // pre-lowercased dmBlock kept in sync by setDanmakuBlock
	dmBlockText    string             // the blocked word being written in the settings
	dmBlockBox     ui.Handle
	dmBadges       map[dmBadgeKey]*dmBadge // merged comments' count pills, by count and size
	dmSprites      dmSpriteCache           // cached GPU canvases for flying bullet comments
	dmSettingsOpen bool                    // the bar's danmaku style popover

	quality         string  // the definition chosen for 红果, "" or "智能"
	liveQuality     string  // the live room definition chosen, "" or "智能" for live default
	volume          float64 // 0 to 1
	muted           bool
	clear           bool    // 清屏: the video alone, without its text, rail or bullet comments
	clearDanmaku    bool    // 清屏时保留弹幕 (#902)
	liveDanmakuOff  bool    // MyLive's 全部弹幕 off (#1193)
	liveHideGifts   bool    // 屏蔽礼物: live chats leave out gift messages (#1137)
	keepOverlay     bool    // 沉浸播放 off: the bar, caption and rail stay while playing (#143)
	revealOnSwitch  bool    // 切换视频时显示文案: in 沉浸播放 a switch shows the caption and bar until they idle out again (#765)
	keepIdleCaption bool    // 空闲时保留标题: in 沉浸播放 keep a single unshaded author + title line after controls hide (#795)
	dockLabels      bool    // 侧栏显示文字: the dock's names stay under its icons (#151)
	theater         bool    // 网页全屏: the video fills the window, the dock and bars away
	theaterPrev     bool    // theater as it was when full screen came on, which leaving it by toggle restores (#24)
	tookScreen      bool    // the player made the window full screen, and takes it out again; false for one the user made so (#1544)
	winFS           bool    // window full-screen state when win is nil (tests)
	topLeftEnd      float32 // the top bar's left group's right edge, as laid out last (searchField)
	topRightX       float32 // the top-right buttons' left edge, as laid out last
	autoTheater     bool    // 网页全屏 came on as the window shrank, and goes as it grows (syncMinSize)
	wasSmall        bool    // the window was smaller than the regular layout needs, as last laid out
	lastMinW        int     // last modeMinSize width seen by syncMinSize
	regularSize     [2]int  // the window's size as the regular layout last had it
	minSize         [2]int  // the least size last given the window
	winFrame        [2]int  // what a normal window's frame adds to its content, as last seen (#1417)
	barMoreOpen     bool    // the bar's menus
	qualityOpen     bool
	speedOpen       bool
	volumeOpen      bool
	chaptersOpen    bool
	chaptersReveal  bool
	scaleOpen       bool
	volumeRect      ui.Rect      // the volume slider's box as laid out last, so the speaker and it hover as one
	volumeHeld      bool         // the volume slider pressed: it stays open while the drag strays
	pip             *mygo.Window // 小窗, which shows the current video over other windows
	pipOn           bool
	pipGen          int              // counts setPip's turns: a window one made late is not the open 小窗 (#977)
	pipWins         []pipWindow      // every 小窗 window opened that has not reported closed (#977)
	newPip          func() pipWindow // a test's 小窗 window; nil opens a real one
	pipPress        pipPress
	pipUnpinned     bool      // false keeps 小窗 pinned over other windows by default (#531)
	pipRatio        float64   // the width/height 小窗 was last shaped to (fitPip), 0 for none yet
	pipShape        string    // 小窗方向, a pipShapes value: "" follows the picture (#371)
	pipNavAt        time.Time // 小窗's last wheel or ↑/↓ step (pipStep)
	stealth         stealth   // 隐身模式 (#370)
	alwaysOnTop     bool      // 窗口置顶: session-only, resets to false on restart
	seeThrough      float64   // how see-through the pinned window and 小窗 are, 0 (opaque) to maxSeeThrough (#15)
	// minimizeToTray hides the window in the tray as it is minimized, and
	// trayKeepsPlaying keeps what plays playing there (#362).
	// alwaysShowTray keeps the system tray icon resident from launch (#503).
	minimizeToTray, trayKeepsPlaying bool
	alwaysShowTray                   bool
	inTray                           bool          // the window is hidden in the tray (hideToTray)
	awayStop                         chan struct{} // ends following the video while no frame does (followAway)
	awayMainMin, awayMainOff         bool          // main window minimized or unfocused (may be occluded)
	// closeToTray keeps the app in the tray when the window closes (#33);
	// quitting is set once a quit is under way, which closes it all the same.
	closeToTray  bool
	quitting     bool
	shutdownDone bool
	stopReleases func()
	uiScale      float32         // 界面大小, one of uiScales; 0 for 100% (#37)
	uiFont       string          // 界面字体, "" for default, preset value, or custom family list (#498)
	uiFontDraft  string          // draft text in 设置 → 外观与窗口's 自定义字体 input
	uiFontCustom bool            // whether the 自定义字体 input row is open in Settings
	uiFontBox    ui.Handle       // focus handle for 自定义字体 input
	uiFontListFn func() []string // optional installed-font provider for tests; nil uses cached ui.FontFamilies()
	tray         trayHandle
	newTray      func() (trayHandle, error) // nil uses mygo.NewTray when a.win != nil

	heapTrimBusy atomic.Bool
	heapTrimFn   func() // nil uses debug.FreeOSMemory when a.win != nil

	screenLocked bool
	screenLocks  uint64
	// 老板键 (#48): bossHidden while it hid the window, bossResume plays
	// on what it paused; bossAcc is the key it took system wide, bossErr
	// why it could not.
	bossHidden                   bool
	bossResume                   func()
	bossAcc, bossErr             string
	globalPlayAcc, globalPlayErr string
	globalKeys                   globalShortcutHost // nil uses mygo.GlobalShortcut when a.win != nil
	nowPlaying                   nowPlayingShown    // what the system's media controls show (#786)
	// quit closes every window, the main one saving the settings as it
	// closes, and ends the app: the tray's 退出 and the brand menu's (#261).
	// A test puts its own.
	quit     func()
	dragging bool    // the progress pressed, being dragged
	dragAt   float32 // where along it, 0 to 1

	commentsBelow  bool    // 互动面板位置 下方: every mode's comments and live chat open under the video (#207, #325)
	commentsH      float32 // their height there; 0 until first laid out
	biliDrawerW    float32 // MyBili video's side panel's, as its edge left it; 0 for sideW's (#349)
	biliDrawerDrag sideDrag

	dockAwayMode         dockAwayMode
	dockFrameRect        dockFrameMetrics
	backToTop            backToTopTarget
	dockBackToTopKey     string
	dockBackToTopVisible bool
	autoScroll           autoScroll  // the middle button's autoscroll (#863)
	scrollables          scrollables // the grids it scrolls
	// softwareRender opts Windows into MYGO_GPU=0 (CPU + GDI) on launch when
	// D3D11 flip-model swapchains clash with HDR/OSD hooks (#457).
	softwareRender bool
	// fullScreenMaximized has Windows full screen keep the window maximized,
	// so that tools at the screen's top edge still show over it (#757).
	fullScreenMaximized bool

	stageHUD stageHUD // Stage HUD (controls, caption, rail, cursor) auto-hide state (ui.go).

	posted chan func() // what post runs, in a test without a window

	// keepAwake keeps the computer, and with display the display, from
	// sleeping until release; a test puts its own.
	keepAwake func(reason string, display bool) (release func())
	// awake releases what keeps the computer awake while a video plays,
	// which also kept the display on if awakeDisplay (syncAwake).
	awake        func()
	awakeDisplay bool

	upd updates // checking for new versions and installing them (update.go)

	settingsOpen          bool            // the settings dialog (settings.go)
	settingsPage          settingsPage    // the page of it shown
	settingsModeGroup     modeGroupID     // active group in 各模式专属
	settingsCollapsedMode [modeCount]bool // sibling mode cards collapsed in 各模式专属
	settingsQuery         string          // live global search query in settings nav
	settingsSearchBox     ui.Handle       // focus handle for global settings search input
	settingsKeyQuery      string          // live search query on 快捷键
	settingsKeyBox        ui.Handle       // focus handle for 快捷键 search input
	settingsKeyScope      string          // active scope filter pill on 快捷键 ("", "all", "window", "player", "short", "hongguo", "bili")
	settingsTVAdvOpen     bool            // collapsible MyTV 高级 · TMDB 与安卓源引擎 panel
	settingsCompOpen      bool            // collapsible 客厅电视伴侣 panel
	settingsDAVOpen       bool            // collapsible WebDAV 云同步 panel
	settingsSponsorOpen   bool            // collapsible B 站空降助手 panel (#278)
	sponsor               sponsorSettings
	settingsFile          string      // where the settings are kept, "" not to keep them
	dl                    dyDownloads // shared download list for 红果 and Bilibili
	saved                 settings    // latest settings queued for disk
	settingsSave          settingsWriter
	backup                backupState // the settings' 备份 page (#189)

	isolatedSearch map[hub.Source]bool
	hub            *hub.Log   // the cross-mode watch timeline and recent searches (hub_ui.go)
	hubUI          hubUIState // its 历史 / 全部来源搜索 panel
	hubRev         int        // counts what was recorded, so the panel reloads after one
	hubLast        hub.Item   // the item recorded last, which a relaunch for an update opens again (#131)

	mode             appMode
	brandMenuOpen    bool
	quitConfirmOpen  bool
	brandHoverAt     time.Time               // last pointer hover over brand-cluster for quick sibling tab linger
	groupLast        [modeGroupCount]appMode // last active mode remembered per mode group
	groupLastSet     [modeGroupCount]bool
	modes            modeLayout // their order and the ones hidden from the lists (#197)
	hg               *hgApp
	bili             *biliApp
	biliCDN          biliCDNSettings
	biliAudioQuality string
	pgcQuery         bili.PGCIndexQuery
	pgcFilterOpen    bool
	rr               *rrApp
	rrSaves          int // watch progress 人人视频 has been given, by any tab (#1506)
	tv               *tvApp
	ml               *liveApp

	subtitlesOff         bool
	subSize              float32 // 字幕大小, a scale of subSizes; 0 for 标准
	subtitleOpen         bool
	hgSignerURL          string
	hgSignerToken        string
	hgFeedScope          string // what 红果刷剧 plays, one of hgFeedScopes' values (#62)
	hgFeedEpisodes       bool   // 刷剧's navigation goes to another episode before another drama (#62)
	hgWheelVolume        bool   // Alt reverses the picture's wheel action
	hgNextSeasonOff      bool   // a season's last episode ends there, not on the next season's first (#189)
	hgSourceReader       bool   // Media Engine here rejected 红果's HEVC: open episodes with Source Reader (#52)
	hgOneEngine          bool   // the GPU's driver hangs with a second Media Engine open beside the one playing (#1442, #1561)
	hgOneEngineSet       *bool  // 单解码引擎 as chosen in 设置, nil for as hgOneEngine (#1561)
	hgDenseGrid          bool   // 红果's series grids show smaller cards, more to a screen (#199)
	hgSignerURLBox       ui.Handle
	hgSignerTokenBox     ui.Handle
	hgSignerURLFocused   bool
	hgSignerTokenFocused bool
	settingsWasOpen      bool // as of the last frame, so the dialog knows it opened or closed
	hgResetBusy          bool
	hevc                 hevcFix                                              // the one-click HEVC Video Extension install, Windows only
	installHEVCExt       func(context.Context, bool, func(int)) (bool, error) // test hook; nil means media.InstallHEVC
	newHGService         func(hg.Config) (hg.Service, error)                  // test hook for lazy Hongguo service creation
	newHGAccount         func(hg.Service) hgAccountAPI                        // test hook for the Hongguo account service
	openHGStream         func(ctx context.Context, rawURL string, opts media.StreamOptions, native bool) (players, error)
	newBiliService       func(bili.Config) bili.Service // desktop client or injected test service
	openBiliStream       func(ctx context.Context, rawURL string, opts media.StreamOptions, native bool) (players, error)

	biliGridDensity        string // "" (large), "medium", or "compact"
	biliDynamicGridDensity string // "large", "medium" (default), or "compact"
	biliWatchLayout        string // "" (classic wide) or "immersive" (full-height player + integrated sidebar)

	newRRService    func(rr.Config) rr.Service // test hook for lazy Renren Video service creation
	openRRStream    func(ctx context.Context, rawURL string, opts media.StreamOptions, native bool) (players, error)
	openExternalURL func(rawURL string) error // test hook for external browser launches
	newTVService    func(tvbox.Config) tvbox.Service
	newLiveHub      func(livehub.Config) (*livehub.Hub, error)
	newLiveService  func(livehub.Config, *livehub.Hub) liveService
	openLiveStream  func(ctx context.Context, rawURL string, opts media.StreamOptions, native bool) (players, error)
	openTVStream    func(ctx context.Context, rawURL string, opts media.StreamOptions, native, vod bool) (players, error)
	exposeStream    func(ctx context.Context, source string, opts media.StreamOptions, vod bool) (string, func(), error) // defaults to media.ExposeProxy
	cli             cliState                                                                                             // CLI dispatch state (cli.go)

	diskWriters map[string]*atomicfile.Writer // by file, the writers of saveInBackground (disk_writers.go)
}

func nameMatches(query string, names ...string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	return q == "" || slices.ContainsFunc(names, func(n string) bool { return strings.Contains(strings.ToLower(n), q) })
}

func seekRunsOut(paused bool, at, target, dur time.Duration) bool {
	return !paused && dur > 2*time.Second && target > at && target >= dur-time.Second
}

// seek has s's video go on from t: its picture a few frames on, its sound
// at once, its bullet comments loaded again from there. A seek that runs into
// the end loops it to the start, as the looping player does, and watch takes
// that for the end: 连播 goes on to the next video.

// loudnessNormNow is whether streams level their loudness (音量均衡): a
// stream takes it as it opens, and again whenever its sound is set.
var loudnessNormNow atomic.Bool

// atomicFloat is a float64 that goroutines read and write.
type atomicFloat struct{ bits atomic.Uint64 }

func (f *atomicFloat) Load() float64   { return math.Float64frombits(f.bits.Load()) }
func (f *atomicFloat) Store(v float64) { f.bits.Store(math.Float64bits(v)) }

// loudness is the gain the sound plays at: the volume, or none when muted.
func (a *app) loudness() float64 {
	if a.muted {
		return 0
	}
	return a.volume
}

// setVolume sets the sound of every video, muted or at v from 0 to 1.
func (a *app) setVolume(v float64, muted bool) {
	a.volume, a.muted = max(0, min(1, v)), muted
	a.refreshTrayMenu()
	g := a.loudness()
	volumeNow.Store(g)
	a.hgApplyVolume(a.sound(modeHongguo))
	a.biliApplyVolume(a.sound(modeBili))
	a.rrApplyVolume(a.sound(modeRenren))
	a.tvApplyVolume(a.sound(modeTVBox))
	a.liveApplyVolume()
}

// setLoudnessNorm turns 音量均衡 on or off for every stream, open or not.
func (a *app) setLoudnessNorm(on bool) {
	a.loudnessNorm = on
	loudnessNormNow.Store(on)
	a.setVolume(a.volume, a.muted) // each player sets its sound with loudnessNormNow
}

type pipWindow interface {
	Close()
	OnClosed(func()) (off func())
}

// setPip opens 小窗, which plays the current video over other windows, or
// closes it; the main window shows the video's cover meanwhile, minimized
// out of the way as 小窗 opens (#177): leavePip brings it back.
//
// mygo runs the main window's focus and blur, and what was posted, within
// its own calls (an await, AppKit's delegates), so setPip may run again
// while it opens a window (#977). Each turn counts in pipGen: a window
// whose turn passed while it was made closes at once. Every window opened
// stays in pipWins until it reports closed, and is closed again before
// another opens, so no 小窗 is left over, black, beside the one playing.
func (a *app) setPip(on bool) {
	if on == a.pipOn {
		return
	}
	a.pipOn = on
	a.pipGen++
	a.pipPress = pipPress{}
	if !on {
		a.pipVideo.hide()
		a.pip = nil
		a.closePips()
		a.redraw()
		return
	}
	a.pipRatio = 0 // shaped to the picture as it first shows
	open := a.newPip
	if open == nil {
		if a.win == nil { // a test's view
			return
		}
		open = a.openPipWindow
	}
	a.closePips()
	gen := a.pipGen
	w := open()
	a.pipWins = append(a.pipWins, w)
	w.OnClosed(func() {
		a.pipWins = slices.DeleteFunc(a.pipWins, func(x pipWindow) bool { return x == w })
		if a.pipOn && gen == a.pipGen { // closed from its own window
			a.pipGen++
			a.pipVideo.hide()
			a.pip, a.pipOn = nil, false
			a.pipPress = pipPress{}
			a.showMain()
			a.redraw()
		}
	})
	if gen != a.pipGen { // setPip ran again while the window was made
		w.Close()
		return
	}
	if mw, ok := w.(*mygo.Window); ok {
		a.pip = mw
		mw.SetAlwaysOnTop(!a.pipUnpinned)
		mw.SetOpacity(1 - a.seeThrough)
	}
	if gen == a.pipGen && a.win != nil {
		a.win.Minimize()
	}
}

// closePips closes every 小窗 window not yet closed, the one showing and
// any left from before; each leaves pipWins as it reports closed.
func (a *app) closePips() {
	for _, w := range slices.Clone(a.pipWins) {
		w.Close()
	}
}

func (a *app) openPipWindow() pipWindow {
	return mygo.NewWindow(mygo.WindowOptions{
		Title:           tl("聚合视频小窗"),
		Width:           480,
		Height:          270,
		MinWidth:        240,
		MinHeight:       135,
		StateKey:        "pip",
		Panel:           runtime.GOOS == "windows", // only the main window belongs in Alt+Tab
		Frameless:       true,
		BackgroundColor: "#000000",
		Content:         ui.View(a.pipView),
	})
}

// pipMinSide is the least 小窗's shorter side can be.
const pipMinSide = 135

// fitPip shapes 小窗 to a picture w×h as it shows, and again as another of
// another shape plays or a live stream's size comes (#252): a portrait
// picture gets a portrait window, not a landscape one with bars beside it,
// and resizing keeps that shape. 小窗方向 fixed to 竖屏 or 横屏 (#371)
// keeps 9:16 or 16:9 whatever plays, the picture contained in it.
func (a *app) fitPip(w, h int) {
	if w <= 0 || h <= 0 {
		return
	}
	w, h = pipFrame(a.pipShape, w, h)
	r := float64(w) / float64(h)
	if math.Abs(r-a.pipRatio) < 0.01 {
		return
	}
	a.pipRatio = r
	if a.pip == nil {
		return
	}
	cw, ch := a.pip.ContentSize()
	nw, nh := pipFit(cw, ch, w, h)
	a.pip.SetMinimumSize(onOff(w >= h, pipMinSide*16/9, pipMinSide), onOff(w >= h, pipMinSide, pipMinSide*16/9))
	a.pip.SetAspectRatio(r)
	a.pip.SetContentSize(nw, nh)
}

// pipShapes are 小窗方向's choices, in the order its button goes through
// them (#371).
var pipShapes = []struct{ value, label string }{{"", "自动"}, {"portrait", "竖屏"}, {"landscape", "横屏"}}

// pipFrame is the shape 小窗 takes for a picture w×h: its own, or 9:16 or
// 16:9 as 小窗方向 fixes it.
func pipFrame(shape string, w, h int) (int, int) {
	switch shape {
	case "portrait":
		return 9, 16
	case "landscape":
		return 16, 9
	}
	return w, h
}

// setPipShape picks 小窗方向, 小窗 reshaped as its next frame shows.
func (a *app) setPipShape(shape string) {
	a.pipShape, a.pipRatio = shape, 0
	a.redraw()
}

// pipStep is 小窗's wheel and ↑/↓ (#371): step, its 上一个 or 下一个,
// at most once in 400 ms, as the main window's wheel steps, a
// trackpad's swipe once.
func (a *app) pipStep(step func(int), d int) {
	if now := a.clockNow(); now.Sub(a.pipNavAt) >= 400*time.Millisecond {
		a.pipNavAt = now
		step(d)
		a.redraw()
	}
}

// pipFit is the size 小窗 of cw×ch takes for a picture w×h: its longer side
// kept, so a 小窗 made bigger stays so, the other one to the picture's
// shape, never under pipMinSide.
func pipFit(cw, ch, w, h int) (int, int) {
	long := max(cw, ch, pipMinSide*16/9)
	if w >= h {
		return long, max(pipMinSide, long*h/w)
	}
	return max(pipMinSide, long*w/h), long
}

// leavePip, from 小窗's 回到主窗口 and Escape, plays the video in the main
// window again, brought back from where setPip minimized it.
func (a *app) leavePip() {
	a.setPip(false)
	a.showMain()
}

// showMain brings the main window back up, minimized or not.
func (a *app) showMain() {
	if a.win != nil {
		a.win.Restore()
		a.win.Focus()
	}
}

// mainWindowOpacity returns the opacity applied to the main window (1 - seeThrough),
// regardless of whether always-on-top is enabled (#485).
func (a *app) mainWindowOpacity() float64 {
	return 1 - a.seeThrough
}

// syncAlwaysOnTop applies the main window's always-on-top state without
// changing workspace visibility (stays on the current macOS Space), and keeps
// window opacity synced regardless of whether the window is pinned (#485).
func (a *app) syncAlwaysOnTop() {
	if a.win != nil {
		a.win.SetAlwaysOnTop(a.alwaysOnTop)
		if !a.stealth.hides(a.win) { // 隐身模式 gives it back as it shows
			a.win.SetOpacity(a.mainWindowOpacity())
		}
	}
	if a.pip != nil {
		a.pip.SetAlwaysOnTop(!a.pipUnpinned)
		if !a.stealth.hides(a.pip) {
			a.pip.SetOpacity(1 - a.seeThrough)
		}
	}
}

const maxSeeThrough = 0.7

// seeThroughSteps are the pin button's menu's, opaque first.
var seeThroughSteps = []float64{0, 0.2, 0.4, 0.6}

func seeThroughLabel(v float64) string {
	if v == 0 {
		return "不透明"
	}
	return fmt.Sprintf("透明度 %d%%", int(math.Round(v*100)))
}

// setSeeThrough makes the windows v see-through, in tenths, for watching over
// other work (#15, #485), as the keys, the pin button's menu and the settings'
// slider do.
func (a *app) setSeeThrough(v float64) {
	a.seeThrough = min(maxSeeThrough, max(0, math.Round(v*10)/10))
	a.syncAlwaysOnTop()
}

// pickSeeThrough sets opacity from the keyboard shortcuts without forcing
// always-on-top (#485).
func (a *app) pickSeeThrough(v float64) {
	a.setSeeThrough(v)
	a.toast = seeThroughLabel(a.seeThrough)
}

// toggleAlwaysOnTop pins the main window over the others, or not, for this
// session.
func (a *app) toggleAlwaysOnTop() {
	a.alwaysOnTop = !a.alwaysOnTop
	a.syncAlwaysOnTop()
	a.toast = onOff(a.alwaysOnTop, "已置顶窗口，"+seeThroughKeyName+" 调透明度", "已取消置顶")
}

func (a *app) pipPinned() bool {
	return !a.pipUnpinned
}

// togglePipAlwaysOnTop pins 小窗 over other windows, or lets other windows
// cover it (#531).
func (a *app) togglePipAlwaysOnTop() {
	a.pipUnpinned = !a.pipUnpinned
	if a.pip != nil {
		a.pip.SetAlwaysOnTop(!a.pipUnpinned)
	}
	a.redraw()
}

// minSpeed and maxSpeed bound the speed; the menus' speeds are presets in it.
const minSpeed = 0.25

var maxSpeed = fastestSpeed(runtime.GOOS)

// fastestSpeed is the fastest goos's players keep the picture moving at.
// Above 3x, 3.01x already, Windows' IMFMediaEngine shows key frames alone,
// a picture every second or more for a Douyin video, as its clock and sound
// run on: it stops at the speed menu's 3x there (#1043).
func fastestSpeed(goos string) float64 {
	if goos == "windows" {
		return 3
	}
	return 4
}

// setSpeed plays m's videos at s, kept within the bounds to the hundredth,
// and the ones to come; the other modes keep their own (#217). What is not a
// speed plays at 1x.
func (a *app) setSpeed(m appMode, s float64) {
	cs := clampSpeed(s)
	if int(m) >= 0 && int(m) < modeCount {
		a.speeds[m] = cs
	}
	a.speedDue = time.Time{}
	a.applyRate()
}

// defaultSpeedOf returns m's configured global default speed, or 0 when m
// remembers the last playback speed across videos (#576).
func (a *app) defaultSpeedOf(m appMode) float64 {
	if int(m) < 0 || int(m) >= modeCount || a.defaultSpeeds[m] <= 0 {
		return 0
	}
	return a.defaultSpeeds[m]
}

// setDefaultSpeed configures m's global default speed (<=0 restores "记住上次").
// When a positive default speed is chosen, it also applies immediately to m.
func (a *app) setDefaultSpeed(m appMode, s float64) {
	if int(m) < 0 || int(m) >= modeCount {
		return
	}
	if math.IsNaN(s) || math.IsInf(s, 0) || s <= 0 {
		a.defaultSpeeds[m] = 0
		return
	}
	cs := clampSpeed(s)
	a.defaultSpeeds[m] = cs
	a.setSpeed(m, cs)
}

// resetModeSpeedToDefault restores m's active speed to its global default when
// starting a new video (#576). It is a no-op while m is in "记住上次" mode.
func (a *app) resetModeSpeedToDefault(m appMode) {
	if def := a.defaultSpeedOf(m); def > 0 {
		a.setSpeed(m, def)
	}
}

func clampSpeed(s float64) float64 {
	if math.IsNaN(s) || math.IsInf(s, 0) || s <= 0 {
		return 1
	}
	return math.Round(min(max(s, minSpeed), maxSpeed)*100) / 100
}

// speedSettle is how long the speed keys wait for another press before the
// players take the speed, so a run of presses changes each rate once (#26).
const speedSettle = 120 * time.Millisecond

// keySpeed records the speed a key chose; settleSpeed plays it once the
// presses stop.
func (a *app) keySpeed(s float64) {
	cs := clampSpeed(s)
	if int(a.mode) >= 0 && int(a.mode) < modeCount {
		a.speeds[a.mode] = cs
	}
	a.speedDue = a.clockNow().Add(speedSettle)
}

// settleSpeed plays the speed the keys chose once speedSettle has passed
// since the last press. Run every frame.
func (a *app) settleSpeed(c *ui.Context) {
	if a.speedDue.IsZero() {
		return
	}
	if wait := a.speedDue.Sub(a.clockNow()); wait > 0 {
		c.After(wait)
		return
	}
	a.speedDue = time.Time{}
	a.applyRate()
}

// applyRate plays every mode's videos at its rateOf, and the ones to come.
func (a *app) applyRate() {
	a.speedBits.Store(math.Float64bits(a.rate()))
	a.hgApplySpeed(a.rateOf(modeHongguo))
	a.biliApplySpeed(a.rateOf(modeBili))
	a.rrApplySpeed(a.rateOf(modeRenren))
	a.tvApplySpeed(a.rateOf(modeTVBox))
}

func (a *app) escape() {
	if a.hubUI.open {
		a.hubUI.open = false
		return
	}
	if a.brandMenuOpen {
		a.brandMenuOpen = false
		return
	}
	if a.picViewer.open {
		a.picViewer.open = false
		return
	}
	if a.upd.dialogOpen {
		a.upd.dialogOpen = false
		return
	}
	if a.settingsOpen {
		a.settingsOpen = false
		return
	}
	if a.mode == modeHongguo {
		if a.hgCloseAuthDialogs() {
			return
		}
		if a.enlarged() {
			a.setFullScreen(false)
			return
		}
		if a.hg != nil && a.hg.player != nil {
			hp := a.hg.player
			if hp.qualityOpen || hp.speedOpen || hp.volumeOpen || hp.dmSettingsOpen {
				hp.qualityOpen, hp.speedOpen, hp.volumeOpen, hp.dmSettingsOpen = false, false, false, false
				return
			}
		}
		if a.hg != nil && a.hg.root == hgRootOrbit && len(a.hg.stack) == 0 && a.hg.orbit.hotOpen {
			a.hg.orbit.hotOpen = false
			return
		}
		a.hgPop()
		return
	}
	if a.mode == modeBili {
		if a.bili != nil {
			if a.bili.loginOpen {
				a.biliCloseLogin()
				return
			}
			if a.bili.accountOpen {
				a.bili.accountOpen = false
				return
			}
		}
		if a.enlarged() {
			a.setFullScreen(false)
			return
		}
		if a.bili != nil && a.bili.player != nil {
			bp := a.bili.player
			if bp.favOpen {
				bp.favOpen = false
				return
			}
			if bp.audioOpen || bp.qualityOpen || bp.speedOpen || bp.volumeOpen || bp.dmSettingsOpen || bp.subtitleOpen || bp.coinOpen {
				bp.audioOpen, bp.qualityOpen, bp.speedOpen, bp.volumeOpen, bp.dmSettingsOpen, bp.subtitleOpen, bp.coinOpen = false, false, false, false, false, false, false
				return
			}
		}
		if a.bili != nil && a.bili.live != nil {
			lp := a.bili.live
			if lp.qualityOpen || lp.volumeOpen || lp.dmSettingsOpen {
				lp.qualityOpen, lp.volumeOpen, lp.dmSettingsOpen = false, false, false
				return
			}
		}
		a.biliPop()
		return
	}
	if a.mode == modeRenren {
		if a.rr != nil {
			if a.rr.loginOpen {
				a.rrCloseLogin()
				return
			}
			if a.rr.accountOpen {
				a.rr.accountOpen = false
				return
			}
		}
		if a.enlarged() {
			a.setFullScreen(false)
			return
		}
		if a.rrPlayerEscape() {
			return
		}
		a.rrPop()
		return
	}
	if a.mode == modeTVBox {
		a.tvEscape()
		return
	}
	if a.mode == modeLive {
		a.liveEscape()
		return
	}
}

func (a *app) setAllowAdSources(on bool) {
	a.allowAdSources = on
}

// pruneSkipped takes what the pages now skip out of the lists already loaded.
func (a *app) post(fn func()) {
	if a.win == nil { // a test's view without a window: its own queue, if it keeps one
		if a.posted != nil {
			a.posted <- fn
		}
		return
	}
	a.win.Update(func() {
		fn()
		if a.inTray {
			a.refreshTrayMenu()
		}
		if a.pip != nil {
			a.pip.Invalidate()
		}
		a.biliInvalidateWindows()
		a.liveInvalidateWindows()
	})
}

// postQuiet runs fn on the main thread without invalidating any window, so
// background polls whose state did not visibly change do not force a redraw.
func (a *app) postQuiet(fn func()) {
	if a.win == nil {
		if a.posted != nil {
			a.posted <- fn
		}
		return
	}
	mygo.RunOnMain(fn)
}

func (a *app) syncAwake() {
	on, display := false, false
	switch {
	case a.hgPlaying() && a.hg.player != nil:
		vp := a.hg.player.pl.vp
		on, display = vp != nil && vp.Playing(), true
	case a.biliPlaying() && a.bili.player != nil:
		vp := a.bili.player.pl.vp
		on, display = vp != nil && vp.Playing(), true
	case a.biliLivePlaying() && a.bili.live != nil:
		vp := a.bili.live.pl.vp
		on, display = vp != nil && vp.Playing(), true
	case a.rrPlaying() && a.rr.player != nil:
		vp := a.rr.player.pl.vp
		on, display = vp != nil && vp.Playing(), true
	case (a.tvPlaying() || a.tvLivePlaying()) && a.tv.player != nil:
		vp := a.tv.player.pl.vp
		on, display = vp != nil && vp.Playing(), true
	case a.mode == modeLive && a.liveAnyCellPlaying():
		on, display = true, true
	}
	if (!on || !display) && (a.biliAnyWindowPlaying() || a.liveAnyWindowPlaying()) {
		on, display = true, true
	}
	if on == (a.awake != nil) && (!on || display == a.awakeDisplay) {
		return
	}
	if a.awake != nil {
		a.awake()
		a.awake = nil
	}
	hold := a.keepAwake
	if hold == nil && a.win != nil {
		hold = mygo.Power.KeepAwake
	}
	if on && hold != nil {
		a.awake, a.awakeDisplay = hold("播放视频", display), display
	}
}

// play plays pl's picture, and its sound if sound, else none of it.
func (pl players) play(sound bool) {
	if pl.vp != nil {
		pl.vp.Play()
	}
	if pl.live != nil {
		pl.live.SetLoudnessNorm(loudnessNormNow.Load())
		pl.live.SetMuted(!sound)
		pl.live.SetVolume(volumeNow.Load())
		pl.live.Play()
	}
	if pl.ap != nil {
		if sound {
			pl.ap.Play()
		} else {
			pl.ap.Pause()
		}
	}
}

func (pl players) pause() {
	if pl.vp != nil {
		pl.vp.Pause()
	}
	if pl.live != nil {
		pl.live.Pause()
	}
	if pl.ap != nil {
		pl.ap.Pause()
	}
}

// step moves to the next (+1) or previous (-1) video. A wheel's momentum sends
// events for a second after the finger lifts, so one step per 400 ms.
// loops, and 连播 / 下一集 advances on time rather than waiting for the
// window to return. A window in the tray is followed too (hideToTray).
func (a *app) followWhileMinimized(w *mygo.Window) {
	setMin := func(on bool) {
		a.awayMainMin = on
		a.syncFollowAway()
	}
	setBlur := func(on bool) {
		a.awayMainOff = on
		a.syncFollowAway()
	}
	w.OnMinimize(func() { setMin(true) })
	w.OnRestore(func() {
		setMin(false)
		a.restoreExternalTray()
	})
	w.OnBlur(func() { setBlur(true) })
	w.OnFocus(func() { setBlur(false) })
	w.OnClosed(func() {
		a.awayMainMin, a.awayMainOff = false, false
		a.followAway(false)
	})
}

// windowAway reports whether any open app window may not be rendering UI
// frames (hidden in tray, minimized, or unfocused/occluded).
func (a *app) windowAway() bool {
	if a.inTray || a.awayMainMin || a.awayMainOff {
		return true
	}
	if a.win != nil && a.win.IsMinimized() {
		return true
	}
	return a.biliAnyWindowAway() || a.liveAnyWindowAway()
}

// awayPlaybackActive reports whether any player is actively playing (or
// loading its next episode/video) and needs periodic background ticks.
func (a *app) awayPlaybackActive() bool {
	if a.quitting {
		return false
	}
	if a.biliAnyWindowPlaybackActive() || a.liveAnyWindowPlaybackActive() {
		return true
	}
	switch {
	case a.hgPlaying():
		return a.hg.player != nil && !a.hg.player.paused && !a.hg.player.finished
	case a.biliPlaying():
		return a.bili.player != nil && !a.bili.player.paused && !a.bili.player.finished
	case a.biliLivePlaying():
		return a.bili.live != nil && !a.bili.live.paused
	case a.rrPlaying():
		return a.rr.player != nil && !a.rr.player.paused && !a.rr.player.finished
	case a.tvPlaying() || a.tvLivePlaying():
		return a.tv.player != nil && !a.tv.player.paused && !a.tv.player.finished
	}
	return false
}

// syncFollowAway runs the background tick loop only while a window is away
// and playback is active, stopping cleanly once focused or paused.
func (a *app) syncFollowAway() {
	a.refreshTrayMenu()
	a.followAway(a.windowAway() && a.awayPlaybackActive())
}

// followAway starts following the video with no frame to do it, or stops.
func (a *app) followAway(on bool) {
	switch {
	case on && a.awayStop == nil:
		stop := make(chan struct{})
		a.awayStop = stop
		go func() {
			t := time.NewTicker(minimizedTick)
			defer t.Stop()
			for {
				select {
				case <-stop:
					return
				case <-t.C:
					a.post(a.followVideo)
				}
			}
		}()
	case !on && a.awayStop != nil:
		close(a.awayStop)
		a.awayStop = nil
	}
}

// followVideo does for the video showing what its stage does each frame:
// where it plays, which keeps a stream's sound with its picture, in the
// feed 连播 once it looped, and in 红果 the next episode once one ended. Hongguo's Source Reader and TVBox play their
// sound apart too.
func (a *app) followVideo() {
	if !a.awayPlaybackActive() {
		a.syncFollowAway()
		return
	}
	follow := func(vp videoPlayer) {
		if s, ok := vp.(*streamPlayer); ok {
			s.update()
		}
	}
	a.biliFollowWindows(follow)
	a.liveFollowWindows(follow)
	switch {
	case a.hgPlaying():
		if hp := a.hg.player; hp != nil && !hp.paused {
			follow(hp.pl.vp)
			a.hgTick(hp, hp.at(), hp.duration()) // 下一集 as one ends, with 小窗 playing it (#177, #439)
		}
	case a.biliPlaying():
		if bp := a.bili.player; bp != nil && !bp.paused {
			follow(bp.pl.vp)
			a.biliTick(bp, bp.at(), bp.duration()) // the next part, episode or 合集 video, and the progress, with 小窗 playing it (#297)
		}
	case a.biliLivePlaying():
		if lp := a.bili.live; lp != nil && !lp.paused {
			follow(lp.pl.vp)
		}
	case a.rrPlaying():
		if rp := a.rr.player; rp != nil && !rp.paused {
			follow(rp.pl.vp)
			a.rrTick(rp, rp.at(), rp.duration())
		}
	case a.tvPlaying() || a.tvLivePlaying():
		if tp := a.tv.player; tp != nil && !tp.paused {
			follow(tp.pl.vp)
		}
	}
}

// advanceAfterFrame lets a manual selection made after this frame take precedence.
func authFailure(err error) string {
	var netErr net.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, errBiliNavIncomplete):
		return "incomplete or temporary API response"
	case errors.As(err, &netErr):
		return "network"
	default:
		return fmt.Sprintf("request or response failure %T", err)
	}
}

// Settings can show both accounts before either mode has started its network requests.
func (a *app) restoreLocalAccounts() {
	if a.newBiliService == nil {
		a.newBiliService = newDesktopBili
	}
	a.restoreBiliProfile()
}

func (a *app) onMainClose(e *mygo.CloseEvent) {
	if a.quitting && !a.shutdownDone {
		// COM can dispatch another WM_CLOSE while we release a player.
		e.PreventDefault()
		return
	}
	if a.keepInTray() {
		e.PreventDefault()
		a.hideToTray()
		return
	}
	a.shutdownBeforeDestroy()
}

func (a *app) beforeQuit(e *mygo.QuitEvent) {
	a.shutdownBeforeDestroy()
	if !a.shutdownDone && !e.SessionEnding {
		e.PreventDefault()
	}
}

// Windows installs this hook to drain players still being opened off the UI thread.
var shutdownPlayback func()

// OnClose and OnBeforeQuit run while the host window is still usable.
// OnClosed also covers a direct Destroy, which skips OnClose. All three run
// on the UI thread and may reenter one another during native calls.
func (a *app) shutdownBeforeDestroy() {
	if a.quitting {
		return
	}
	a.quitting = true
	// Persist pending changes before any slow player or WebView teardown (#504).
	if err := a.flushSettings(); err != nil {
		log.Printf("settings: flush on close: %v", err)
	}
	a.flushDiskWriters()
	a.unregisterGlobalKeys()
	a.destroyTray()
	a.syncNowPlaying() // quitting: the media keys go back to other apps
	a.followAway(false)
	if a.stopReleases != nil {
		a.stopReleases()
	}
	a.mainVideo.hide()
	a.setPip(false)
	a.hgClose()
	a.biliClose()
	a.rrClose()
	a.tvClose()
	a.liveClose()
	cctvH5E.close()
	a.stopCompanion()
	if a.win != nil && shutdownPlayback != nil {
		shutdownPlayback()
	}
	if a.hub != nil {
		_ = a.hub.Flush()
	}
	if err := a.flushSettings(); err != nil {
		log.Printf("settings: %v", err)
	}
	a.shutdownDone = true
}

// StateKey restores native fullscreen even though the new player starts out
// of theater mode. On Windows that also removes the caption buttons (#721).
// Leave fullscreen before the first frame, keeping normal bounds and maximize.
func (a *app) restoreLaunchWindow(goos string) {
	if goos == "windows" && a.fullScreen() {
		a.setWindowFull(false)
	}
}

// Run opens the window and blocks until it closes.
func Run() error {
	initRuntimePaths()
	if !mygo.App.RequestSingleInstanceLock() {
		log.Println("douyin: already running")
		return nil
	}
	var cliQueue cliInbox
	mygo.App.OnSecondInstance(func(args []string, _ string) { cliQueue.push(args) })
	startLog(logDir()) // after the lock: a second instance would rotate the first's log
	media.SyncLoopbackProxy()
	cache, err := appUserCacheDir()
	if err != nil {
		return err
	}
	a := &app{
		hgOneEngine: runtime.GOOS == "windows" && (hgOldIntelDriver(gpuNames()) || hgOldVega(gpuIDs())),
		dir:         filepath.Join(cache, "Douyin", "videos"),
		cacheDir:    filepath.Join(cache, "Douyin"),
	}
	a.loadSettings(settingsFile())
	log.Printf("settings: mode=%s path=%s", runtimeProfileMode(), a.settingsFile)
	if applySoftwareRenderEnv(runtime.GOOS, a.softwareRender) {
		log.Print("douyin: software UI rendering enabled (MYGO_GPU=0)")
	}
	a.loadDyDownloads()
	a.openHubLog()
	a.setCompanionMode(a.comp.effectiveMode(), false)
	os.RemoveAll(a.dir) // leftovers of a crashed run
	a.installZoomMenu()
	// A notification that launched the app may arrive before its window.
	var launchNotice string
	mygo.App.OnNotificationClick(func(id string) {
		if a.win == nil {
			launchNotice = id
			return
		}
		if a.hgOpenReleaseNotice(id) {
			mygo.App.Focus()
			a.win.Invalidate()
		}
	})
	mygo.App.WhenReady(func() {
		// mygo.App.Run points SetCrashOutput at PathLogs/crash.log (MyDouyin/logs);
		// restore Douyin/logs/crash.log so crashes and diagnostics stay together.
		setCrashLog(logDir())
		syncLinuxWindowButtons()
		if f := stallFile(); f != "" {
			go watchMainThread(context.Background(), func(fn func()) { go mygo.RunOnMain(fn) }, f, mainStallAfter)
		}
		healLaunchWindowState(runtime.GOOS)
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title:     tl(a.windowTitle()),
			Hidden:    false,
			Width:     launchWinW,
			Height:    launchWinH,
			MinWidth:  minWinW,
			MinHeight: minWinH,
			StateKey:  mainStateKey,
			// As MySpotify's: no title bar, the window buttons inset at the top left.
			TitleBarStyle:        mygo.TitleBarHidden,
			TitleBarHeight:       topBarHeight,
			TrafficLightPosition: &mygo.Point{X: 18, Y: 18},
			BackgroundColor:      onOff(a.orbit.theme == "dark" || a.orbit.theme == "" && mygo.Theme.IsDark(), darkPal.bgHex, lightPal.bgHex),
			Content: ui.View(func(c *ui.Context) {
				if !a.quitting {
					a.view(c)
				}
			}),
		})
		a.restoreLaunchWindow(runtime.GOOS)
		a.healWindowBounds(runtime.GOOS)
		// Restore local account state after a.win exists so Bilibili's image
		// cache initializes with releasePixels enabled.
		a.restoreLocalAccounts()
		// Install the CCTV H5E decryptor; its hidden WebView is created on
		// the first encrypted CCTV segment, never unless one is played.
		a.installCCTVH5E()
		// loadSettings ran before the window, when applyThemeSource could not
		// reach the native parts: without this, Windows' caption buttons are
		// drawn for the system's appearance, black on a dark page (#57, #59).
		a.applyThemeSource()
		a.stopReleases = a.hgWatchReleases()
		mygo.App.OnBeforeQuit(a.beforeQuit)
		a.quit = mygo.App.Quit
		a.applyBossKey()
		a.applyStealthKey()
		a.syncTray()
		if runtime.GOOS == "windows" {
			offLock := mygo.Power.OnLockScreen(a.pauseOnScreenLock)
			offUnlock := mygo.Power.OnUnlockScreen(func() { a.screenLocked = false })
			a.win.OnClosed(func() {
				offLock()
				offUnlock()
			})
		}
		a.win.OnClose(a.onMainClose)
		a.win.OnBlur(a.windowBlurred)
		mygo.App.OnActivate(a.reopened)
		// mygo clears native key state on blur, so clear app-owned held player
		// shortcuts at the same boundary instead of waiting for a missing KeyUp.
		a.win.OnBlur(a.clearHeldPlayerKey)
		a.win.OnFocus(a.cameBack)
		a.followWhileMinimized(a.win)
		a.win.OnMinimize(func() {
			a.post(func() {
				if a.awayMainMin { // a Dock may already have restored the window
					a.minimizedToTray()
				}
			})
		})
		a.win.OnClosed(a.shutdownBeforeDestroy)
		a.win.OnLeaveFullScreen(func() {
			a.tookScreen = false
			a.syncAlwaysOnTop()
			a.healWindowBoundsLater()
		})
		a.win.OnUnmaximize(a.healWindowBoundsLater)
		switch a.mode {
		case modeHongguo:
			a.ensureHG()
			a.hgEnsureActiveLoaded()
		case modeBili:
			a.ensureBili()
			a.biliEnsureActiveLoaded()
		case modeRenren:
			a.ensureRR()
			a.rrEnsureActiveLoaded()
		case modeTVBox:
			a.ensureTV()
			a.tvEnsureActiveLoaded()
		case modeLive:
			a.ensureLive()
			a.liveEnsureActiveLoaded()
		}
		if launchNotice != "" {
			a.hgOpenReleaseNotice(launchNotice)
		}
		a.resumeLaunch(os.Args[1:])
		a.applyLaunchCLI(os.Args[1:])
		cliQueue.attach(a)
		a.watchUpdates()
		mygo.Theme.OnUpdated(func() { a.post(func() {}) })
	})
	log.Println("douyin: running")
	return mygo.App.Run()
}

func (a *app) cancelSuggestions() {
	if a.stopSuggest != nil {
		a.stopSuggest()
		a.stopSuggest = nil
	}
}

// All modes using a.query share one debounce timer. Posting even an empty
// callback invalidates every open player window, so only post a live result.
func (a *app) scheduleSuggestions(delay, timeout time.Duration, fetch func(context.Context, string) ([]string, error), apply func(string, []string)) {
	a.cancelSuggestions()
	q := strings.TrimSpace(a.query)
	if q == "" {
		apply("", nil)
		return
	}
	if delay <= 0 {
		delay = 300 * time.Millisecond
	}
	ctx, cancel := context.WithCancel(context.Background())
	timer := time.AfterFunc(delay, func() {
		if ctx.Err() != nil {
			return
		}
		req, done := context.WithTimeout(ctx, timeout)
		defer done()
		words, err := fetch(req, q)
		if err != nil || req.Err() != nil {
			return
		}
		a.post(func() {
			// The user may have switched modes after the result was queued.
			if ctx.Err() == nil && strings.TrimSpace(a.query) == q {
				apply(q, words)
			}
		})
	})
	a.stopSuggest = func() {
		cancel()
		timer.Stop()
	}
}

var volumeNow atomicFloat

const minimizedTick = 250 * time.Millisecond
const seekBufferDelay = 300 * time.Millisecond

func downloadProgress(done, total int64) string {
	const mb = 1 << 20
	if total <= 0 {
		return fmt.Sprintf("下载中 %.0f MB", float64(done)/mb)
	}
	return fmt.Sprintf("下载中 %d%%（共 %.1f MB）", done*100/total, float64(total)/mb)
}
