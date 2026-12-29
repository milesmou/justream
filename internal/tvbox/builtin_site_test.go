package tvbox

import (
	"context"
	"testing"
)

type stubBuiltinBackend struct {
	tag string
}

func (s stubBuiltinBackend) Home(context.Context, Site) (*HomeResult, error) {
	return &HomeResult{Items: []Vod{{ID: s.tag + "_home", Title: s.tag}}}, nil
}

func (s stubBuiltinBackend) Category(context.Context, Site, string, int, map[string]string) (*PageResult, error) {
	return &PageResult{Items: []Vod{{ID: s.tag + "_cat", Title: s.tag}}}, nil
}

func (s stubBuiltinBackend) Search(context.Context, Site, string, int) (*PageResult, error) {
	return &PageResult{Items: []Vod{{ID: s.tag + "_search", Title: s.tag}}}, nil
}

func (s stubBuiltinBackend) Detail(context.Context, Site, string) (*VodDetail, error) {
	return &VodDetail{Vod: Vod{ID: s.tag + "_detail", Title: s.tag}}, nil
}

func (s stubBuiltinBackend) Play(context.Context, Site, string, string) (*PlayResult, error) {
	return &PlayResult{URL: "https://" + s.tag + ".example/play.m3u8"}, nil
}

func TestMergeSearchHitsPrioritizesDongpian(t *testing.T) {
	t.Parallel()
	hits := []SearchHit{
		{
			SiteKey:  "ffzy",
			SiteName: "非凡资源",
			Items:    []Vod{{ID: "1", Title: "三体", CoverURL: "https://ff/1.jpg"}},
		},
		{
			SiteKey:  "bfzy",
			SiteName: "暴风资源",
			Items:    []Vod{{ID: "2", Title: "三体", CoverURL: "https://bf/2.jpg"}},
		},
		{
			SiteKey:  BuiltinDongpianKey,
			SiteName: BuiltinDongpianName,
			Items:    []Vod{{ID: "av_1", Title: "三体", CoverURL: "https://dp/3.jpg"}},
		},
	}
	got := MergeSearchHits("三体", hits)
	if len(got) != 1 || len(got[0].Hits) != 3 {
		t.Fatalf("unexpected merged groups: %+v", got)
	}
	if got[0].Hits[0].SiteKey != BuiltinDongpianKey {
		t.Fatalf("Hits[0].SiteKey = %q, want %q", got[0].Hits[0].SiteKey, BuiltinDongpianKey)
	}
	if got[0].Hits[1].SiteKey != "ffzy" || got[0].Hits[2].SiteKey != "bfzy" {
		t.Fatalf("expected non-dongpian hits to keep relative order: %+v", got[0].Hits)
	}
}

func TestMultiBuiltinSiteRegistryAndDispatch(t *testing.T) {
	t.Parallel()
	c := New(Config{})
	c.RegisterBuiltinBackend(BuiltinDongpianSite(), stubBuiltinBackend{tag: "dp"})
	c.RegisterBuiltinBackend(BuiltinAcFunSite(), stubBuiltinBackend{tag: "acfun"})

	sites := c.BuiltinSites()
	if len(sites) != 2 || sites[0].Key != BuiltinDongpianKey || sites[1].Key != BuiltinAcFunKey {
		t.Fatalf("BuiltinSites() = %+v", sites)
	}
	only := c.BuiltinOnlyConfig()
	if only == nil || len(only.Sites) != 2 || only.Diag.SupportedSites != 2 {
		t.Fatalf("BuiltinOnlyConfig() = %+v", only)
	}

	cfg, err := c.LoadConfig(context.Background(), BuiltinCineFlowURL, "")
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if len(cfg.Sites) != len(BuiltinCineFlowSites())+2 {
		t.Fatalf("loaded sites = %d, want %d", len(cfg.Sites), len(BuiltinCineFlowSites())+2)
	}
	if cfg.Sites[0].Key != BuiltinDongpianKey || cfg.Sites[1].Key != BuiltinAcFunKey {
		t.Fatalf("builtin sites should prepend in registration order: %s, %s", cfg.Sites[0].Key, cfg.Sites[1].Key)
	}

	ctx := context.Background()
	dpHome, err := c.Home(ctx, BuiltinDongpianSite())
	if err != nil || len(dpHome.Items) != 1 || dpHome.Items[0].ID != "dp_home" {
		t.Fatalf("Dongpian Home dispatch = %+v, %v", dpHome, err)
	}
	acHome, err := c.Home(ctx, BuiltinAcFunSite())
	if err != nil || len(acHome.Items) != 1 || acHome.Items[0].ID != "acfun_home" {
		t.Fatalf("AcFun Home dispatch = %+v, %v", acHome, err)
	}
	acPlay, err := c.Play(ctx, BuiltinAcFunSite(), "AcFun 官方", "123")
	if err != nil || acPlay.URL != "https://acfun.example/play.m3u8" {
		t.Fatalf("AcFun Play dispatch = %+v, %v", acPlay, err)
	}

	// Legacy plugin://dongpian API URL still resolves to Dongpian backend.
	legacy := Site{Key: "legacy", Type: SiteBuiltin, API: legacyBuiltinDongpianAPI}
	legacyPlay, err := c.Play(ctx, legacy, "", "tok")
	if err != nil || legacyPlay.URL != "https://dp.example/play.m3u8" {
		t.Fatalf("legacy Dongpian dispatch = %+v, %v", legacyPlay, err)
	}

	// Official AcFun builtin site participates in CollectionSources and ranks first.
	cms := Site{Key: "ffzy", Name: "非凡资源", Type: SiteCMSJSON}
	lead := Vod{SiteKey: BuiltinAcFunKey, ID: "6147910"}
	srcs := CollectionSources([]Vod{lead, {SiteKey: cms.Key, ID: "99"}}, []Site{BuiltinAcFunSite(), cms}, lead)
	if len(srcs) != 2 || srcs[0].Site.Key != BuiltinAcFunKey || srcs[1].Site.Key != cms.Key {
		t.Fatalf("CollectionSources with AcFun = %+v", srcs)
	}

	// Unregistering one builtin leaves the other intact.
	c.RegisterBuiltinBackend(BuiltinAcFunSite(), nil)
	if len(c.BuiltinSites()) != 1 || !c.HasBuiltinBackend() {
		t.Fatalf("after removing AcFun: %+v", c.BuiltinSites())
	}
	if _, err := c.Home(ctx, BuiltinAcFunSite()); err == nil {
		t.Fatal("removed AcFun backend should return error")
	}
}
