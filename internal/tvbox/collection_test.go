package tvbox

import (
	"context"
	"testing"
)

func TestCollectionProviderAliases(t *testing.T) {
	for _, s := range BuiltinCineFlowSites() {
		if k := providerKey(s.Key); k == "" || k != providerKey(s.Name) {
			t.Fatalf("unmatched %s %s", s.Key, s.Name)
		}
	}
	for k, v := range map[string]string{"iqiyi": "aqyzy", "360zy": "zy360", "maoyan": "myzy", "dytt": "dyttzy", "zuida": "zuid", "bfzym3u8": "bfzy", "liangzi": "lzzy", "lzm3u8": "lzzy", "ruyi": "ryzy", "rym3u8": "ryzy", "优质": "yzzy"} {
		if providerKey(k) != providerKey(v) {
			t.Errorf("%s != %s", k, v)
		}
	}
}

func TestCollectionMergedDetail(t *testing.T) {
	dp := BuiltinDongpianSite()
	cms := Site{Key: "aqyzy", Name: "爱奇艺资源", Type: SiteCMSJSON}
	lead := Vod{SiteKey: dp.Key, ID: "dp", Year: "2025"}
	hits := []Vod{{SiteKey: cms.Key, ID: "old", Year: "1999"}, {SiteKey: cms.Key, ID: "new"}, lead}
	src := CollectionSources(hits, []Site{dp, cms}, lead)
	if len(src) != 2 || src[0].ID != "dp" || src[1].ID != "new" {
		t.Fatal(src)
	}
	eps := []Episode{{URL: "a"}, {URL: "b"}}
	load := func(_ context.Context, site Site, id string) (*VodDetail, error) {
		if site.Key == cms.Key {
			return &VodDetail{Routes: []PlayRoute{{Flag: "raw", Episodes: []Episode{{URL: "1.mp4"}, {URL: "2.mp4"}}}}}, nil
		}
		var routes []PlayRoute
		for _, o := range []*RouteOrigin{{Provider: "xinlang", Watermark: true}, {Provider: "iqiyi"}, {Provider: "mgzy"}, {Provider: "V", Official: true}, {Provider: "V", Official: true}} {
			o.Site = site
			routes = append(routes, PlayRoute{Flag: o.Provider, Origin: o, Episodes: eps})
		}
		return &VodDetail{Routes: routes}, nil
	}
	d, err := MergedDetail(t.Context(), load, src)
	if err != nil || len(d.Routes) != 5 {
		t.Fatalf("%+v %v", d, err)
	}
	for i, name := range []string{"V", "V #2", "mgzy", cms.Name, "xinlang"} {
		if d.Routes[i].Flag != name {
			t.Errorf("%d: %s", i, d.Routes[i].Flag)
		}
	}
	r := d.Routes[3]
	site, flag := r.PlaybackSource(dp)
	if site.Key != cms.Key || flag != "raw" || r.Episodes[1].URL != "2.mp4" || PickDefaultRoute(d.Routes, "") != 0 || PickDefaultRoute(d.Routes, cms.Name) != 3 {
		t.Fatal(r)
	}
	short := r
	short.Episodes = short.Episodes[:1]
	if got := RankRoutes([]PlayRoute{short, r}); len(got) != 1 || len(got[0].Episodes) != 2 {
		t.Fatal(got)
	}
}

func TestMatchEpisode(t *testing.T) {
	for _, tc := range []struct {
		from, to string
		want     int
	}{
		{"第02集", "EP2", 0}, {"第二季 第三集", "S02E03", 0}, {"第2季第03集", "S02E03", 0},
		{"第０２集", "002", 0}, {"第131话", "第一百三十一集", 0}, {"剧名.E02.1080p", "第2集", 0},
		{"第2集", "第2集预告", -1}, {"第2集", "第2集（上）", -1}, {"S02E01", "第一季 第1集", -1},
		{"正片", "HD中字", 0}, {"第01集", "第02集", -1},
	} {
		if got := MatchEpisode([]Episode{{Name: tc.from}}, 0, []Episode{{Name: tc.to}}); got != tc.want {
			t.Errorf("%q -> %q = %d", tc.from, tc.to, got)
		}
	}
	from := []Episode{{Name: "开端", Number: 1}, {Name: "重逢", Number: 2}}
	if i := MatchEpisode(from, 1, []Episode{{Name: "第3集"}, {Name: "第1集"}, {Name: "EP02"}}); i != 2 {
		t.Fatal(i)
	}
	if i := MatchEpisode(from, 1, []Episode{{Name: "S01E02"}, {Name: "S02E02"}}); i != -1 {
		t.Fatal(i)
	}
}

func TestCollectionSupplementEpisodes(t *testing.T) {
	dp := PlayRoute{Flag: "暴风", Origin: &RouteOrigin{Site: BuiltinDongpianSite(), Flag: "bfzy", Provider: "bfzy"}, Episodes: []Episode{{Name: "第3集", URL: "tok3"}, {Name: "第1集", URL: "tok1"}}}
	cms := PlayRoute{Flag: "暴风资源", Origin: &RouteOrigin{Site: Site{Type: SiteCMSJSON, Key: "bfzy"}, Provider: "bfzy", Flag: "bfzym3u8"}, Episodes: []Episode{{Name: "EP01", URL: "1.mp4"}, {Name: "EP02", URL: "2.mp4"}}}
	routes := RankRoutes([]PlayRoute{dp, cms})
	if len(routes) != 1 || len(routes[0].Episodes) != 3 {
		t.Fatal(routes)
	}
	r := routes[0]
	for i, want := range []string{"1.mp4", "2.mp4", "tok3"} {
		site, flag := r.EpisodeSource(Site{}, i)
		if r.Episodes[i].URL != want || r.Episodes[i].Index != i || (i == 2 && (!IsBuiltinDongpianSite(site) || flag != "bfzy")) || (i < 2 && (site.Type != SiteCMSJSON || flag != "bfzym3u8")) {
			t.Fatalf("%d: %v %s %v", i, site, flag, r.Episodes[i])
		}
	}
	dp.Episodes = []Episode{{Name: "S02E03"}}
	cms.Episodes = []Episode{{Name: "S01E02"}}
	if len(RankRoutes([]PlayRoute{dp, cms})[0].Episodes) != 1 {
		t.Fatal("merged across seasons")
	}
}
