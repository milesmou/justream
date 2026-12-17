package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func click(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("%s: %v; texts %q", label, err, tt.Texts())
	}
	tt.Frame()
}

// dragOver presses the item labeled label and moves the pointer, a step a
// frame, to (x, y), where it stays pressed.
func dragOver(t *testing.T, tt *ui.Tester, label string, x, y float32) {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok {
		t.Fatalf("no %s to drag: %q", label, tt.Texts())
	}
	fx, fy := r.X+r.W/2, r.Y+r.H/2
	tt.Press(fx, fy)
	tt.Frame()
	for k := float32(1); k <= 6; k++ {
		tt.Move(fx+(x-fx)*k/6, fy+(y-fy)*k/6)
		tt.Frame()
	}
}

func dropAt(tt *ui.Tester, x, y float32) {
	tt.Release(x, y)
	tt.Frame()
	tt.Frame()
}

// shot saves what tt shows to DY_SHOT_DIR, for inspection by eye.
func shot(t *testing.T, tt *ui.Tester, name string) {
	dir := os.Getenv("DY_SHOT_DIR")
	if dir == "" {
		return
	}
	img := tt.Image()
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}
