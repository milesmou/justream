package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
)

func TestDouyinCaptionClearance(t *testing.T) {
	const epsilon = 0.001 // Adjacent float32 layout edges can differ by a few ULPs.
	for _, tc := range []struct {
		name           string
		width, height  int
		comments, full bool
	}{
		{"wide", 1600, 900, false, false},
		{"narrow", 960, 620, false, false},
		{"comments", 960, 620, true, false},
		{"small", 520, 320, false, false},
		{"minimum", 400, 200, false, false},
		{"chapters", 400, 200, false, false},
		{"fullscreen", 1920, 1080, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := stub("推荐", 1)
			s := p.list[0]
			if tc.name == "chapters" {
				p.authorID = "author"
				s.v.Chapters = []dy.Chapter{{Title: "第一章"}, {At: 30 * time.Second, Title: "第二章"}}
			}
			s.v.Duration = time.Minute
			s.v.Created = time.Now().Add(-time.Minute)
			s.v.Desc = "城市夜景 #旅行 @朋友"
			a := withRoots(&app{pages: []*page{p}})
			if tc.comments {
				a.sheet = &sheet{done: true}
			}
			if tc.full {
				a.setFullScreen(true)
			}
			tt := newTesterSized(a, tc.width, tc.height)
			find := func(label string) ui.Rect {
				t.Helper()
				r, ok := tt.Find(label)
				if !ok || r.H <= 0 || r.W <= 0 {
					t.Fatalf("missing %q", label)
				}
				return r
			}
			check := func(bar string, maxGap float32) {
				t.Helper()
				progress, author, date := find(bar), find("@作者"), find("· 1分钟前")
				tag, mention := find("#旅行"), find("@朋友")
				if author.Y < a.pictureBounds.Y || author.X+author.W > date.X || max(author.Y+author.H, date.Y+date.H) > tag.Y+epsilon || tag.X+tag.W > mention.X {
					t.Fatalf("caption collision: author %+v date %+v tag %+v mention %+v", author, date, tag, mention)
				}
				gap := progress.Y - max(tag.Y+tag.H, mention.Y+mention.H)
				if gap < 0 || gap > maxGap {
					t.Errorf("gap to %s = %.1f, want 0..%.1f", bar, gap, maxGap)
				}
			}
			tt.Frame()
			tt.Advance(time.Second)
			tt.Frame()
			tt.Frame()
			check("进度", 3)
			shot(t, tt, "caption-"+tc.name+".png")
			tt.Advance(controlsHideAfter + time.Second)
			tt.Frame()
			tt.Advance(250 * time.Millisecond)
			tt.Frame()
			if _, ok := tt.Find("@作者"); ok {
				t.Fatal("idle caption should fade with the controls")
			}
			shot(t, tt, "idle-"+tc.name+".png")
			if tc.name == "chapters" {
				s.v.Mix.ID, s.v.Mix.Name = "mix", "城市夜景"
			}
			s.v.Desc += strings.Repeat("\n沿途记录城市街景和夜色", 32)
			tt.Move(a.pictureBounds.X+120, a.pictureBounds.Y+60)
			tt.Advance(time.Second)
			tt.Frame()
			tt.Frame()
			if author := find("@作者"); author.H < 15 {
				t.Errorf("clipped author above collapsed caption: %+v", author)
			}
			if err := tt.Click("展开"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			tt.Frame()
			shot(t, tt, "expanded-"+tc.name+".png")
			author, collapse, bar := find("@作者"), find("收起"), find("进度")
			mention := find("@朋友")
			if tc.name == "chapters" {
				date, mix := find("· 1分钟前"), find("合集：城市夜景")
				if mix.X < date.X+date.W || mix.Y+mix.H > mention.Y+epsilon {
					t.Errorf("collection overlaps caption: %+v", mix)
				}
			}
			if author.Y < a.pictureBounds.Y || author.H < 15 || author.Y+author.H > find("#旅行").Y+epsilon ||
				max(collapse.Y+collapse.H, mention.Y+mention.H) > bar.Y || s.descScroll.MaxY <= 0 {
				t.Fatalf("expanded caption does not fit: author %+v collapse %+v progress %+v", author, collapse, bar)
			}
		})
	}
}

// A narrow window wraps the controls a group at a time: playback keeps the
// bottom line, and 弹幕 stays beside its input. Widened again, the controls
// return to one line.
func TestNarrowControlsWrapByGroup(t *testing.T) {
	for _, width := range []int{400, 640, 960} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			p := stub("推荐", 1)
			p.list[0].v.Duration = 22 * time.Minute
			p.list[0].v.Qualities = []dy.Quality{{Name: "1080P"}, {Name: "720P"}}
			a := withRoots(&app{pages: []*page{p}, theater: true})
			tt := newTesterSized(a, width, 900)
			settle := func() {
				for range 3 {
					tt.Frame()
					tt.Advance(300 * time.Millisecond)
				}
			}
			settle()
			find := func(label string) ui.Rect {
				t.Helper()
				r, ok := tt.Find(label)
				if !ok {
					t.Fatalf("missing %q", label)
				}
				return r
			}
			mid := func(r ui.Rect) float32 { return r.Y + r.H/2 }
			pause, full := find("暂停"), find("全屏")
			chip, field, clear := find("弹幕"), find("弹幕内容"), find("清屏")
			if d := mid(pause) - mid(full); d < -1 || d > 1 {
				t.Errorf("playback split across lines: 暂停 %+v 全屏 %+v", pause, full)
			}
			if d := mid(chip) - mid(field); d < -1 || d > 1 {
				t.Errorf("弹幕 %+v left its input %+v", chip, field)
			}
			if mid(chip) >= mid(pause) || mid(clear) >= mid(pause) {
				t.Errorf("playback should own the bottom line: 暂停 %+v 弹幕 %+v 清屏 %+v", pause, chip, clear)
			}
			tt.SetSize(1600, 900)
			settle()
			if pause, chip, full := find("暂停"), find("弹幕"), find("全屏"); mid(chip) != mid(pause) || mid(full) != mid(pause) {
				t.Errorf("widened controls stay wrapped: 暂停 %+v 弹幕 %+v 全屏 %+v", pause, chip, full)
			}
		})
	}
}
