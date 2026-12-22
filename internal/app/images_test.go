package app

import (
	"bytes"
	"image"
	"image/png"
	"testing"
)

// A cover fades in the frame it arrives, and shows at once when its element
// is built again later from the cache, as on the way back to a list.
func TestCoverFadesOnlyAsItArrives(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 400, 500)))
	done := make(chan func(), 4)
	im := newImages(func(string) ([]byte, error) { return buf.Bytes(), nil }, func(fn func()) { done <- fn })
	if im.getSized("cover", coverEdge) != nil {
		t.Fatal("returned picture before load")
	}
	(<-done)()
	im.sweep()
	bmp := im.getSized("cover", coverEdge)
	if bmp == nil || im.coverFadeFor(bmp).Duration == -1 {
		t.Fatal("a cover that just arrived shows without fading in")
	}
	for range 3 {
		im.sweep()
	}
	if bmp = im.getSized("cover", coverEdge); im.coverFadeFor(bmp).Duration != -1 {
		t.Fatal("a cover the cache had fades in again")
	}
}
