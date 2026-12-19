package app

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func chapterRadioStates(tt *ui.Tester) map[string]bool {
	checked := map[string]bool{}
	for _, node := range tt.AccessAll() {
		if node.Role == ui.RoleMenuItemRadio {
			checked[node.Name] = node.Checked
		}
	}
	return checked
}

func findAccessNode(tt *ui.Tester, name string) (ui.AccessInfo, bool) {
	for _, node := range tt.AccessAll() {
		if node.Name == name {
			return node, true
		}
	}
	return ui.AccessInfo{}, false
}

func requireAccessNode(t *testing.T, tt *ui.Tester, name string) ui.AccessInfo {
	t.Helper()
	node, ok := findAccessNode(tt, name)
	if !ok {
		t.Fatalf("accessibility node %q not found", name)
	}
	return node
}

func pngBytes(w, h int) []byte {
	var buf bytes.Buffer
	_ = png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h)))
	return buf.Bytes()
}

func samplePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, color.RGBA{R: 200, G: 100, B: 60, A: 255})
		}
	}
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func solidPNG(c color.RGBA) ([]byte, error) {
	m := image.NewRGBA(image.Rect(0, 0, 120, 160))
	for y := range 160 {
		for x := range 120 {
			m.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	err := png.Encode(&buf, m)
	return buf.Bytes(), err
}

func clickScrolled(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	for range 40 {
		err := tt.Click(label)
		if err == nil {
			return
		}
		msg := err.Error()
		if !strings.Contains(msg, "no visible area") && !strings.Contains(msg, "outside the window") {
			t.Fatalf("click %s: %v", label, err)
		}
		dy := float32(120)
		if r, ok := tt.Find(label); ok && r.Y < 300 {
			dy = -120
		}
		tt.Scroll(600, 360, 0, dy)
		tt.Advance(100 * time.Millisecond)
		tt.Frame()
	}
	t.Fatalf("could not scroll %q into view", label)
}

var testViewMu sync.Mutex

// testInactiveMode models starting outside Hongguo without initializing one of
// the other real product modes just to set up a transition.
const testInactiveMode appMode = ^appMode(0)

func newTesterSized(a *app, width, height int) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		testViewMu.Lock()
		defer testViewMu.Unlock()
		a.view(c)
	}, width, height)
}

// newPlayerKeyTester gives the app an active retained-mode player while
// rendering only the global player shortcuts under test.
func newPlayerKeyTester(a *app, width, height int) *ui.Tester {
	a.mode = modeBili
	if a.bili == nil {
		a.bili = &biliApp{}
	}
	a.bili.stack = []*biliPage{{kind: biliPagePlayer}}
	return ui.NewTester(func(c *ui.Context) {
		a.playerKeys(c, false, false)
	}, width, height)
}

func newPipTester(a *app, width, height int) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		testViewMu.Lock()
		defer testViewMu.Unlock()
		a.pipView(c)
	}, width, height)
}

func newTester(a *app) *ui.Tester {
	return newTesterSized(a, 1100, 760)
}

// cleanupTestApp drains debounced settings and file writers before t.TempDir
// removes the directory. Mode-specific close hooks registered after this run
// first and get the opportunity to flush their own stores.
func cleanupTestApp(t *testing.T, a *app) {
	t.Helper()
	t.Cleanup(func() {
		a.hgClose()
		a.biliClose()
		a.rrClose()
		a.tvClose()
		a.liveClose()
		if a.hub != nil {
			_ = a.hub.Flush()
		}
		_ = a.flushSettings()
		a.flushDiskWriters()
	})
}

func useConfigHome(t *testing.T) string {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AppData", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	return home
}

func useDownloads(t *testing.T, dir string) {
	old := downloadsDir
	downloadsDir = func() (string, error) { return dir, nil }
	t.Cleanup(func() { downloadsDir = old })
}

func drainPostedUntil(t *testing.T, a *app, timeout time.Duration, until func() bool) {
	t.Helper()
	deadline := time.After(timeout)
	for !until() {
		select {
		case fn := <-a.posted:
			fn()
		case <-deadline:
			t.Fatal("timed out waiting for background condition")
		}
	}
}

func drain(t *testing.T, a *app, want func() bool) {
	t.Helper()
	for deadline := time.After(5 * time.Second); !want(); {
		select {
		case fn := <-a.posted:
			fn()
		case <-deadline:
			t.Fatal("timed out")
		}
	}
}

type startupTransport func(*http.Request) (*http.Response, error)

func (f startupTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

type still struct{}

func (still) Next() (ui.VideoFrame, error) {
	return ui.VideoFrame{Image: image.NewRGBA(image.Rect(0, 0, 4, 4))}, nil
}

func (still) Rewind() error { return nil }

func solidCover(c color.RGBA) *picture {
	img := image.NewRGBA(image.Rect(0, 0, 90, 160))
	for i := range img.Pix {
		img.Pix[i] = []uint8{c.R, c.G, c.B, 255}[i%4]
	}
	return &picture{bmp: ui.NewBitmap(img)}
}

var (
	red  = color.RGBA{255, 0, 0, 255}
	blue = color.RGBA{0, 0, 255, 255}
)

func isRed(c color.RGBA) bool  { return c.R > 200 && c.B < 60 }
func isBlue(c color.RGBA) bool { return c.B > 200 && c.R < 60 }
