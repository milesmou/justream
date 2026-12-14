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
