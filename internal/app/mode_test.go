package app

import (
	"bytes"
	"context"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
	"douyin/internal/dy"
	"douyin/internal/hg"
	"douyin/internal/rr"
	"douyin/internal/tvbox"
	"douyin/internal/xm"
	"douyin/internal/yt"
)

type fakeHGService struct {
	mu          sync.Mutex
	reconfigs   []hg.Config
	resetCalls  int
	reconfigErr error
	resetErr    error
}

func (f *fakeHGService) Discover(context.Context, string, string) (hg.Page[hg.Series], error) {
	return hg.Page[hg.Series]{}, nil
}
func (f *fakeHGService) Search(context.Context, string, string, hg.SearchFilter) (hg.Page[hg.Series], error) {
	return hg.Page[hg.Series]{}, nil
}
func (f *fakeHGService) Suggest(context.Context, string) ([]string, error) { return nil, nil }
func (f *fakeHGService) HotSearch(context.Context) (hg.HotSearch, error)   { return hg.HotSearch{}, nil }
func (f *fakeHGService) ShortRank(context.Context, string, string, string) (hg.ShortRankPage, error) {
	return hg.ShortRankPage{}, nil
}
func (f *fakeHGService) ShortFilterPanel(context.Context, string) ([]hg.FilterRow, error) {
	return nil, nil
}
func (f *fakeHGService) ShortFilter(context.Context, string, map[string]string, string) (hg.Page[hg.Series], error) {
	return hg.Page[hg.Series]{}, nil
}
func (f *fakeHGService) NewReleases(context.Context, string, string) (hg.NewReleasePage, error) {
	return hg.NewReleasePage{}, nil
}
func (f *fakeHGService) GetSeries(context.Context, string) (hg.Series, error) {
	return hg.Series{}, nil
}
func (f *fakeHGService) ListEpisodes(context.Context, string) ([]hg.Episode, error) {
	return nil, nil
}
func (f *fakeHGService) Seasons(context.Context, string) ([]hg.Season, error) { return nil, nil }
func (f *fakeHGService) GetSeriesBatch(context.Context, []string) ([]hg.Series, error) {
	return nil, nil
}
func (f *fakeHGService) SeriesRecommend(context.Context, string) ([]hg.Series, error) {
	return nil, nil
}
func (f *fakeHGService) Person(context.Context, string) (hg.Person, error) { return hg.Person{}, nil }
func (f *fakeHGService) PersonWorks(context.Context, string, string) (hg.Page[hg.Series], error) {
	return hg.Page[hg.Series]{}, nil
}
func (f *fakeHGService) ResolvePlayback(context.Context, string) (hg.Playback, error) {
	return hg.Playback{}, nil
}
func (f *fakeHGService) ListDanmaku(context.Context, string, string, int64, string) (hg.DanmakuPage, error) {
	return hg.DanmakuPage{}, nil
}
func (f *fakeHGService) ListEpisodeComments(context.Context, string, string, string) (hg.CommentPage, error) {
	return hg.CommentPage{}, nil
}
func (f *fakeHGService) ListEpisodeReplies(context.Context, string, string, string, string) (hg.CommentPage, error) {
	return hg.CommentPage{}, nil
}
func (f *fakeHGService) ListSeriesComments(context.Context, string, string) (hg.CommentPage, error) {
	return hg.CommentPage{}, nil
}
func (f *fakeHGService) ListSeriesReplies(context.Context, string, string, string) (hg.CommentPage, error) {
	return hg.CommentPage{}, nil
}
func (f *fakeHGService) Image(context.Context, string) ([]byte, error) { return nil, nil }
func (f *fakeHGService) MediaClient() *http.Client                     { return nil }

func (f *fakeHGService) Reconfigure(cfg hg.Config) error {
	f.mu.Lock()
	f.reconfigs = append(f.reconfigs, cfg)
	err := f.reconfigErr
	f.mu.Unlock()
	return err
}

func (f *fakeHGService) ResetDevice(context.Context) error {
	f.mu.Lock()
	f.resetCalls++
	err := f.resetErr
	f.mu.Unlock()
	return err
}

func TestModeSwitchLazyHGAndDouyinRelease(t *testing.T) {
	t.Parallel()
	feed := stub("推荐", 2)
	ready(t, feed.list[0])
	heldSlot := &slot{v: dy.Video{ID: "held"}}
	ready(t, heldSlot)

	initCalls := 0
	var fake *fakeHGService
	a := withRoots(&app{
		pages: []*page{feed},
		held:  heldSlot,
		newHGService: func(cfg hg.Config) (hg.Service, error) {
			initCalls++
			fake = &fakeHGService{}
			return fake, nil
		},
	})
	a.sync()
	if !feed.list[0].vp.Playing() {
		t.Fatal("expected Douyin slot to be playing before switching mode")
	}

	tt := newTester(a)
	tt.Frame()
	if a.hg != nil || initCalls != 0 {
		t.Fatalf("expected lazy HG init to stay idle in Douyin mode: hg=%v calls=%d", a.hg, initCalls)
	}

	// Open popover via brand switcher and switch to MyHongguo.
	if err := tt.Click("切换模式"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.brandMenuOpen || !tt.HasText("红果") {
		t.Fatalf("brand popover did not open: open=%v texts=%q", a.brandMenuOpen, tt.Texts())
	}
	if err := tt.Click("切换到 红果"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	if a.mode != modeHongguo || a.brandMenuOpen {
		t.Fatalf("after switch to Hongguo: mode=%v menuOpen=%v", a.mode, a.brandMenuOpen)
	}
	if initCalls != 1 || a.hg == nil || a.hg.svc != fake {
		t.Fatalf("expected HG initialized once: calls=%d hg=%+v", initCalls, a.hg)
	}
	if feed.list[0].vp != nil || a.held != nil {
		t.Fatalf("expected Douyin playback released on leave: vp=%v held=%v", feed.list[0].vp, a.held)
	}

	// Guard: sync and fill in modeHongguo must never play Douyin slots.
	ready(t, feed.list[0])
	feed.list[0].vp.Pause()
	a.sync()
	a.fill()
	if feed.list[0].vp.Playing() {
		t.Fatal("Douyin slot started playing while in Hongguo mode")
	}

	// Switch back to Douyin via Cmd+4 / Ctrl+4 shortcut.
	tt.Key(ui.Cmd, ui.Key4)
	tt.Frame()
	if a.mode != modeDouyin {
		t.Fatalf("Cmd+4 did not switch back to Douyin: mode=%v", a.mode)
	}
	if !feed.list[0].vp.Playing() {
		t.Fatal("expected Douyin slot to resume playing on returning to Douyin mode")
	}

	// Switch to Hongguo again via Cmd+1 / Ctrl+1: must reuse existing hgApp.
	tt.Key(ui.Cmd, ui.Key1)
	tt.Frame()
	if a.mode != modeHongguo || initCalls != 1 {
		t.Fatalf("second switch to Hongguo: mode=%v initCalls=%d", a.mode, initCalls)
	}
}

func TestBrandMenuEscapeAndOutsideClick(t *testing.T) {
	t.Parallel()
	a := withRoots(&app{pages: []*page{stub("推荐", 1), stub("搜索：猫", 1)}})
	tt := newTester(a)
	tt.Frame()

	a.brandMenuOpen = true
	tt.Frame()
	if !tt.HasText("切换到 抖音") {
		t.Fatalf("expected brand menu visible: %q", tt.Texts())
	}

	// First Escape closes brandMenuOpen without popping the child page.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.brandMenuOpen || len(a.pages) != 2 {
		t.Fatalf("first Escape: menuOpen=%v pages=%d", a.brandMenuOpen, len(a.pages))
	}

	// Second Escape pops the child page as usual.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if len(a.pages) != 1 {
		t.Fatalf("second Escape did not pop page: pages=%d", len(a.pages))
	}

	// Clicking outside the popover closes it.
	a.brandMenuOpen = true
	tt.Frame()
	tt.ClickAt(900, 500)
	tt.Frame()
	if a.brandMenuOpen {
		t.Fatal("outside click did not dismiss brand popover")
	}
}

func TestSettingsModeAndHGRoundTrip(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	file := filepath.Join(dir, "settings.json")

	// Backward compatibility: legacy settings.json without mode.
	if err := os.WriteFile(file, []byte(`{"autoNext":true,"volume":0.6}`), 0o644); err != nil {
		t.Fatal(err)
	}
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	if a.mode != modeHongguo || !a.autoNext || a.volume != 0.6 {
		t.Fatalf("legacy load mismatch: mode=%v autoNext=%v volume=%v", a.mode, a.autoNext, a.volume)
	}

	// Mutate mode and Hongguo settings, save, and reload into a fresh app.
	a.mode = modeHongguo
	a.hgSignerURL = "https://signer.example/sign"
	a.hgSignerToken = "secret-token"
	flushTestSettings(t, a)

	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{`"mode": "hongguo"`, `"hgSignerURL": "https://signer.example/sign"`, `"hgSignerToken": "secret-token"`} {
		if !strings.Contains(text, want) {
			t.Fatalf("saved JSON missing %s:\n%s", want, text)
		}
	}

	next := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	next.loadSettings(file)
	if next.mode != modeHongguo || next.hgSignerURL != "https://signer.example/sign" || next.hgSignerToken != "secret-token" {
		t.Fatalf("round-trip mismatch: mode=%v url=%q tok=%q", next.mode, next.hgSignerURL, next.hgSignerToken)
	}
}

func TestHongguoShellViewAndAccentIsolation(t *testing.T) {
	origLightAccent := lightPal.accent
	origDarkAccent := darkPal.accent

	a := &app{
		mode: modeHongguo,
		c:    &dy.Client{},
		newHGService: func(cfg hg.Config) (hg.Service, error) {
			return &fakeHGService{}, nil
		},
	}
	tt := newTester(a)
	tt.Frame()

	for _, want := range []string{"红果", "发现", "推荐", "真人剧", "漫剧", "追剧"} {
		if !tt.HasText(want) {
			t.Fatalf("Hongguo view missing %q: %q", want, tt.Texts())
		}
	}
	if tt.HasText("搜剧") {
		t.Fatalf("Hongguo view unexpectedly rendered removed orbit entry: %q", tt.Texts())
	}
	// Douyin-only top-right controls must be hidden in MyHongguo mode.
	texts := tt.Texts()
	for _, forbidden := range []string{"登录", "私信", "通知"} {
		if slices.Contains(texts, forbidden) {
			t.Fatalf("Hongguo view unexpectedly rendered Douyin button %q: %q", forbidden, texts)
		}
		if err := tt.Click(forbidden); err == nil {
			t.Fatalf("Hongguo view unexpectedly allowed clicking Douyin button %q", forbidden)
		}
	}
	if err := tt.Click("设置"); err != nil {
		t.Fatalf("expected shared settings button in Hongguo view: %v", err)
	}
	tt.Frame()
	if !a.settingsOpen {
		t.Fatal("settings dialog did not open from Hongguo view")
	}
	if pal.accent != hongguoAccent {
		t.Fatalf("expected Hongguo accent %v, got %v", hongguoAccent, pal.accent)
	}
	if lightPal.accent != origLightAccent || darkPal.accent != origDarkAccent {
		t.Fatal("mode palette mutated package-level lightPal or darkPal")
	}
}

func TestHGSettingsReconfigureAndReset(t *testing.T) {
	t.Parallel()
	fake := &fakeHGService{}
	a := withRoots(&app{
		pages:  []*page{stub("推荐", 1)},
		mode:   modeHongguo,
		posted: make(chan func(), 16),
		newHGService: func(cfg hg.Config) (hg.Service, error) {
			return fake, nil
		},
	})
	tt := newTester(a)
	tt.Frame()

	// Open settings from Hongguo top-right controls (opens on 各模式专属 → 红果).
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.settingsOpen || a.settingsPage != settingsModes || a.settingsModeGroup != modeGroupHongguo {
		t.Fatalf("settings did not open on 各模式专属/红果: page=%v group=%v texts=%q", a.settingsPage, a.settingsModeGroup, tt.Texts())
	}
	if !tt.HasText("红果网络与签名") || !tt.HasText("留空使用内置签名") {
		t.Fatalf("Hongguo network & signer settings missing: %q", tt.Texts())
	}

	// The signer URL/Token changed apply as the settings close.
	a.hgSignerURL = "https://sign.local/v1"
	a.hgSignerToken = "abc"
	if err := tt.Click("关闭设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	fake.mu.Lock()
	if len(fake.reconfigs) != 1 || fake.reconfigs[0].SignerURL != "https://sign.local/v1" || fake.reconfigs[0].SignerToken != "abc" {
		t.Fatalf("expected Reconfigure with signer settings, got %+v", fake.reconfigs)
	}
	fake.mu.Unlock()

	// 重置, the settings opened again, invokes ResetDevice asynchronously and posts toast.
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tvClickScrolled(t, a, tt, "重置")
	deadline := time.After(2 * time.Second)
	for a.hgResetBusy {
		select {
		case fn := <-a.posted:
			fn()
		case <-deadline:
			t.Fatal("resetHGDevice did not post completion")
		}
	}
	fake.mu.Lock()
	resets := fake.resetCalls
	fake.mu.Unlock()
	if resets != 1 {
		t.Fatalf("expected 1 ResetDevice call, got %d", resets)
	}
	if a.toast != "已重置红果匿名设备" {
		t.Fatalf("unexpected toast after reset: %q", a.toast)
	}
}

func TestBrandSwitcherPositionUnifiedAcrossModesAndPages(t *testing.T) {
	t.Parallel()
	if got := brandBarLeftFor("windows"); got != 20 {
		t.Fatalf("brandBarLeftFor(windows) = %v, want 20", got)
	}
	if got := brandBarLeftFor("darwin"); got != floatingDockContentLeft+8 {
		t.Fatalf("brandBarLeftFor(darwin) = %v, want %v", got, floatingDockContentLeft+8)
	}

	home := &page{title: "引力场", grid: true}
	picks := stub("精选", 2)
	picks.grid = true
	a := &app{
		home:       home,
		picks:      picks,
		orbitPicks: picks,
		feed:       stub("推荐", 1),
		pages:      []*page{home},
		newHGService: func(cfg hg.Config) (hg.Service, error) {
			return &fakeHGService{}, nil
		},
	}
	tt := newTester(a)

	measure := func(label string) (float32, float32) {
		tt.Frame()
		box, ok := tt.Find("切换模式")
		if !ok {
			t.Fatalf("%s: brand switcher not found", label)
		}
		if box.X != a.brandMenuLeft() {
			t.Fatalf("%s: brand switcher X=%v != brandMenuLeft=%v", label, box.X, a.brandMenuLeft())
		}
		return box.X, box.Y
	}

	dyOrbitX, dyOrbitY := measure("抖音 引力场")

	a.root(picks)
	dyPicksX, dyPicksY := measure("抖音 精选")

	a.switchMode(modeHongguo)
	hgOrbitX, hgOrbitY := measure("红果 引力场")

	a.hgSelectRoot(hgRootDiscover)
	hgDiscX, hgDiscY := measure("红果 发现")

	for _, tc := range []struct {
		name string
		x, y float32
	}{
		{"抖音 精选", dyPicksX, dyPicksY},
		{"红果 引力场", hgOrbitX, hgOrbitY},
		{"红果 发现", hgDiscX, hgDiscY},
	} {
		if tc.x != dyOrbitX || tc.y != dyOrbitY {
			t.Fatalf("brand switcher jumped on %s: got (%v, %v), want (%v, %v)", tc.name, tc.x, tc.y, dyOrbitX, dyOrbitY)
		}
	}
}

func TestBrandLogoPerMode(t *testing.T) {
	t.Parallel()
	a := &app{}
	cases := []struct {
		mode appMode
		want *ui.Bitmap
	}{
		{modeDouyin, logo},
		{modeHongguo, hongguoLogo},
		{modeTikTok, tiktokLogo},
		{modeBili, biliLogo},
		{modeYouTube, youtubeLogo},
		{modeRenren, renrenLogo},
		{modeTVBox, tvboxLogo},
		{modeFanqie, fanqieLogo},
		{modeLive, liveLogo},
		{modeXimalaya, ximalayaLogo},
		{pluginMode("dongpian"), modeLogo(pluginMode("dongpian"))},
	}
	seen := make(map[*ui.Bitmap]appMode, len(cases))
	for _, tc := range cases {
		a.mode = tc.mode
		got := a.brandLogo()
		if got == nil || got != tc.want {
			t.Fatalf("%s brandLogo = %v, want non-nil %v", tc.mode, got, tc.want)
		}
		if prev, dup := seen[got]; dup {
			t.Fatalf("%s shares bitmap with %s", tc.mode, prev)
		}
		seen[got] = tc.mode
	}
}

func TestModeLogosTransparentCorners(t *testing.T) {
	t.Parallel()
	assets := []struct {
		name string
		raw  []byte
	}{
		{"logo.png", logoPNG},
		{"hongguo_logo.png", hongguoLogoPNG},
		{"tiktok_logo.png", tiktokLogoPNG},
		{"bili_logo.png", biliLogoPNG},
		{"youtube_logo.png", youtubeLogoPNG},
		{"renren_logo.png", renrenLogoPNG},
		{"tvbox_logo.png", tvboxLogoPNG},
		{"fanqie_logo.png", fanqieLogoPNG},
		{"live_logo.png", liveLogoPNG},
		{"ximalaya_logo.png", ximalayaLogoPNG},
	}
	for _, asset := range assets {
		img, err := png.Decode(bytes.NewReader(asset.raw))
		if err != nil {
			t.Fatalf("decode %s: %v", asset.name, err)
		}
		b := img.Bounds()
		if b.Dx() != 128 || b.Dy() != 128 {
			t.Fatalf("%s size = %dx%d, want 128x128", asset.name, b.Dx(), b.Dy())
		}
		corners := [][2]int{
			{b.Min.X, b.Min.Y},
			{b.Max.X - 1, b.Min.Y},
			{b.Min.X, b.Max.Y - 1},
			{b.Max.X - 1, b.Max.Y - 1},
		}
		for _, pt := range corners {
			_, _, _, alpha := img.At(pt[0], pt[1]).RGBA()
			if alpha != 0 {
				t.Fatalf("%s corner (%d,%d) alpha = %d, want 0 (transparent rounded corner)", asset.name, pt[0], pt[1], alpha)
			}
		}
		for _, pt := range [][2]int{{14, 14}, {114, 14}, {14, 114}, {114, 114}} {
			r, g, b, a := img.At(pt[0], pt[1]).RGBA()
			r8, g8, b8, a8 := r>>8, g>>8, b>>8, a>>8
			if a8 < 240 || r8 < 196 || g8 < 204 || b8 < 216 {
				t.Fatalf("%s cushion pixel (%d,%d) = rgba(%d,%d,%d,%d), want porcelain silver-white squircle base", asset.name, pt[0], pt[1], r8, g8, b8, a8)
			}
		}
	}
}

// allModesApp is an app on 抖音 whose other modes open on stubs.
func allModesApp(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	t.Setenv("HOME", t.TempDir()) // tiktok.New reads TikTok/cookies.json under it
	a := withRoots(&app{
		pages:          []*page{stub("推荐", 1)},
		posted:         make(chan func(), 256),
		newHGService:   func(hg.Config) (hg.Service, error) { return &fakeHGService{}, nil },
		newBiliService: func(bili.Config) bili.Service { return &stubBiliService{} },
		newYTService:   func(yt.Config) yt.Service { return &stubYTService{} },
		newRRService:   func(rr.Config) rr.Service { return &stubRRService{} },
		newTVService:   func(tvbox.Config) tvbox.Service { return &fakeTVService{} },
		newFQService:   newOfflineFQService,
		newXMService:   func(xm.Config) xm.Service { return newFakeXMService() },
	})
	registerFakeDPPlugin(a)
	tt := newTester(a)
	tt.Frame()
	return a, tt
}

// 循环切换模式 (#194) goes round the modes in the brand menu's order, from
// any page, and past the one 分屏 plays beside the main pane.
func TestCycleModeKey(t *testing.T) {
	a, tt := allModesApp(t)
	var got []appMode
	for range len(a.modes.shown()) {
		tt.Key(0, ui.KeyM)
		tt.Frame()
		got = append(got, a.mode)
	}
	if want := []appMode{modeFanqie, modeLive, modeXimalaya, modeHongguo, modeBili, modeRenren, modeTVBox, modeDouyin}; !slices.Equal(got, want) {
		t.Fatalf("M went %v, want %v", got, want)
	}

	a.cycleMode() // from Douyin to Fanqie
	a.cycleMode() // from Fanqie to Live
	a.cycleMode() // from Live to Ximalaya
	a.split.on, a.split.side = true, modeHongguo
	a.cycleMode()
	if a.mode != modeBili {
		t.Fatalf("with 红果 beside, from 喜马拉雅 to %v; want B站", a.mode)
	}
}

// The modes' order and the ones hidden (#197) load from the settings, a
// damaged list as far as it reads, and go into a backup and out of it.
func TestModeLayoutSettings(t *testing.T) {
	t.Parallel()
	if s := settingsApp(t, `{}`).current(); s.ModeOrder != nil || s.HiddenModes != nil {
		t.Fatalf("a first launch saves order %q hidden %q", s.ModeOrder, s.HiddenModes)
	}
	a := settingsApp(t, `{"modeOrder":["youtube","bilibili","bogus","youtube"],
		"hiddenModes":["douyin","hongguo","tiktok","bilibili","youtube","renren","tvbox","fanqie","live","ximalaya","dongpian"]}`)
	if got, want := a.modes.ordered(), []appMode{modeBili, modeHongguo, modeRenren, modeTVBox, modeDouyin, modeFanqie, modeLive, modeXimalaya}; !slices.Equal(got, want) {
		t.Fatalf("order %v, want %v", got, want)
	}
	if got := a.modes.shown(); !slices.Equal(got, []appMode{modeBili}) {
		t.Fatalf("with every mode hidden the lists show %v, want the first", got)
	}
	s := a.current()
	if !slices.Equal(s.ModeOrder, []string{"bilibili", "hongguo", "renren", "tvbox", "douyin", "fanqie", "live", "ximalaya"}) ||
		!slices.Equal(s.HiddenModes, []string{"hongguo", "renren", "tvbox", "douyin", "fanqie", "live", "ximalaya"}) {
		t.Fatalf("saved order %q hidden %q", s.ModeOrder, s.HiddenModes)
	}

	data, err := a.settingsBackupJSON(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	to := settingsApp(t, `{}`)
	if _, err := to.restoreSettings(data); err != nil {
		t.Fatal(err)
	}
	if !to.modes.equal(a.modes) {
		t.Fatalf("restored order %v shown %v", to.modes.ordered(), to.modes.shown())
	}

	a.modes.move(modeBili, 1)
	if got := a.modes.ordered(); !slices.Equal(got, modeLayout{}.ordered()) {
		t.Fatalf("Bili moved down one: %v", got)
	}
	if order, _ := a.modes.names(); order != nil {
		t.Fatalf("back in the default order the settings keep %q", order)
	}
}

// The brand menu and 循环切换模式 (#197) list the modes in the order set,
// without the hidden ones.
func TestModeListsFollowLayout(t *testing.T) {
	a, tt := allModesApp(t)
	a.modes.move(modeHongguo, slices.Index(a.modes.ordered(), modeDouyin))
	for _, m := range []appMode{modeBili, modeRenren, modeTVBox, modeFanqie, modeLive, modeXimalaya, pluginMode("dongpian")} {
		a.modes.hide(m, true)
	}
	if err := tt.Click("切换模式"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	hgItem, okHG := tt.Find("切换到 红果")
	dyItem, okDY := tt.Find("切换到 抖音")
	if _, bili := tt.Find("切换到 B站"); !okHG || !okDY || bili || dyItem.Y != hgItem.Y || dyItem.X >= hgItem.X {
		t.Fatalf("menu: 红果 %v at (%v,%v), 抖音 %v at (%v,%v), B站 listed %v", okHG, hgItem.X, hgItem.Y, okDY, dyItem.X, dyItem.Y, bili)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	var got []appMode
	for range 3 {
		tt.Key(0, ui.KeyM)
		tt.Frame()
		got = append(got, a.mode)
	}
	if want := []appMode{modeHongguo, modeDouyin, modeHongguo}; !slices.Equal(got, want) {
		t.Fatalf("M went %v, want %v", got, want)
	}
}

// 设置 → 模式 (#197) moves a mode up, and keeps the last one shown.
func TestModeSettingsPage(t *testing.T) {
	t.Parallel()
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	tt := newTester(a)
	a.modes.move(modeHongguo, 1)
	for _, m := range []appMode{modeBili, modeRenren, modeTVBox, modeFanqie, modeLive, modeXimalaya, pluginMode("dongpian")} {
		a.modes.hide(m, true)
	}
	a.openSettings(settingsChannels)
	tt.Frame()
	for _, label := range []string{"红果 上移", "显示 红果", "显示 抖音"} {
		tvClickScrolled(t, a, tt, label)
		tt.Frame()
	}
	if got := a.modes.ordered()[0]; got != modeHongguo {
		t.Fatalf("上移 left %v first", got)
	}
	if got := a.modes.shown(); !slices.Equal(got, []appMode{modeDouyin}) {
		t.Fatalf("after hiding 红果 and then 抖音, the last shown, the lists show %v; want 抖音 kept", got)
	}
}

// The brand menu ends with 退出聚合视频 (#261), under 分屏 or 退出分屏: the
// frameless window has no close button, and it quits as the tray's 退出 does.
func TestBrandMenuQuits(t *testing.T) {
	t.Parallel()
	for _, split := range []bool{false, true} {
		a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
		a.split.on = split
		quits := 0
		a.quit = func() { quits++ }
		tt := newTester(a)
		if err := tt.Click("切换模式"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		above, _ := tt.Find(onOff(split, "退出分屏", "分屏"))
		quit, ok := tt.Find("退出聚合视频")
		if !ok || quit.Y <= above.Y {
			t.Fatalf("split %v: 退出聚合视频 at %+v, under %+v? texts %q", split, quit, above, tt.Texts())
		}
		if err := tt.Click("退出聚合视频"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if quits != 1 || a.brandMenuOpen {
			t.Fatalf("split %v: quit %d times, menu open %v", split, quits, a.brandMenuOpen)
		}
	}
}

func TestSingleVisibleModeShowsBrandActionsDirectly(t *testing.T) {
	a, tt := allModesApp(t)
	for _, mode := range a.modes.shown() {
		if mode != modeDouyin {
			a.modes.hide(mode, true)
		}
	}
	a.upd.found = &release{Version: "9.9.9"}
	tt = newTesterSized(a, 960, 760)
	tt.Frame()
	tt.Frame()
	quits := 0
	a.quit = func() { quits++ }
	a.brandMenuOpen = true
	tt.Frame()
	if _, found := tt.Find("切换模式"); found || a.brandMenuOpen {
		t.Fatalf("single mode still shows the switcher: open=%v texts=%q", a.brandMenuOpen, tt.Texts())
	}
	split, hasSplit := tt.Find("分屏")
	window, hasWindow := tt.Find("副屏独立窗口")
	quit, hasQuit := tt.Find("退出聚合视频")
	if !hasSplit || !hasWindow || !hasQuit || split.Y != window.Y || window.Y != quit.Y || split.X >= window.X || window.X >= quit.X {
		t.Fatalf("expected three inline actions in order, got split=%+v window=%+v quit=%+v", split, window, quit)
	}
	assertSingleModeSearchFits(t, tt, quit)
	if err := tt.Click("退出聚合视频"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if quits != 0 || !tt.HasText("确定退出聚合视频？") {
		t.Fatalf("expected confirmation before quitting, got %d quits and texts %q", quits, tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if quits != 0 || a.quitConfirmOpen {
		t.Fatalf("cancel: quit %d times, confirmation open %v", quits, a.quitConfirmOpen)
	}
	if err := tt.Click("退出聚合视频"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("退出"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if quits != 1 || a.quitConfirmOpen {
		t.Fatalf("confirm: quit %d times, confirmation open %v", quits, a.quitConfirmOpen)
	}

	a.modes.hide(modeBili, false)
	tt.Frame()
	if _, found := tt.Find("切换模式"); !found {
		t.Fatalf("switcher missing with two visible modes: %q", tt.Texts())
	}
	if _, found := tt.Find("退出聚合视频"); found {
		t.Fatalf("quit action shown outside the multi-mode menu: %q", tt.Texts())
	}
}

func assertSingleModeSearchFits(t *testing.T, tt *ui.Tester, lastAction ui.Rect) {
	t.Helper()
	search, hasSearch := tt.Access("搜索")
	searchButton, hasSearchButton := tt.Find("搜索按钮")
	pill, hasPill := tt.Find("有新版本 v9.9.9")
	if !hasSearch || !hasSearchButton || !hasPill || search.Bounds.W < 120 ||
		lastAction.X+lastAction.W > search.Bounds.X || searchButton.X+searchButton.W > pill.X {
		t.Fatalf("single-mode top bar: action=%+v search=%+v search button=%+v update=%+v texts=%q", lastAction, search.Bounds, searchButton, pill, tt.Texts())
	}
}

func TestSingleVisibleModeKeepsSplitExitInFirstActionSlot(t *testing.T) {
	a, tt := allModesApp(t)
	for _, mode := range a.modes.shown() {
		if mode != modeDouyin {
			a.modes.hide(mode, true)
		}
	}
	tt = newTesterSized(a, 960, 760)
	tt.Frame()
	tt.Frame()
	split, ok := tt.Find("分屏")
	if !ok {
		t.Fatalf("split action missing: %q", tt.Texts())
	}

	a.split.on = true
	tt.Frame()
	exit, hasExit := tt.Find("退出分屏")
	window, hasWindow := tt.Find("弹出独立窗口")
	if !hasExit || !hasWindow || exit.X != split.X || exit.X >= window.X {
		t.Fatalf("split exit should take the original split slot, got exit=%+v window=%+v texts=%q", exit, window, tt.Texts())
	}

	a.split.detached = true
	a.upd.found = &release{Version: "9.9.9"}
	tt.Frame()
	tt.Frame()
	closeWindow, hasClose := tt.Find("关闭副窗")
	dock, hasDock := tt.Find("收回分屏")
	badge, hasBadge := tt.Find("副屏窗口")
	if !hasClose || !hasDock || !hasBadge || closeWindow.X != split.X || closeWindow.X >= dock.X || dock.X >= badge.X {
		t.Fatalf("detached actions: close=%+v dock=%+v badge=%+v texts=%q", closeWindow, dock, badge, tt.Texts())
	}
	assertSingleModeSearchFits(t, tt, badge)
}

func TestModeGroupsBrandMenuTabsAndMemory(t *testing.T) {
	a, tt := allModesApp(t)

	// Default layout produces 6 groups with ⌘1..⌘6 (Ctrl+1..Ctrl+6).
	groups := a.visibleModeGroups()
	if len(groups) != 6 {
		t.Fatalf("visibleModeGroups() len = %d, want 6: %+v", len(groups), groups)
	}
	wantSuffix := map[appMode]string{
		modeHongguo: "1",
		modeBili:   "2",
		modeRenren: "3", modeTVBox: "3",
		modeDouyin: "4",
		modeFanqie: "5", modeXimalaya: "5",
		modeLive: "6",
	}
	for m, suf := range wantSuffix {
		if got := a.modeKeyName(m); !strings.HasSuffix(got, suf) {
			t.Fatalf("modeKeyName(%v) = %q, want suffix %q", m, got, suf)
		}
	}

	// Open brandMenu and verify all 8 channels render as independent cards in a 3-column grid.
	if err := tt.Click("切换模式"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{"红果", "B站", "人人", "TV", "抖音", "番茄", "聚合直播", "喜马拉雅"} {
		if !tt.HasText(want) {
			t.Fatalf("brandMenu missing channel card %q: %q", want, tt.Texts())
		}
	}
	if tt.HasText("懂片帝") {
		t.Fatalf("brandMenu should not show retired 懂片帝 channel: %q", tt.Texts())
	}
	for _, unwanted := range []string{"影视剧集", "阅读听书"} {
		if tt.HasText(unwanted) {
			t.Fatalf("brandMenu should not show group tag %q: %q", unwanted, tt.Texts())
		}
	}
	hgBox, ok := tt.Find("切换到 红果")
	biliBox, okB := tt.Find("切换到 B站")
	rrBox, okR := tt.Find("切换到 人人")
	tvBox, okT := tt.Find("切换到 TV")
	if !ok || !okB || !okR || !okT {
		t.Fatalf("expected first four mode cards: hg=%v bili=%v rr=%v tv=%v", ok, okB, okR, okT)
	}
	if hgBox.Y != biliBox.Y || biliBox.Y != rrBox.Y || biliBox.X <= hgBox.X || rrBox.X <= biliBox.X {
		t.Fatalf("expected 3 cards on row 1: hg=%+v bili=%+v rr=%+v", hgBox, biliBox, rrBox)
	}
	if tvBox.Y <= rrBox.Y || tvBox.X != hgBox.X {
		t.Fatalf("expected TV to wrap after 人人: rr=%+v tv=%+v", rrBox, tvBox)
	}
	if err := tt.Click("切换到 喜马拉雅"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.mode != modeXimalaya || a.brandMenuOpen {
		t.Fatalf("clicking Ximalaya card: mode=%v menuOpen=%v", a.mode, a.brandMenuOpen)
	}

	// Switch away to Hongguo; Cmd+5 remembers Ximalaya within the Read group.
	tt.Key(ui.Cmd, ui.Key1)
	tt.Frame()
	if a.mode != modeHongguo {
		t.Fatalf("Cmd+1 mode=%v, want modeHongguo", a.mode)
	}
	tt.Key(ui.Cmd, ui.Key5)
	tt.Frame()
	if a.mode != modeXimalaya {
		t.Fatalf("Cmd+5 did not remember Ximalaya: mode=%v", a.mode)
	}

	// Direct card switching for TV <-> Renren without hover-morphing.
	a.brandMenuOpen = true
	tt.Frame()
	if err := tt.Click("切换到 TV"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.mode != modeTVBox {
		t.Fatalf("clicking TV card: mode=%v", a.mode)
	}
	a.brandMenuOpen = true
	tt.Frame()
	if err := tt.Click("切换到 人人"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.mode != modeRenren {
		t.Fatalf("clicking 人人 card: mode=%v", a.mode)
	}
}

func TestModeGroupShortcutRepeatTogglesSiblings(t *testing.T) {
	a, tt := allModesApp(t)

	steps := []struct {
		key  ui.Key
		want appMode
	}{
		{ui.Key1, modeHongguo},  // enter Hongguo (single-mode)
		{ui.Key1, modeHongguo},  // repeat stays on Hongguo
		{ui.Key2, modeBili},     // enter Video group (single-mode Bili)
		{ui.Key2, modeBili},     // repeat stays on Bili
		{ui.Key3, modeRenren},   // enter VOD primary (Renren)
		{ui.Key3, modeTVBox},    // flip to TV
		{ui.Key3, modeRenren},   // cycle back to Renren
		{ui.Key4, modeDouyin},   // enter Short Video (single-mode Douyin)
		{ui.Key5, modeFanqie},   // enter Read primary (Fanqie)
		{ui.Key5, modeXimalaya}, // flip to Ximalaya
		{ui.Key6, modeLive},     // enter Live (single-mode)
		{ui.Key6, modeLive},     // repeat stays on Live
	}
	for i, step := range steps {
		tt.Key(ui.Cmd, step.key)
		tt.Frame()
		if a.mode != step.want {
			t.Fatalf("step %d (Cmd+%v): mode=%v, want %v", i, step.key, a.mode, step.want)
		}
	}
}

func TestBrandSwitcherHoverSiblingQuickTabAndAlignment(t *testing.T) {
	a, tt := allModesApp(t)
	a.switchMode(modeFanqie)
	tt.Frame()

	btn, ok := tt.Find("切换模式")
	if !ok {
		t.Fatalf("brand switcher missing: %q", tt.Texts())
	}
	if btn.X != a.brandMenuLeft() {
		t.Fatalf("unhovered brand switcher X=%v != brandMenuLeft=%v", btn.X, a.brandMenuLeft())
	}
	if _, found := tt.Find("切换到 喜马拉雅"); found {
		t.Fatal("sibling quick-tab shown before hovering brand switcher")
	}

	// Hover brand switcher: sibling pill appears to its right without shifting X or Y.
	tt.Move(btn.X+btn.W/2, btn.Y+btn.H/2)
	tt.Frame()
	btnHover, _ := tt.Find("切换模式")
	if btnHover.X != a.brandMenuLeft() || btnHover.Y != btn.Y {
		t.Fatalf("hovered brand switcher moved to (%v,%v), want (%v,%v)", btnHover.X, btnHover.Y, a.brandMenuLeft(), btn.Y)
	}
	sibBtn, ok := tt.Find("切换到 喜马拉雅")
	if !ok || sibBtn.X < btnHover.X+btnHover.W {
		t.Fatalf("sibling quick-tab missing or misplaced: sib=%+v ok=%v brand=%+v", sibBtn, ok, btnHover)
	}

	// Moving right onto sibling pill keeps it open and clicking switches directly.
	tt.Move(sibBtn.X+sibBtn.W/2, sibBtn.Y+sibBtn.H/2)
	tt.Frame()
	if err := tt.Click("切换到 喜马拉雅"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.mode != modeXimalaya {
		t.Fatalf("clicking brand sibling quick-tab: mode=%v, want modeXimalaya", a.mode)
	}

	// Single-mode group (Hongguo) shows no sibling pill on hover.
	a.switchMode(modeHongguo)
	tt.Frame()
	hgBtn, _ := tt.Find("切换模式")
	tt.Move(hgBtn.X+hgBtn.W/2, hgBtn.Y+hgBtn.H/2)
	tt.Frame()
	if _, found := tt.Find("切换到 抖音"); found {
		t.Fatal("single-mode Hongguo unexpectedly showed sibling quick-tab")
	}
}

func TestHideSiblingDegradesGroupToSingleMode(t *testing.T) {
	a, tt := allModesApp(t)
	a.switchMode(modeFanqie)
	a.modes.hide(modeXimalaya, true)
	tt.Frame()

	groups := a.visibleModeGroups()
	readGroup, ok := a.visibleModeGroupOf(modeFanqie)
	if len(groups) != 6 || !ok || !slices.Equal(readGroup.modes, []appMode{modeFanqie}) {
		t.Fatalf("groups after hiding Ximalaya: %+v", groups)
	}

	// Repeating Cmd+5 stays on Fanqie when Ximalaya is hidden.
	tt.Key(ui.Cmd, ui.Key5)
	tt.Frame()
	if a.mode != modeFanqie {
		t.Fatalf("Cmd+5 with Ximalaya hidden switched to %v, want modeFanqie", a.mode)
	}

	// Hovering brand switcher reveals no sibling pill.
	btn, _ := tt.Find("切换模式")
	tt.Move(btn.X+btn.W/2, btn.Y+btn.H/2)
	tt.Frame()
	if _, found := tt.Find("切换到 喜马拉雅"); found {
		t.Fatal("hidden Ximalaya appeared as brandSwitcher sibling pill")
	}

	// brandMenu renders Fanqie as a single-mode row (no Ximalaya button, no multi-mode tag).
	a.brandMenuOpen = true
	tt.Frame()
	if _, found := tt.Find("切换到 喜马拉雅"); found {
		t.Fatal("hidden Ximalaya appeared in brandMenu")
	}
	if tt.HasText("阅读听书") {
		t.Fatalf("degraded single-mode Fanqie still showed multi-mode tag 阅读听书: %q", tt.Texts())
	}
	a.brandMenuOpen = false
}

func TestSideModeSwitcherGroupsSideableModes(t *testing.T) {
	a, tt := allModesApp(t)
	a.splitOpen()
	a.split.menu = sideMenuMode
	tt.Frame()

	biliBox, okBili := tt.Find("副栏看 B站")
	rrBox, okRR := tt.Find("副栏看 人人")
	tvBox, okTV := tt.Find("副栏看 TV")
	if !okBili || !okRR || !okTV {
		t.Fatalf("side mode menu missing grouped modes: bili=%v rr=%v tv=%v texts=%q", okBili, okRR, okTV, tt.Texts())
	}
	if biliBox.W <= 0 {
		t.Fatalf("expected valid B站 row: %+v", biliBox)
	}
	if rrBox.Y != tvBox.Y || tvBox.X <= rrBox.X {
		t.Fatalf("expected [人人 | TV] side-by-side on one row: rr=%+v tv=%+v", rrBox, tvBox)
	}
}

func TestMultiPluginVODGroupCyclingBrandMenuAndHideByStringID(t *testing.T) {
	a, tt := allModesApp(t)
	registerFakeNovaPlugin(a)
	novaMode := pluginMode("novavod")

	// External plugin novavod appears in visibleModeGroups() under VOD; built-in dongpian is integrated into MyTV.
	vodGroup, ok := a.visibleModeGroupOf(novaMode)
	if !ok || !slices.Equal(vodGroup.modes, []appMode{modeRenren, modeTVBox, novaMode}) {
		t.Fatalf("VOD group modes = %+v, want [renren tvbox novavod]", vodGroup.modes)
	}

	// Cmd+3 cycles Renren -> TV -> MyNova -> Renren.
	for i, want := range []appMode{modeRenren, modeTVBox, novaMode, modeRenren} {
		tt.Key(ui.Cmd, ui.Key3)
		tt.Frame()
		if a.mode != want {
			t.Fatalf("Cmd+3 step %d: mode=%v, want %v", i, a.mode, want)
		}
	}

	// Hiding "novavod" by string ID removes it from visibleModeGroups() while keeping dongpian.
	a.modes.hide(novaMode, true)
	_, hiddenNames := a.modes.names()
	if !slices.Contains(hiddenNames, "novavod") {
		t.Fatalf("hiddenNames = %v, want novavod", hiddenNames)
	}
	vodAfter, ok := a.visibleModeGroupOf(modeTVBox)
	if !ok || !slices.Equal(vodAfter.modes, []appMode{modeRenren, modeTVBox}) {
		t.Fatalf("VOD group after hiding novavod = %+v", vodAfter.modes)
	}
}
