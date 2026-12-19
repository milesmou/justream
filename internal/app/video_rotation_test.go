package app

import (
	"image"
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Dragging off the button cancels a pending hold without locking or rotating.

// After a hold toggles lock, dragging out and back in before release must not re-toggle or rotate.

type quadrantVideo struct{ frame *image.RGBA }

func (v quadrantVideo) Next() (ui.VideoFrame, error) { return ui.VideoFrame{Image: v.frame}, nil }
func (quadrantVideo) Rewind() error                  { return nil }

func TestVideoRotationPaintsClockwiseAndFits(t *testing.T) {
	colors := [4]color.RGBA{{R: 255, A: 255}, {G: 255, A: 255}, {B: 255, A: 255}, {R: 255, G: 255, A: 255}}
	frame := image.NewRGBA(image.Rect(0, 0, 40, 80))
	for y := range 80 {
		for x := range 40 {
			frame.SetRGBA(x, y, colors[(y/40)*2+x/20])
		}
	}
	vp, err := ui.NewVideoPlayer(quadrantVideo{frame})
	if err != nil {
		t.Fatal(err)
	}
	defer vp.Close()
	turns := 0
	tt := ui.NewTester(func(c *ui.Context) {
		rotatedVideo(c, vp, turns, ui.Contain).Fill().Fit(ui.Contain)
	}, 320, 180)
	for _, order := range [][4]int{{0, 1, 2, 3}, {2, 0, 3, 1}, {3, 2, 1, 0}, {1, 3, 0, 2}} {
		tt.Frame()
		tt.Frame()
		img := tt.Image()
		for i, pt := range [4]image.Point{{130, 60}, {190, 60}, {130, 120}, {190, 120}} {
			if got := img.RGBAAt(pt.X, pt.Y); got != colors[order[i]] {
				t.Fatalf("%d° at %v = %v, want %v", turns*90, pt, got, colors[order[i]])
			}
		}
		left := img.RGBAAt(20, 70)
		if turns%2 == 1 && left != colors[order[0]] || turns%2 == 0 && left == colors[order[0]] {
			t.Fatalf("%d°: left edge has %v, quadrant has %v", turns*90, left, colors[order[0]])
		}
		turns++
	}
	turns = 1
	tt.SetSize(160, 280)
	tt.Frame()
	tt.Frame()
	if got := tt.Image().RGBAAt(25, 120); got != colors[2] {
		t.Fatalf("after resize: top-left quadrant = %v, want %v", got, colors[2])
	}
}
