package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"douyin/internal/tvbox"
)

type fakeLineService struct {
	hits    []tvbox.SearchHit
	details map[string]*tvbox.VodDetail
	play    func(tvbox.Site, string, string) (*tvbox.PlayResult, error)
}

func (f *fakeLineService) SearchSites(_ context.Context, sites []tvbox.Site, _ string, onHit func(tvbox.SearchHit)) []tvbox.SearchHit {
	out := make([]tvbox.SearchHit, 0, len(sites))
	for _, site := range sites {
		for _, hit := range f.hits {
			if hit.SiteKey != site.Key {
				continue
			}
			out = append(out, hit)
			if onHit != nil {
				onHit(hit)
			}
		}
	}
	return out
}

func (f *fakeLineService) Detail(_ context.Context, site tvbox.Site, id string) (*tvbox.VodDetail, error) {
	if detail := f.details[site.Key+"\x00"+id]; detail != nil {
		return detail, nil
	}
	return nil, errors.New("missing detail")
}

func (f *fakeLineService) Play(_ context.Context, site tvbox.Site, flag, episode string) (*tvbox.PlayResult, error) {
	if f.play != nil {
		return f.play(site, flag, episode)
	}
	return &tvbox.PlayResult{URL: "https://cdn." + site.Key + ".example/" + episode + ".m3u8", Format: "hls"}, nil
}

func TestSearchLinesMergesSitesAndResolvesRoutes(t *testing.T) {
	sites := []tvbox.Site{
		{Key: "alpha", Name: "Alpha", Type: tvbox.SiteCMSJSON, API: "https://alpha.example/api", Searchable: 1},
		{Key: "beta", Name: "Beta", Type: tvbox.SiteCMSJSON, API: "https://beta.example/api", Searchable: 1},
	}
	svc := &fakeLineService{
		hits: []tvbox.SearchHit{
			{SiteKey: "alpha", SiteName: "Alpha", Items: []tvbox.Vod{{SiteKey: "alpha", SiteName: "Alpha", ID: "a1", Title: "示例影片"}}},
			{SiteKey: "beta", SiteName: "Beta", Items: []tvbox.Vod{{SiteKey: "beta", SiteName: "Beta", ID: "b1", Title: "示例影片"}}},
		},
		details: map[string]*tvbox.VodDetail{
			"alpha\x00a1": {
				Vod: tvbox.Vod{Title: "示例影片"},
				Routes: []tvbox.PlayRoute{{
					Flag: "主线路",
					Episodes: []tvbox.Episode{
						{Name: "第1集", URL: "alpha-1"},
						{Name: "第2集", URL: "alpha-2"},
					},
				}},
			},
			"beta\x00b1": {
				Vod: tvbox.Vod{Title: "示例影片"},
				Routes: []tvbox.PlayRoute{{
					Flag: "备用线路",
					Episodes: []tvbox.Episode{
						{Name: "第1集", URL: "beta-1"},
						{Name: "第2集", URL: "beta-2"},
					},
				}},
			},
		},
	}

	rep, err := searchLines(context.Background(), svc, sites, options{query: "示例影片", episode: "2", resolve: true})
	if err != nil {
		t.Fatal(err)
	}
	if rep.SelectedTitle != "示例影片" || len(rep.Sources) != 2 {
		t.Fatalf("report = %+v", rep)
	}
	seen := map[string]bool{}
	for _, source := range rep.Sources {
		if len(source.Routes) != 1 {
			t.Fatalf("source %s routes = %+v", source.SiteKey, source.Routes)
		}
		route := source.Routes[0]
		if !route.Resolved || route.Episode != "第2集" || route.TargetHost == "" {
			t.Fatalf("route = %+v", route)
		}
		seen[source.SiteKey] = true
	}
	if !seen["alpha"] || !seen["beta"] {
		t.Fatalf("resolved sites = %v", seen)
	}
}

func TestChooseEpisode(t *testing.T) {
	route := tvbox.PlayRoute{Episodes: []tvbox.Episode{
		{Name: "第01集", URL: "1"},
		{Name: "第02集", URL: "2"},
		{Name: "番外·加更", URL: "extra"},
	}}
	if index, ok := chooseEpisode(route, "2"); !ok || index != 1 {
		t.Fatalf("numeric index = %d, %v", index, ok)
	}
	if index, ok := chooseEpisode(route, "加更"); !ok || index != 2 {
		t.Fatalf("text index = %d, %v", index, ok)
	}
	if _, ok := chooseEpisode(route, "99"); ok {
		t.Fatal("missing episode was selected")
	}
}

func TestSelectSitesSkipsHiddenAndPutsActiveFirst(t *testing.T) {
	sites := []tvbox.Site{
		{Key: "alpha", Name: "Alpha", Type: tvbox.SiteCMSJSON, API: "https://alpha.example/api", Searchable: 1},
		{Key: "beta", Name: "Beta", Type: tvbox.SiteCMSJSON, API: "https://beta.example/api", Searchable: 1},
	}
	state := tvbox.State{ActiveSiteKey: "beta", HiddenSiteKeys: []string{"alpha"}}
	visible := selectSites(sites, state, 24, false)
	if len(visible) != 1 || visible[0].Key != "beta" {
		t.Fatalf("visible sites = %+v", visible)
	}
	all := selectSites(sites, state, 24, true)
	if len(all) != 2 || all[0].Key != "beta" || all[1].Key != "alpha" {
		t.Fatalf("all sites = %+v", all)
	}
}

func TestWriteReportWithURLsOnlyWhenRequested(t *testing.T) {
	rep := report{
		Query:         "示例",
		SelectedTitle: "示例",
		Subscription:  "测试订阅",
		SearchedSites: 1,
		Sources: []sourceResult{{
			SiteKey:  "alpha",
			SiteName: "Alpha",
			Hits:     1,
			Routes: []routeResult{{
				Name:       "主线路",
				Status:     "resolved",
				Resolved:   true,
				TargetHost: "cdn.example",
				URL:        "https://cdn.example/private-token.m3u8",
			}},
		}},
	}
	var hidden strings.Builder
	if err := writeReport(&hidden, rep, options{}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(hidden.String(), "private-token") {
		t.Fatalf("default output leaked URL: %s", hidden.String())
	}
	var shown strings.Builder
	if err := writeReport(&shown, rep, options{showURL: true}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(shown.String(), "private-token") {
		t.Fatalf("show-url output omitted URL: %s", shown.String())
	}
}
