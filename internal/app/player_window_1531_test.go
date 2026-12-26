package app

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
	livepkg "douyin/internal/live"
)

// #1531: a separate video window has one row at its top, not Windows' title
// bar over its own: the window's buttons share the row, nothing in it lies
// under them, and full screen gives their room back.
func TestPlayerWindows1531OneTopRow(t *testing.T) {
	var opts mygo.WindowOptions
	hidePlayerTitleBar(&opts, 44)
	if opts.TitleBarStyle != mygo.TitleBarHidden || opts.TitleBarHeight != 44 || opts.Frameless {
		t.Fatalf("window options %+v", opts)
	}

	check := func(t *testing.T, name string, tt *ui.Tester, w, barH float32, labels ...string) {
		t.Helper()
		for _, os := range []struct {
			name string
			bar  ui.TitleBar
		}{
			{"windows", ui.TitleBar{Height: barH, Right: 138, Bottom: barH}},
			{"mac", ui.TitleBar{Height: barH, Left: 68, Bottom: barH/2 + 7}},
			{"full", ui.TitleBar{}},
		} {
			tt.SetTitleBar(os.bar)
			tt.Frame()
			shot(t, tt, fmt.Sprintf("1531-%s-%s-%v.png", name, os.name, w))
			for _, label := range labels {
				r, ok := tt.Find(label)
				if !ok {
					t.Fatalf("%s: no %q: %q", os.name, label, tt.Texts())
				}
				if r.Y < 0 || r.Y+r.H > barH || r.X < os.bar.Left || r.X+r.W > w-os.bar.Right {
					t.Errorf("%s: %q at %+v is off the row or under the window's buttons", os.name, label, r)
				}
			}
		}
	}

	t.Run("bili", func(t *testing.T) {
		a, tt, _ := newBiliTestApp(t, newBiliPlaylistTestService(nil, nil, nil))
		a.setBiliWindowMode(biliWindowModeMulti)
		a.switchMode(modeBili)
		tt.Frame()
		v := makeBiliTestVideos("win", 1)[0]
		a.biliOpenVideo(bili.Video{BVID: v.BVID, AID: v.AID, Title: v.Title})
		waitUntil(t, a, tt, "a window", func() bool { return len(a.bili.windows) == 1 })
		bw := a.bili.windows[0]
		for _, w := range []int{1180, biliMinWidth} {
			wt := newBiliWinTester(bw, w, 720)
			waitMultiWin(t, a, []*ui.Tester{tt, wt}, "playing", func() bool { return bw.player != nil && bw.player.pl.vp != nil })
			check(t, "bili", wt, float32(w), biliWindowBarH, "置顶")
		}
		// 网页全屏 has no row: the picture's own title line makes the room.
		bw.toggleTheater()
		wt := newBiliWinTester(bw, 1180, 720)
		wt.SetTitleBar(ui.TitleBar{Height: biliWindowBarH, Left: 68, Bottom: 29})
		wt.Move(500, 300)
		wt.Frame()
		if r, ok := wt.Find("退出网页全屏"); !ok || r.X < 68 {
			t.Errorf("网页全屏's back button at %+v, shown %v", r, ok)
		}
	})

	t.Run("live", func(t *testing.T) {
		env := newMyLiveTestEnv(t)
		env.a.switchMode(modeLive)
		lw := env.a.liveOpenRoomInWindow(livepkg.PlatformHuya, "669", "", "", "", "")
		env.settle()
		for _, w := range []int{1080, liveMinWidth} {
			tt := ui.NewTester(lw.view, w, 680)
			check(t, "live", tt, float32(w), liveWindowBarH, "收回主窗口", "置顶")
			// Windows' own ✕ is there: no second one beside it.
			tt.SetTitleBar(ui.TitleBar{Height: liveWindowBarH, Right: 138, Bottom: liveWindowBarH})
			if _, ok := tt.Find("关闭窗口"); ok {
				t.Error("two close buttons side by side")
			}
		}
	})
}
