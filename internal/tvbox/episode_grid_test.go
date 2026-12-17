package tvbox

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCollectionSeasonSearch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("wd") == "现在就出发" {
			fmt.Fprint(w, `{"list":[{"vod_id":"4","vod_name":"现在就出发第4季"},{"vod_id":"3","vod_name":"现在就出发第三季"}]}`)
		} else {
			fmt.Fprint(w, `{"list":[]}`)
		}
	}))
	defer srv.Close()
	c := New(Config{})
	site := Site{Key: "cms", Type: SiteCMSJSON, API: srv.URL, Searchable: 1}
	q := "现在就出发 第四季"
	hits := c.SearchSites(t.Context(), []Site{site}, q, nil)
	hits = append(hits, SearchHit{SiteKey: BuiltinDongpianKey, Items: []Vod{{Title: q, ID: "dp"}}})
	groups := MergeSearchHits(q, hits)
	if len(groups) != 1 || len(groups[0].Hits) != 2 || groups[0].Hits[1].ID != "4" {
		t.Fatalf("hits %+v", hits)
	}
}

func TestCollectionVarietyGrid(t *testing.T) {
	routes := []PlayRoute{
		{Origin: &RouteOrigin{Site: BuiltinDongpianSite(), Flag: "V"}, Episodes: []Episode{
			{Name: "2026-12-13 第10期 下 正片", URL: "main"},
			{Name: "2026-12-13 第10期 下 见手青纯享", URL: "cut"},
			{Name: "2026-12-14 第10期 加更", URL: "extra"},
		}},
		{Origin: &RouteOrigin{Site: Site{Type: SiteCMSJSON}}, Episodes: []Episode{
			{Name: "20261213第10期下纯享·见手青", URL: "c"},
			{Name: "20261213第10期下", URL: "m"},
			{Name: "20261213第10期下纯享·冰哥厨房版笨蛋杀手", URL: "other"},
			{Name: "20261215还有加更", URL: "extra2"},
		}},
		{Origin: &RouteOrigin{Site: Site{Type: SiteCMSJSON}}, Episodes: []Episode{
			{Name: "第20261213期", URL: "fff"},
			{Name: "第20261214期加更", URL: "plus"},
		}},
	}
	alignEpisodes(routes)
	a, b, c := routes[0], routes[1], routes[2]
	if len(a.Episodes) != 5 || b.Episodes[0].URL != "m" || c.Episodes[0].URL != "fff" || b.Episodes[1].URL != "c" || c.Episodes[3].URL != "plus" {
		t.Fatal(routes)
	}
	if a.HasEpisode(2) || c.HasEpisode(1) || RouteForEpisode(routes, 0, 2) != 1 || RouteForEpisode(routes, 1, 3) != 0 {
		t.Fatal("incorrect episode availability")
	}
	if a.ListedFor(0, &PlayResult{RouteFlags: map[string]bool{"Z": true}}) {
		t.Fatal("missing Dongpian provider listed")
	}
	if HistoryIndex(a, HistoryEntry{EpisodeIdx: 2, EpisodeName: "2026-12-14 第10期 加更"}) != 3 {
		t.Fatal("history shifted")
	}
}

func TestCollectionAmbiguousDay(t *testing.T) {
	routes := []PlayRoute{
		{Episodes: []Episode{{Name: "20261213第10期上", URL: "a"}, {Name: "20261213第10期下", URL: "b"}}},
		{Episodes: []Episode{{Name: "第20261213期", URL: "unknown"}, {Name: "20261213第11期下", URL: "wrong"}}},
	}
	alignEpisodes(routes)
	if len(routes[0].Episodes) != 4 || routes[1].HasEpisode(0) || routes[1].HasEpisode(1) {
		t.Fatal(routes)
	}
}

func TestCollectionSeriesGrid(t *testing.T) {
	r := []PlayRoute{
		{Episodes: []Episode{{Name: "第3集", URL: "3"}, {Name: "第1集", URL: "1"}}},
		{Episodes: []Episode{{Name: "S01E01", URL: "a"}, {Name: "S01E02", URL: "b"}}},
	}
	alignEpisodes(r)
	if len(r[0].Episodes) != 3 || r[0].Episodes[0].URL != "1" || r[1].Episodes[0].URL != "a" || r[0].HasEpisode(1) || r[1].HasEpisode(2) {
		t.Fatal(r)
	}
}

func TestCollectionVarietyOnlyMainAndCuts(t *testing.T) {
	d := &VodDetail{Routes: []PlayRoute{
		{Episodes: []Episode{
			{Name: "2026-09-05 回顾特辑", URL: "recap"},
			{Name: "2026-10-01 上 先导", URL: "intro"},
			{Name: "2026-12-11 第10期 超前彩蛋", URL: "bonus"},
			{Name: "2026-12-12 第10期 上 正片", URL: "main"},
			{Name: "2026-12-13 第10期 下 见手青纯享", URL: "cut"},
			{Name: "2026-12-14 第10期 加更", URL: "extra"},
			{Name: "第10期还有加更", URL: "more"},
			{Name: "第10期花絮特辑", URL: "bts"},
			{Name: "第10期直播回放", URL: "live"},
		}},
		{Episodes: []Episode{{Name: "第20261212期", URL: "same"}, {Name: "第20261214期", URL: "unknown"}, {Name: "第20261213期纯享下", URL: "cut2"}}},
		{Episodes: []Episode{{Name: "第10期预告", URL: "trailer"}}},
	}}
	FilterVariety(d)
	if len(d.Routes) != 2 {
		t.Fatal(d.Routes)
	}
	for i, want := range [][]string{{"main", "cut"}, {"same", "cut2"}} {
		eps := d.Routes[i].Episodes
		if len(eps) != len(want) {
			t.Fatalf("route %d: %+v", i, eps)
		}
		for j, token := range want {
			if eps[j].Index != j || eps[j].URL != token {
				t.Fatal(eps[j])
			}
		}
	}
	if HistoryIndex(d.Routes[0], HistoryEntry{EpisodeIdx: 4, EpisodeName: "2026-12-13 第10期 下 见手青纯享"}) != 1 {
		t.Fatal("history not remapped")
	}
	if HistoryIndex(d.Routes[0], HistoryEntry{EpisodeIdx: 1, EpisodeName: "第10期还有加更"}) >= 0 {
		t.Fatal("removed extra resumed as unrelated cut")
	}
}

func TestCollectionVarietyLeavesDramaAlone(t *testing.T) {
	d := &VodDetail{Vod: Vod{TypeName: "电视剧"}, Routes: []PlayRoute{{Episodes: []Episode{{Name: "第1集"}, {Name: "第2集"}, {Name: "预告"}}}}}
	FilterVariety(d)
	if len(d.Routes) != 1 || len(d.Routes[0].Episodes) != 3 || d.Routes[0].Filtered {
		t.Fatal(d.Routes)
	}
}

func TestOrganizeIssuesUsesSharedDatesAndStopsBeforeCuts(t *testing.T) {
	d := &VodDetail{Routes: []PlayRoute{
		{Episodes: []Episode{{Name: "第20261213期", URL: "cms-down"}, {Name: "第20261212期", URL: "cms-up"}}},
		{Episodes: []Episode{
			{Name: "2026-10-01 沙滩小黑脚纯享", URL: "other"},
			{Name: "2026-12-12 第10期 上 正片", URL: "up"},
			{Name: "2026-12-13 下", URL: "down"},
			{Name: "2026-12-13 第10期 下 见手青纯享", URL: "cut"},
			{Name: "第10期 下", URL: "duplicate"},
			{Name: "第9期 下", URL: "nine"},
		}},
	}}
	FilterVariety(d)
	alignEpisodes(d.Routes)
	OrganizeIssues(d)
	a, b := d.Routes[0].Episodes, d.Routes[1].Episodes
	if MainCount(a) != 3 || len(IssueStarts(a)) != 2 || len(a) != 5 {
		t.Fatalf("%+v", a)
	}
	if a[0].Issue != 9 || a[1].Issue != 10 || a[1].Edition != "正片·上" || a[1].URL != "cms-up" || a[2].URL != "cms-down" || b[1].URL != "up" {
		t.Fatalf("wrong halves: %+v", d)
	}
	if !b[3].Cut || b[3].Issue != 0 || !b[4].Cut || b[4].Issue != 10 || b[4].URL != "cut" {
		t.Fatalf("cuts %+v", b)
	}
}
