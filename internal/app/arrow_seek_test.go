package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestArrowSeekTiers(t *testing.T) {
	for ms, seconds := range map[int]int{0: 10, 299: 10, 300: 20, 1900: 100, 2100: 130, 2500: 190, 5900: 700, 6100: 760} {
		if got := arrowOffset(time.Duration(ms) * time.Millisecond); got != time.Duration(seconds)*time.Second {
			t.Errorf("%dms: got %v, want %ds", ms, got, seconds)
		}
	}
}

func TestArrowSeekRelease(t *testing.T) {
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	bp := a.bili.player
	waitUntil(t, a, tt, "video ready", func() bool { return bp.pl.vp != nil && !bp.loading })
	fp := bp.pl.vp.(*fakeHGVideoPlayer)
	fp.mu.Lock()
	fp.pos, fp.dur = 30*time.Second, time.Minute
	fp.mu.Unlock()
	for _, tc := range []struct {
		key     ui.Key
		preview string
		target  time.Duration
	}{
		{ui.KeyRight, "+20s → 00:50", 50 * time.Second},
		{ui.KeyLeft, "-20s → 00:30", 30 * time.Second},
	} {
		n := len(fp.seekLog())
		tt.KeyDown(tc.key)
		tt.Frame()
		tt.Advance(150 * time.Millisecond)
		tt.KeyRepeat(0, tc.key)
		tt.Advance(200 * time.Millisecond)
		tt.Frame()
		if len(fp.seekLog()) != n || a.rate() != 1 || !tt.HasText(tc.preview) {
			t.Fatalf("held %v: seeks=%v rate=%g want %s, got %q", tc.key, fp.seekLog(), a.rate(), tc.preview, tt.Texts())
		}
		tt.KeyUp(tc.key)
		tt.Frame()
		tt.Frame()
		if len(fp.seekLog()) != n+1 || fp.Position() != tc.target || tt.HasText(tc.preview) {
			t.Fatalf("released %v: seeks=%v want %v", tc.key, fp.seekLog(), tc.target)
		}
	}
}

func TestArrowSeekPip(t *testing.T) {
	a, main := biliPipApp(t)
	a.setPip(true)
	pip := newPipTester(a, 360, 200)
	pip.Frame()
	fp := a.bili.player.pl.vp.(*fakeHGVideoPlayer)
	n := len(fp.seekLog())
	pip.KeyDown(ui.KeyRight)
	pip.Advance(350 * time.Millisecond)
	main.Frame()
	pip.Frame()
	if len(fp.seekLog()) != n || !pip.HasText("+20s → 00:30") {
		t.Fatalf("PiP preview: seeks=%v texts=%q", fp.seekLog(), pip.Texts())
	}
	pip.KeyUp(ui.KeyRight)
	pip.Frame()
	if len(fp.seekLog()) != n+1 || fp.Position() != 30*time.Second {
		t.Fatalf("PiP release: seeks=%v", fp.seekLog())
	}
}

func TestArrowSeekCancelledOnPlayerChange(t *testing.T) {
	var h arrowSeek
	owner := new(int)
	var offset time.Duration
	tt := ui.NewTester(func(c *ui.Context) {
		timeline := arrowTimeline{owner, 10 * time.Second, time.Minute}
		c.OnShortcut(0, ui.KeyRight, func() { h.press(c, ui.KeyRight, 1, false, timeline) })
		if h.owner != nil {
			offset = h.update(c, timeline)
		}
	}, 800, 450)
	tt.Frame()
	tt.KeyDown(ui.KeyRight)
	tt.Advance(time.Second)
	if h.offset == 0 {
		t.Fatal("missing preview")
	}
	owner = new(int)
	tt.KeyUp(ui.KeyRight)
	tt.Frame()
	if offset != 0 || h.owner != nil {
		t.Fatal("sought a different video")
	}
}
