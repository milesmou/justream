package acfun

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"douyin/internal/tvbox"
)

func TestAcFunCatalogSearchDetailPlay(t *testing.T) {
	t.Parallel()
	const listHTML = `<!doctype html><html><body>
<div id="bangumiList"><div class="ac-mod-list" data-totalcount="60" data-pageSize="42"><ul class="ac-mod-ul">
<li class="ac-mod-li" data-index="1" data-aid="6147910"><a href="https://www.acfun.cn/bangumi/aa6147910" class="ac-mod-link"><div class="ac-mod-cover-wrap"><img src="//imgs.aixifan.com/cover1.jpg" class="ac-mod-cover" /></div><div class="ac-mod-title" title="大风歌"><span>大风歌</span><br/><em>全42话</em></div></a></li>
<li class="ac-mod-li" data-index="2" data-aid="5022161"><a href="https://www.acfun.cn/bangumi/aa5022161" class="ac-mod-link"><div class="ac-mod-cover-wrap"><img src="https://imgs.aixifan.com/cover2.jpg" class="ac-mod-cover" /></div><div class="ac-mod-title" title="佐贺偶像是传奇"><span>佐贺偶像是传奇</span><br/><em>全12话</em></div></a></li>
</ul></div></div>
</body></html>`

	ksPlay, _ := json.Marshal(map[string]any{
		"adaptationSet": []map[string]any{{
			"representation": []map[string]any{
				{"url": "https://cdn.example/720.m3u8", "qualityLabel": "720P", "width": 1280, "height": 720, "maxBitrate": 1500000},
				{"url": "https://cdn.example/2160.m3u8", "qualityLabel": "2160P", "width": 3840, "height": 2160, "maxBitrate": 6000000},
				{"url": "https://cdn.example/1080.m3u8", "qualityLabel": "1080P+", "width": 1920, "height": 1080, "maxBitrate": 3500000},
			},
		}},
	})
	detailHTML := `<script>
window.bangumiData = {"bangumiId":6147910,"bangumiTitle":"大风歌","bangumiIntro":"西汉王朝汉文帝传奇","areaName":"中国大陆","firstPlayDate":1289232000000,"lastUpdateItemName":"全42集","image":"//imgs.aixifan.com/cover1.jpg","bangumiPaymentType":{"value":0},"currentVideoInfo":{"ksPlayJson":` + mustJSON(string(ksPlay)) + `}};
window.bangumiList = {"totalCount":3,"items":[{"itemId":2204184,"episodeName":"第1集","title":"01","paymentType":{"value":0}},{"itemId":2204185,"episodeName":"第2集","title":"风云再起","paymentType":{"value":0}},{"itemId":2204186,"episodeName":"第3集","title":"会员专享","paymentType":{"value":1}}]};
</script>`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bangumilist":
			if r.URL.Query().Get("filters") == "62,12" && r.URL.Query().Get("pageNum") == "2" {
				_, _ = w.Write([]byte(listHTML))
				return
			}
			_, _ = w.Write([]byte(listHTML))
		case "/rest/pc-direct/search/bgm":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"result":   0,
				"totalNum": 2,
				"pageSize": 30,
				"bgmList": []map[string]any{
					{"bgmId": 5022161, "emTitle": "<em>佐贺</em>偶像是传奇", "coverImageV": "//imgs.aixifan.com/s.jpg", "itemCount": 12, "paymentType": map[string]any{"value": 0, "name": "免费"}},
					{"bgmId": 9999999, "bgmTitle": "付费番剧", "coverImageV": "https://imgs.aixifan.com/p.jpg", "itemCount": 10, "paymentType": map[string]any{"value": 1, "name": "付费"}},
				},
			})
		case "/bangumi/aa6147910", "/bangumi/aa6147910_36188_2204185":
			_, _ = w.Write([]byte(detailHTML))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cli := New(Config{BaseURL: srv.URL, HTTPClient: srv.Client()})
	svc := tvbox.New(tvbox.Config{})
	svc.RegisterBuiltinBackend(tvbox.BuiltinAcFunSite(), NewTVBoxBackend(cli))

	site := tvbox.BuiltinAcFunSite()
	ctx := context.Background()

	home, err := svc.Home(ctx, site)
	if err != nil {
		t.Fatalf("Home: %v", err)
	}
	if len(home.Categories) != 5 || len(home.Items) != 2 {
		t.Fatalf("unexpected Home: cats=%d items=%d", len(home.Categories), len(home.Items))
	}
	if home.Items[0].CoverURL != "https://imgs.aixifan.com/cover1.jpg" {
		t.Fatalf("normalized cover = %q", home.Items[0].CoverURL)
	}

	catPage, err := svc.Category(ctx, site, "62", 2, map[string]string{"sort": "12"})
	if err != nil {
		t.Fatalf("Category: %v", err)
	}
	if len(catPage.Items) != 2 || catPage.Page != 2 {
		t.Fatalf("unexpected Category page: %+v", catPage)
	}

	searchPage, err := svc.Search(ctx, site, "佐贺", 1)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(searchPage.Items) != 1 || searchPage.Items[0].Title != "佐贺偶像是传奇" || searchPage.Items[0].ID != "5022161" {
		t.Fatalf("Search should keep only free items and strip <em>: %+v", searchPage.Items)
	}

	detail, err := svc.Detail(ctx, site, "6147910")
	if err != nil {
		t.Fatalf("Detail: %v", err)
	}
	if detail.Vod.Title != "大风歌" || detail.Vod.Year != "2010" || len(detail.Routes) != 1 {
		t.Fatalf("unexpected Detail: %+v", detail)
	}
	route := detail.Routes[0]
	if route.Origin == nil || !route.Origin.Official || route.Origin.Provider != tvbox.BuiltinAcFunKey {
		t.Fatalf("AcFun route must be marked Official: %+v", route.Origin)
	}
	if len(route.Episodes) != 2 {
		t.Fatalf("paid episode should be filtered out, got %+v", route.Episodes)
	}
	if route.Episodes[0].Name != "第1集" || route.Episodes[1].Name != "第2集 风云再起" {
		t.Fatalf("unexpected episode labels: %+v", route.Episodes)
	}
	if route.Episodes[1].URL != "6147910_36188_2204185" {
		t.Fatalf("unexpected episode token: %q", route.Episodes[1].URL)
	}

	playRes, err := svc.Play(ctx, site, route.Flag, route.Episodes[1].URL)
	if err != nil {
		t.Fatalf("Play: %v", err)
	}
	if playRes.URL != "https://cdn.example/2160.m3u8" || len(playRes.Streams) != 3 {
		t.Fatalf("expected streams sorted highest-first: %+v", playRes)
	}
	if playRes.Streams[0].Label != "2160P" || playRes.Streams[1].Label != "1080P+" || playRes.Streams[2].Label != "720P" {
		t.Fatalf("unexpected stream order: %+v", playRes.Streams)
	}
}

func mustJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
