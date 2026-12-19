package app

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
)

func TestBiliHistorySearch(t *testing.T) {
	page := bili.HistoryPage{HasMore: true, Next: bili.HistoryCursor{Max: 20}}
	for i := range 20 {
		page.Items = append(page.Items, bili.HistoryItem{Video: bili.Video{
			BVID: fmt.Sprint(i), Title: fmt.Sprintf("Go 入门 %d", i), Owner: bili.Author{Name: "Ben"},
		}})
	}
	target := bili.HistoryItem{Video: bili.Video{BVID: "BV1hs0000002", Title: "Go 进阶", Owner: bili.Author{Name: "Alice"}}, Progress: 75 * time.Second}
	svc := &stubBiliService{loggedIn: true, account: bili.Account{MID: 1},
		historyFn: func(_ context.Context, cursor bili.HistoryCursor) (bili.HistoryPage, error) {
			if cursor.Max == 0 {
				return page, nil
			}
			return bili.HistoryPage{Items: []bili.HistoryItem{target}}, nil
		}}
	a, tt, _ := newBiliTestApp(t, svc)
	a.switchMode(modeBili)
	a.biliOpenMineTab(biliMineTabHistory)
	tt.Frame()
	waitUntil(t, a, tt, "first page", func() bool { return tt.HasText("Go 入门 0") })
	if err := tt.Click("搜索观看历史"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyM)
	tt.Type("gO  aLiCe")
	if a.mode != modeBili || tt.HasText("Go 入门 0") || !tt.HasText("载入历史记录中…") {
		t.Fatalf("unexpected search state: %q", tt.Texts())
	}
	tt.Advance(time.Second)
	waitUntil(t, a, tt, "author match on next page", func() bool { return tt.HasText("Go 进阶") })
	tt.Type(" missing")
	if !tt.HasText("没有匹配的观看记录") {
		t.Fatalf("no empty state: %q", tt.Texts())
	}
	if err := tt.Click("清空搜索"); err != nil || !tt.HasText("Go 入门 0") {
		t.Fatalf("clear: %v, %q", err, tt.Texts())
	}
	tt.Type("Alice")
	if err := tt.Click("Go 进阶"); err != nil {
		t.Fatal(err)
	}
	if bp := a.bili.player; bp == nil || bp.video.BVID != target.Video.BVID || bp.resume != target.Progress {
		t.Fatal("filtered history did not resume the selected video")
	}
}
