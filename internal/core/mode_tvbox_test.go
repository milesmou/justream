package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"douyin/internal/tvbox"
)

// fakeTVBox is a subscription with one CMS JSON site and one live
// playlist, all served from srv.
func fakeTVBox(t *testing.T, episodeCount int) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	base := srv.URL
	episodes := make([]string, episodeCount)
	for i := range episodes {
		episodes[i] = fmt.Sprintf("第%d集$%s/v/%d.m3u8", i+1, base, i+1)
	}
	vod := func(withPlay bool) map[string]any {
		v := map[string]any{"vod_id": "42", "vod_name": "三体", "vod_pic": base + "/pic.jpg", "vod_remarks": fmt.Sprintf("全%d集", episodeCount), "vod_year": "2026", "type_name": "科幻"}
		if withPlay {
			v["vod_play_from"] = "m3u8线路"
			v["vod_play_url"] = strings.Join(episodes, "#")
			v["vod_content"] = "地球往事"
		}
		return v
	}
	mux.HandleFunc("/config.json", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"sites":[{"key":"cms","name":"测试站","type":1,"api":%q,"searchable":1}],"lives":[{"name":"测试直播","url":%q}]}`,
			base+"/api.php/provide/vod/", base+"/live.m3u")
	})
	mux.HandleFunc("/api.php/provide/vod/", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		var body map[string]any
		switch {
		case q.Get("ac") == "":
			body = map[string]any{
				"class":   []any{map[string]any{"type_id": "1", "type_name": "电影"}},
				"filters": map[string]any{"1": []any{map[string]any{"key": "year", "name": "年份", "value": []any{map[string]any{"n": "2026", "v": "2026"}}}}},
				"list":    []any{vod(false)},
			}
		case q.Get("ids") != "":
			body = map[string]any{"list": []any{vod(true)}}
		default: // a category page or a search
			body = map[string]any{"list": []any{vod(false)}, "page": 1, "pagecount": 1}
		}
		_ = json.NewEncoder(w).Encode(body)
	})
	playlist := "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXTINF:4,\n" + base + "/seg.ts\n#EXT-X-ENDLIST\n"
	mux.HandleFunc("/v/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		io.WriteString(w, playlist)
	})
	mux.HandleFunc("/live.m3u", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "#EXTM3U\n#EXTINF:-1 group-title=\"央视\",CCTV-1\n%s/live/1.m3u8\n", base)
	})
	mux.HandleFunc("/live/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		io.WriteString(w, "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXT-X-MEDIA-SEQUENCE:1\n#EXTINF:4,\n"+base+"/seg.ts\n")
	})
	return srv
}

type apiClient struct {
	t    *testing.T
	base string
	tok  string
}

func (a apiClient) do(method, path string, in, out any) {
	a.t.Helper()
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, a.base+path, body)
	req.Header.Set("Authorization", "Bearer "+a.tok)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		a.t.Fatalf("%s %s: %d %s", method, path, resp.StatusCode, raw)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			a.t.Fatalf("%s %s: %v in %s", method, path, err, raw)
		}
	}
}

func TestTVBoxCineFlowUpgrade(t *testing.T) {
	for _, tc := range []struct {
		name, active, want string
		subs               []tvbox.Subscription
	}{
		{"empty legacy profile", "lost", "builtin", nil},
		{"lost selection", "lost", "builtin", []tvbox.Subscription{{ID: "custom", URL: "https://example.org"}, {ID: "builtin", URL: tvbox.BuiltinCineFlowURL}}},
		{"custom selection", "custom", "custom", []tvbox.Subscription{{ID: "custom", URL: "https://example.org"}, {ID: "builtin", URL: tvbox.BuiltinCineFlowURL}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			store := tvbox.NewStore(dir)
			if err := store.SaveState(tvbox.State{BuiltinInitialized: true, ActiveSubID: tc.active, Subscriptions: tc.subs}); err != nil {
				t.Fatal(err)
			}
			tvbox.NewStore(dir).EnsureTVBuiltinSubscription()
			st := tvbox.NewStore(dir).LoadState()
			sub, ok := activeSubscription(st)
			if !ok || sub.ID != st.ActiveSubID || len(st.Subscriptions) != max(1, len(tc.subs)) ||
				(tc.want == "builtin" && sub.URL != tvbox.BuiltinCineFlowURL) || (tc.want == "custom" && sub.ID != tc.want) {
				t.Fatalf("unexpected upgraded state: %+v", st)
			}
		})
	}
}

func TestTVBoxDropsRetiredFamilySourceOnOpen(t *testing.T) {
	swap(t, &enableTVBoxBuiltinDefaults, false)
	dir := t.TempDir()
	store := tvbox.NewStore(filepath.Join(dir, "tvbox"))
	if err := store.SaveState(tvbox.State{
		ActiveSubID: "family",
		Subscriptions: []tvbox.Subscription{
			{ID: "family", Name: "家庭影视源", URL: "http://127.0.0.1:5049/config.json"},
			{ID: "keep", Name: "我的订阅", URL: "https://example.com/config.json"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	a, err := newTVBoxMode(&env{profileDir: dir, cacheDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	st := a.(*tvboxMode).store.LoadState()
	if len(st.Subscriptions) != 1 || st.Subscriptions[0].ID != "keep" || st.ActiveSubID != "keep" {
		t.Fatalf("TVBox state after open = %+v", st)
	}
}

func TestTVBoxDefaultCineFlow(t *testing.T) {
	data, cache := t.TempDir(), t.TempDir()
	cfg := Config{ConfigDir: t.TempDir()}
	start := func() (*tvboxMode, func()) {
		t.Helper()
		c, err := Start(data, cache, cfg)
		if err != nil {
			t.Fatal(err)
		}
		a, err := c.mode(ModeTVBox)
		if err != nil {
			c.Stop()
			t.Fatal(err)
		}
		return a.(*tvboxMode), func() { c.Stop() }
	}
	func() {
		m, stop := start()
		defer stop()
		st := m.store.LoadState()
		sub, ok := activeSubscription(st)
		if !ok || sub.ID == "" || st.ActiveSubID != sub.ID || sub.URL != tvbox.BuiltinCineFlowURL {
			t.Fatalf("expected active CineFlow subscription, got %+v", st)
		}
		loaded, err := m.config(context.Background())
		if err != nil || loaded == nil || loaded.SourceURL != sub.URL || len(loaded.Sites) == 0 {
			t.Fatalf("loading CineFlow: %+v, %v", loaded, err)
		}
		site, ok := m.activeSite(loaded)
		if !ok || site.Key != tvbox.BuiltinCineFlowSites()[0].Key {
			t.Fatalf("default site = %+v (%v), want %s", site, ok, tvbox.BuiltinCineFlowSites()[0].Key)
		}
		if _, err := m.store.RemoveSubscription(sub.ID); err != nil {
			t.Fatal(err)
		}
	}()
	m, stop := start()
	defer stop()
	if st := m.store.LoadState(); len(st.Subscriptions) != 0 {
		t.Fatalf("removed subscription restored: %+v", st.Subscriptions)
	}
}

func TestTVBoxLazyDiscover(t *testing.T) {
	swap(t, &enableTVBoxBuiltinDefaults, false)
	c, err := Start(t.TempDir(), t.TempDir(), Config{ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Stop()
	api := apiClient{t: t, base: c.Info().APIBaseURL, tok: c.Info().Token}
	a, err := c.mode(ModeTVBox)
	if err != nil {
		t.Fatal(err)
	}
	calls := make(chan string, 32)
	a.(*tvboxMode).discover = func(_ context.Context, cat string, page int) ([]tvbox.DiscoverItem, bool, error) {
		calls <- fmt.Sprintf("%s:%d", cat, page)
		return []tvbox.DiscoverItem{{Source: "douban", Title: "三体"}}, page == 1, nil
	}
	const feed = "/api/v1/modes/tvbox/feed?channel=discover"
	index := func() []Shelf {
		var p FeedPage
		api.do("GET", feed+"&filter=lazy%3D1", nil, &p)
		return p.Shelves
	}
	n := len(tvbox.DiscoverCategories())
	if rows := index(); len(rows) != n || rows[0].Cursor != "disc:movie_hot:1" || rows[0].Items == nil {
		t.Fatalf("unexpected rows without subscription: %+v", rows)
	}
	srv := fakeTVBox(t, 2)
	api.do("POST", "/api/v1/tvbox/sources", TVSourceInput{Kind: "sub", URL: srv.URL + "/config.json"}, &TVSourceAdded{})
	rows := index()
	if len(rows) != n+1 || rows[0].Cursor != "home" || len(calls) != 0 {
		t.Fatalf("index fetched remote rows or lost home: %+v", rows)
	}
	var first, second, home FeedPage
	api.do("GET", feed+"&cursor="+rows[1].Cursor, nil, &first)
	if len(calls) != 1 || <-calls != "movie_hot:1" || len(first.Items) != 1 || first.NextCursor != "disc:movie_hot:2" {
		t.Fatalf("first page: %+v", first)
	}
	api.do("GET", feed+"&cursor="+first.NextCursor, nil, &second)
	api.do("GET", feed+"&cursor=home", nil, &home)
	if len(calls) != 1 || <-calls != "movie_hot:2" || second.HasMore || len(home.Shelves) != 1 || len(home.Shelves[0].Items) != 1 {
		t.Fatalf("second page or home: %+v %+v", second, home)
	}
}

func TestTVBoxSubscriptionToPlayback(t *testing.T) {
	swap(t, &enableTVBoxBuiltinDefaults, false)
	srv := fakeTVBox(t, 2)
	c, err := Start(t.TempDir(), t.TempDir(), Config{ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Stop()
	api := apiClient{t: t, base: c.Info().APIBaseURL, tok: c.Info().Token}

	// 发现's Douban shelves would leave the machine: one stands in.
	a, err := c.mode(ModeTVBox)
	if err != nil {
		t.Fatal(err)
	}
	a.(*tvboxMode).discover = func(_ context.Context, catID string, _ int) ([]tvbox.DiscoverItem, bool, error) {
		if catID != "movie_hot" {
			return nil, false, fmt.Errorf("offline")
		}
		return []tvbox.DiscoverItem{{Source: "douban", Title: "三体"}}, false, nil
	}

	var added TVSourceAdded
	api.do("POST", "/api/v1/tvbox/sources", TVSourceInput{Kind: "sub", URL: srv.URL + "/config.json"}, &added)
	if added.Kind != "sub" || added.ID == "" {
		t.Fatalf("added %+v", added)
	}

	var disc FeedPage
	api.do("GET", "/api/v1/modes/tvbox/feed?channel=discover", nil, &disc)
	shelves := map[string]Shelf{}
	for _, s := range disc.Shelves {
		shelves[s.ID] = s
	}
	if h := shelves["home"]; len(h.Items) != 1 || h.Items[0].ID != "cms::42" {
		t.Fatalf("site shelf %+v", h)
	}
	if d := shelves["disc-movie_hot"]; len(d.Items) != 1 {
		t.Fatalf("discover shelf %+v", d)
	}

	var lib FeedPage
	api.do("GET", "/api/v1/modes/tvbox/feed?channel=library&filter="+url.QueryEscape("type=1&year=2026"), nil, &lib)
	if len(lib.Items) != 1 || lib.Items[0].Title != "三体" {
		t.Fatalf("library items %+v", lib.Items)
	}
	if len(lib.Filters) != 3 || lib.Filters[2].Key != "year" {
		t.Fatalf("library filters %+v", lib.Filters)
	}

	// A Douban card opens by finding its title on the sites.
	var d Detail
	api.do("GET", "/api/v1/modes/tvbox/detail?id="+url.QueryEscape(shelves["disc-movie_hot"].Items[0].ID), nil, &d)
	if d.Card.ID != "cms::42" || len(d.Routes) != 1 || len(d.Routes[0].Episodes) != 2 || d.Description != "地球往事" {
		t.Fatalf("detail %+v", d)
	}

	// A route is a TVBox site's line, not a definition: the preferred one leaves it alone.
	api.do("PUT", "/api/v1/settings", map[string]any{"preferredQuality": "720P"}, nil)
	var s PlaySession
	api.do("POST", "/api/v1/play", PlayRequest{Source: ModeTVBox, ID: "cms::42", RouteID: d.Routes[0].ID, EpisodeIndex: 1}, &s)
	if s.StreamType != "hls" || !strings.HasPrefix(s.StreamURL, "http://127.0.0.1:") || s.CurrentEpisodeIndex != 1 {
		t.Fatalf("session %+v", s)
	}
	resp, err := http.Get(s.StreamURL)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.HasPrefix(string(body), "#EXTM3U") {
		t.Fatalf("stream served %q", body)
	}

	// Progress lands in MyTV's history, which the detail resumes from.
	api.do("POST", "/api/v1/play/progress", ProgressReport{SessionID: s.SessionID, Source: ModeTVBox, ID: "cms::42", EpisodeIndex: 1, PositionSec: 100, DurationSec: 2000}, nil)
	deadline := time.Now().Add(5 * time.Second)
	for {
		api.do("GET", "/api/v1/modes/tvbox/detail?id=cms::42", nil, &d)
		if d.ResumeEpisodeIndex == 1 && d.ResumePositionSec == 100 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("resume %d@%d", d.ResumeEpisodeIndex, d.ResumePositionSec)
		}
		time.Sleep(50 * time.Millisecond)
	}

	var found struct{ Sections []SearchSection }
	api.do("GET", "/api/v1/search?mode=tvbox&q="+url.QueryEscape("三体"), nil, &found)
	if len(found.Sections) != 1 || found.Sections[0].Error != "" || len(found.Sections[0].Items) == 0 || found.Sections[0].Items[0].ID != "cms::42" {
		t.Fatalf("search %+v", found.Sections)
	}
}

// A site whose film plays from a loopback address, as a netdisk spider's
// proxy on 6677 does (#312), fails with a clear need_engine error when no
// local T3 engine is available on this device.
func TestTVBoxLoopbackStreamSaysWhereItShouldComeFrom(t *testing.T) {
	swap(t, &enableTVBoxBuiltinDefaults, false)
	closed := func() string {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		return strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	}
	play := "http://127.0.0.1:" + closed() + "/proxy/play/%E5%A4%B8%E7%88%B6%E5%8E%9F/Papeles.2025.1080p.mp4"
	sub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/config.json" {
			fmt.Fprintf(w, `{"sites":[{"key":"cms","name":"夸父原","type":1,"api":%q}]}`, "http://"+r.Host+"/api.php/provide/vod/")
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"list": []any{map[string]any{
			"vod_id": "42", "vod_name": "巴拿马文件", "vod_play_from": "夸父原", "vod_play_url": "正片$" + play,
		}}})
	}))
	defer sub.Close()
	lan := func(u string) string { return strings.Replace(u, "127.0.0.1", "localhost.", 1) }

	c := startCore(t, Config{})
	var added struct{ Error Error }
	if status := call(t, c, "POST", "/api/v1/tvbox/sources", TVSourceInput{Kind: "sub", URL: lan(sub.URL) + "/config.json"}, &added); status != http.StatusOK {
		t.Fatalf("adding the subscription: HTTP %d %+v", status, added.Error)
	}
	var env struct{ Error Error }
	status := call(t, c, "POST", "/api/v1/play", PlayRequest{Source: ModeTVBox, ID: "cms::42"}, &env)
	if status == http.StatusOK || env.Error.Code != "unsupported" || !strings.Contains(env.Error.Message, "127.0.0.1:") ||
		strings.Contains(env.Error.Message, "connection refused") {
		t.Errorf("loopback stream: HTTP %d %+v", status, env.Error)
	}
}

// Pure type-3 JAR spider subscriptions report unsupported cleanly, and leave
// genuinely unsearchable non-T3 subscriptions unchanged.
func TestTVBoxSearchRejectsPureType3Subscription(t *testing.T) {
	swap(t, &enableTVBoxBuiltinDefaults, false)
	t3Sub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"sites":[{"key":"fm","name":"肥猫","type":3,"api":"csp_FeiMao","searchable":1}]}`)
	}))
	defer t3Sub.Close()

	unsearchableSub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"sites":[{"key":"cms","name":"只读站","type":1,"api":%q,"searchable":0}]}`, "http://"+r.Host+"/api.php/provide/vod/")
	}))
	defer unsearchableSub.Close()

	lan := func(u string) string { return strings.Replace(u, "127.0.0.1", "localhost.", 1) }

	t.Run("pure T3 reports unsupported", func(t *testing.T) {
		c := startCore(t, Config{})
		var added struct{ Error Error }
		if st := call(t, c, "POST", "/api/v1/tvbox/sources", TVSourceInput{Kind: "sub", URL: lan(t3Sub.URL)}, &added); st != http.StatusOK {
			t.Fatalf("add sub: HTTP %d %+v", st, added.Error)
		}
		a, err := c.mode(ModeTVBox)
		if err != nil {
			t.Fatal(err)
		}
		_, err = a.Search(context.Background(), "三体", "")
		var ce *Error
		if !errors.As(err, &ce) || ce.Code != "unsupported" || !strings.Contains(ce.Message, "CMS / T4") {
			t.Fatalf("Search err = %v (%+v), want unsupported", err, ce)
		}
	})

	t.Run("truly unsearchable non-T3 subscription keeps original error", func(t *testing.T) {
		c := startCore(t, Config{})
		var added struct{ Error Error }
		if st := call(t, c, "POST", "/api/v1/tvbox/sources", TVSourceInput{Kind: "sub", URL: lan(unsearchableSub.URL)}, &added); st != http.StatusOK {
			t.Fatalf("add sub: HTTP %d %+v", st, added.Error)
		}
		a, err := c.mode(ModeTVBox)
		if err != nil {
			t.Fatal(err)
		}
		_, err = a.Search(context.Background(), "三体", "")
		var ce *Error
		if !errors.As(err, &ce) || ce.Code != "unsupported" || ce.Message != "这个订阅没有能搜索的站点" {
			t.Fatalf("Search err = %v (%+v), want unsupported original error", err, ce)
		}
	})
}

func TestTVBoxSubCustomUserAgent(t *testing.T) {
	swap(t, &enableTVBoxBuiltinDefaults, false)
	configDir := t.TempDir()
	var mu sync.Mutex
	wantUA := "AptvPlayer/1.4.10"
	hits := 0
	var lastUA string

	mux := http.NewServeMux()
	mux.HandleFunc("/sub.json", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits++
		lastUA = r.Header.Get("User-Agent")
		expect := wantUA
		mu.Unlock()
		if r.Header.Get("User-Agent") != expect {
			http.Error(w, "bad sub ua: "+r.Header.Get("User-Agent"), http.StatusForbidden)
			return
		}
		fmt.Fprint(w, `{"sites":[{"key":"cms","name":"测试站","type":1,"api":"https://cms.example/api.php/provide/vod"}]}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c, err := Start(t.TempDir(), t.TempDir(), Config{ConfigDir: configDir})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Stop()
	api := apiClient{t: t, base: c.Info().APIBaseURL, tok: c.Info().Token}

	var added TVSourceAdded
	api.do("POST", "/api/v1/tvbox/sources", TVSourceInput{
		Kind:      "sub",
		Name:      "定制UA订阅",
		URL:       srv.URL + "/sub.json",
		UserAgent: "AptvPlayer/1.4.10",
	}, &added)
	if added.Kind != "sub" || added.Name != "定制UA订阅" {
		t.Fatalf("added = %+v", added)
	}

	var sources struct {
		Subscriptions []struct {
			ID        string `json:"id"`
			Name      string `json:"name"`
			URL       string `json:"url"`
			UserAgent string `json:"userAgent"`
		} `json:"subscriptions"`
	}
	api.do("GET", "/api/v1/tvbox/sources", nil, &sources)
	if len(sources.Subscriptions) != 1 || sources.Subscriptions[0].UserAgent != "AptvPlayer/1.4.10" {
		t.Fatalf("sources.Subscriptions = %+v", sources.Subscriptions)
	}
	mu.Lock()
	gotUA, hits1 := lastUA, hits
	mu.Unlock()
	if gotUA != "AptvPlayer/1.4.10" || hits1 == 0 {
		t.Fatalf("upstream UA=%q hits=%d", gotUA, hits1)
	}
}

func TestTVBoxCollectionFallbackKeepsEpisode(t *testing.T) {
	// No built-in backend: the first route fails, and the short CMS lacks episode 2.
	m := tvboxMode{svc: tvbox.New(tvbox.Config{})}
	dp := tvbox.BuiltinDongpianSite()
	cms := tvbox.Site{Key: "ffzy", Type: tvbox.SiteCMSJSON, Headers: map[string]string{"Referer": "https://example.org/"}}
	routes := []tvbox.PlayRoute{
		{Origin: &tvbox.RouteOrigin{Site: dp}, Episodes: []tvbox.Episode{{Name: "第1集", URL: "first"}, {Name: "第2集", URL: "second"}}},
		{Origin: &tvbox.RouteOrigin{Site: cms}, Episodes: []tvbox.Episode{{Name: "EP03", URL: "https://example.org/1.mp4"}}},
		{Origin: &tvbox.RouteOrigin{Site: cms}, Episodes: []tvbox.Episode{{Name: "S01E02", URL: "https://example.org/2.mp4"}, {Name: "S01E01", URL: "https://example.org/1.mp4"}}},
	}
	res, i, ei, err := m.resolve(t.Context(), dp, routes, 0, 1)
	if err != nil || i != 2 || ei != 0 || res.URL != routes[2].Episodes[0].URL || res.Headers["Referer"] != cms.Headers["Referer"] {
		t.Fatalf("route=%d result=%+v err=%v", i, res, err)
	}
}
