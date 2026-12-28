package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hub"
	"douyin/internal/media"
	"douyin/internal/tvbox"
)

// fakeTVService is a scripted tvbox.Service recording what the app asked.
type fakeTVService struct {
	mu         sync.Mutex
	cfg        *tvbox.LoadedConfig
	home       *tvbox.HomeResult
	pages      map[string][]tvbox.Vod // tid -> items, one page
	detail     *tvbox.VodDetail
	play       *tvbox.PlayResult
	hits       []tvbox.SearchHit
	cues       []tvbox.SubtitleCue
	loadedURLs []string
	catCalls   []string // tid|page|filters
	playCalls  []string // flag|url
	subFetches []string

	// CineService
	disc        map[string][]tvbox.DiscoverItem // shelf id, or "mood:"+label
	probeMs     map[string]int                  // site key -> latency; missing fails
	probeFail   tvbox.ProbeFailure
	probeErr    string
	cineCalls   []string
	detailCalls []string // site|id
	subHeaders  []map[string]string // per FetchSubtitle call

	siteLog []string // home:key / search:keys
}

func (f *fakeTVService) logSite(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.siteLog = append(f.siteLog, s)
}

func (f *fakeTVService) logs() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.siteLog, ",")
}

// LoadConfig reads a local JSON file as MyTV's pasted configs are saved, and
// answers cfg for any URL.
func (f *fakeTVService) LoadConfig(_ context.Context, subURL, depot string) (*tvbox.LoadedConfig, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.loadedURLs = append(f.loadedURLs, subURL+"|"+depot)
	if tvbox.IsBuiltinCineFlowURL(subURL) {
		return tvbox.BuiltinCineFlowConfig(), nil
	}
	if data, err := os.ReadFile(subURL); err == nil {
		var doc struct {
			Sites []tvbox.Site `json:"sites"`
		}
		if err := json.Unmarshal(data, &doc); err != nil {
			return nil, err
		}
		return &tvbox.LoadedConfig{SourceURL: subURL, Sites: doc.Sites}, nil
	}
	if depot != "" {
		cfg := *f.cfg
		cfg.ActiveDepot = depot
		return &cfg, nil
	}
	return f.cfg, nil
}

func (f *fakeTVService) record(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cineCalls = append(f.cineCalls, s)
}

func (f *fakeTVService) calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.cineCalls...)
}

func (f *fakeTVService) Discover(_ context.Context, cat string, page int) ([]tvbox.DiscoverItem, bool, error) {
	f.record(fmt.Sprintf("discover:%s:%d", cat, page))
	return f.disc[cat], false, nil
}
func (f *fakeTVService) SearchDiscover(_ context.Context, q string) ([]tvbox.DiscoverItem, error) {
	f.record("mood:" + q)
	return f.disc["mood:"+q], nil
}

// ParseTextConfig reads 名称|接口地址 lines as T4 sites.
func (f *fakeTVService) ParseTextConfig(_ context.Context, raw string) (*tvbox.LoadedConfig, error) {
	cfg := &tvbox.LoadedConfig{}
	for _, line := range strings.Split(raw, "\n") {
		if name, api, ok := strings.Cut(strings.TrimSpace(line), "|"); ok {
			cfg.Sites = append(cfg.Sites, tvbox.Site{Key: name, Name: name, Type: tvbox.SiteT4, API: api, Searchable: 1})
		}
	}
	return cfg, nil
}
func (f *fakeTVService) ProbeSites(_ context.Context, sites []tvbox.Site, onDone func(tvbox.SiteProbe)) []tvbox.SiteProbe {
	var out []tvbox.SiteProbe
	for _, s := range sites {
		ms, ok := f.probeMs[s.Key]
		p := tvbox.SiteProbe{SiteKey: s.Key, SiteName: s.Name, OK: ok, LatencyMs: ms}
		if !ok {
			p.Failure, p.Err = f.probeFail, f.probeErr
		}
		onDone(p)
		out = append(out, p)
	}
	return out
}
func (f *fakeTVService) Home(_ context.Context, site tvbox.Site) (*tvbox.HomeResult, error) {
	f.logSite("home:" + site.Key)
	return f.home, nil
}
func (f *fakeTVService) Category(_ context.Context, _ tvbox.Site, tid string, page int, filters map[string]string) (*tvbox.PageResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var kv []string
	for k, v := range filters {
		kv = append(kv, k+"="+v)
	}
	f.catCalls = append(f.catCalls, tid+"|"+string(rune('0'+page))+"|"+strings.Join(kv, ","))
	if page > 1 {
		return &tvbox.PageResult{Page: page}, nil
	}
	return &tvbox.PageResult{Items: f.pages[tid], Page: 1, PageCount: 2, HasMore: true}, nil
}
func (f *fakeTVService) Detail(_ context.Context, site tvbox.Site, id string) (*tvbox.VodDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.detailCalls = append(f.detailCalls, site.Key+"|"+id)
	return f.detail, nil
}
func (f *fakeTVService) Search(context.Context, tvbox.Site, string, int) (*tvbox.PageResult, error) {
	return &tvbox.PageResult{}, nil
}
func (f *fakeTVService) SearchSites(_ context.Context, sites []tvbox.Site, _ string, onHit func(tvbox.SearchHit)) []tvbox.SearchHit {
	keys := make([]string, len(sites))
	for i, s := range sites {
		keys[i] = s.Key
	}
	f.logSite("search:" + strings.Join(keys, "+"))
	for _, h := range f.hits {
		if onHit != nil {
			onHit(h)
		}
	}
	return f.hits
}
func (f *fakeTVService) Play(_ context.Context, _ tvbox.Site, flag, epURL string) (*tvbox.PlayResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.playCalls = append(f.playCalls, flag+"|"+epURL)
	res := *f.play
	return &res, nil
}
func (f *fakeTVService) FetchImage(context.Context, string, map[string]string) ([]byte, error) {
	return nil, errors.New("no images in tests")
}
func (f *fakeTVService) FetchSubtitle(_ context.Context, tr tvbox.SubtitleTrack, hdrs map[string]string) ([]tvbox.SubtitleCue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.subFetches = append(f.subFetches, tr.URL)
	f.subHeaders = append(f.subHeaders, hdrs)
	return f.cues, nil
}

func (f *fakeTVService) MediaClient() *http.Client { return http.DefaultClient }

func (f *fakeTVService) snapshot() (loaded, cats, plays, subs []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.loadedURLs...), append([]string(nil), f.catCalls...),
		append([]string(nil), f.playCalls...), append([]string(nil), f.subFetches...)
}

// tvTestSites are what the decoder keeps without a T3 engine: the type-3 site
// is only counted in Diag.SkippedType3, as tvbox's decoder does.
var tvTestSites = []tvbox.Site{
	{Key: "alist", Name: "Alist T4", Type: tvbox.SiteT4, API: "http://nas/t4/tok", Searchable: 1},
	{Key: "cms", Name: "量子CMS", Type: tvbox.SiteCMSJSON, API: "http://cms/api", Searchable: 1},
}

func newFakeTVService() *fakeTVService {
	return &fakeTVService{
		cfg: &tvbox.LoadedConfig{
			Sites: tvTestSites,
			Diag:  tvbox.LoadDiagnostics{TotalSites: 3, SupportedSites: 2, SkippedType3: 1},
		},
		home: &tvbox.HomeResult{
			Categories: []tvbox.Category{
				{ID: "1", Name: "电影", Filters: []tvbox.Filter{{Key: "area", Name: "地区", Options: []tvbox.FilterOption{{Name: "全部", Value: ""}, {Name: "美国", Value: "US"}}}}},
				{ID: "2", Name: "剧集"},
			},
			Items: []tvbox.Vod{{ID: "h1", Title: "首页推荐"}},
		},
		pages: map[string][]tvbox.Vod{
			"1": {{ID: "m1", Title: "电影一"}, {ID: "m1", Title: "电影一 重复"}, {ID: "m2", Title: "电影二"}},
		},
		detail: &tvbox.VodDetail{
			Vod: tvbox.Vod{ID: "v1", Title: "漫长的季节", Year: "2023", Content: "简介"},
			Routes: []tvbox.PlayRoute{
				{Flag: "夸克原画", Episodes: []tvbox.Episode{{Name: "第1集", URL: "q1"}, {Name: "第2集", URL: "q2"}}},
				{Flag: "115直连", Episodes: []tvbox.Episode{{Name: "第1集", URL: "o1"}, {Name: "第2集", URL: "o2"}}},
			},
		},
		play: &tvbox.PlayResult{
			URL:     "http://cdn/ep.m3u8",
			Headers: map[string]string{"Referer": "http://nas/"},
			Subs:    []tvbox.SubtitleTrack{{URL: "http://sub/en.srt", Lang: "en"}, {URL: "http://sub/zh.ass", Name: "简体中文"}},
		},
		cues: []tvbox.SubtitleCue{{Start: 0, End: time.Hour, Text: "你好"}},
	}
}

type tvOpened struct {
	mu   sync.Mutex
	urls []string
	vod  []bool
	hdrs []map[string]string
	fps  []*fakeHGVideoPlayer
}

func (o *tvOpened) last() (string, bool, map[string]string, *fakeHGVideoPlayer) {
	o.mu.Lock()
	defer o.mu.Unlock()
	n := len(o.urls) - 1
	if n < 0 {
		return "", false, nil, nil
	}
	return o.urls[n], o.vod[n], o.hdrs[n], o.fps[n]
}

func newTVTestApp(t *testing.T, svc tvbox.Service) (*app, *ui.Tester, *tvOpened) {
	t.Helper()
	opened := &tvOpened{}
	a := &app{
		posted:       make(chan func(), 256),
		mode:         testInactiveMode,
		settingsFile: filepath.Join(t.TempDir(), "settings.json"),
		volume:       1,
		newTVService: func(tvbox.Config) tvbox.Service { return svc },
		openTVStream: func(_ context.Context, rawURL string, opts media.StreamOptions, _ bool, vod bool) (players, error) {
			if strings.Contains(rawURL, "bad") {
				return players{}, errors.New("connection refused")
			}
			fp := &fakeHGVideoPlayer{url: rawURL, opts: opts, dur: 40 * time.Minute, volume: 1, speed: 1}
			opened.mu.Lock()
			opened.urls = append(opened.urls, rawURL)
			opened.vod = append(opened.vod, vod)
			opened.hdrs = append(opened.hdrs, opts.Headers)
			opened.fps = append(opened.fps, fp)
			opened.mu.Unlock()
			return players{vp: fp}, nil
		},
	}
	a.openHubLog()
	tt := newTester(a)
	cleanupTestApp(t, a)
	t.Cleanup(func() { a.tvClose() })
	return a, tt, opened
}

func waitTV(t *testing.T, a *app, tt *ui.Tester, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
	drain:
		for {
			select {
			case fn := <-a.posted:
				fn()
			default:
				break drain
			}
		}
		if tt != nil {
			tt.Frame()
		}
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for MyTV: %s", what)
}

var _ tvbox.CineService = (*fakeTVService)(nil)

// tvClickScrolled scrolls a dialog near its top, as a user would, until label
// is on screen, then clicks it.
func tvClickScrolled(t *testing.T, a *app, tt *ui.Tester, label string) {
	t.Helper()
	for range 40 {
		err := tt.Click(label)
		if err == nil {
			return
		}
		if msg := err.Error(); !strings.Contains(msg, "outside the window") && !strings.Contains(msg, "no visible area") {
			t.Fatal(err)
		}
		tt.Scroll(620, 360, 0, 80)
		tt.Advance(100 * time.Millisecond)
		tvFrames(a, tt, 1)
	}
	t.Fatalf("could not scroll %q into view", label)
}

func TestTVModeWiring(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"tvbox", "TV", " mytv "} {
		if got := parseAppMode(s); got != modeTVBox {
			t.Fatalf("parseAppMode(%q) = %v", s, got)
		}
	}
	a := &app{mode: modeTVBox}
	if modeTVBox.String() != "tvbox" || a.windowTitle() != "TV" || a.brandLogo() != tvboxLogo {
		t.Fatalf("mode identity: %s %s", modeTVBox.String(), a.windowTitle())
	}
	if paletteFor(true, modeTVBox).accent != tvboxAccent || hubSourceColor(hub.TVBox) != tvboxAccent {
		t.Fatal("MyTV accent not applied")
	}
	if hub.TVBox.Label() != "影视" || !hubPortrait(hub.TVBox) {
		t.Fatal("hub source label/portrait")
	}
	found := false
	for _, s := range hub.Sources() {
		found = found || s == hub.TVBox
	}
	if !found {
		t.Fatal("hub.Sources lacks TVBox")
	}
}

// Importing a subscription from the onboarding card loads the config, picks
// the first supported site, its home, and a category with filters.
func TestTVImportBrowseCategoryAndFilter(t *testing.T) {
	t.Parallel()
	svc := newFakeTVService()
	a, tt, _ := newTVTestApp(t, svc)
	a.switchMode(modeTVBox)
	tt.Frame()
	if a.tv.root != tvRootDiscover {
		t.Fatalf("root without subscriptions = %v, want 发现", a.tv.root)
	}
	if err := tt.Click("片库"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("先添加一个片源"); !ok {
		t.Fatal("片库 shows no onboarding card without subscriptions")
	}

	a.tvAddSubscription("家里 NAS", "http://nas/t4/tok")
	tv := a.tv
	waitTV(t, a, tt, "home loaded", func() bool { return tv.homeLoaded })
	if loaded, _, _, _ := svc.snapshot(); len(loaded) != 1 || loaded[0] != "http://nas/t4/tok|" {
		t.Fatalf("LoadConfig calls = %v", loaded)
	}
	if tv.activeSiteKey != "alist" || len(tv.sites()) != 2 {
		t.Fatalf("site = %q, supported = %d", tv.activeSiteKey, len(tv.sites()))
	}
	if _, ok := tt.Find("已跳过 1 个不支持的安卓站点（type 3），请使用 CMS / T4 或内置片源"); !ok {
		t.Fatal("diagnostics banner missing")
	}
	if st := tvbox.NewStore(a.tvDir()).LoadState(); st.ActiveSubID == "" || len(st.Subscriptions) != 1 {
		t.Fatalf("subscription not persisted: %+v", st)
	}

	a.tvSelectCategory("1")
	waitTV(t, a, tt, "category page", func() bool { return tv.vodList.loaded })
	if n := len(tv.vodList.items); n != 2 {
		t.Fatalf("category items = %d, want 2 after dedupe", n)
	}
	a.tvSelectFilter("area", "US")
	waitTV(t, a, tt, "filtered page", func() bool { return tv.vodList.loaded && !tv.vodList.loading })
	_, cats, _, _ := svc.snapshot()
	if !strings.Contains(strings.Join(cats, " "), "1|1|area=US") {
		t.Fatalf("no filtered first page among Category calls %v", cats)
	}
}

// Search streams hits per site and filters by site pill.
func TestTVAggregatedSearch(t *testing.T) {
	t.Parallel()
	svc := newFakeTVService()
	svc.hits = []tvbox.SearchHit{
		{SiteKey: "alist", SiteName: "Alist T4", Items: []tvbox.Vod{{ID: "a1", Title: "繁花"}, {ID: "a2", Title: "繁花 4K"}}},
		{SiteKey: "cms", SiteName: "量子CMS", Items: []tvbox.Vod{{ID: "c1", Title: "繁花"}}},
	}
	a, tt, _ := newTVTestApp(t, svc)
	a.switchMode(modeTVBox)
	a.tvAddSubscription("", "http://nas/t4/tok")
	waitTV(t, a, tt, "config", func() bool { return a.tv.loaded != nil })

	a.tvSearch("繁花")
	s := a.tv.top().search
	waitTV(t, a, tt, "search done", func() bool { return !s.running })
	if got := len(s.items()); got != 3 || s.items()[2].SiteName != "量子CMS" {
		t.Fatalf("search items = %+v", s.items())
	}
	s.site = "cms"
	if got := s.items(); len(got) != 1 || got[0].SiteKey != "cms" {
		t.Fatalf("filtered items = %+v", got)
	}
	if rec := a.hub.Searches(5); len(rec) == 0 || rec[0].Text != "繁花" || rec[0].Source != hub.TVBox {
		t.Fatalf("search not recorded in hub: %+v", rec)
	}
}

// A folder item (vod_tag folder), as an AList T4 site lists, opens as a
// folder in 片库 rather than as a video; its path goes back up, and a file
// inside plays.
func TestTVFolderBrowsing(t *testing.T) {
	t.Parallel()
	svc := newFakeTVService()
	svc.home.Items = []tvbox.Vod{{ID: "/每日更新", Title: "每日更新", Folder: true}}
	svc.pages["/每日更新"] = []tvbox.Vod{{ID: "/每日更新/剧A", Title: "剧A", Folder: true}}
	svc.pages["/每日更新/剧A"] = []tvbox.Vod{{ID: "v1", Title: "第01集"}}
	a, tt, _ := newTVTestApp(t, svc)
	a.switchMode(modeTVBox)
	a.tvAddSubscription("", "http://nas/t4/tok")
	tv := a.tv
	waitTV(t, a, tt, "home", func() bool { _, ok := tt.Find("每日更新"); return ok })
	open := func(label, want string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		waitTV(t, a, tt, want, func() bool { _, ok := tt.Find(want); return ok && !tv.vodList.loading })
		if tv.player != nil {
			t.Fatalf("%s opened the player", label)
		}
	}
	open("每日更新", "剧A")
	open("剧A", "第01集")
	if err := tt.Click("‹ 上一级"); err != nil {
		t.Fatal(err)
	}
	waitTV(t, a, tt, "back up", func() bool { _, ok := tt.Find("剧A"); return ok && len(tv.folders) == 1 })
	open("剧A", "第01集")
	if err := tt.Click("第01集"); err != nil {
		t.Fatal(err)
	}
	waitTV(t, a, tt, "file plays", func() bool { return tv.player != nil })
	if got := strings.Join(svc.catCalls, " "); !strings.Contains(got, "/每日更新|1|") || !strings.Contains(got, "/每日更新/剧A|1|") {
		t.Fatalf("category calls = %s", got)
	}
}

// Holding a poster down, or right-clicking it, searches its title across
// sources instead of opening it, as TVBox does on Android.
func TestTVPosterLongPressSearchesTitle(t *testing.T) {
	t.Parallel()
	for _, right := range []bool{false, true} {
		svc := newFakeTVService()
		a, tt, _ := newTVTestApp(t, svc)
		a.switchMode(modeTVBox)
		a.tvAddSubscription("", "http://nas/t4/tok")
		tv := a.tv
		waitTV(t, a, tt, "home", func() bool { _, ok := tt.Find("首页推荐"); return ok })
		if right {
			if err := tt.RightClick("首页推荐"); err != nil {
				t.Fatal(err)
			}
		} else {
			r, _ := tt.Find("首页推荐")
			x, y := r.X+r.W/2, r.Y+r.H/2
			tt.Press(x, y)
			tvFrames(a, tt, 1)
			tt.Advance(tvLongPressDelay)
			tvFrames(a, tt, 1)
			tt.Release(x, y)
		}
		tvFrames(a, tt, 2)
		if top := tv.top(); top == nil || top.kind != tvPageSearch || top.search.query != "首页推荐" || tv.player != nil {
			t.Fatalf("right=%v: top=%+v player=%v", right, top, tv.player != nil)
		}
	}
}

// Right-clicking a poster in the search results searches again from inside
// the results list, which must not tear down the list mid-frame.
func TestTVRightClickInSearchResultsSearchesAgain(t *testing.T) {
	t.Parallel()
	svc := newFakeTVService()
	svc.hits = []tvbox.SearchHit{{SiteKey: "cms", SiteName: "量子CMS", Items: []tvbox.Vod{{ID: "c1", Title: "复仇者联盟"}, {ID: "c2", Title: "复仇者联盟2"}}}}
	a, tt, _ := newTVTestApp(t, svc)
	a.switchMode(modeTVBox)
	a.tvAddSubscription("", "http://nas/t4/tok")
	waitTV(t, a, tt, "config", func() bool { return a.tv.loaded != nil })
	for _, merged := range []bool{true, false} {
		a.tvSearch("复仇者")
		s := a.tv.top().search
		s.mergedMode = merged
		waitTV(t, a, tt, "results", func() bool { _, ok := tt.Find("复仇者联盟2"); return ok && !s.running })
		if err := tt.RightClick("复仇者联盟2"); err != nil {
			t.Fatal(err)
		}
		tvFrames(a, tt, 2)
		if top := a.tv.top(); top.kind != tvPageSearch || top.search.query != "复仇者联盟2" {
			t.Fatalf("merged=%v: query=%q", merged, top.search.query)
		}
	}
}

func TestTVNetdiskCannotOpen(t *testing.T) {
	for _, tc := range []struct {
		original, transcode string
		postOpen            bool
	}{
		{"原画 / 直链", "夸克智能转码", false},
		{"夸克直链", "夸克智能转码", true},
		{"夸克R原畫#0102", "夸克智#0102", true},
	} {
		t.Run(tc.original, func(t *testing.T) {
			svc := newFakeTVService()
			svc.detail.Routes = []tvbox.PlayRoute{
				{Flag: tc.original, Episodes: []tvbox.Episode{{Name: "第1集", URL: "q1"}, {Name: "第2集", URL: "q2"}}},
				{Flag: tc.transcode, Episodes: []tvbox.Episode{{Name: "EP02.mkv", URL: "t2"}, {Name: "EP01.mkv", URL: "t1"}}},
			}
			a, tt, opened := newTVTestApp(t, svc)
			a.switchMode(modeTVBox)
			a.tvAddSubscription("", "http://nas/t4/tok")
			waitTV(t, a, tt, "config", func() bool { return a.tv.loaded != nil })
			failure := errors.New("FailedToBecomeReadyForPlayback: Cannot Open (OSStatus -12847)")
			if !tc.postOpen {
				open := a.openTVStream
				a.openTVStream = func(ctx context.Context, url string, opts media.StreamOptions, muted, vod bool) (players, error) {
					_, _, plays, _ := svc.snapshot()
					if len(plays) == 1 {
						return players{}, failure
					}
					return open(ctx, url, opts, muted, vod)
				}
			}
			a.tvOpenVodAt("alist", svc.detail.Vod, 1, tc.original, 4*time.Minute)
			if tc.postOpen {
				waitTV(t, a, tt, "original", func() bool { return a.tv.player.pl.vp != nil })
				_, _, _, fp := opened.last()
				fp.setErr(failure)
			}
			waitTV(t, a, tt, "transcode", func() bool { return a.tv.player.pl.vp != nil || a.tv.player.errMsg != "" })
			_, _, plays, _ := svc.snapshot()
			_, _, _, next := opened.last()
			if strings.Join(plays, ",") != tc.original+"|q2,"+tc.transcode+"|t2" || next == nil || next.Position() != 4*time.Minute {
				t.Fatalf("expected same episode at 4m on transcode, got %v", plays)
			}
		})
	}
}

func TestTVNetdiskTranscodeAfterPlayerError(t *testing.T) {
	svc := newFakeTVService()
	svc.detail.Routes = append(svc.detail.Routes,
		tvbox.PlayRoute{Flag: "夸克转码", Episodes: []tvbox.Episode{{Name: "第1集", URL: "wrong"}}},
		tvbox.PlayRoute{Flag: "夸父智能转码", Episodes: []tvbox.Episode{{Name: "第2集", URL: "t2"}}},
	)
	a, tt, opened := newTVTestApp(t, svc)
	a.switchMode(modeTVBox)
	a.tvAddSubscription("", "http://nas/t4/tok")
	waitTV(t, a, tt, "config", func() bool { return a.tv.loaded != nil })
	a.tvOpenVodAt("alist", svc.detail.Vod, 1, "夸克原画", 0)
	waitTV(t, a, tt, "original", func() bool { return a.tv.player.pl.vp != nil })
	_, _, _, fp := opened.last()
	fp.Seek(6 * time.Minute)
	fp.setErr(errors.New("stream failed"))
	waitTV(t, a, tt, "transcoded", func() bool { return a.tv.player.pl.vp != nil && a.tv.player.pl.vp != fp })
	_, _, plays, _ := svc.snapshot()
	_, _, _, next := opened.last()
	if strings.Join(plays, ",") != "夸克原画|q2,夸父智能转码|t2" || next.Position() != 6*time.Minute {
		t.Fatalf("unexpected routes %v or position %v", plays, next.Position())
	}
}

func TestTVNetdiskTranscodeFallback(t *testing.T) {
	svc := newFakeTVService()
	svc.detail.Routes = append(svc.detail.Routes,
		tvbox.PlayRoute{Flag: "115智能转码", Episodes: []tvbox.Episode{{Name: "第2集", URL: "other"}}},
		tvbox.PlayRoute{Flag: "夸克智能转码", Episodes: []tvbox.Episode{{Name: "第2集.mp4", URL: "t2"}, {Name: "第1集", URL: "t1"}}},
	)
	a, tt, opened := newTVTestApp(t, svc)
	a.switchMode(modeTVBox)
	a.tvAddSubscription("", "http://nas/t4/tok")
	waitTV(t, a, tt, "config", func() bool { return a.tv.loaded != nil })
	open := a.openTVStream
	attempts := 0
	a.openTVStream = func(ctx context.Context, url string, opts media.StreamOptions, muted, vod bool) (players, error) {
		attempts++
		if attempts != 2 {
			return players{}, errors.New("Cannot Open (-12847)")
		}
		return open(ctx, url, opts, muted, vod)
	}
	a.tvOpenVodAt("alist", svc.detail.Vod, 1, "夸克原画", 8*time.Minute)
	waitTV(t, a, tt, "fallback", func() bool { return a.tv.player.pl.vp != nil || a.tv.player.errMsg != "" })
	_, _, plays, _ := svc.snapshot()
	if got := strings.Join(plays, ","); got != "夸克原画|q2,夸克智能转码|t2" {
		t.Fatalf("wrong fallback: %s", got)
	}
	if _, _, _, fp := opened.last(); fp == nil || fp.Position() != 8*time.Minute {
		t.Fatal("lost resume position")
	}
	a.tvPlayEpisode(0, 0, 0)
	waitTV(t, a, tt, "both routes failed", func() bool { return a.tv.player.errMsg != "" })
	_, _, plays, _ = svc.snapshot()
	if got := strings.Join(plays[2:], ","); got != "夸克原画|q1,夸克智能转码|t1" {
		t.Fatalf("expected one new attempt per route after switching episodes, got %s", got)
	}
}

// Opening a VOD resolves the first route's episode with its headers, loads
// the Chinese subtitle, saves progress, and moves to the next episode at the end.
func TestTVPlayEpisodeSubtitleCheckpointAutoNext(t *testing.T) {
	t.Parallel()
	svc := newFakeTVService()
	a, tt, opened := newTVTestApp(t, svc)
	a.switchMode(modeTVBox)
	a.tvAddSubscription("", "http://nas/t4/tok")
	waitTV(t, a, tt, "config", func() bool { return a.tv.loaded != nil })

	a.tvOpenVod(tvbox.Vod{SiteKey: "alist", ID: "v1", Title: "漫长的季节", CoverURL: "http://img/v1.jpg"})
	waitTV(t, a, tt, "playing", func() bool { return a.tv.player != nil && a.tv.player.pl.vp != nil && len(a.tv.player.cues) > 0 })
	tp := a.tv.player
	url, vod, hdrs, fp := opened.last()
	if url != "http://cdn/ep.m3u8" || !vod || hdrs["Referer"] != "http://nas/" {
		t.Fatalf("opened %q vod=%v headers=%v", url, vod, hdrs)
	}
	if _, _, plays, subs := svc.snapshot(); plays[0] != "夸克原画|q1" || subs[0] != "http://sub/zh.ass" {
		t.Fatalf("play=%v subs=%v", plays, subs)
	}
	if !a.tvPlaying() || tvbox.ActiveSubtitle(tp.cues, time.Minute) != "你好" {
		t.Fatal("player page or subtitle not active")
	}

	fp.setPos(10 * time.Minute)
	a.tvCheckpoint(true)
	h, ok := a.tv.store.LookupHistory("alist", "v1")
	if !ok || h.Position != 10*time.Minute || h.RouteFlag != "夸克原画" || h.EpisodeIdx != 0 {
		t.Fatalf("history = %+v ok=%v", h, ok)
	}
	if rec := a.hub.Recent(1); len(rec) != 1 || rec[0].ID != tvHubEncodeID("alist", "v1") || rec[0].Source != hub.TVBox {
		t.Fatalf("hub record = %+v", rec)
	}

	fp.setPos(40 * time.Minute)
	waitTV(t, a, tt, "auto next", func() bool { return a.tv.player.epIdx == 1 && a.tv.player.pl.vp != nil })
	if _, _, plays, _ := svc.snapshot(); plays[len(plays)-1] != "夸克原画|q2" {
		t.Fatalf("auto-next play = %v", plays)
	}
}

// A hub history entry opens MyTV at its saved route, episode and position,
// waiting for the subscription to load first.
func TestTVHubProviderAndOpenItem(t *testing.T) {
	t.Parallel()
	svc := newFakeTVService()
	a, tt, opened := newTVTestApp(t, svc)
	a.switchMode(modeTVBox)
	a.tvAddSubscription("", "http://nas/t4/tok")
	waitTV(t, a, tt, "config", func() bool { return a.tv.loaded != nil })
	_ = a.tv.store.SaveHistory(tvbox.HistoryEntry{SiteKey: "alist", SiteName: "Alist T4", VodID: "v1", Title: "漫长的季节",
		RouteFlag: "115直连", EpisodeIdx: 1, EpisodeName: "第2集", Position: 5 * time.Minute, Duration: 40 * time.Minute, UpdatedAt: time.Now()})

	var p hub.Provider
	for _, pr := range a.hubProviders() {
		if pr.Source() == hub.TVBox {
			p = pr
		}
	}
	if p == nil {
		t.Fatal("no TVBox hub provider")
	}
	recent, _ := p.Recent(context.Background())
	if len(recent) != 1 || recent[0].Episode != 2 || recent[0].Progress != 5*time.Minute {
		t.Fatalf("recent = %+v", recent)
	}
	svc.hits = []tvbox.SearchHit{{SiteKey: "cms", SiteName: "量子CMS", Items: []tvbox.Vod{{ID: "c::9", Title: "繁花"}}}}
	found, _ := p.Search(context.Background(), "繁花")
	if len(found) != 1 {
		t.Fatalf("search = %+v", found)
	}
	if sk, id, ok := tvHubDecodeID(found[0].ID); !ok || sk != "cms" || id != "c::9" {
		t.Fatalf("decode %q = %q %q %v", found[0].ID, sk, id, ok)
	}

	a.switchMode(modeRenren)
	a.tv.loaded = nil // as on a fresh launch, before the config is back
	a.hubOpenItem(recent[0])
	if a.mode != modeTVBox {
		t.Fatalf("mode = %v", a.mode)
	}
	waitTV(t, a, tt, "resumed", func() bool { return a.tv.player != nil && a.tv.player.pl.vp != nil })
	tp := a.tv.player
	url, _, _, fp := opened.last()
	if tp.routeIdx != 1 || tp.epIdx != 1 || url != "http://cdn/ep.m3u8" {
		t.Fatalf("route=%d ep=%d url=%s", tp.routeIdx, tp.epIdx, url)
	}
	if len(fp.seeks) == 0 || fp.seeks[0] != 5*time.Minute {
		t.Fatalf("seeks = %v", fp.seeks)
	}
}

// End-to-end verification using the real pure-Go tvbox.Client, real tvbox.Store
// on disk, real media.ExposeProxy, and a real local HTTP server mimicking
// alist-tvbox's /t4/{t4token} API + header-protected MP4 + SRT subtitle.
func TestTVRealEndToEndAlistT4Flow(t *testing.T) {
	t.Parallel()
	mp4Bytes, err := os.ReadFile(filepath.Join("..", "..", "testdata", "silent.mp4"))
	if err != nil {
		t.Fatalf("read silent.mp4: %v", err)
	}
	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/t4/secret123":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{
				"sites": [
					{"key":"csp_FishPanSou","name":"盘搜","type":4,"api":"%s/t4/secret123/v/FishPanSou","searchable":1,"quickSearch":1,"filterable":1},
					{"key":"pg_only","name":"PG老源","type":3,"api":"csp_PgOnly","jar":"./pg.jar"}
				],
				"lives": [{"name":"自建直播","url":"./live.m3u"}]
			}`, srvURL)
		case "/t4/secret123/v/FishPanSou":
			w.Header().Set("Content-Type", "application/json")
			q := r.URL.Query()
			switch {
			case q.Get("play") != "":
				fmt.Fprintf(w, `{
					"parse":0,
					"url":["原画","%s/p/vod/ep1.mp4","备用","%s/p/vod/ep1.mp4"],
					"header":{"Referer":"https://pan.quark.cn/"},
					"subs":[{"name":"中文字幕","lang":"zh","format":"text/srt","url":"%s/subs/ep1.srt"}]
				}`, srvURL, srvURL, srvURL)
			case q.Get("ids") != "":
				fmt.Fprintf(w, `{
					"list":[{
						"vod_id":"quark-101","vod_name":"星际穿越","vod_year":"2014","vod_area":"美国",
						"vod_remarks":"4K原画","vod_content":"<p>穿越虫洞</p>",
						"vod_play_from":"夸克网盘$$$115网盘",
						"vod_play_url":"第1集$ep1-id#第2集$ep2-id$$$原画$115-ep1"
					}]
				}`)
			case q.Get("wd") != "":
				fmt.Fprintf(w, `{"list":[{"vod_id":"quark-101","vod_name":"星际穿越","vod_remarks":"4K原画"}]}`)
			case q.Get("t") != "":
				// Verify base64url ext filter round-trip from UI -> tvbox.Client -> server.
				if ext := q.Get("ext"); ext != "" {
					raw, derr := base64.RawURLEncoding.DecodeString(ext)
					if derr != nil {
						http.Error(w, "bad ext", http.StatusBadRequest)
						return
					}
					var m map[string]string
					_ = json.Unmarshal(raw, &m)
					if m["year"] != "2014" {
						http.Error(w, "unexpected filter", http.StatusBadRequest)
						return
					}
				}
				fmt.Fprintf(w, `{"page":1,"pagecount":1,"total":1,"list":[{"vod_id":"quark-101","vod_name":"星际穿越","vod_remarks":"4K原画"}]}`)
			default:
				fmt.Fprintf(w, `{
					"class":[{"type_id":"movie","type_name":"电影"}],
					"filters":{"movie":[{"key":"year","name":"年份","value":[{"n":"全部","v":""},{"n":"2014","v":"2014"}]}]},
					"list":[{"vod_id":"quark-101","vod_name":"星际穿越","vod_remarks":"4K原画"}]
				}`)
			}
		case "/p/vod/ep1.mp4":
			if r.Header.Get("Referer") != "https://pan.quark.cn/" {
				http.Error(w, "missing referer", http.StatusForbidden)
				return
			}
			w.Header().Set("Content-Type", "video/mp4")
			w.Header().Set("Accept-Ranges", "bytes")
			http.ServeContent(w, r, "ep1.mp4", time.Now(), strings.NewReader(string(mp4Bytes)))
		case "/subs/ep1.srt":
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			io.WriteString(w, "1\n00:00:01,000 --> 00:00:05,500\n不要温和地走进那个良夜\n")
		case "/t4/live.m3u":
			io.WriteString(w, "#EXTM3U\n#EXTINF:-1 group-title=\"央视\",CCTV-1\n"+srvURL+"/p/vod/ep1.mp4\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	a, tt, opened := newTVTestApp(t, tvbox.New(tvbox.Config{}))
	dir := filepath.Dir(a.settingsFile)

	a.switchMode(modeTVBox)
	a.tvAddSubscription("本地 Alist T4", srvURL+"/t4/secret123")
	waitTV(t, a, tt, "real config loaded", func() bool { return a.tv.loaded != nil && a.tv.homeLoaded })

	if a.tv.loaded.Diag.SkippedType3 != 1 || len(a.tv.sites()) != 1 || a.tv.sites()[0].Key != "csp_FishPanSou" {
		t.Fatalf("unexpected loaded config: sites=%+v diag=%+v", a.tv.sites(), a.tv.loaded.Diag)
	}

	// Category + base64url filter round-trip.
	a.tvSelectCategory("movie")
	waitTV(t, a, tt, "category loaded", func() bool { return a.tv.vodList.loaded && len(a.tv.vodList.items) == 1 })
	a.tvSelectFilter("year", "2014")
	waitTV(t, a, tt, "filtered category loaded", func() bool { return a.tv.vodList.loaded && !a.tv.vodList.loading && len(a.tv.vodList.items) == 1 })

	// Open VOD -> Detail -> Play (multi-stream + header + real SRT subtitle).
	a.tvOpenVod(a.tv.vodList.items[0])
	waitTV(t, a, tt, "real playback + subtitle loaded", func() bool {
		tp := a.tv.player
		return tp != nil && tp.pl.vp != nil && len(tp.cues) == 1
	})
	tp := a.tv.player
	if len(tp.detail.Routes) != 2 || len(tp.res.Streams) != 2 {
		t.Fatalf("routes=%d streams=%d", len(tp.detail.Routes), len(tp.res.Streams))
	}
	if sub := tvbox.ActiveSubtitle(tp.cues, 2*time.Second); sub != "不要温和地走进那个良夜" {
		t.Fatalf("subtitle = %q", sub)
	}
	openedURL, openedVod, openedHeaders, _ := opened.last()
	if openedURL != srvURL+"/p/vod/ep1.mp4" || !openedVod || openedHeaders["Referer"] != "https://pan.quark.cn/" {
		t.Fatalf("opened url=%q vod=%v headers=%v", openedURL, openedVod, openedHeaders)
	}

	// Verify real Store persistence survives closing & reloading from disk.
	a.tvClose()
	reloadedStore := tvbox.NewStore(filepath.Join(dir, "tvbox"))
	st := reloadedStore.LoadState()
	if len(st.Subscriptions) != 1 || st.Subscriptions[0].URL != srvURL+"/t4/secret123" {
		t.Fatalf("persisted state = %+v", st)
	}
}

// With no source, MyTV opens on 发现: shelves and moods load Douban picks,
// and a poster asks for a source, then searches for it once one is added.
func TestTVDiscoverAndMoodSearch(t *testing.T) {
	t.Parallel()
	svc := newFakeTVService()
	svc.disc = map[string][]tvbox.DiscoverItem{
		"movie_hot": {{ID: "d1", Source: "douban", Title: "流浪地球2", Score: "8.3", Year: "2023"}},
		"tv_hot":    {{ID: "d2", Source: "douban", Title: "繁花", Score: "8.7", IsTV: true}},
		"mood:下饭":   {{ID: "d9", Source: "douban", Title: "请回答1988", Score: "9.7", IsTV: true}},
	}
	svc.hits = []tvbox.SearchHit{{SiteKey: "alist", SiteName: "Alist T4", Items: []tvbox.Vod{{ID: "a9", Title: "请回答1988"}}}}
	a, tt, _ := newTVTestApp(t, svc)
	a.switchMode(modeTVBox)
	tv := a.tv
	waitTV(t, a, tt, "发现 loaded", func() bool { return tv.discLoaded && len(tv.discItems) == 1 })
	for _, s := range []string{"还没有片源，现在只能浏览片单。添加片源后，点海报就能直接播放", "流浪地球2", "★ 8.3", "热门电影"} {
		if _, ok := tt.Find(s); !ok {
			t.Fatalf("发现 does not show %q", s)
		}
	}

	if err := tt.Click("热门剧集"); err != nil {
		t.Fatal(err)
	}
	waitTV(t, a, tt, "剧集 shelf", func() bool { return len(tv.discItems) == 1 && tv.discItems[0].Title == "繁花" })
	if err := tt.Click("下饭"); err != nil {
		t.Fatal(err)
	}
	waitTV(t, a, tt, "下饭 picks", func() bool { return len(tv.discItems) == 1 && tv.discItems[0].Title == "请回答1988" })
	if got := strings.Join(svc.calls(), " "); !strings.Contains(got, "discover:tv_hot:1") || !strings.Contains(got, "mood:下饭") {
		t.Fatalf("cine calls = %s", got)
	}

	if err := tt.Click("请回答1988"); err != nil {
		t.Fatal(err)
	}
	const hint = "先添加一个片源，就能直接搜索播放「请回答1988」"
	if !tv.subDialogOpen || (!tt.HasText(hint) && a.toast != hint) {
		t.Fatalf("no source: dialog=%v toast=%q", tv.subDialogOpen, a.toast)
	}
	a.tvAddSubscription("", "http://nas/t4/tok")
	waitTV(t, a, tt, "pending search", func() bool {
		top := tv.top()
		return top != nil && top.kind == tvPageSearch && !top.search.running && len(top.search.merged()) == 1
	})
	if q := tv.top().search.query; q != "请回答1988" {
		t.Fatalf("searched %q", q)
	}
}

// 同片归并 folds one title from two sites into a card with 2 个片源; the player
// lists both, and switching keeps the episode.
func TestTVMergedSearchAndSwitchAltSource(t *testing.T) {
	t.Parallel()
	svc := newFakeTVService()
	svc.hits = []tvbox.SearchHit{
		{SiteKey: "alist", SiteName: "Alist T4", Items: []tvbox.Vod{{ID: "a1", Title: "漫长的季节"}}},
		{SiteKey: "cms", SiteName: "量子CMS", Items: []tvbox.Vod{{ID: "c1", Title: "漫长的季节"}, {ID: "c2", Title: "繁花"}}},
	}
	a, tt, _ := newTVTestApp(t, svc)
	a.switchMode(modeTVBox)
	a.tvAddSubscription("", "http://nas/t4/tok")
	waitTV(t, a, tt, "config", func() bool { return a.tv.loaded != nil })

	a.tvSearch("漫长的季节")
	s := a.tv.top().search
	waitTV(t, a, tt, "search done", func() bool { return !s.running })
	if ms := s.merged(); len(ms) != 2 || len(ms[0].Hits) != 2 {
		t.Fatalf("merged = %+v", ms)
	}
	if _, ok := tt.Find("2 个片源"); !ok {
		t.Fatal("merged card has no 2 个片源 badge")
	}
	if _, ok := tt.Find("按站查看"); ok {
		t.Fatal("按站查看 toggle should be removed")
	}
	if _, ok := tt.Find("同片归并"); ok {
		t.Fatal("同片归并 toggle should be removed")
	}

	if err := tt.Click("漫长的季节"); err != nil {
		t.Fatal(err)
	}
	waitTV(t, a, tt, "playing", func() bool { return a.tv.player != nil && a.tv.player.pl.vp != nil })
	tp := a.tv.player
	if len(tp.altSources) != 2 || tp.altIdx != 0 || tp.site.Key != "alist" {
		t.Fatalf("alts=%d idx=%d site=%s", len(tp.altSources), tp.altIdx, tp.site.Key)
	}
	a.tvPlayEpisode(tp.routeIdx, 1, 0)
	waitTV(t, a, tt, "episode 2", func() bool { return tp.epIdx == 1 && tp.pl.vp != nil })
	tt.Frame()
	if _, ok := tt.Find("片源 (2)"); !ok {
		t.Fatal("drawer has no 片源 row")
	}
	if err := tt.Click("量子CMS"); err != nil {
		t.Fatal(err)
	}
	waitTV(t, a, tt, "switched source", func() bool {
		nt := a.tv.player
		return nt != tp && nt != nil && nt.pl.vp != nil
	})
	nt := a.tv.player
	if nt.site.Key != "cms" || nt.epIdx != 1 || nt.altIdx != 1 || len(nt.altSources) != 2 {
		t.Fatalf("after switch site=%s ep=%d alt=%d/%d", nt.site.Key, nt.epIdx, nt.altIdx, len(nt.altSources))
	}
	svc.mu.Lock()
	details := append([]string(nil), svc.detailCalls...)
	svc.mu.Unlock()
	if details[len(details)-1] != "cms|c1" {
		t.Fatalf("detail calls = %v", details)
	}
	if _, _, plays, _ := svc.snapshot(); plays[len(plays)-1] != "夸克原画|q2" {
		t.Fatalf("plays = %v", plays)
	}
	if n := len(a.tv.stack); n != 2 {
		t.Fatalf("stack depth %d, want search + player", n)
	}
}

// 一键测速 fills latencies as sites answer; HLS 去广告 reaches the stream
// options of VOD and persists.
func TestTVSiteProbeAndFilterAds(t *testing.T) {
	t.Parallel()
	svc := newFakeTVService()
	svc.probeMs, svc.probeFail = map[string]int{"alist": 72}, tvbox.ProbeTimeout
	a, tt, opened := newTVTestApp(t, svc)
	a.switchMode(modeTVBox)
	a.tvAddSubscription("", "http://nas/t4/tok")
	waitTV(t, a, tt, "home", func() bool { return a.tv.homeLoaded })
	tv := a.tv
	tv.siteMenuOpen = true
	tt.Frame()
	if err := tt.Click("一键测速"); err != nil {
		t.Fatal(err)
	}
	waitTV(t, a, tt, "probed", func() bool { return !tv.probing && len(tv.probes) == 2 })
	if p := tv.probes["alist"]; !p.OK || p.LatencyMs != 72 || tv.probes["cms"].OK {
		t.Fatalf("probes = %+v", tv.probes)
	}
	for _, s := range []string{"72 ms", "超时"} {
		if _, ok := tt.Find(s); !ok {
			t.Fatalf("site menu does not show %q", s)
		}
	}
	// No site opens: the menu says why rather than 超时 (#1168).
	svc.probeMs, svc.probeFail, svc.probeErr = nil, tvbox.ProbeError, "引擎还不支持这个源"
	a.tvProbeSites()
	waitTV(t, a, tt, "probed again", func() bool { return !tv.probing && len(tv.probes) == 2 })
	for _, s := range []string{"失败", "2 个站点因为同一个原因打不开：", "引擎还不支持这个源"} {
		if _, ok := tt.Find(s); !ok {
			t.Fatalf("site menu does not show %q", s)
		}
	}
	tv.siteMenuOpen = false

	a.tvOpenVod(tvbox.Vod{SiteKey: "alist", ID: "v1"})
	waitTV(t, a, tt, "playing", func() bool { return tv.player != nil && tv.player.pl.vp != nil })
	if _, _, _, fp := opened.last(); !fp.opts.FilterAds {
		t.Fatal("VOD opened without the default ad filter")
	}
	a.tvToggleFilterAds()
	if tv.state.AdsFiltered() || tvbox.NewStore(a.tvDir()).LoadState().AdsFiltered() {
		t.Fatal("ad filter not turned off and saved")
	}
	first := tv.player
	a.tvPlayEpisode(first.routeIdx, 1, 0)
	waitTV(t, a, tt, "episode 2", func() bool { return first.epIdx == 1 && first.pl.vp != nil })
	if _, _, _, fp := opened.last(); fp.opts.FilterAds {
		t.Fatal("ad filter still on after turning it off")
	}
	a.tvToggleFilterAds()
}

// Picking another 仓库 of a multi-repo subscription, from the site menu or
// from 片源管理, loads that repo; it used to crash MyTV (#87).
func TestTVSwitchDepot(t *testing.T) {
	t.Parallel()
	svc := newFakeTVService()
	svc.cfg.Depots = []tvbox.Depot{{Name: "仓库甲", URL: "http://repo/a"}, {Name: "仓库乙", URL: "http://repo/b"}, {Name: "仓库丙", URL: "http://repo/c"}}
	svc.cfg.ActiveDepot = "http://repo/a"
	a, tt, _ := newTVTestApp(t, svc)
	a.switchMode(modeTVBox)
	a.tvAddSubscription("多仓库", "http://repo/index.json")
	tv := a.tv
	waitTV(t, a, tt, "home loaded", func() bool { return tv.homeLoaded })

	switchTo := func(name, url string) {
		t.Helper()
		waitTV(t, a, tt, name+" visible", func() bool { return tt.HasText(name) })
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
		waitTV(t, a, tt, name+" loaded", func() bool {
			return tv.loaded != nil && tv.loaded.ActiveDepot == url && tv.homeLoaded
		})
		if st := tvbox.NewStore(a.tvDir()).LoadState(); st.ActiveDepotURL != url {
			t.Fatalf("saved depot = %q, want %q", st.ActiveDepotURL, url)
		}
	}

	site, _ := tv.activeSite()
	if err := tt.Click("切换站点：" + site.Name); err != nil {
		t.Fatal(err)
	}
	switchTo("仓库乙", "http://repo/b")

	a.tvOpenSubDialog()
	switchTo("仓库甲", "http://repo/a")

	if loaded, _, _, _ := svc.snapshot(); strings.Join(loaded, " ") != "http://repo/index.json| http://repo/index.json|http://repo/b http://repo/index.json|http://repo/a" {
		t.Fatalf("LoadConfig calls = %v", loaded)
	}
}

// Pasting 名称|接口地址 lines in 订阅管理 saves them as a config file that loads
// like any subscription and survives a restart.
func TestTVInlineTextConfigImport(t *testing.T) {
	t.Parallel()
	svc := newFakeTVService()
	a, tt, _ := newTVTestApp(t, svc)
	a.switchMode(modeTVBox)
	a.tvOpenSubDialog()
	const pasted = "家里 T4|http://nas/t4/a\n量子|http://cms/api.php/provide/vod"
	a.tv.subURL = pasted
	tt.Frame()
	if err := tt.Click("添加"); err != nil {
		t.Fatal(err)
	}
	tv := a.tv
	waitTV(t, a, tt, "pasted config loaded", func() bool { return tv.loaded != nil && len(tv.sites()) == 2 })
	if tv.sites()[0].Key != "家里 T4" || tv.sites()[1].API != "http://cms/api.php/provide/vod" {
		t.Fatalf("sites = %+v", tv.sites())
	}
	st := tvbox.NewStore(a.tvDir()).LoadState()
	if len(st.Subscriptions) != 1 || st.Subscriptions[0].Name != "粘贴的配置 · 2 个站点" {
		t.Fatalf("subscriptions = %+v", st.Subscriptions)
	}
	file := st.Subscriptions[0].URL
	if filepath.Dir(file) != a.tvDir() || !strings.HasPrefix(filepath.Base(file), "inline-") {
		t.Fatalf("saved at %q", file)
	}
	if tv.subURL != "" || tv.subErr != "" {
		t.Fatalf("form not cleared: url=%q err=%q", tv.subURL, tv.subErr)
	}

	a.tvAddSubscriptionOrText("", pasted)
	waitTV(t, a, tt, "re-paste", func() bool { return !tv.subSubmitting })
	if n := len(tvbox.NewStore(a.tvDir()).LoadState().Subscriptions); n != 1 {
		t.Fatalf("pasting the same text again made %d subscriptions", n)
	}

	a.tvClose()
	a.switchMode(modeRenren)
	a.switchMode(modeTVBox)
	waitTV(t, a, tt, "reloaded after restart", func() bool { return a.tv.loaded != nil && len(a.tv.sites()) == 2 })
}

// End-to-end integration test against the real tvbox.Client and media.ExposeProxy:
// pasted M3U live groups survive reload and switch to 直播; fullwidth pipe site
// import works; OpenList remote library accepts bare host:port, browses, and
// plays with sibling subtitle; VOD HLS ad burst is stripped via FilterAds proxy.
func TestTVRealCineFlowEndToEnd(t *testing.T) {
	t.Parallel()
	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/fs/list":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			p, _ := body["path"].(string)
			w.Header().Set("Content-Type", "application/json")
			if p == "/剧集" {
				io.WriteString(w, `{"code":200,"message":"success","data":{"total":2,"content":[{"name":"第1集.mp4","size":2048,"is_dir":false,"sign":"s1"},{"name":"第1集.chs.srt","size":64,"is_dir":false,"sign":"sub1"}]}}`)
			} else {
				io.WriteString(w, `{"code":200,"message":"success","data":{"total":1,"content":[{"name":"剧集","is_dir":true}]}}`)
			}
		case "/api/fs/get":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"code":200,"message":"success","data":{"name":"第1集.mp4","is_dir":false,"raw_url":"%s/hls/ad-vod.m3u8"}}`, srvURL)
		case "/d/剧集/第1集.chs.srt":
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			io.WriteString(w, "1\n00:00:01,000 --> 00:00:04,000\n网盘同名字幕正常\n")
		case "/hls/ad-vod.m3u8":
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			io.WriteString(w, "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:20\n"+
				"#EXTINF:20.0,\nseg0.ts\n#EXTINF:20.0,\nseg1.ts\n"+
				"#EXT-X-DISCONTINUITY\n#EXTINF:5.0,\nad0.ts\n#EXTINF:5.0,\nad1.ts\n#EXT-X-DISCONTINUITY\n"+
				"#EXTINF:20.0,\nseg2.ts\n#EXTINF:20.0,\nseg3.ts\n#EXT-X-ENDLIST\n")
		case "/cms":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"class":[{"type_id":"1","type_name":"电影"}],"list":[{"vod_id":"1","vod_name":"测试影片"}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	a, tt, _ := newTVTestApp(t, tvbox.New(tvbox.Config{}))
	a.switchMode(modeTVBox)

	// 1) Fullwidth pipe single-line import is recognized as inline text and loads CMS home.
	a.tvAddSubscriptionOrText("", "全角测源｜"+srvURL+"/cms")
	waitTV(t, a, tt, "fullwidth site loaded", func() bool {
		return a.tv.loaded != nil && len(a.tv.sites()) == 1 && a.tv.sites()[0].Name == "全角测源"
	})

	// 2) Real media.ExposeProxy strips the short discontinuity ad burst when FilterAds=true.
	proxied, release, err := media.ExposeProxy(context.Background(), srvURL+"/hls/ad-vod.m3u8", media.StreamOptions{
		Client:    a.tv.svc.MediaClient(),
		FilterAds: true,
	}, true)
	if err != nil {
		t.Fatalf("ExposeProxy: %v", err)
	}
	defer release()
	resp, err := http.Get(proxied)
	if err != nil {
		t.Fatalf("GET proxied m3u8: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	text := string(body)
	var keptSegs []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "http://") {
			continue
		}
		if seg, err := url.Parse(line); err == nil {
			if dec, err := base64.RawURLEncoding.DecodeString(seg.Query().Get("u")); err == nil {
				keptSegs = append(keptSegs, filepath.Base(string(dec)))
			}
		}
	}
	if strings.Join(keptSegs, ",") != "seg0.ts,seg1.ts,seg2.ts,seg3.ts" || strings.Contains(text, "#EXT-X-DISCONTINUITY") {
		t.Fatalf("FilterAds proxy kept=%v, want seg0..seg3 without discontinuity:\n%s", keptSegs, text)
	}
}

// A subscription that does not work is never saved: the list and
// the subscription in use stay as they were, and the error says in Chinese
// what to fix.
func TestTVBadSourcesLeaveWorkingOneInPlace(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tv.json":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"sites":[{"key":"cms","name":"测试站","type":1,"api":"http://%s/cms"}]}`, r.Host)
		case "/page":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, "<html><body>欢迎</body></html>")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	refused := "http://" + ln.Addr().String() // nothing listens there once closed
	ln.Close()

	a, tt, _ := newTVTestApp(t, tvbox.New(tvbox.Config{}))
	a.switchMode(modeTVBox)
	a.tvAddSubscription("", srv.URL+"/tv.json")
	waitTV(t, a, tt, "working subscription", func() bool { return a.tv.loaded != nil })
	good := a.tv.activeSubID

	for _, c := range []struct{ in, want string }{
		{"你好这是什么", "这不是订阅地址"},
		{refused + "/tv.json", "服务器拒绝连接"},
		{srv.URL + "/page", "不是 TVBox 订阅"},
		{srv.URL + "/gone.json", "HTTP 404"},
	} {
		a.tvAddSubscription("", c.in)
		waitTV(t, a, tt, "rejected "+c.in, func() bool { return !a.tv.subSubmitting })
		if !strings.Contains(a.tv.subErr, c.want) {
			t.Errorf("adding %q: error %q, want it to say %q", c.in, a.tv.subErr, c.want)
		}
	}
	st := tvbox.NewStore(a.tvDir()).LoadState()
	if len(st.Subscriptions) != 1 || st.ActiveSubID != good || a.tv.activeSubID != good || a.tv.loaded == nil {
		t.Fatalf("after bad addresses: subscriptions=%+v active=%q (want %q) loaded=%v", st.Subscriptions, st.ActiveSubID, good, a.tv.loaded != nil)
	}
}

// 片源管理 opens over an empty 片库, whose onboarding card has its own 添加订阅
// form: the two forms show at once and must not share their fields.
func TestTVSubDialogOverOnboarding(t *testing.T) {
	t.Parallel()
	a, tt, _ := newTVTestApp(t, newFakeTVService())
	a.switchMode(modeTVBox)
	a.tvSelectRoot(tvRootVod)
	tt.Frame()
	a.tvOpenSubDialog()
	tt.Frame()
	if !tt.HasText("先添加一个片源") || !tt.HasText("片源管理") {
		t.Fatal("onboarding card or 片源管理 not shown")
	}
}

// TestTVOneClickCineFlowSources: adding the built-in pack opens one of its
// own sources, not the Dongpian site injected into every config.
func TestTVOneClickCineFlowSources(t *testing.T) {
	t.Parallel()
	svc := &dongpianTVService{fakeTVService: newFakeTVService()}
	a, tt, _ := newTVTestApp(t, svc)
	a.switchMode(modeTVBox)
	tt.Frame()
	if err := tt.Click("片库"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("一键接入内置片源"); err != nil {
		t.Fatalf("click builtin CineFlow button: %v", err)
	}
	waitTV(t, a, tt, "cineflow builtin loaded", func() bool {
		return a.tv.loaded != nil && len(a.tv.sites()) == len(tvbox.BuiltinCineFlowSites())+1 && a.tv.homeLoaded
	})
	st := tvbox.NewStore(a.tvDir()).LoadState()
	if len(st.Subscriptions) != 1 || st.Subscriptions[0].URL != tvbox.BuiltinCineFlowURL || !a.tv.hasBuiltinCineFlow() {
		t.Fatalf("builtin subscription = %+v", st.Subscriptions)
	}
	if got, want := a.tv.activeSiteKey, tvbox.BuiltinCineFlowSites()[0].Key; got != want {
		t.Fatalf("default CineFlow site = %q, want %q", got, want)
	}
}

// dongpianTVService injects BuiltinDongpianSite as the real client does.
type dongpianTVService struct{ *fakeTVService }

func (s *dongpianTVService) LoadConfig(ctx context.Context, subURL, depot string) (*tvbox.LoadedConfig, error) {
	cfg, err := s.fakeTVService.LoadConfig(ctx, subURL, depot)
	if err == nil {
		tvbox.EnsureBuiltinDongpianSite(cfg)
	}
	return cfg, err
}

// tvFrames runs n frames, applying what background work posted.
func tvFrames(a *app, tt *ui.Tester, n int) {
	for range n {
	drain:
		for {
			select {
			case fn := <-a.posted:
				fn()
			default:
				break drain
			}
		}
		tt.Frame()
	}
}

func (f *fakeHGVideoPlayer) seekLog() []time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]time.Duration(nil), f.seeks...)
}

func (f *fakeHGVideoPlayer) setDur(d time.Duration) {
	f.mu.Lock()
	f.dur = d
	f.mu.Unlock()
}

// Searches land in the history newest first; on 发现 a tag searches again,
// its × forgets it, and 清空 forgets them all, on disk too.
func TestTVSearchHistoryCloud(t *testing.T) {
	t.Parallel()
	svc := newFakeTVService()
	svc.disc = map[string][]tvbox.DiscoverItem{"movie_hot": {{ID: "d1", Source: "douban", Title: "流浪地球2"}}}
	a, tt, _ := newTVTestApp(t, svc)
	a.switchMode(modeTVBox)
	a.tvAddSubscription("", "http://nas/t4/tok")
	waitTV(t, a, tt, "config", func() bool { return a.tv.loaded != nil })
	tv := a.tv

	for _, q := range []string{"繁花", "漫长的季节", " 繁花 "} {
		a.tvSearch(q)
	}
	want := []string{"繁花", "漫长的季节"}
	if got := tv.state.SearchHistory; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("history = %v, want %v", got, want)
	}
	if got := tvbox.NewStore(a.tvDir()).LoadState().SearchHistory; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("saved history = %v", got)
	}

	a.tvSelectRoot(tvRootDiscover)
	waitTV(t, a, tt, "发现 with history", func() bool { _, ok := tt.Find("漫长的季节"); return tv.discLoaded && ok })
	if err := tt.Click("漫长的季节"); err != nil {
		t.Fatal(err)
	}
	if top := tv.top(); top == nil || top.kind != tvPageSearch || top.search.query != "漫长的季节" || tv.state.SearchHistory[0] != "漫长的季节" {
		t.Fatalf("tag did not search again: top=%+v history=%v", top, tv.state.SearchHistory)
	}

	a.tvPop()
	tvFrames(a, tt, 2)
	if err := tt.Click("删除搜索记录 繁花"); err != nil {
		t.Fatal(err)
	}
	if got := tv.state.SearchHistory; len(got) != 1 || got[0] != "漫长的季节" {
		t.Fatalf("after ×: %v", got)
	}
	tvFrames(a, tt, 1)
	if err := tt.Click("清空搜索历史"); err != nil {
		t.Fatal(err)
	}
	tvFrames(a, tt, 1)
	if len(tv.state.SearchHistory) != 0 || len(tvbox.NewStore(a.tvDir()).LoadState().SearchHistory) != 0 || tt.HasText("搜索历史") {
		t.Fatalf("清空 left %v", tv.state.SearchHistory)
	}
}

// A rule set from the 片头片尾 menu is saved per title: reaching the outro
// moves to the next episode, which starts past the intro once; dragging back
// into the intro stays there; the last episode plays its outro.
func TestTVSkipIntroOutro(t *testing.T) {
	t.Parallel()
	svc := newFakeTVService()
	a, tt, opened := newTVTestApp(t, svc)
	a.switchMode(modeTVBox)
	a.tvAddSubscription("", "http://nas/t4/tok")
	waitTV(t, a, tt, "config", func() bool { return a.tv.loaded != nil })

	a.tvOpenVod(tvbox.Vod{SiteKey: "alist", ID: "v1", Title: "漫长的季节"})
	waitTV(t, a, tt, "playing", func() bool { return a.tv.player != nil && a.tv.player.pl.vp != nil })
	_, _, _, fp := opened.last()
	for _, label := range []string{"片头片尾", "片头 90s", "片尾 120s"} {
		if err := tt.Click(label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
		tvFrames(a, tt, 1)
	}
	if r := tvbox.NewStore(a.tvDir()).GetSkipRule("alist", "v1"); r != (tvbox.SkipRule{IntroSec: 90, OutroSec: 120}) {
		t.Fatalf("saved rule = %+v", r)
	}
	if s := fp.seekLog(); len(s) != 0 {
		t.Fatalf("episode already playing was seeked: %v", s)
	}

	fp.setPos(40*time.Minute - 100*time.Second)
	sawOutro := false
	waitTV(t, a, tt, "outro skipped", func() bool {
		sawOutro = sawOutro || tt.HasText("已跳过片尾，播放下一集")
		return a.tv.player.epIdx == 1 && a.tv.player.pl.vp != nil
	})
	if !sawOutro {
		t.Fatal("no 已跳过片尾 toast")
	}
	tp := a.tv.player
	_, _, _, fp2 := opened.last()
	tvFrames(a, tt, 1)
	if s := fp2.seekLog(); len(s) != 1 || s[0] != 90*time.Second || !tt.HasText("已跳过片头 1:30") {
		t.Fatalf("intro: seeks=%v texts=%v", s, tt.Texts())
	}

	a.tvSeek(tp, 10*time.Second)
	tvFrames(a, tt, 3)
	if s := fp2.seekLog(); len(s) != 2 || fp2.Position() != 10*time.Second {
		t.Fatalf("intro skipped twice: seeks=%v pos=%v", s, fp2.Position())
	}

	fp2.setPos(40*time.Minute - 100*time.Second)
	tvFrames(a, tt, 3)
	if tp.epIdx != 1 || tp.finished || a.tv.player != tp {
		t.Fatalf("last episode skipped its outro: ep=%d finished=%v", tp.epIdx, tp.finished)
	}
}

// When the player reports no duration at first, the start is settled once it
// does: a position saved at the very end starts over past the intro instead
// of ending at once, and a resume seek the player dropped is sent again.
func TestTVStartWaitsForDuration(t *testing.T) {
	t.Parallel()
	svc := newFakeTVService()
	a, tt, opened := newTVTestApp(t, svc)
	open := a.openTVStream
	a.openTVStream = func(ctx context.Context, rawURL string, opts media.StreamOptions, native, vod bool) (players, error) {
		pl, err := open(ctx, rawURL, opts, native, vod)
		if fp, ok := pl.vp.(*fakeHGVideoPlayer); ok {
			fp.setDur(0)
		}
		return pl, err
	}
	a.switchMode(modeTVBox)
	a.tvAddSubscription("", "http://nas/t4/tok")
	waitTV(t, a, tt, "config", func() bool { return a.tv.loaded != nil })
	if _, err := a.ensureTV().store.SetSkipRule("alist", "v1", tvbox.SkipRule{IntroSec: 90}); err != nil {
		t.Fatal(err)
	}

	end := 40*time.Minute - 500*time.Millisecond
	a.tvOpenVodAt("alist", tvbox.Vod{ID: "v1", Title: "漫长的季节"}, 1, "", end)
	waitTV(t, a, tt, "opened", func() bool { return a.tv.player != nil && a.tv.player.pl.vp != nil })
	tp := a.tv.player
	_, _, _, fp := opened.last()
	tvFrames(a, tt, 2)
	if s := fp.seekLog(); len(s) != 1 || s[0] != end {
		t.Fatalf("early seeks = %v", s)
	}
	fp.setDur(40 * time.Minute)
	waitTV(t, a, tt, "start settled", func() bool { s := fp.seekLog(); return len(s) == 2 && s[1] == 90*time.Second })
	tvFrames(a, tt, 2)
	if tp.finished || tp.paused || !tt.HasText("已跳过片头 1:30") {
		t.Fatalf("finished=%v paused=%v texts=%v", tp.finished, tp.paused, tt.Texts())
	}

	a.tvPlayEpisode(0, 0, 20*time.Minute)
	waitTV(t, a, tt, "episode 1", func() bool { _, _, _, f := opened.last(); return f != fp && tp.pl.vp != nil })
	_, _, _, fp = opened.last()
	tvFrames(a, tt, 1)
	fp.setPos(0) // the player dropped the seek sent before it was ready
	fp.setDur(40 * time.Minute)
	waitTV(t, a, tt, "resume re-sent", func() bool { return fp.Position() == 20*time.Minute })
	if s := fp.seekLog(); len(s) != 2 || s[0] != 20*time.Minute || s[1] != 20*time.Minute {
		t.Fatalf("resume seeks = %v", s)
	}
}

// The wheel scrolls the 按站查看 search grid and the site's 推荐 grid: their
// list state lives on across frames, not in a copy made while drawing.
func TestTVGridsScrollWithWheel(t *testing.T) {
	t.Parallel()
	svc := newFakeTVService()
	var found, home []tvbox.Vod
	for i := range 60 {
		found = append(found, tvbox.Vod{ID: fmt.Sprintf("s%d", i), Title: fmt.Sprintf("搜索结果%02d", i)})
		home = append(home, tvbox.Vod{ID: fmt.Sprintf("h%d", i), Title: fmt.Sprintf("首页推荐%02d", i)})
	}
	svc.hits = []tvbox.SearchHit{{SiteKey: "alist", SiteName: "Alist T4", Items: found}}
	svc.home.Items = home
	a, tt, _ := newTVTestApp(t, svc)
	a.switchMode(modeTVBox)
	a.tvAddSubscription("", "http://nas/t4/tok")
	waitTV(t, a, tt, "config", func() bool { return a.tv.loaded != nil })
	tv := a.tv

	wheel := func(first string, visible func() int) {
		t.Helper()
		r, ok := tt.Find(first)
		if !ok {
			t.Fatalf("%q not shown", first)
		}
		tt.Scroll(r.X+r.W/2, r.Y+r.H/2, 0, 1500)
		tvFrames(a, tt, 3)
		if _, still := tt.Find(first); still || visible() == 0 {
			t.Fatalf("wheel did not scroll past %q: first visible row %d", first, visible())
		}
	}

	a.tvSearch("搜索结果")
	s := tv.top().search
	waitTV(t, a, tt, "search done", func() bool { return !s.running })
	tvFrames(a, tt, 2)
	wheel("搜索结果00", func() int { f, _ := s.list.Visible(); return f })

	a.tvSelectRoot(tvRootVod)
	waitTV(t, a, tt, "推荐 grid", func() bool { _, ok := tt.Find("首页推荐00"); return tv.homeLoaded && ok })
	wheel("首页推荐00", func() int { f, _ := tv.vodList.list.Visible(); return f })
}

func TestTVUnsupportedStreamShowsError(t *testing.T) {
	t.Parallel()
	svc := newFakeTVService()
	svc.play.Headers, svc.play.Subs = nil, nil
	a, tt, _ := newTVTestApp(t, svc)
	a.openTVStream = func(_ context.Context, _ string, _ media.StreamOptions, _, _ bool) (players, error) {
		return players{}, fmt.Errorf("%w: MKV audio is A_TRUEHD", media.ErrNeedsExternalPlayer)
	}
	a.switchMode(modeTVBox)
	a.tvAddSubscription("", "http://nas/t4/tok")
	waitTV(t, a, tt, "config", func() bool { return a.tv.loaded != nil })
	a.tvOpenVod(tvbox.Vod{SiteKey: "alist", ID: "v1", Title: "蓝光原盘"})
	waitTV(t, a, tt, "unsupported error", func() bool { return a.tv.player != nil && a.tv.player.errMsg != "" })
	if !strings.Contains(a.tv.player.errMsg, "A_TRUEHD") {
		t.Fatalf("errMsg = %q", a.tv.player.errMsg)
	}
	if strings.Contains(a.tv.player.errMsg, "外部播放") || tt.HasText("外部播放") || tt.HasText("用 IINA 打开") {
		t.Fatalf("unsupported stream still offers external playback: errMsg=%q texts=%q", a.tv.player.errMsg, tt.Texts())
	}
}

// A MyTV video Windows has no decoder for offers the free HEVC extension,
// as 红果 does, and plays again once it is in.
func TestTVOffersHEVCInstall(t *testing.T) {
	t.Parallel()
	svc := newFakeTVService()
	svc.play.Subs = nil
	a, tt, opened := newTVTestApp(t, svc)
	a.switchMode(modeTVBox)
	a.tvAddSubscription("", "http://nas/t4/tok")
	waitTV(t, a, tt, "config", func() bool { return a.tv.loaded != nil })
	a.tvOpenVod(tvbox.Vod{SiteKey: "alist", ID: "v1"})
	waitTV(t, a, tt, "playing", func() bool { return a.tv.player != nil && a.tv.player.pl.vp != nil })
	_, _, _, fp := opened.last()
	fp.setErr(errors.New("video: Media Foundation could not play the video (error 4, 0xc00d5212)"))
	tt.Frame()
	if !tt.HasText("HEVC 视频扩展") {
		t.Fatalf("no install offer: %q", tt.Texts())
	}
	installed := false
	a.installHEVCExt = func(context.Context, bool, func(int)) (bool, error) {
		installed = true
		return false, nil
	}
	if err := tt.Click("一键安装"); err != nil {
		t.Fatal(err)
	}
	waitTV(t, a, tt, "played again", func() bool {
		_, _, _, again := opened.last()
		return installed && again != fp && a.tv.player.pl.vp != nil
	})
}

// A subtitle shows in the menu as its language and source over the release
// it was made for, both inside its own item, however long the release: a
// wrapped label used to spill over the items under it.
func TestTVSubtitleMenuItemsKeepApart(t *testing.T) {
	t.Parallel()
	svc := newFakeTVService()
	zhRelease := "Marvel.Studios'.Avengers.Age.of.Ultron.2015.WEB-DSNP"
	enRelease := "Avengers.Age.of.Ultron.2015.UHD.BluRay.2160p.DTS-HD.MA.7.1.HEVC.REMUX-FraMeSToR"
	svc.play.Subs = []tvbox.SubtitleTrack{
		{URL: "http://s/1.srt", Name: "简体中文 · " + zhRelease + " · SubHD"},
		{URL: "http://s/2.srt", Name: "英文 · " + enRelease + " · SubHD"},
	}
	a, tt, _ := newTVTestApp(t, svc)
	a.switchMode(modeTVBox)
	a.tvAddSubscription("", "http://nas/t4/tok")
	waitTV(t, a, tt, "config", func() bool { return a.tv.loaded != nil })
	a.tvOpenVod(tvbox.Vod{SiteKey: "alist", ID: "v1"})
	waitTV(t, a, tt, "playing", func() bool { return a.tv.player != nil && a.tv.player.pl.vp != nil })
	if err := tt.Click("字幕：字幕"); err != nil { // the first track picked
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tvFrames(a, tt, 2)
	items := map[string]ui.Rect{}
	var order []ui.Rect
	for _, in := range tt.AccessAll() {
		if in.Role == ui.RoleMenuItemRadio {
			items[in.Name] = in.Bounds
			order = append(order, in.Bounds)
		}
	}
	for i := 1; i < len(order); i++ {
		if order[i].Y < order[i-1].Y+order[i-1].H {
			t.Fatalf("item %d %v over item %d %v", i, order[i], i-1, order[i-1])
		}
	}
	inside := func(r, in ui.Rect) bool {
		return r.X >= in.X && r.Y >= in.Y && r.X+r.W <= in.X+in.W+0.5 && r.Y+r.H <= in.Y+in.H+0.5
	}
	for _, s := range svc.play.Subs {
		item, ok := items[s.Name]
		if !ok {
			t.Fatalf("no item for %q", s.Name)
		}
		lang, _, _ := strings.Cut(s.Name, " · ")
		release := strings.TrimSuffix(strings.TrimPrefix(s.Name, lang+" · "), " · SubHD")
		for _, text := range []string{lang + " · SubHD", tvBreakDots.Replace(release)} {
			r, ok := tt.Find(text)
			if !ok || !inside(r, item) {
				t.Fatalf("%q at %v (shown %v), outside its item %v", text, r, ok, item)
			}
		}
	}
}

// 字幕大小 in the subtitle menu makes the subtitles larger, and is kept.
func TestTVSubtitleSize(t *testing.T) {
	t.Parallel()
	svc := newFakeTVService()
	a, tt, _ := newTVTestApp(t, svc)
	a.switchMode(modeTVBox)
	a.tvAddSubscription("", "http://nas/t4/tok")
	waitTV(t, a, tt, "config", func() bool { return a.tv.loaded != nil })
	a.tvOpenVod(tvbox.Vod{SiteKey: "alist", ID: "v1"})
	waitTV(t, a, tt, "subtitles", func() bool { return a.tv.player != nil && len(a.tv.player.cues) > 0 })
	tt.SetSize(1380, 994)
	tvFrames(a, tt, 2)
	before, ok := tt.Find("你好")
	if !ok {
		t.Fatalf("no subtitle shown: %q", tt.Texts())
	}
	if err := tt.Click("字幕：字幕"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tvFrames(a, tt, 1)
	if err := tt.Click("字幕大小：特大"); err != nil {
		t.Fatal(err)
	}
	tvFrames(a, tt, 2)
	after, _ := tt.Find("你好")
	if after.H < before.H*1.4 {
		t.Fatalf("subtitle %v high, before %v", after.H, before.H)
	}
	if a.current().SubtitleSize != 1.5 {
		t.Fatalf("saved 字幕大小 %v", a.current().SubtitleSize)
	}
}

func TestTVExplainErrWindowsWinsock(t *testing.T) {
	t.Parallel()
	refused := fmt.Errorf("connectex: %w", syscall.Errno(10061))
	if got := tvErrorText(refused); !strings.Contains(got, "拒绝连接") {
		t.Fatalf("WSAECONNREFUSED = %q", got)
	}
	timedOut := fmt.Errorf("connectex: %w", syscall.Errno(10060))
	if got := tvErrorText(timedOut); !strings.Contains(got, "超时") {
		t.Fatalf("WSAETIMEDOUT = %q", got)
	}
	hostUnreach := fmt.Errorf("connectex: %w", syscall.Errno(10065))
	if got := tvErrorText(hostUnreach); !strings.Contains(got, "网络不可达") {
		t.Fatalf("WSAEHOSTUNREACH = %q", got)
	}
	netUnreach := fmt.Errorf("connectex: %w", syscall.Errno(10051))
	if got := tvErrorText(netUnreach); !strings.Contains(got, "网络不可达") {
		t.Fatalf("WSAENETUNREACH = %q", got)
	}
}

// TestTVErrorTextFirewallBlocked: a source whose firewall refuses the
// address says to change the proxy node, not that a link expired.
func TestTVErrorTextFirewallBlocked(t *testing.T) {
	t.Parallel()
	err := fmt.Errorf("tvbox: 4K 海外源（Vegas）：%w", tvbox.ErrFirewallBlocked)
	if got := tvErrorText(err); !strings.Contains(got, "防火墙") || !strings.Contains(got, "切换网络") {
		t.Fatalf("tvErrorText = %q", got)
	}
}

func TestTVSubscriptionCustomUserAgentAndLivePlayback(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var mu sync.Mutex
	wantUA := "DesktopCustomUA/1.0"
	var seenPlaylistUAs []string

	var base string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sub.json" {
			mu.Lock()
			seenPlaylistUAs = append(seenPlaylistUAs, r.Header.Get("User-Agent"))
			expect := wantUA
			mu.Unlock()
			if r.Header.Get("User-Agent") != expect {
				http.Error(w, "forbidden ua", http.StatusForbidden)
				return
			}
			fmt.Fprintf(w, `{"sites":[{"key":"cms","name":"测试站","type":1,"api":"%s/cms"}]}`, base)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	base = srv.URL

	svc := tvbox.New(tvbox.Config{ProfileDir: t.TempDir()})
	a, tt, _ := newTVTestApp(t, svc)
	a.switchMode(modeTVBox)

	a.tvAddSubscriptionWithUA("自定义UA订阅", base+"/sub.json", "DesktopCustomUA/1.0")
	waitTV(t, a, tt, "config loaded with custom UA", func() bool {
		return a.tv.loaded != nil && len(a.tv.loaded.Sites) == 1 && len(a.tv.state.Subscriptions) == 1
	})
	sub := a.tv.state.Subscriptions[0]
	if sub.UserAgent != "DesktopCustomUA/1.0" {
		t.Fatalf("persisted subscription UA = %q", sub.UserAgent)
	}

	// Update UA on existing subscription and confirm reload uses the new UA.
	mu.Lock()
	wantUA = "DesktopUpdatedUA/2.0"
	mu.Unlock()
	a.tvUpdateSubscriptionUA(sub.ID, "DesktopUpdatedUA/2.0")
	waitTV(t, a, tt, "config reloaded with updated UA", func() bool {
		return a.tv.loaded != nil && !a.tv.configLoading && a.tv.activeSub.UserAgent == "DesktopUpdatedUA/2.0"
	})

	mu.Lock()
	uas := append([]string(nil), seenPlaylistUAs...)
	mu.Unlock()
	if len(uas) < 2 || uas[0] != "DesktopCustomUA/1.0" || uas[len(uas)-1] != "DesktopUpdatedUA/2.0" {
		t.Fatalf("seenPlaylistUAs = %v", uas)
	}
}

func TestTVCollectionRoundTrip(t *testing.T) {
	t.Parallel()
	svc := newFakeTVService()
	svc.cfg.Sites = append([]tvbox.Site{{Key: "ffzy", Name: "非凡资源", Type: tvbox.SiteCMSJSON, API: "http://ff/api"}}, tvTestSites...)
	svc.detail.Routes = svc.detail.Routes[:1]
	a, tt, _ := newTVTestApp(t, svc)
	a.switchMode(modeTVBox)
	a.tvAddSubscription("", "http://nas/t4/tok")
	waitTV(t, a, tt, "config", func() bool { return a.tv.loaded != nil })
	a.tvOpenMergedVod(tvbox.MergedVod{Hits: []tvbox.Vod{
		{SiteKey: "ffzy", ID: "f1", Title: "漫长的季节"},
		{SiteKey: "cms", ID: "c1", Title: "漫长的季节"},
		{SiteKey: "alist", ID: "a1", Title: "漫长的季节"},
	}})
	waitTV(t, a, tt, "merged playback", func() bool { return a.tv.player != nil && a.tv.player.pl.vp != nil })
	tp := a.tv.player
	if len(tp.detail.Routes) != 2 || len(tp.altSources) != 2 {
		t.Fatalf("routes=%d sources=%d", len(tp.detail.Routes), len(tp.altSources))
	}
	a.tvPlayEpisode(1, 1, 0)
	waitTV(t, a, tt, "episode 2", func() bool { return tp.epIdx == 1 && tp.pl.vp != nil })
	for _, idx := range []int{1, 0} {
		a.tvSwitchAltSource(tp, idx)
		waitTV(t, a, tt, "switched", func() bool { return a.tv.player != tp && a.tv.player.pl.vp != nil })
		tp = a.tv.player
		if tp.epIdx != 1 || len(tp.detail.Routes) != 2-idx {
			t.Fatalf("alt=%d episode=%d routes=%d", idx, tp.epIdx, len(tp.detail.Routes))
		}
	}
}

func TestTVLongRouteMenuScroll(t *testing.T) {
	t.Parallel()
	svc := newFakeTVService()
	var eps []tvbox.Episode
	for i := 1; i <= 131; i++ {
		eps = append(eps, tvbox.Episode{Name: fmt.Sprintf("第%d集", i), URL: fmt.Sprintf("ep%d", i)})
	}
	svc.detail.Routes = nil
	for i := 1; i <= 32; i++ {
		svc.detail.Routes = append(svc.detail.Routes, tvbox.PlayRoute{Flag: fmt.Sprintf("测试线路%02d", i), Episodes: eps})
	}
	a, tt, _ := newTVTestApp(t, svc)
	a.switchMode(modeTVBox)
	a.tvAddSubscription("", "http://nas/t4/tok")
	waitTV(t, a, tt, "config", func() bool { return a.tv.loaded != nil })
	a.tvOpenVod(tvbox.Vod{SiteKey: "cms", ID: "v1", Title: "漫长的季节"})
	waitTV(t, a, tt, "playing", func() bool { return a.tv.player != nil && a.tv.player.pl.vp != nil })
	tp := a.tv.player
	tp.drawerOpen = true
	tt.Frame()
	tt.Frame()
	first, ok := tt.Find("测试线路01 · 131")
	if !ok {
		t.Fatal("first route missing")
	}
	clickInDrawer := func(label string) {
		t.Helper()
		for n := 0; n < 20; n++ {
			if r, found := tt.Find(label); found && r.W > 0 && r.H > 0 {
				if err := tt.Click(label); err == nil {
					return
				}
			}
			tt.Scroll(first.X+20, first.Y+10, 0, 100)
			tvFrames(a, tt, 2)
		}
		r, _ := tt.Find(label)
		t.Fatalf("cannot reach %s in scrollable drawer: %+v", label, r)
	}
	clickInDrawer("测试线路32 · 131")
	waitTV(t, a, tt, "last route", func() bool { return tp.routeIdx == 31 && tp.pl.vp != nil })
	tvFrames(a, tt, 3)
	clickInDrawer("121-131")
	if tp.epGroup != 4 {
		t.Fatal("episode picker not accessible")
	}
}

func TestTVCollectionSwitchByEpisodeNumber(t *testing.T) {
	t.Parallel()
	svc := newFakeTVService()
	origin := &tvbox.RouteOrigin{Site: tvTestSites[1], Flag: "cms"}
	svc.detail.Routes = []tvbox.PlayRoute{
		{Flag: "正序", Origin: origin, Episodes: []tvbox.Episode{{Name: "第1集", URL: "1"}, {Name: "第2集", URL: "2"}}},
		{Flag: "倒序", Origin: origin, Episodes: []tvbox.Episode{{Name: "S01E02", URL: "ep2"}, {Name: "S01E01", URL: "ep1"}}},
		{Flag: "缺集", Origin: origin, Episodes: []tvbox.Episode{{Name: "EP01", URL: "one"}, {Name: "EP03", URL: "three"}}},
	}
	a, tt, _ := newTVTestApp(t, svc)
	a.switchMode(modeTVBox)
	a.tvAddSubscription("", "http://nas/t4/tok")
	waitTV(t, a, tt, "config", func() bool { return a.tv.loaded != nil })
	a.tvOpenVodAt("cms", tvbox.Vod{SiteKey: "cms", ID: "v1"}, 1, "", 0)
	waitTV(t, a, tt, "playing", func() bool { return a.tv.player != nil && a.tv.player.pl.vp != nil })
	tp := a.tv.player
	tp.drawerOpen = true
	tt.Frame()
	if err := tt.Click("倒序 · 2"); err != nil {
		t.Fatal(err)
	}
	waitTV(t, a, tt, "switch", func() bool { return tp.routeIdx == 1 && tp.pl.vp != nil })
	if ep, ok := tp.episode(); !ok || ep.URL != "ep2" {
		t.Fatalf("wrong episode %+v", ep)
	}
	if err := tt.Click("缺集 · 2"); err != nil {
		t.Fatal(err)
	}
	if tp.routeIdx != 1 || tp.epIdx != 0 {
		t.Fatal("switched to missing episode")
	}
}

func TestTVCollectionOnlyListsCurrentEpisode(t *testing.T) {
	t.Parallel()
	svc := newFakeTVService()
	origin := &tvbox.RouteOrigin{Site: tvTestSites[1], Flag: "cms"}
	svc.detail.Routes = []tvbox.PlayRoute{
		{Unified: true, Flag: "主线路", Origin: origin, Episodes: []tvbox.Episode{{Name: "第10期下", URL: "main"}, {Name: "第10期加更"}}},
		{Unified: true, Flag: "加更线路", Origin: origin, Episodes: []tvbox.Episode{{Name: "第10期下"}, {Name: "第10期加更", URL: "extra"}}},
	}
	a, tt, _ := newTVTestApp(t, svc)
	a.switchMode(modeTVBox)
	a.tvAddSubscription("", "http://nas/t4/tok")
	waitTV(t, a, tt, "config", func() bool { return a.tv.loaded != nil })
	a.tvOpenVod(tvbox.Vod{SiteKey: "cms", ID: "v1"})
	waitTV(t, a, tt, "playing", func() bool { return a.tv.player != nil && a.tv.player.pl.vp != nil })
	tp := a.tv.player
	tp.drawerOpen = true
	tt.Frame()
	if _, ok := tt.Find("加更线路"); ok {
		t.Fatal("extra-only route shown on main episode")
	}
	a.tvPlayEpisode(0, 1, 0)
	waitTV(t, a, tt, "extra", func() bool { return tp.routeIdx == 1 && tp.epIdx == 1 && tp.pl.vp != nil })
	tt.Frame()
	if _, ok := tt.Find("加更线路"); !ok {
		t.Fatal("missing extra route")
	}
	if _, ok := tt.Find("主线路"); ok {
		t.Fatal("main-only route shown on extra")
	}
}

func TestTVIssuePickerAndAutoplay(t *testing.T) {
	svc := newFakeTVService()
	var eps []tvbox.Episode
	for n := 1; n <= 10; n++ {
		eps = append(eps, tvbox.Episode{Name: fmt.Sprintf("第%d期 上 正片", n), URL: fmt.Sprintf("%da", n)},
			tvbox.Episode{Name: fmt.Sprintf("第%d期 下 见手青纯享", n), URL: fmt.Sprintf("%dc", n)},
			tvbox.Episode{Name: fmt.Sprintf("第%d期 下 正片", n), URL: fmt.Sprintf("%db", n)})
	}
	svc.detail.Vod.Title = "现在就出发 第四季"
	svc.detail.Vod.Year = "2026"
	svc.play.Subs = nil
	svc.detail.Routes = []tvbox.PlayRoute{{Flag: "非凡资源", Episodes: eps}, {Flag: "暴风资源", Episodes: eps}}
	a, tt, opened := newTVTestApp(t, svc)
	a.switchMode(modeTVBox)
	a.tvAddSubscription("", "http://nas/t4/tok")
	waitTV(t, a, tt, "config", func() bool { return a.tv.loaded != nil })
	a.tvOpenVod(tvbox.Vod{SiteKey: "cms", ID: "v1", Title: svc.detail.Vod.Title})
	waitTV(t, a, tt, "playing", func() bool { return a.tv.player != nil && a.tv.player.pl.vp != nil })
	tp := a.tv.player
	tp.drawerOpen = true
	tt.Frame()
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	check := func(token string) {
		t.Helper()
		waitTV(t, a, tt, token, func() bool { ep, ok := tp.episode(); return ok && ep.URL == token && tp.pl.vp != nil })
	}
	finish := func() { t.Helper(); _, _, _, fp := opened.last(); fp.setPos(40 * time.Minute) }
	check("1a")
	finish()
	check("1b")
	finish()
	check("2a")
	click("第10期")
	check("10a")
	click("正片·下")
	check("10b")
	click("暴风资源")
	check("10b")
	if tp.routeIdx != 1 || !tp.manualRoute {
		t.Fatal("manual source not selected")
	}
	click("自动选源")
	check("10b")
	if tp.routeIdx != 0 || tp.manualRoute {
		t.Fatal("automatic source not restored")
	}
	tt.Frame()
	first, ok1 := tt.Find("第1期")
	fifth, ok5 := tt.Find("第5期")
	tenth, ok10 := tt.Find("第10期")
	if !ok1 || !ok5 || !ok10 || first.Y != fifth.Y || tenth.Y <= fifth.Y {
		t.Fatal("issue grid did not fit two rows")
	}
	finish()
	waitTV(t, a, tt, "stop at last main", func() bool { return tp.finished && tp.paused })
	click("纯享")
	tt.Frame()
	click("下 · 见手青")
	check("10c")
	finish()
	waitTV(t, a, tt, "stop at cut", func() bool { return tp.finished && tp.paused })
}
