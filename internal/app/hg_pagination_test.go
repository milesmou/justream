package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
)

func scrollReadingList(tt *ui.Tester, dy float32) {
	tt.Move(160, 170)
	tt.Wheel(160, 170, 0, dy)
	tt.Advance(time.Second)
	tt.Frame()
}

func TestHGFirstCommentPageWaitsForRetry(t *testing.T) {
	for _, tab := range []int{hgCommentTabEpisode, hgCommentTabSeries} {
		hp := &hgPlayer{series: hg.Series{ID: "s"}, episodes: []hg.Episode{{ID: "ep"}}, commentTab: tab}
		hp.epComments = newHGCommentFeed("s", "ep")
		hp.seriesComments = newHGCommentFeed("s", "")
		hp.epComments.err, hp.seriesComments.err = "failed", "failed"
		a := &app{hg: &hgApp{svc: &stubHGService{}, player: hp}}
		tt := ui.NewTester(func(c *ui.Context) { a.hgCommentsDrawerBody(c, a.hg, hp) }, 420, 320)
		tt.Frame()
		if hp.epComments.loading || hp.seriesComments.loading || !tt.HasText("重试") {
			t.Fatalf("tab %d retried on redraw", tab)
		}
	}
}
