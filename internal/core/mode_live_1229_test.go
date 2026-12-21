package core

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"douyin/internal/bili"
)

type fakePagedLiveBili struct {
	fakeLiveBili
	pages map[int][]bili.LiveRoom
}

func (f *fakePagedLiveBili) SearchLive(_ context.Context, _ string, page int) ([]bili.LiveRoom, bool, error) {
	_, hasNext := f.pages[page+1]
	return f.pages[page], hasNext, nil
}

// #1229: MyLive search includes Huya and Douyu alongside Bilibili on page 1
// (live rooms before offline) and pages Bilibili on page 2 without re-querying
// or duplicating Huya/Douyu.
func TestLiveSearchIncludesHuyaAndDouyuWithoutPaginationDuplicates(t *testing.T) {
	var huyaCalls, douyuCalls atomic.Int32

	fb := &fakePagedLiveBili{
		pages: map[int][]bili.LiveRoom{
			1: {{RoomID: 101, Title: "B站赛事一", UName: "B站主播1", AreaName: "英雄联盟", Cover: "//i0.hdslb.com/101.jpg", LiveStatus: 1, Online: 52000}},
			2: {{RoomID: 102, Title: "B站赛事二", UName: "B站主播2", AreaName: "英雄联盟", Cover: "//i0.hdslb.com/102.jpg", LiveStatus: 1, Online: 18000}},
		},
	}
	swap(t, &newBiliService, func(bili.Config) tvBiliService { return fb })
	swap(t, &newLiveHTTPClient, func() *http.Client {
		return &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				u := req.URL.String()
				switch {
				case strings.Contains(u, "search.cdn.huya.com"):
					huyaCalls.Add(1)
					return jsonHTTPResp(map[string]any{
						"response": map[string]any{"1": map[string]any{"docs": []map[string]any{
							{"room_id": 485503, "game_nick": "<em>Doinb</em>", "live_intro": "解说杯训练赛", "game_name": "英雄联盟", "game_screenshot": "https://huyaimg.msstatic.com/485503.jpg", "gameLiveOn": true, "game_activityCount": 230000},
							{"room_id": 999111, "game_nick": "休息虎牙", "live_intro": "明日再战", "game_name": "综合", "gameLiveOn": false},
						}}},
					}), nil
				case strings.Contains(u, "/japi/search/api/searchShow"):
					douyuCalls.Add(1)
					return jsonHTTPResp(map[string]any{
						"error": 0,
						"data": map[string]any{"relateShow": []map[string]any{
							{"rid": 5526219, "nickName": `<em class="keyword">南波儿</em>`, "roomName": "冲王者", "cateName": "英雄联盟", "roomSrc": "https://rpic.douyucdn.cn/5526219.jpg", "hot": "336.8万", "isLive": 1},
						}},
					}), nil
				default:
					return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(""))}, nil
				}
			}),
		}
	})

	c := startCore(t, Config{})

	var page1 struct{ Sections []SearchSection }
	if code := call(t, c, "GET", "/api/v1/search?mode=live&q="+url.QueryEscape("LOL"), nil, &page1); code != http.StatusOK {
		t.Fatalf("search page 1 HTTP %d", code)
	}
	if len(page1.Sections) != 1 {
		t.Fatalf("page 1 sections = %+v", page1.Sections)
	}
	sec1 := page1.Sections[0]
	ids1 := make([]string, 0, len(sec1.Items))
	byID := map[string]MediaCard{}
	for _, it := range sec1.Items {
		if _, dup := byID[it.ID]; dup {
			t.Fatalf("duplicate item on page 1: %q in %+v", it.ID, sec1.Items)
		}
		ids1 = append(ids1, it.ID)
		byID[it.ID] = it
	}
	for _, want := range []string{"bilibili:101", "huya:485503", "huya:999111", "douyu:5526219"} {
		if !slices.Contains(ids1, want) {
			t.Fatalf("page 1 ids = %v, missing %q", ids1, want)
		}
	}
	if ids1[len(ids1)-1] != "huya:999111" {
		t.Fatalf("expected offline huya:999111 last, got order %v", ids1)
	}
	if hy := byID["huya:485503"]; hy.Author != "Doinb" || hy.Badge != "[虎牙] 直播中" || !strings.Contains(hy.Cover, "/api/v1/image?") {
		t.Fatalf("unexpected Huya card: %+v", hy)
	}
	if dyu := byID["douyu:5526219"]; dyu.Author != "南波儿" || dyu.Badge != "[斗鱼] 直播中" || !strings.Contains(dyu.Subtitle, "336.8万人气") {
		t.Fatalf("unexpected Douyu card: %+v", dyu)
	}
	if sec1.NextCursor == "" {
		t.Fatalf("expected non-empty NextCursor for page 2, got %+v", sec1)
	}

	var page2 struct{ Sections []SearchSection }
	q2 := "/api/v1/search?mode=live&q=" + url.QueryEscape("LOL") + "&cursor=" + url.QueryEscape(sec1.NextCursor)
	if code := call(t, c, "GET", q2, nil, &page2); code != http.StatusOK {
		t.Fatalf("search page 2 HTTP %d", code)
	}
	if len(page2.Sections) != 1 {
		t.Fatalf("page 2 sections = %+v", page2.Sections)
	}
	ids2 := make([]string, 0, len(page2.Sections[0].Items))
	for _, it := range page2.Sections[0].Items {
		if _, dup := byID[it.ID]; dup {
			t.Fatalf("page 2 repeated page 1 item %q: %+v", it.ID, page2.Sections[0].Items)
		}
		ids2 = append(ids2, it.ID)
	}
	if !slices.Equal(ids2, []string{"bilibili:102"}) {
		t.Fatalf("page 2 ids = %v, want [bilibili:102]", ids2)
	}
	if huyaCalls.Load() != 1 || douyuCalls.Load() != 1 {
		t.Fatalf("hub search calls huya=%d douyu=%d, want 1/1 (no re-query on page 2)", huyaCalls.Load(), douyuCalls.Load())
	}
}
