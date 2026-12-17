package tvbox

import "testing"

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
