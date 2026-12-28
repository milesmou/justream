package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
	"douyin/internal/hub"
	livepkg "douyin/internal/live"
	"douyin/internal/live/livehub"
	"douyin/internal/media"
)

type fakeLiveVideoPlayer struct {
	mu      sync.Mutex
	url     string
	playing bool
	closed  bool
	muted   bool
	volume  float64
	err     error
}

func (p *fakeLiveVideoPlayer) Play() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.closed {
		p.playing = true
	}
}

func (p *fakeLiveVideoPlayer) Pause() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.playing = false
}

func (p *fakeLiveVideoPlayer) Playing() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.playing && !p.closed && p.err == nil
}

func (p *fakeLiveVideoPlayer) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	p.playing = false
}

func (p *fakeLiveVideoPlayer) Err() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.err
}

func (p *fakeLiveVideoPlayer) Size() (int, int)        { return 1920, 1080 }
func (p *fakeLiveVideoPlayer) Position() time.Duration { return 12 * time.Second }
func (p *fakeLiveVideoPlayer) Duration() time.Duration { return 0 }
func (p *fakeLiveVideoPlayer) Seeking() bool           { return false }
func (p *fakeLiveVideoPlayer) Seek(time.Duration)      {}
func (p *fakeLiveVideoPlayer) SetSpeed(float64)        {}

func (p *fakeLiveVideoPlayer) SetVolume(v float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.volume = v
}

func (p *fakeLiveVideoPlayer) SetMuted(m bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.muted = m
}

func (p *fakeLiveVideoPlayer) isClosed() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.closed
}

func (p *fakeLiveVideoPlayer) isMuted() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.muted || p.volume == 0
}

func (p *fakeLiveVideoPlayer) setErr(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.err = err
}

type stubLiveBackend struct {
	mu            sync.Mutex
	statuses      map[string]livepkg.RoomStatus
	plans         map[string]livepkg.StreamPlan
	resolveCalls  map[string]int
	lastRequest   livepkg.StreamRequest
	dmFeeds       map[string][]livepkg.DanmakuMsg
	dmActive      map[string]int
	canSend       map[livepkg.Platform]bool
	sendErr       error // what the platform answers a send with
	sentDanmaku   []string
	searchResults []livepkg.SearchRoom
	searchErr     error
	follows       []livepkg.AccountFollows
}

func (s *stubLiveBackend) AccountFollows(context.Context) []livepkg.AccountFollows {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.follows)
}

func newStubLiveBackend() *stubLiveBackend {
	return &stubLiveBackend{
		statuses:     map[string]livepkg.RoomStatus{},
		plans:        map[string]livepkg.StreamPlan{},
		resolveCalls: map[string]int{},
		dmFeeds:      map[string][]livepkg.DanmakuMsg{},
		dmActive:     map[string]int{},
		canSend:      map[livepkg.Platform]bool{},
	}
}

func (s *stubLiveBackend) key(p livepkg.Platform, roomID string) string {
	return string(p) + ":" + strings.TrimSpace(roomID)
}

func (s *stubLiveBackend) ResolveInput(_ context.Context, raw string, fallback livepkg.Platform) (livepkg.ParsedInput, error) {
	parsed := livepkg.ParseInput(raw, fallback)
	if parsed.OK {
		return parsed, nil
	}
	return parsed, errors.New(firstNonEmptyStr(parsed.Reason, "invalid input"))
}

func (s *stubLiveBackend) CheckStatus(_ context.Context, platform livepkg.Platform, roomID string) (livepkg.RoomStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st, ok := s.statuses[s.key(platform, roomID)]; ok {
		return st, nil
	}
	return livepkg.RoomStatus{
		Platform:  platform,
		RoomID:    roomID,
		Anchor:    livePlatformLabel(platform) + "主播" + roomID,
		Title:     "精彩直播 " + roomID,
		State:     livepkg.StateLive,
		CheckedAt: time.Now(),
	}, nil
}

func (s *stubLiveBackend) CheckStatuses(ctx context.Context, channels []livepkg.Channel) map[string]livepkg.RoomStatus {
	out := make(map[string]livepkg.RoomStatus, len(channels))
	for _, ch := range channels {
		st, _ := s.CheckStatus(ctx, ch.Platform, ch.RoomID)
		k := ch.ID
		if k == "" {
			k = s.key(ch.Platform, ch.RoomID)
		}
		out[k] = st
	}
	return out
}

func (s *stubLiveBackend) ResolveStream(_ context.Context, req livepkg.StreamRequest) (livepkg.StreamPlan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := s.key(req.Platform, req.RoomID)
	s.resolveCalls[k]++
	s.lastRequest = req
	seq := s.resolveCalls[k]
	if plan, ok := s.plans[k]; ok {
		return plan, nil
	}
	return livepkg.StreamPlan{
		Platform:       req.Platform,
		RoomID:         req.RoomID,
		RealRoomID:     req.RoomID,
		Title:          fmt.Sprintf("%s 房间 %s", livePlatformLabel(req.Platform), req.RoomID),
		Anchor:         fmt.Sprintf("%s主播%s", livePlatformLabel(req.Platform), req.RoomID),
		Category:       "英雄联盟",
		State:          livepkg.StateLive,
		FlvURL:         fmt.Sprintf("https://cdn.example.com/%s/%s/main-%d.flv", req.Platform, req.RoomID, seq),
		FlvFallbackURL: fmt.Sprintf("https://cdn.example.com/%s/%s/h264-%d.flv", req.Platform, req.RoomID, seq),
		HlsURL:         fmt.Sprintf("https://cdn.example.com/%s/%s/index-%d.m3u8", req.Platform, req.RoomID, seq),
		Qualities: []livepkg.Quality{
			{ID: "0", Label: "蓝光 10M", Active: req.QualityID == "" || req.QualityID == "0"},
			{ID: "2000", Label: "超清", Active: req.QualityID == "2000"},
		},
		Lines: []livepkg.Line{
			{ID: "tx", Label: "主线路 TX", Active: req.LineID == "" || req.LineID == "tx"},
			{ID: "ali", Label: "备用线路 ALI", Active: req.LineID == "ali"},
		},
	}, nil
}

func (s *stubLiveBackend) Search(_ context.Context, keyword string, platform livepkg.Platform) ([]livepkg.SearchRoom, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	kw := strings.ToLower(strings.TrimSpace(keyword))
	var out []livepkg.SearchRoom
	for _, rm := range s.searchResults {
		if platform != "" && rm.Platform != platform {
			continue
		}
		if kw == "" || strings.Contains(strings.ToLower(rm.Anchor), kw) || strings.Contains(strings.ToLower(rm.Title), kw) || strings.Contains(strings.ToLower(rm.Category), kw) {
			out = append(out, rm)
		}
	}
	return out, s.searchErr
}

func (s *stubLiveBackend) ConnectDanmaku(ctx context.Context, platform livepkg.Platform, roomID string, onMsg func(livepkg.DanmakuMsg)) error {
	k := s.key(platform, roomID)
	s.mu.Lock()
	s.dmActive[k]++
	feed := append([]livepkg.DanmakuMsg(nil), s.dmFeeds[k]...)
	s.mu.Unlock()

	livepkg.NotifyDanmakuStatus(ctx, true, nil)
	for _, m := range feed {
		onMsg(m)
	}
	<-ctx.Done()

	s.mu.Lock()
	s.dmActive[k]--
	s.mu.Unlock()
	return ctx.Err()
}

func (s *stubLiveBackend) activeDanmakuCount(p livepkg.Platform, roomID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dmActive[s.key(p, roomID)]
}

func (s *stubLiveBackend) resolveCount(p livepkg.Platform, roomID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.resolveCalls[s.key(p, roomID)]
}

func (s *stubLiveBackend) CanSendDanmaku(platform livepkg.Platform) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.canSend[platform]
}

// SendDanmaku answers as livehub does for retained platforms.
func (s *stubLiveBackend) SendDanmaku(_ context.Context, platform livepkg.Platform, roomID, text string) (livepkg.DanmakuMsg, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.canSend[platform] {
		return livepkg.DanmakuMsg{}, errors.New("not logged in")
	}
	if s.sendErr != nil {
		return livepkg.DanmakuMsg{}, s.sendErr
	}
	s.sentDanmaku = append(s.sentDanmaku, roomID+":"+text)
	msg := livepkg.DanmakuMsg{Platform: platform, Text: text}
	return msg, nil
}

type myLiveTestEnv struct {
	a       *app
	tt      *ui.Tester
	backend *stubLiveBackend
	clock   time.Time
	mu      sync.Mutex
	opened  []*fakeLiveVideoPlayer
	failURL map[string]error
}

func newMyLiveTestEnv(t *testing.T) *myLiveTestEnv {
	t.Helper()
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "settings.json")
	backend := newStubLiveBackend()

	env := &myLiveTestEnv{
		backend: backend,
		clock:   time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC),
		failURL: map[string]error{},
	}

	a := &app{
		posted:         make(chan func(), 256),
		mode:           testInactiveMode,
		volume:         1.0,
		newBiliService: func(bili.Config) bili.Service { return &stubBiliService{} },
		newLiveService: func(_ livehub.Config, _ *livehub.Hub) liveService {
			return backend
		},
	}
	a.now = func() time.Time {
		env.mu.Lock()
		defer env.mu.Unlock()
		return env.clock
	}
	a.openLiveStream = func(_ context.Context, rawURL string, _ media.StreamOptions, _ bool) (players, error) {
		env.mu.Lock()
		ferr := env.failURL[rawURL]
		env.mu.Unlock()
		if ferr != nil {
			return players{}, ferr
		}
		fp := &fakeLiveVideoPlayer{url: rawURL, playing: true, volume: 1.0}
		env.mu.Lock()
		env.opened = append(env.opened, fp)
		env.mu.Unlock()
		return players{vp: fp}, nil
	}
	a.settingsFile = settingsPath
	a.openHubLog()
	tt := newTester(a)
	tt.SetSize(1360, 860)
	tt.Frame()

	env.a = a
	env.tt = tt
	cleanupTestApp(t, a)
	t.Cleanup(func() {
		a.liveClose()
	})
	return env
}

func (e *myLiveTestEnv) advance(d time.Duration) {
	e.mu.Lock()
	e.clock = e.clock.Add(d)
	e.mu.Unlock()
	e.tt.Advance(d)
	e.settle()
}

func (e *myLiveTestEnv) settle() {
	for range 12 {
		e.tt.Frame()
		drained := false
		deadline := time.After(15 * time.Millisecond)
	loop:
		for {
			select {
			case fn := <-e.a.posted:
				fn()
				drained = true
			case <-deadline:
				break loop
			}
		}
		if !drained {
			break
		}
	}
	e.tt.Frame()
}

func (e *myLiveTestEnv) lastPlayer() *fakeLiveVideoPlayer {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.opened) == 0 {
		return nil
	}
	return e.opened[len(e.opened)-1]
}

func TestMyLiveModeSettingsMigrationAndShortcut(t *testing.T) {
	// 1. Load legacy settings containing removed modes and no live entry.
	legacyJSON := `{
		"modeOrder": ["bilibili", "douyin", "hongguo", "tiktok", "youtube", "renren", "tvbox", "fanqie"],
		"hiddenModes": ["tiktok"]
	}`
	a := settingsApp(t, legacyJSON)
	ordered := a.modes.ordered()
	if want := []appMode{modeBili, modeHongguo, modeRenren, modeTVBox, modeLive}; !slices.Equal(ordered, want) {
		t.Fatalf("legacy mode order = %v, want %v", ordered, want)
	}
	shown := a.modes.shown()
	if !slices.Contains(shown, modeLive) {
		t.Fatalf("legacy mode menu = %v, want live visible and retired modes omitted", shown)
	}

	// 2. Identity, accent, shortcut reservation, and Cmd+9 lazy initialization.
	for _, raw := range []string{"live", "mylive", "livehub", "LIVE"} {
		if got := parseAppMode(raw); got != modeLive {
			t.Fatalf("parseAppMode(%q) = %v, want modeLive", raw, got)
		}
	}
	if modeLive.String() != "live" || modeTitle(modeLive) != "聚合直播" || modeLogo(modeLive) != liveLogo {
		t.Fatalf("modeLive identity mismatch: str=%q title=%q", modeLive.String(), modeTitle(modeLive))
	}
	if !strings.HasSuffix(modeKeyName(modeLive), "4") {
		t.Fatalf("modeKeyName(modeLive) = %q, want Cmd/Ctrl+4", modeKeyName(modeLive))
	}
	if what, ok := reservedKey(keyCombo{ui.Cmd, ui.Key4}); !ok || what != "窗口快捷键" {
		t.Fatalf("Cmd+4 reserved = (%q, %v), want window shortcut", what, ok)
	}
	if paletteFor(true, modeLive).accent != liveAccent || paletteFor(false, modeLive).accent != liveAccent {
		t.Fatal("paletteFor(modeLive) did not apply liveAccent")
	}

	env := newMyLiveTestEnv(t)
	if env.a.ml != nil {
		t.Fatal("MyLive must stay lazily nil before entering modeLive")
	}
	env.tt.Key(ui.Cmd, ui.Key4)
	env.settle()
	if env.a.mode != modeLive || env.a.ml == nil || env.a.ml.hub == nil {
		t.Fatalf("Cmd+5 did not switch to modeLive and initialize liveApp: mode=%v ml=%v", env.a.mode, env.a.ml)
	}
}

func TestMyLivePasteToWatchAutoGroupAndShelfActions(t *testing.T) {
	env := newMyLiveTestEnv(t)
	env.backend.statuses["huya:660000"] = livepkg.RoomStatus{
		Platform:  livepkg.PlatformHuya,
		RoomID:    "660000",
		Title:     "LPL 夏季赛总决赛",
		Anchor:    "英雄联盟官方",
		Category:  "英雄联盟",
		State:     livepkg.StateLive,
		CheckedAt: env.clock,
	}
	env.backend.plans["huya:660000"] = livepkg.StreamPlan{
		Platform: livepkg.PlatformHuya,
		RoomID:   "660000",
		Title:    "LPL 夏季赛总决赛",
		Anchor:   "英雄联盟官方",
		Category: "英雄联盟",
		State:    livepkg.StateLive,
		FlvURL:   "https://al.flv.huya.com/src/660000-hevc.flv",
	}

	env.a.switchMode(modeLive)
	env.settle()

	// Paste prefixed command hy:660000 into the smart input bar and click Add & Watch.
	env.a.ml.rawInput = "hy:660000"
	env.tt.Frame()
	if err := env.tt.Click("添加并观看"); err != nil {
		t.Fatalf("click 添加并观看: %v", err)
	}
	env.settle()

	cell0 := env.a.ml.cells[0]
	if cell0.platform != livepkg.PlatformHuya || cell0.roomID != "660000" || cell0.pl.vp == nil || !cell0.pl.vp.Playing() {
		t.Fatalf("hy:660000 did not immediately play in slot 0: platform=%q room=%q vp=%v", cell0.platform, cell0.roomID, cell0.pl.vp)
	}

	// Verify channel was added to FollowStore and auto-enriched to Anchor + "LOL" group via MatchGroup.
	channels := env.a.ml.follows.List()
	if len(channels) != 1 {
		t.Fatalf("follows count = %d, want 1", len(channels))
	}
	if channels[0].Name != "英雄联盟官方" || channels[0].Group != "LOL" {
		t.Fatalf("auto-enriched channel = %+v, want Name=英雄联盟官方 Group=LOL", channels[0])
	}

	// Verify cross-mode hub watch history & hub provider Search (both direct input and followed streamer keyword).
	recent := env.a.hub.Recent(0)
	if len(recent) == 0 || recent[0].Source != hub.Live || recent[0].ID != "huya:660000" || !recent[0].Live {
		t.Fatalf("hub watch log = %+v, want hub.Live huya:660000", recent)
	}
	var liveProv hub.Provider
	for _, p := range env.a.hubProviders() {
		if p.Source() == hub.Live {
			liveProv = p
		}
	}
	if liveProv == nil {
		t.Fatal("hubProviders() missing hub.Live provider")
	}
	hits, err := liveProv.Search(context.Background(), "斗鱼9999")
	if err != nil || len(hits) == 0 || hits[0].ID != "douyu:9999" {
		t.Fatalf("hub.Live direct command search = %+v, err=%v", hits, err)
	}
	subHits, err := liveProv.Search(context.Background(), "英雄联盟")
	if err != nil || len(subHits) == 0 || subHits[0].ID != "huya:660000" {
		t.Fatalf("hub.Live followed search = %+v, err=%v", subHits, err)
	}

	// Custom group add/rename/delete and JSON ExportBackup/ImportBackup round-trip.
	env.a.liveAddCustomGroup("FPS")
	if !slices.Contains(env.a.ml.follows.CustomGroups(), "FPS") {
		t.Fatalf("custom groups missing FPS: %v", env.a.ml.follows.CustomGroups())
	}
	env.a.liveRenameGroup("FPS", "CS2")
	if !slices.Contains(env.a.ml.follows.CustomGroups(), "CS2") || slices.Contains(env.a.ml.follows.CustomGroups(), "FPS") {
		t.Fatalf("renamed custom groups = %v", env.a.ml.follows.CustomGroups())
	}

	exported, err := env.a.ml.follows.ExportBackup()
	if err != nil {
		t.Fatal(err)
	}
	otherStore, err := livepkg.NewFollowStore(filepath.Join(t.TempDir(), "imported.json"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := otherStore.ImportBackup(exported)
	if err != nil || res.Added != 1 || !slices.Contains(otherStore.CustomGroups(), "CS2") {
		t.Fatalf("ImportBackup res=%+v groups=%v err=%v", res, otherStore.CustomGroups(), err)
	}
	env.a.liveDeleteGroup("CS2")
	if slices.Contains(env.a.ml.follows.CustomGroups(), "CS2") {
		t.Fatalf("deleted group CS2 still present: %v", env.a.ml.follows.CustomGroups())
	}
}

func TestLiveHubDanmakuIgnoresVideoClear(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a := env.a
	a.now = nil
	a.clear, a.dmOff = true, true
	a.switchMode(modeLive)
	env.settle()
	cell := a.ml.cells[0]
	cell.platform, cell.roomID, cell.state = livepkg.PlatformBili, "6", livepkg.StateLive
	a.liveHandleCellDanmaku(0, livepkg.DanmakuMsg{Text: "直播弹幕", Color: 0xff00ff, Mode: dmModeScroll})
	env.tt.Advance(time.Second)
	countMagenta := func(img *image.RGBA) int {
		pixels := 0
		for i := 0; i < len(img.Pix); i += 4 {
			if img.Pix[i] > 180 && img.Pix[i+1] < 90 && img.Pix[i+2] > 180 {
				pixels++
			}
		}
		return pixels
	}
	for _, on := range []bool{true, false} {
		if !on {
			env.tt.Key(0, ui.KeyB)
		}
		env.tt.Frame()
		pixels := countMagenta(env.tt.Image())
		if !a.clear || !a.dmOff || (pixels > 20) != on {
			t.Fatalf("clear=%v dmOff=%v danmaku=%v stage=%d", a.clear, a.dmOff, on, pixels)
		}
	}

	env.tt.Key(0, ui.KeyB)
	a.liveTogglePip(0)
	pt := newPipTester(a, 480, 270)
	a.liveHandleCellDanmaku(0, livepkg.DanmakuMsg{Text: "小窗弹幕", Color: 0xff00ff, Mode: dmModeScroll})
	pt.Advance(time.Second)
	for _, on := range []bool{true, false} {
		if !on {
			a.liveToggleCellDanmaku(0)
		}
		pt.Frame()
		pipPixels := countMagenta(pt.Image())
		if !a.clear || !a.dmOff || (pipPixels > 20) != on {
			t.Fatalf("clear=%v dmOff=%v danmaku=%v pip=%d", a.clear, a.dmOff, on, pipPixels)
		}
	}
}

func TestMyLiveDanmakuSwitchesKeepChat(t *testing.T) {
	for _, toggle := range []string{"快捷键", "顶栏弹幕"} {
		t.Run(toggle, func(t *testing.T) {
			env := newMyLiveTestEnv(t)
			a, tt := env.a, env.tt
			env.backend.dmFeeds["douyu:550"] = []livepkg.DanmakuMsg{{Text: "开场"}}
			a.switchMode(modeLive)
			a.liveOpenRoomInSlot(0, livepkg.PlatformDouyu, "550", "", "", "", "")
			a.liveChatFor(0)
			env.settle()
			cell := a.ml.cells[0]
			if cell.pl.vp == nil || !tt.HasText("开场") {
				t.Fatal("missing initial stream or danmaku feed")
			}
			switchDM := func() {
				t.Helper()
				if toggle == "快捷键" {
					tt.Key(0, ui.KeyB)
				} else if err := tt.Click(tl("弹幕")); err != nil {
					t.Fatal(err)
				}
				env.settle()
			}
			switchDM()
			if !tt.HasText("弹幕已连接") || env.backend.activeDanmakuCount(cell.platform, cell.roomID) != 1 {
				t.Fatalf("chat disconnected with overlay off, status=%q", cell.wsStatusTxt)
			}
			a.liveHandleCellDanmaku(0, livepkg.DanmakuMsg{User: "水友", Text: "精彩团战"})
			a.liveHandleCellDanmaku(0, livepkg.DanmakuMsg{User: "舰长", Text: "加油冲冲冲"})
			env.advance(time.Second)
			for _, text := range []string{"精彩团战", "加油冲冲冲"} {
				if !tt.HasText(text) {
					t.Fatalf("chat missing %q in %q", text, tt.Texts())
				}
			}
			if flying, _ := a.liveCellFly(cell, 640, 360, 0, dmPointer{}); len(flying) != 0 || len(cell.bullets) != 0 {
				t.Fatalf("overlay off, flying=%v queued=%v", flying, cell.bullets)
			}
			switchDM()
			a.liveHandleCellDanmaku(0, livepkg.DanmakuMsg{Text: "新消息"})
			env.advance(time.Second)
			flying, _ := a.liveCellFly(cell, 640, 360, 0, dmPointer{})
			if len(flying) != 1 || flying[0].bullet.Text != "新消息" || len(cell.messages) != 4 {
				t.Fatalf("after reopening, flying=%v chat=%v", flying, cell.messages)
			}
		})
	}
}

func TestMyLiveTopDanmakuSettings(t *testing.T) {
	env := newMyLiveTestEnv(t)
	env.tt.SetSize(minWinW, minWinH)
	env.a.switchMode(modeLive)
	env.settle()
	shot(t, env.tt, "live-narrow.png")
	sidebar, found := env.tt.Find(tl("收起订阅栏"))
	if !found || sidebar.X+sidebar.W > minWinW {
		t.Fatalf("toolbar clipped: sidebar=%v", sidebar)
	}
	if err := env.tt.Click(tl("弹幕")); err != nil {
		t.Fatal(err)
	}
	if err := env.tt.Click("弹幕设置"); err != nil {
		t.Fatal(err)
	}
	env.advance(300 * time.Millisecond)
	shot(t, env.tt, "live-settings.png")
	for _, label := range []string{"弹幕字号", "弹幕不透明度", "弹幕显示区域", "弹幕速度"} {
		if r, ok := env.tt.Find(label); !ok || r.Y < 0 || r.Y+r.H > minWinH {
			t.Fatalf("missing or clipped %q at %v", label, r)
		}
	}
}

func TestMyLiveSingleRoomMuteAndBiliChatSend(t *testing.T) {
	env := newMyLiveTestEnv(t)
	env.backend.canSend[livepkg.PlatformBili] = true
	env.backend.dmFeeds["bilibili:6"] = []livepkg.DanmakuMsg{
		{Platform: livepkg.PlatformBili, User: "观众A", Text: "高能预警", Color: 0x00ff88, Mode: 1},
		{Platform: livepkg.PlatformBili, User: "观众B", Text: "高能预警", Color: 0xffb020, Mode: 5},
	}

	env.a.switchMode(modeLive)
	env.a.liveOpenRoomInSlot(0, livepkg.PlatformBili, "6", "", "", "", "")
	env.settle()

	biliCell := env.a.ml.cells[0]
	vp, ok := biliCell.pl.vp.(*fakeLiveVideoPlayer)
	if !ok || vp == nil || !vp.Playing() || vp.isMuted() {
		t.Fatalf("single room player = %v muted=%v, want playing & unmuted", biliCell.pl.vp, vp != nil && vp.isMuted())
	}

	// 'M' toggles mute without leaving modeLive.
	env.tt.Key(0, ui.KeyM)
	env.tt.Frame()
	if env.a.mode != modeLive || !vp.isMuted() {
		t.Fatalf("M in modeLive: mode=%v muted=%v, want modeLive & muted", env.a.mode, vp.isMuted())
	}
	env.tt.Key(0, ui.KeyM)
	env.tt.Frame()
	if vp.isMuted() {
		t.Fatal("second M did not unmute")
	}

	// Verify colored danmaku bullets with distinct monotonic Seq and direct danmaku sending on Bilibili.
	if len(biliCell.bullets) != 2 || biliCell.bullets[0].Seq == biliCell.bullets[1].Seq ||
		biliCell.bullets[0].Color != 0x00ff88 || biliCell.bullets[1].Mode != 5 {
		t.Fatalf("unexpected danmaku bullets: %+v", biliCell.bullets)
	}
	env.a.ml.chatOpen = true
	biliCell.wsOnline = true
	beforeSend := len(biliCell.messages)
	biliCell.chatDraft = "干杯 MyLive!"
	env.tt.Frame()
	if err := env.tt.Click("发送"); err != nil {
		t.Fatalf("click 发送 in live chat drawer: %v", err)
	}
	env.settle()
	for _, user := range []string{"我", "观众"} {
		env.a.liveHandleDanmakuForCell(biliCell, livepkg.DanmakuMsg{Platform: livepkg.PlatformBili, User: user, Text: "干杯 MyLive!"})
	}
	if len(biliCell.messages) != beforeSend+2 || biliCell.chatDraft != "" {
		t.Fatalf("push after receipt: %v", biliCell.messages[beforeSend:])
	}
	if len(env.backend.sentDanmaku) != 1 || env.backend.sentDanmaku[0] != "6:干杯 MyLive!" {
		t.Fatalf("sentDanmaku = %v, want [6:干杯 MyLive!]", env.backend.sentDanmaku)
	}
}

// The room's push repeats the sent message under the receipt's ID.

func TestMyLiveReconnectAfterHealthyPlayback(t *testing.T) {
	env := newMyLiveTestEnv(t)
	env.a.switchMode(modeLive)
	const platform, room = livepkg.PlatformHuya, "656"
	env.a.liveOpenRoomInSlot(0, platform, room, "", "", "", "")
	env.settle()
	cell := env.a.ml.cells[0]
	env.advance(21 * time.Second)
	old := env.lastPlayer()
	old.setErr(io.ErrUnexpectedEOF)
	env.settle()
	if !old.isClosed() || !strings.HasSuffix(cell.activeURL, "main-2.flv") || cell.errMsg != "" {
		t.Fatalf("expired URL: playing %q, error %q", cell.activeURL, cell.errMsg)
	}

	// Stable playback restores all three attempts. Each new plan fails to open.
	env.advance(15 * time.Second)
	env.a.openLiveStream = func(context.Context, string, media.StreamOptions, bool) (players, error) {
		return players{}, errors.New("CDN unavailable")
	}
	env.lastPlayer().setErr(errLivePictureStalled)
	env.settle()
	for attempt := 1; attempt <= 3; attempt++ {
		env.advance(2 * time.Second)
		if got := env.backend.resolveCount(platform, room); got != 2+attempt {
			t.Fatalf("attempt %d: got %d resolutions, want %d", attempt, got, 2+attempt)
		}
		env.advance(time.Second)
	}
	env.advance(time.Minute)
	if got := env.backend.resolveCount(platform, room); got != 5 || cell.errMsg != "CDN unavailable" {
		t.Fatalf("after retry limit: %d resolutions, error %q", got, cell.errMsg)
	}
}

func TestMyLiveBiliSelectedLineAndFailover(t *testing.T) {
	env := newMyLiveTestEnv(t)
	const hls, flv, backup = "https://a/live.m3u8", "https://b/live.flv", "https://c/live.m3u8"
	env.backend.plans["bilibili:6"] = livepkg.StreamPlan{
		Platform: livepkg.PlatformBili, RoomID: "6", State: livepkg.StateLive, HlsURL: hls, FlvURL: flv,
		Lines: []livepkg.Line{{URL: flv, Protocol: "flv"}, {URL: hls, Protocol: "hls", Active: true}, {URL: backup, Protocol: "hls", Label: "线路 3"}},
	}
	env.a.switchMode(modeLive)
	env.a.liveOpenRoomInSlot(0, livepkg.PlatformBili, "6", "", "", "", "")
	env.settle()
	cell := env.a.ml.cells[0]
	if cell.activeURL != hls {
		t.Fatalf("selected line ignored, playing %q", cell.activeURL)
	}
	env.advance(10 * time.Second)
	env.failURL[flv] = errors.New("CDN unavailable")
	cell.pl.vp.(*fakeLiveVideoPlayer).setErr(errors.New("decoder failed"))
	env.advance(100 * time.Millisecond)
	if cell.activeURL != backup || cell.errMsg != "" || cell.lineShown() != "线路 3" {
		t.Fatalf("backup line = %q (%s), error = %q", cell.activeURL, cell.lineShown(), cell.errMsg)
	}
}

func TestMyLiveCodecRequest(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a := env.a
	a.switchMode(modeLive)
	a.liveOpenRoomInSlot(0, livepkg.PlatformHuya, "666", "", "", "", "")
	env.settle()
	check := func(want bool) {
		t.Helper()
		env.backend.mu.Lock()
		defer env.backend.mu.Unlock()
		req := env.backend.lastRequest
		if req.RoomID != "666" || req.SupportsHEVC != want {
			t.Fatalf("room %q HEVC=%v, want %v", req.RoomID, req.SupportsHEVC, want)
		}
	}
	check(liveSupportsHEVC())
	a.ml.cells[0].forceFlvFallback = true
	a.liveLoadCellStream(0, false)
	env.settle()
	check(false)
}

func TestMyLiveWaitingPictureKeepsCover(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a := env.a
	a.switchMode(modeLive)
	l := a.ml
	cell := l.cells[0]
	cell.platform, cell.roomID, cell.state = livepkg.PlatformHuya, "666", livepkg.StateLive
	// Suppress native placement in the headless renderer but keep the real readiness check.
	cell.surface = nativeSurface{window: &mygo.Window{}, off: true}
	cell.pl.vp = &streamPlayer{native: true, layer: &media.Layer{}}
	cell.coverURL = "poster"
	poster := image.NewRGBA(image.Rect(0, 0, 2, 2))
	for i := 0; i < len(poster.Pix); i += 4 {
		poster.Pix[i+1], poster.Pix[i+3] = 255, 255
	}
	l.img.m[cell.coverURL] = &picture{bmp: ui.NewBitmap(poster)}
	tt := ui.NewTester(func(c *ui.Context) { ui.Column(c).Fill().Children(func() { a.liveCellStage(c, l, cell, "stage") }) }, 640, 360)
	tt.Frame()
	tt.Frame()
	if px := tt.Image().RGBAAt(240, 100); px.G < 200 || px.R > 30 || px.B > 30 {
		t.Fatalf("waiting for first frame lost cover: %v", px)
	}
	if !tt.HasText("正在缓冲直播画面…") {
		t.Fatal("connected stream without a first frame lost its buffering hint")
	}
	cell.paused = true
	tt.Frame()
	if tt.HasText("正在缓冲直播画面…") {
		t.Fatal("paused stream still shows buffering")
	}
	cell.paused = false
	cell.pl.vp = &fakeLiveVideoPlayer{playing: true}
	tt.Frame()
	if tt.HasText("正在缓冲直播画面…") || tt.Image().RGBAAt(240, 100).G > 200 {
		t.Fatal("first frame did not clear cover and buffering hint")
	}
}

func TestMyLiveHEVCToH264AndHLSStreamFallback(t *testing.T) {
	t.Run("open_failure_fallback", func(t *testing.T) {
		env := newMyLiveTestEnv(t)
		hevcURL := "https://tx.flv.huya.com/src/660000-codec265.flv"
		h264URL := "https://tx.flv.huya.com/src/660000-codec264.flv"
		hlsURL := "https://tx.hls.huya.com/src/660000.m3u8"
		env.backend.plans["huya:660000"] = livepkg.StreamPlan{
			Platform:       livepkg.PlatformHuya,
			RoomID:         "660000",
			Title:          "虎牙 HEVC 降级测试",
			Anchor:         "测试主播",
			State:          livepkg.StateLive,
			FlvURL:         hevcURL,
			FlvFallbackURL: h264URL,
			HlsURL:         hlsURL,
		}
		env.failURL[hevcURL] = errors.New("media: unsupported HEVC Annex-B parameter set")

		env.a.switchMode(modeLive)
		env.a.liveOpenRoomInSlot(0, livepkg.PlatformHuya, "660000", "", "", "", "")
		env.settle()

		cell := env.a.ml.cells[0]
		if cell.activeURL != h264URL || cell.fallbackStage != 1 || !cell.forceFlvFallback {
			t.Fatalf("expected H.264 FLV fallback: url=%q stage=%d force=%v", cell.activeURL, cell.fallbackStage, cell.forceFlvFallback)
		}
		if cell.title != "虎牙 HEVC 降级测试" || cell.errMsg != "" {
			t.Fatalf("room state blanked or errored: title=%q err=%q", cell.title, cell.errMsg)
		}

		// When H.264 FLV also fails, falls back to HLS cleanly.
		env.failURL[h264URL] = errors.New("flv cdn reset")
		env.a.liveReloadCell(0)
		env.settle()
		if cell.activeURL != hlsURL || cell.fallbackStage != 2 || cell.activeProto != "HLS" {
			t.Fatalf("expected HLS fallback: url=%q stage=%d proto=%q", cell.activeURL, cell.fallbackStage, cell.activeProto)
		}
	})

	t.Run("runtime_decoder_error_fallback", func(t *testing.T) {
		env := newMyLiveTestEnv(t)
		hevcURL := "https://al.flv.huya.com/src/770000-hevc.flv"
		h264URL := "https://al.flv.huya.com/src/770000-h264.flv"
		env.backend.plans["huya:770000"] = livepkg.StreamPlan{
			Platform:       livepkg.PlatformHuya,
			RoomID:         "770000",
			Title:          "运行时解码降级房间",
			Anchor:         "虎牙主播",
			State:          livepkg.StateLive,
			FlvURL:         hevcURL,
			FlvFallbackURL: h264URL,
		}

		env.a.switchMode(modeLive)
		env.a.liveOpenRoomInSlot(0, livepkg.PlatformHuya, "770000", "", "", "", "")
		env.settle()

		cell := env.a.ml.cells[0]
		firstVP, _ := cell.pl.vp.(*fakeLiveVideoPlayer)
		if firstVP == nil || cell.activeURL != hevcURL {
			t.Fatalf("initial stream = %q, want %q", cell.activeURL, hevcURL)
		}

		// Simulate decoder failing right after stream starts.
		firstVP.setErr(errors.New("MF_E_INVALIDMEDIATYPE hevc"))
		env.advance(100 * time.Millisecond)

		if !firstVP.isClosed() || cell.activeURL != h264URL || cell.fallbackStage != 1 || cell.title != "运行时解码降级房间" {
			t.Fatalf("runtime fallback failed: closed=%v url=%q stage=%d title=%q",
				firstVP.isClosed(), cell.activeURL, cell.fallbackStage, cell.title)
		}
	})
}

func TestMyLivePauseAndModeSwitchBandwidthSuspend(t *testing.T) {
	env := newMyLiveTestEnv(t)
	env.a.switchMode(modeLive)
	env.a.liveOpenRoomInSlot(0, livepkg.PlatformHuya, "1001", "", "", "", "")
	env.settle()

	cell0 := env.a.ml.cells[0]
	vp0 := cell0.pl.vp.(*fakeLiveVideoPlayer)
	resolvesBefore := env.backend.resolveCount(livepkg.PlatformHuya, "1001")

	// 1. Pause: alive at 5s, stream released after >10s (11s).
	env.a.liveToggleCellPlay(0)
	env.advance(5 * time.Second)
	if vp0.isClosed() || cell0.pauseSuspended {
		t.Fatal("stream closed before 10s pause threshold")
	}
	env.advance(6 * time.Second) // 11s total paused
	if !vp0.isClosed() || !cell0.pauseSuspended || cell0.pl.vp != nil {
		t.Fatalf("stream not released after 11s pause: closed=%v pauseSuspended=%v vp=%v",
			vp0.isClosed(), cell0.pauseSuspended, cell0.pl.vp)
	}

	// Resume at <60s paused: reopens cached plan URL without re-extracting via ResolveStream.
	env.a.liveToggleCellPlay(0)
	env.settle()
	if cell0.paused || cell0.pauseSuspended || cell0.pl.vp == nil || !cell0.pl.vp.Playing() {
		t.Fatalf("resume <60s failed: paused=%v suspended=%v vp=%v", cell0.paused, cell0.pauseSuspended, cell0.pl.vp)
	}
	if got := env.backend.resolveCount(livepkg.PlatformHuya, "1001"); got != resolvesBefore {
		t.Fatalf("resume <60s called ResolveStream (%d -> %d), want cached plan reuse", resolvesBefore, got)
	}

	// Pause >60s (65s), then resume -> re-extracts fresh signed URL via ResolveStream!
	env.a.liveToggleCellPlay(0)
	env.advance(65 * time.Second)
	if !cell0.pauseSuspended {
		t.Fatal("expected pauseSuspended after 65s")
	}
	env.a.liveToggleCellPlay(0)
	env.settle()
	if got := env.backend.resolveCount(livepkg.PlatformHuya, "1001"); got != resolvesBefore+1 {
		t.Fatalf("resume >60s resolveCount = %d, want %d (fresh URL extraction)", got, resolvesBefore+1)
	}

	// 2. Switching away from modeLive suspends stream & danmaku, and switching back resumes cleanly.
	env.a.switchMode(modeBili)
	env.settle()
	if !env.a.ml.modeSuspended || cell0.pl.vp != nil || env.backend.activeDanmakuCount(livepkg.PlatformHuya, "1001") != 0 {
		t.Fatalf("switchMode away did not suspend live: modeSusp=%v vp=%v dm=%d",
			env.a.ml.modeSuspended, cell0.pl.vp, env.backend.activeDanmakuCount(livepkg.PlatformHuya, "1001"))
	}
	env.a.switchMode(modeLive)
	env.settle()
	if env.a.ml.modeSuspended || cell0.pl.vp == nil || !cell0.pl.vp.Playing() || env.backend.activeDanmakuCount(livepkg.PlatformHuya, "1001") != 1 {
		t.Fatalf("switchMode back did not resume live: modeSusp=%v vp=%v dm=%d",
			env.a.ml.modeSuspended, cell0.pl.vp, env.backend.activeDanmakuCount(livepkg.PlatformHuya, "1001"))
	}
}

func TestMyLiveSplitCookieAuthPersistence(t *testing.T) {
	useConfigHome(t)
	cfgRoot, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	profileDir := filepath.Join(cfgRoot, "Douyin")
	if err := os.MkdirAll(profileDir, 0o700); err != nil {
		t.Fatal(err)
	}

	env := newMyLiveTestEnv(t)
	env.a.settingsFile = filepath.Join(profileDir, "settings.json")
	env.a.switchMode(modeLive)
	env.settle()

	// Cookie import & logout persistence for Huya and Douyu.
	env.a.liveImportCookieText(livepkg.PlatformHuya, "yyuid=123456; udb_biztoken=tok_hy")
	env.a.liveImportCookieText(livepkg.PlatformDouyu, "acf_uid=98765; acf_auth=tok_dy")
	if !env.a.livePlatformLoggedIn(env.a.ml, livepkg.PlatformHuya) || !env.a.livePlatformLoggedIn(env.a.ml, livepkg.PlatformDouyu) {
		t.Fatal("expected Huya and Douyu logged in after cookie import")
	}
	if !strings.Contains(env.a.ml.huyaCookies(), "yyuid=123456") || !strings.Contains(env.a.ml.douyuCookies(), "acf_auth=tok_dy") {
		t.Fatalf("cookie getters mismatch: hy=%q dy=%q", env.a.ml.huyaCookies(), env.a.ml.douyuCookies())
	}

	// Logout Huya removes huya-cookies.json.
	env.a.liveLogoutPlatform(livepkg.PlatformHuya)
	if env.a.livePlatformLoggedIn(env.a.ml, livepkg.PlatformHuya) || localFileExists(env.a.liveCookiePath(livepkg.PlatformHuya)) {
		t.Fatal("Huya cookie logout did not clear state and file")
	}
}

func TestMyLivePorcelainLogoAndMediaClientNoBodyTimeout(t *testing.T) {
	img, err := png.Decode(bytes.NewReader(liveLogoPNG))
	if err != nil {
		t.Fatalf("decode liveLogoPNG: %v", err)
	}
	for _, pt := range [][2]int{{14, 14}, {114, 114}, {64, 10}, {64, 118}} {
		r, g, b, a := img.At(pt[0], pt[1]).RGBA()
		r8, g8, b8, a8 := r>>8, g>>8, b>>8, a>>8
		if a8 < 240 || r8 < 200 || g8 < 208 || b8 < 220 {
			t.Fatalf("liveLogoPNG cushion pixel (%d,%d) = rgba(%d,%d,%d,%d), want porcelain-white squircle base", pt[0], pt[1], r8, g8, b8, a8)
		}
	}

	env := newMyLiveTestEnv(t)
	env.a.switchMode(modeLive)
	env.settle()
	l := env.a.ml
	if l.mediaClient == nil || l.mediaClient.Timeout != 0 {
		t.Fatalf("mediaClient.Timeout = %v, want 0 (unbounded streaming body)", l.mediaClient)
	}
	if l.httpClient == nil || l.httpClient.Timeout != 12*time.Second {
		t.Fatalf("httpClient.Timeout = %v, want 12s", l.httpClient)
	}

	env.a.livePlayChannelInSlot(0, livepkg.Channel{
		Platform: livepkg.PlatformDouyu,
		RoomID:   "6135669",
		Name:     "甜星kitty",
	})
	env.settle()
	if !l.cells[0].wsOnline || l.cells[0].wsStatusTxt != "弹幕已连接" {
		t.Fatalf("slot 0 danmaku status = (online=%v, txt=%q), want (true, 弹幕已连接)", l.cells[0].wsOnline, l.cells[0].wsStatusTxt)
	}
}

func TestMyLiveCrossPlatformSearchAndSubscribe(t *testing.T) {
	env := newMyLiveTestEnv(t)
	env.backend.searchResults = []livepkg.SearchRoom{
		{Platform: livepkg.PlatformHuya, RoomID: "660000", Anchor: "英雄联盟赛事", Title: "LPL 总决赛", Category: "英雄联盟", State: livepkg.StateLive, OnlineText: "180万"},
		{Platform: livepkg.PlatformDouyu, RoomID: "288016", Anchor: "英雄联盟官方赛事", Title: "LPL 二路解说", Category: "英雄联盟", State: livepkg.StateLive, OnlineText: "96万"},
		{Platform: livepkg.PlatformBili, RoomID: "7734200", Anchor: "哔哩哔哩英雄联盟赛事", Title: "4K 原画直播", Category: "英雄联盟", State: livepkg.StateLive, OnlineText: "64万"},
		{Platform: livepkg.PlatformHuya, RoomID: "208346497254", Anchor: "抖音英雄联盟", Title: "峡谷之巅冲分", Category: "英雄联盟", State: livepkg.StateLive, OnlineText: "25万"},
	}

	env.a.switchMode(modeLive)
	env.settle()

	l := env.a.ml
	l.rawInput = "英雄联盟"
	env.a.liveSubmitInput()
	env.settle()

	if !l.discoverOpen || l.discoverBusy || len(l.discoverResults) != 4 {
		t.Fatalf("cross-platform search state: open=%v busy=%v results=%d", l.discoverOpen, l.discoverBusy, len(l.discoverResults))
	}

	// Subscribe to the Bilibili result and play the Douyu result.
	env.a.liveSubscribeSearchRoom(l.discoverResults[2])
	env.settle()
	if len(l.follows.List()) != 1 || l.follows.List()[0].Platform != livepkg.PlatformBili {
		t.Fatalf("follows after subscribe = %+v, want bilibili:7734200", l.follows.List())
	}

	env.a.livePlayChannelInSlot(0, livepkg.Channel{
		Platform: l.discoverResults[1].Platform,
		RoomID:   l.discoverResults[1].RoomID,
		Name:     l.discoverResults[1].Anchor,
	})
	env.settle()
	if l.cells[0].platform != livepkg.PlatformDouyu || l.cells[0].roomID != "288016" {
		t.Fatalf("slot 0 after clicking search result = %s:%s, want douyu:288016", l.cells[0].platform, l.cells[0].roomID)
	}

	if err := env.tt.Click("返回订阅"); err != nil {
		t.Fatalf("click 返回订阅: %v", err)
	}
	env.settle()
	if l.discoverOpen {
		t.Fatal("discoverOpen remained true after clicking 返回订阅")
	}
}

func TestMyLiveTwoColumnQRFirstAuthDialog(t *testing.T) {
	env := newMyLiveTestEnv(t)
	env.a.switchMode(modeLive)
	env.settle()

	env.a.liveOpenAuthDialog(livepkg.PlatformHuya)
	env.settle()
	l := env.a.ml
	if !l.auth.open || l.auth.platform != livepkg.PlatformHuya {
		t.Fatalf("auth dialog state = (open=%v, plat=%s), want (true, huya)", l.auth.open, l.auth.platform)
	}

	// Switch across platforms in the left rail.
	for _, label := range []string{"斗鱼", "B站", "虎牙"} {
		if err := env.tt.Click(label); err != nil {
			t.Fatalf("click left rail %s: %v", label, err)
		}
		env.settle()
	}
	if l.auth.platform != livepkg.PlatformHuya {
		t.Fatalf("auth platform = %s, want huya", l.auth.platform)
	}

	if err := env.tt.Click("粘贴 Cookie"); err != nil {
		t.Fatalf("click 粘贴 Cookie: %v", err)
	}
	env.settle()
	if !l.auth.pasteOpen {
		t.Fatal("pasteOpen should be true after clicking 粘贴 Cookie")
	}
	if err := env.tt.Click("返回扫码"); err != nil {
		t.Fatalf("click 返回扫码: %v", err)
	}
	env.settle()
	if l.auth.pasteOpen {
		t.Fatal("pasteOpen should be false after clicking 返回扫码")
	}
}

func TestMyLiveInlineEditBoundsUnifiedFilterAndBrandMenuKeepsVideo(t *testing.T) {
	env := newMyLiveTestEnv(t)
	env.a.switchMode(modeLive)
	env.settle()
	l := env.a.ml

	ch1, _, err := l.follows.Add(livepkg.Channel{Platform: livepkg.PlatformDouyu, RoomID: "6135669", Name: "甜星kitty", Group: "娱乐", RemarkLocked: true, GroupLocked: true})
	if err != nil {
		t.Fatal(err)
	}
	ch2, _, err := l.follows.Add(livepkg.Channel{Platform: livepkg.PlatformHuya, RoomID: "441195", Name: "胖炸", Group: "LOL", RemarkLocked: true, GroupLocked: true})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Unified single search bar filters subscribed channels live without a second input box.
	l.rawInput = "胖炸"
	env.tt.Frame()
	filtered := l.filteredChannels()
	if len(filtered) != 1 || filtered[0].ID != ch2.ID {
		t.Fatalf("unified rawInput live filter = %+v, want only 胖炸", filtered)
	}
	l.rawInput = ""
	env.tt.Frame()

	// 2. Inline channel edit card stays strictly inside the 288px left sidebar without right-edge overflow.
	l.editingChanID = ch1.ID
	l.editingChanName = ch1.Name
	l.editingChanGroup = ch1.Group
	env.tt.Frame()
	for _, btnLabel := range []string{"取消", "保存"} {
		r, ok := env.tt.Find(btnLabel)
		if !ok {
			t.Fatalf("missing %s button in inline channel edit card", btnLabel)
		}
		if r.X < 0 || r.X+r.W > 280 {
			t.Fatalf("inline edit button %s overflowed sidebar bounds: rect=%+v (sidebar width=288)", btnLabel, r)
		}
	}
	if err := env.tt.Click("取消"); err != nil {
		t.Fatalf("click 取消: %v", err)
	}
	env.tt.Frame()
	if l.editingChanID != "" {
		t.Fatal("editingChanID should clear on 取消")
	}

	// 3. Opening top-left mode dropdown (brandMenuOpen) MUST NOT blank active video surface!
	env.a.livePlayChannelInSlot(0, ch1)
	env.settle()

	env.a.brandMenuOpen = true
	env.tt.Frame()
	if l.cells[0].surface.off {
		t.Fatalf("brandMenuOpen blanked live video surface: c0.off=%v", l.cells[0].surface.off)
	}
}

func TestMyLiveVolumeBoost300AndNoHeadroomCut(t *testing.T) {
	env := newMyLiveTestEnv(t)
	// Ensure global loudness norm is ON (the default) to prove MyLive streams
	// are never attenuated by ScalarLeveler's -6 dB metadata-less headroom cut.
	prevNorm := loudnessNormNow.Swap(true)
	t.Cleanup(func() { loudnessNormNow.Store(prevNorm) })

	var capturedOpts []media.StreamOptions
	origOpen := env.a.openLiveStream
	env.a.openLiveStream = func(ctx context.Context, rawURL string, opts media.StreamOptions, native bool) (players, error) {
		capturedOpts = append(capturedOpts, opts)
		return origOpen(ctx, rawURL, opts, native)
	}

	env.a.switchMode(modeLive)
	env.settle()
	env.a.liveOpenRoomInSlot(0, livepkg.PlatformHuya, "660000", "", "测试音量放大", "主播甲", "")
	env.settle()

	if len(capturedOpts) == 0 {
		t.Fatal("expected stream open call")
	}
	if capturedOpts[0].LoudnessNorm {
		t.Fatalf("MyLive stream opened with LoudnessNorm=true; want false to avoid -6 dB cut")
	}

	fp := env.opened[len(env.opened)-1]
	getVol := func() float64 {
		fp.mu.Lock()
		defer fp.mu.Unlock()
		return fp.volume
	}

	// Default 100% passes full 1.0 gain without attenuation.
	if got := getVol(); got != 1.0 {
		t.Fatalf("default player volume = %v, want 1.0", got)
	}

	// Nudge up past 100% up to 300% ceiling.
	for range 25 {
		env.a.liveNudgeCellVolume(0, 0.1)
	}
	if env.a.ml.cells[0].volume != 3.0 {
		t.Fatalf("cell volume after +250%% nudge = %v, want 3.0", env.a.ml.cells[0].volume)
	}
	if got := getVol(); got != 3.0 {
		t.Fatalf("player volume at 300%% = %v, want 3.0", got)
	}
	env.tt.Move(650, 700)
	env.settle()
	mute, found := env.tt.Find("静音")
	fit, ok := env.tt.Find("铺满去黑边")
	if !ok {
		fit, ok = env.tt.Find("适应画面")
	}
	pause, playing := env.tt.Find("暂停播放")
	if !found || !ok || !playing || mute.X < (pause.X+fit.X)/2 || mute.X+mute.W > fit.X || fit.X-mute.X-mute.W > 8 || mute.Y+mute.H/2 != pause.Y+pause.H/2 {
		t.Fatalf("volume must be just before fit on the right: mute=%v fit=%v play=%v", mute, fit, pause)
	}
	shot(t, env.tt, "live-bar.png")
	env.tt.Move(mute.X+mute.W/2, mute.Y+mute.H/2)
	env.tt.Frame()
	if _, ok := env.tt.Find("300%"); !ok {
		t.Fatal("expected 300% on hover")
	}

	// Lower global pane gain to 40% (0.4): at 250% cell boost, effective gain
	// reaches full 1.0 (0.4 * 2.5 = 1.0), proving >100% slider directly boosts
	// live streams even when global/system app volume is kept low.
	env.a.setVolume(0.4, false)
	env.a.ml.cells[0].volume = 2.5
	env.a.liveApplyVolume()
	if got := getVol(); got < 0.99 || got > 1.01 {
		t.Fatalf("effective gain at 40%% app * 250%% cell = %v, want 1.0", got)
	}

	// Mute and unmute preserves boosted volume (250%), not clobbered back to 100%.
	env.a.setVolume(1.0, false)
	env.tt.Frame()
	if err := env.tt.Click("静音"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	if !fp.Playing() || env.a.ml.cells[0].paused || fp.muted {
		t.Fatal("mute must silence audio without triggering the engine's reduced-motion pause")
	}
	if !fp.isMuted() || getVol() != 0 {
		t.Fatalf("muted state mismatch: muted=%v vol=%v", fp.isMuted(), getVol())
	}
	if err := env.tt.Click("取消静音"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	if fp.isMuted() || env.a.ml.cells[0].volume != 2.5 || getVol() != 2.5 {
		t.Fatalf("unmute did not restore 250%%: muted=%v cellVol=%v playerVol=%v", fp.isMuted(), env.a.ml.cells[0].volume, getVol())
	}

	env.tt.Advance(time.Second)
	env.tt.Frame()
	slider, ok := env.tt.Find("画面音量")
	if !ok || slider.H <= slider.W || slider.Y+slider.H > mute.Y {
		t.Fatalf("expected a vertical slider above the speaker, got %v", slider)
	}
	shot(t, env.tt, "live-volume.png")
	x := slider.X + slider.W/2
	env.tt.Move(x, slider.Y+slider.H/2)
	env.tt.ClickAt(x, slider.Y+slider.H/2)
	env.tt.Frame()
	if got := getVol(); got != 1.5 {
		t.Fatalf("halfway up the slider: got %v, want 150%%", got)
	}
	if err := env.tt.Click("重置为 100%"); err != nil {
		t.Fatalf("click 100%% reset: %v", err)
	}
	if env.a.ml.cells[0].volume != 1.0 || getVol() != 1.0 {
		t.Fatalf("after reset: cellVol=%v playerVol=%v, want 1.0", env.a.ml.cells[0].volume, getVol())
	}

	// Nudge down to 0% clamps cleanly and never goes negative.
	for range 15 {
		env.a.liveNudgeCellVolume(0, -0.1)
	}
	if env.a.ml.cells[0].volume != 0 || getVol() != 0 {
		t.Fatalf("floor clamp failed: cellVol=%v playerVol=%v", env.a.ml.cells[0].volume, getVol())
	}
}

func TestMyLiveFullscreenSingleRoomAndPiP(t *testing.T) {
	env := newMyLiveTestEnv(t)
	env.a.switchMode(modeLive)
	env.a.liveOpenRoomInSlot(0, livepkg.PlatformHuya, "660000", "", "虎牙单屏全屏测试", "虎牙主播", "")
	env.settle()

	// Outer chrome is visible before entering fullscreen.
	if _, ok := env.tt.Find("收起订阅栏"); !ok {
		t.Fatal("expected sidebar toggle in normal mode")
	}

	// 1. Click cell header 全屏 button -> enters OS fullscreen and hides outer chrome.
	if err := env.tt.Click("全屏"); err != nil {
		t.Fatalf("click 全屏 button: %v", err)
	}
	env.tt.Frame()
	if !env.a.fullScreen() || !env.a.theater {
		t.Fatalf("after clicking 全屏: fullScreen=%v theater=%v, want true/true", env.a.fullScreen(), env.a.theater)
	}
	if _, ok := env.tt.Find("收起订阅栏"); ok {
		t.Fatal("sidebar toggle should be hidden in fullscreen")
	}
	if _, ok := env.tt.Find("账号"); ok {
		t.Fatal("topbar should be hidden in fullscreen")
	}
	exitBtn, ok := env.tt.Find("退出全屏")
	if !ok {
		t.Fatal("expected floating 退出全屏 button on entering fullscreen")
	}
	if exitBtn.Y > 44 {
		t.Fatalf("expected floating header 退出全屏 near top edge, got rect=%+v", exitBtn)
	}

	// Move pointer to middle of video and wait >2.5s so floating header auto-hides.
	env.tt.Move(640, 360)
	env.tt.Frame()
	env.advance(3 * time.Second)
	if _, ok := env.tt.Find("退出全屏"); ok {
		t.Fatal("expected floating header to auto-hide after idle timeout in fullscreen")
	}

	// Hover near top edge -> floating header reappears with 退出全屏 and clicking it exits.
	env.tt.Move(640, 12)
	env.tt.Frame()
	env.advance(250 * time.Millisecond)
	if err := env.tt.Click("退出全屏"); err != nil {
		t.Fatalf("click floating 退出全屏: %v", err)
	}
	env.tt.Frame()
	if env.a.fullScreen() || env.a.theater {
		t.Fatalf("after clicking 退出全屏: fullScreen=%v theater=%v, want false/false", env.a.fullScreen(), env.a.theater)
	}
	if _, ok := env.tt.Find("收起订阅栏"); !ok {
		t.Fatal("expected outer chrome restored after exiting fullscreen")
	}

	// 2. Double-click video stage toggles OS fullscreen on and off.
	env.tt.ClickAt(760, 360)
	env.tt.ClickAt(760, 360)
	env.tt.Frame()
	if !env.a.fullScreen() || !env.a.theater {
		t.Fatalf("double-click stage enter: fullScreen=%v theater=%v, want true/true", env.a.fullScreen(), env.a.theater)
	}
	env.tt.ClickAt(640, 360)
	env.tt.ClickAt(640, 360)
	env.tt.Frame()
	if env.a.fullScreen() || env.a.theater {
		t.Fatalf("double-click stage exit: fullScreen=%v theater=%v, want false/false", env.a.fullScreen(), env.a.theater)
	}

	// 3. F shortcut enters fullscreen, Esc exits cleanly.
	env.tt.Key(0, ui.KeyF)
	env.tt.Frame()
	if !env.a.fullScreen() || !env.a.theater {
		t.Fatalf("KeyF enter: fullScreen=%v theater=%v, want true/true", env.a.fullScreen(), env.a.theater)
	}
	env.tt.Key(0, ui.KeyEscape)
	env.tt.Frame()
	if env.a.fullScreen() || env.a.theater {
		t.Fatalf("Esc exit: fullScreen=%v theater=%v, want false/false", env.a.fullScreen(), env.a.theater)
	}

	// 4. Right-click context menu toggles 全屏播放 / 退出全屏.
	env.tt.RightClickAt(760, 360)
	env.tt.Frame()
	if err := env.tt.ChooseMenuItem("全屏播放"); err != nil {
		t.Fatalf("context menu 全屏播放: %v", err)
	}
	env.tt.Frame()
	if !env.a.fullScreen() || !env.a.theater {
		t.Fatalf("menu 全屏播放: fullScreen=%v theater=%v, want true/true", env.a.fullScreen(), env.a.theater)
	}
	env.tt.RightClickAt(640, 360)
	env.tt.Frame()
	if err := env.tt.ChooseMenuItem("退出全屏"); err != nil {
		t.Fatalf("context menu 退出全屏: %v", err)
	}
	env.tt.Frame()
	if env.a.fullScreen() || env.a.theater {
		t.Fatalf("menu 退出全屏: fullScreen=%v theater=%v, want false/false", env.a.fullScreen(), env.a.theater)
	}

	// 5. Entering fullscreen while playing in PiP closes PiP and plays fullscreen.
	l := env.a.ml
	env.a.liveTogglePip(0)
	env.tt.Frame()
	if !env.a.pipOn || l.pipSlot != 0 {
		t.Fatalf("expected PiP on slot 0: pipOn=%v pipSlot=%d", env.a.pipOn, l.pipSlot)
	}
	env.a.liveToggleFullScreen(0)
	env.tt.Frame()
	if env.a.pipOn || l.pipSlot != -1 || !env.a.fullScreen() {
		t.Fatalf("fullscreen from PiP: pipOn=%v pipSlot=%d fs=%v", env.a.pipOn, l.pipSlot, env.a.fullScreen())
	}
	env.tt.Key(0, ui.KeyEscape)
	env.tt.Frame()
	if env.a.fullScreen() {
		t.Fatal("Esc after PiP fullscreen did not exit fullscreen")
	}
}

// #1092: the stream MyLive opens can ask for a fresh address of the same
// kind, on the line and quality it plays, once its CDN refuses the one it
// served.
func TestMyLiveStreamRefreshesRefusedAddress(t *testing.T) {
	env := newMyLiveTestEnv(t)
	var mu sync.Mutex
	var refresh func(context.Context) (string, error)
	var opened string
	origOpen := env.a.openLiveStream
	env.a.openLiveStream = func(ctx context.Context, rawURL string, opts media.StreamOptions, native bool) (players, error) {
		mu.Lock()
		refresh, opened = opts.RefreshLive, rawURL
		mu.Unlock()
		return origOpen(ctx, rawURL, opts, native)
	}
	env.a.switchMode(modeLive)
	env.settle()
	env.a.liveOpenRoomForCell(env.a.ml.cells[0], livepkg.PlatformHuya, "880214", "", "", "", "")
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		env.settle()
		mu.Lock()
		done := refresh != nil
		mu.Unlock()
		if done {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the stream opened with no way to refresh its address")
		}
	}
	fresh, err := refresh(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	req := env.backend.lastRequest
	if fresh == opened || !strings.HasSuffix(fresh, "/main-2.flv") || req.QualityID != "0" {
		t.Fatalf("refreshed %q from %q with quality %q, want the main FLV of a second resolve at quality 0", fresh, opened, req.QualityID)
	}
}
