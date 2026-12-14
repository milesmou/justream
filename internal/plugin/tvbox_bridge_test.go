package plugin

import (
	"context"
	"testing"

	"douyin/internal/tvbox"
)

type stubDongpianForTVBox struct {
	BaseInstance
	lastBrowse BrowseQuery
	lastPlay   string
}

func (s *stubDongpianForTVBox) HomeFeed(context.Context, string) (HomeFeed, error) {
	return HomeFeed{
		Sections: []FeedSection{
			{ID: "hot", Title: "热播", Cards: []CatalogCard{
				{ID: "av_1001", Title: "三体", Year: 2024, Area: "中国大陆", PosterURL: "https://img/1.jpg", Remarks: "全30集"},
			}},
		},
	}, nil
}

func (s *stubDongpianForTVBox) BrowseCatalog(_ context.Context, q BrowseQuery) (BrowsePage, error) {
	s.lastBrowse = q
	return BrowsePage{
		Cards:   []CatalogCard{{ID: "av_1002", Title: "流浪地球", Year: 2023, PosterURL: "https://img/2.jpg"}},
		Page:    q.Page,
		HasMore: true,
	}, nil
}

func (s *stubDongpianForTVBox) Detail(_ context.Context, id string) (WorkDetail, error) {
	return WorkDetail{
		Card:        CatalogCard{ID: id, Title: "三体", Year: 2024, Actors: []string{"张鲁一", "于和伟"}},
		Description: "科幻剧集",
	}, nil
}

func (s *stubDongpianForTVBox) AllEpisodes(_ context.Context, _ string) ([]EpisodeItem, error) {
	return []EpisodeItem{
		{ID: "ep1", Number: 1, Title: "第1集", Token: "tok_ep1"},
		{ID: "ep2", Number: 2, Title: "第2集", Token: "tok_ep2"},
	}, nil
}

func (s *stubDongpianForTVBox) ResolvePlayable(_ context.Context, token, _ string) (ResolvedStream, error) {
	s.lastPlay = token
	return ResolvedStream{
		StreamURL: "https://cdn.example/santi/ep1.m3u8",
		URLKind:   "hls",
		Headers:   map[string]string{"Referer": "https://www.dongpian.ai/"},
	}, nil
}

func TestDongpianTVBoxBridgeRoundTrip(t *testing.T) {
	stub := &stubDongpianForTVBox{
		BaseInstance: BaseInstance{
			M: Manifest{
				ID:    tvbox.BuiltinDongpianKey,
				Label: tvbox.BuiltinDongpianName,
				CatalogFilters: []FilterGroup{
					{Key: "kind", Label: "分类", Options: []FilterOption{{Value: "", Label: "全部"}, {Value: "movie", Label: "电影"}, {Value: "series", Label: "剧集"}}},
					{Key: "area", Label: "地区", Options: []FilterOption{{Value: "", Label: "全部"}, {Value: "中国大陆", Label: "中国大陆"}}},
				},
			},
		},
	}
	client := tvbox.New(tvbox.Config{})
	client.SetPluginBackend(&dongpianTVBoxBridge{open: func() (Instance, error) { return stub, nil }})

	cfg, err := client.LoadConfig(t.Context(), tvbox.BuiltinCineFlowURL, "")
	if err != nil {
		t.Fatalf("LoadConfig(cineflow): %v", err)
	}
	if len(cfg.Sites) == 0 || !tvbox.IsBuiltinDongpianSite(cfg.Sites[0]) {
		t.Fatalf("expected built-in Dongpian site prepended, got %+v", cfg.Sites)
	}
	dp := cfg.Sites[0]

	home, err := client.Home(t.Context(), dp)
	if err != nil {
		t.Fatalf("Home: %v", err)
	}
	if len(home.Categories) != 2 || len(home.Items) != 1 || home.Items[0].Title != "三体" {
		t.Fatalf("unexpected Home: cats=%d items=%+v", len(home.Categories), home.Items)
	}

	cat, err := client.Category(t.Context(), dp, "movie", 2, map[string]string{"area": "中国大陆"})
	if err != nil {
		t.Fatalf("Category: %v", err)
	}
	if stub.lastBrowse.Kind != "movie" || stub.lastBrowse.Area != "中国大陆" || stub.lastBrowse.Page != 2 || !cat.HasMore {
		t.Fatalf("unexpected Category query=%+v page=%+v", stub.lastBrowse, cat)
	}

	sr, err := client.Search(t.Context(), dp, "流浪地球", 1)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if stub.lastBrowse.Query != "流浪地球" || len(sr.Items) != 1 || sr.Items[0].SiteKey != tvbox.BuiltinDongpianKey {
		t.Fatalf("unexpected Search: query=%+v items=%+v", stub.lastBrowse, sr.Items)
	}

	det, err := client.Detail(t.Context(), dp, "av_1001")
	if err != nil {
		t.Fatalf("Detail: %v", err)
	}
	if det.Vod.Title != "三体" || len(det.Routes) != 1 || len(det.Routes[0].Episodes) != 2 || det.Routes[0].Episodes[0].URL != "tok_ep1" {
		t.Fatalf("unexpected Detail: %+v", det)
	}

	pr, err := client.Play(t.Context(), dp, det.Routes[0].Flag, det.Routes[0].Episodes[0].URL)
	if err != nil {
		t.Fatalf("Play: %v", err)
	}
	if stub.lastPlay != "tok_ep1" || pr.URL != "https://cdn.example/santi/ep1.m3u8" || pr.Headers["Referer"] != "https://www.dongpian.ai/" {
		t.Fatalf("unexpected Play: token=%q res=%+v", stub.lastPlay, pr)
	}
}

type menuDongpian struct {
	stubDongpianForTVBox
	calls int
	pref  string
}

func (s *menuDongpian) ResolveEpisode(context.Context, string) (EpisodeResolve, error) {
	s.calls++
	return EpisodeResolve{Lines: []LineOption{
		{ProviderID: "bfzy", Label: "暴风", URL: "https://example.org/a"},
		{ProviderID: "v", Label: "官方V", URL: "resolve://ticket", ResolveRequired: true},
		{ProviderID: "mgzy", Label: "MG资源网", URL: "https://example.org/b"},
	}}, nil
}

func (s *menuDongpian) ResolvePlayable(_ context.Context, token, pref string) (ResolvedStream, error) {
	s.lastPlay, s.pref = token, pref
	return ResolvedStream{ProviderID: "mgzy", StreamURL: "https://example.org/2.mp4"}, nil
}

func TestDongpianCollectionPlayback(t *testing.T) {
	s := &menuDongpian{}
	b := dongpianTVBoxBridge{open: func() (Instance, error) { return s, nil }}
	site := tvbox.BuiltinDongpianSite()
	d, err := b.Detail(t.Context(), site, "av_1001")
	if err != nil || len(d.Routes) != 3 || s.calls != 1 || !d.Routes[0].Origin.Official {
		t.Fatalf("%+v %v", d, err)
	}
	if d.Routes[0].Flag != "官方V" || d.Routes[1].Flag != "MG资源网" || tvbox.PickDefaultRoute(d.Routes, "懂片帝 · MG资源网") != 1 {
		t.Fatalf("route names or legacy history: %+v", d.Routes)
	}
	r := d.Routes[1]
	actual, flag := r.PlaybackSource(site)
	if _, err = b.Play(t.Context(), actual, flag, r.Episodes[1].URL); err != nil || s.lastPlay != "tok_ep2" || s.pref != "mgzy" {
		t.Fatalf("%s %s %v", s.lastPlay, s.pref, err)
	}
	if _, err = b.Play(t.Context(), actual, "bfzy", r.Episodes[1].URL); err == nil {
		t.Fatal("silent provider switch")
	}
}
