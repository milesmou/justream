package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
)

func TestVideoControlBounds(t *testing.T) {
	for _, tc := range []struct {
		width, height int
		comments      bool
	}{{400, 200, false}, {520, 320, false}, {960, 620, true}, {960, 620, false}, {1100, 620, true}, {1440, 620, false}, {1920, 900, false}} {
		t.Run(fmt.Sprintf("%d-comments-%t", tc.width, tc.comments), func(t *testing.T) {
			p := stub("推荐", 1)
			p.authorID = "author"
			s := p.list[0]
			s.v.Duration = 260 * time.Second
			s.v.Desc = "城市夜景 #旅行"
			s.v.Chapters = []dy.Chapter{{Title: "第一章"}, {At: time.Minute, Title: "第二章"}}
			a := withRoots(&app{pages: []*page{p}, volume: 1})
			a.ext.scanned = true
			if tc.comments {
				a.sheet = &sheet{done: true}
			}
			tt := newTesterSized(a, tc.width, tc.height)
			tt.Frame()
			tt.Advance(time.Second)
			tt.Frame()
			tt.Frame()
			shot(t, tt, fmt.Sprintf("controls-%d-%t.png", tc.width, tc.comments))
			bar, ok := tt.Find("进度")
			if !ok {
				t.Fatal("missing progress bar")
			}
			stage := a.pictureBounds
			buttons := map[string]ui.Rect{}
			theater := onOff(a.theater, "退出网页全屏", "网页全屏")
			for _, label := range []string{"暂停", "00:00 / 04:20", "弹幕", "弹幕设置", "弹幕内容", "发送弹幕", "章节要点", "下一章", "连播", "倒序", "清屏", "清晰度：智能", "画面：适应", "字幕：字幕", "倍速：倍速", "稍后再看", "小窗", "隐身模式", "外部播放", "静音", theater, "旋转画面", "全屏"} {
				r, ok := tt.Find(label)
				if label == "退出网页全屏" {
					for _, node := range tt.AccessAll() {
						if node.Name == label && node.Bounds.Y > bar.Y {
							r = node.Bounds
						}
					}
				}
				if !ok || r.W <= 0 || r.H <= 0 {
					t.Errorf("missing %s", label)
					continue
				}
				if r.X < stage.X || r.X+r.W > stage.X+stage.W || r.Y < bar.Y+bar.H || r.Y+r.H > stage.Y+stage.H {
					t.Errorf("%s at %+v outside stage %+v below progress %+v", label, r, stage, bar)
				}
				for other, b := range buttons {
					if r.X < b.X+b.W && r.X+r.W > b.X && r.Y < b.Y+b.H && r.Y+r.H > b.Y {
						t.Errorf("%s %+v overlaps %s %+v", label, r, other, b)
					}
				}
				buttons[label] = r
			}
			for _, label := range []string{"静音", theater, "旋转画面", "全屏"} {
				if r := buttons[label]; r.Y+1 < buttons["暂停"].Y || r.Y > buttons["暂停"].Y+1 {
					t.Errorf("%s is not on the playback row", label)
				}
			}
			if r, ok := tt.Find("作者主页"); !a.theater && (!ok || r.Y < stage.Y || r.H < r.W) {
				t.Errorf("author avatar clipped at %+v", r)
			}
			if tc.comments {
				tt.Move(bar.X+bar.W/2, bar.Y+bar.H/2)
				tt.Advance(controlsHideAfter + time.Second)
				tt.Frame()
				tt.Advance(time.Second)
				if err := tt.Click("连播"); err != nil || !a.autoNext {
					t.Fatalf("wrapped row did not stay clickable: %v", err)
				}
			}
			if tc.width == 1920 && stage.Y+stage.H-bar.Y != 62 {
				t.Errorf("wide bar height = %v", stage.Y+stage.H-bar.Y)
			}
		})
	}
}
