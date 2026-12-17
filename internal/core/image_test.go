package core

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"

	"testing"

	"douyin/internal/hg"

	"github.com/gen2brain/h265/heic"
)

// heicCover is a Hongguo-style HEIF cover: ISO-BMFF with a HEIF brand.
func heicCover(t *testing.T) []byte {
	t.Helper()
	src := image.NewRGBA(image.Rect(0, 0, 32, 48))
	for y := 0; y < 48; y++ {
		for x := 0; x < 32; x++ {
			src.SetRGBA(x, y, color.RGBA{R: uint8(x * 8), G: uint8(y * 5), B: 120, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := heic.Encode(&buf, src, heic.EncodeOptions{}); err != nil {
		t.Fatalf("heic.Encode: %v", err)
	}
	return buf.Bytes()
}

// hgCoverCore serves one Hongguo card whose cover comes back as cover.
func hgCoverCore(t *testing.T, cover []byte) *Core {
	t.Helper()
	srv := fakeCDN(t)
	swap(t, &newHGService, func(hg.Config) (hg.Service, error) {
		return &fakeHGCover{fakeHG{cdn: srv.URL}, cover}, nil
	})
	return startCore(t, Config{})
}

type fakeHGCover struct {
	fakeHG
	cover []byte
}

func (f *fakeHGCover) Image(context.Context, string) ([]byte, error) { return f.cover, nil }

// coverBytes requests a cover route with the given Accept and reads the body.
func coverBytes(t *testing.T, c *Core, cover, accept string) (*http.Response, []byte) {
	t.Helper()
	req, _ := http.NewRequest("GET", cover, nil)
	req.Header.Set("Authorization", "Bearer "+c.Info().Token)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, body
}

func hongguoCardCover(t *testing.T, c *Core) string {
	t.Helper()
	var feed FeedPage
	call(t, c, "GET", "/api/v1/modes/hongguo/feed?channel=recommend", nil, &feed)
	if len(feed.Items) != 1 {
		t.Fatalf("feed = %+v", feed)
	}
	return feed.Items[0].Cover
}

func TestHEIFCoverBrands(t *testing.T) {
	cover := heicCover(t)
	for _, brand := range []string{"heic", "heix", "hevc", "hevx", "heim", "heis", "mif1", "msf1"} {
		copy(cover[8:12], brand)
		if got := hgImageType(cover); got != "image/heic" {
			t.Errorf("%s detected as %q", brand, got)
		}
	}
}

func TestHEIFCoverNegotiation(t *testing.T) {
	trustImageHosts(t)
	cover := heicCover(t)
	c := hgCoverCore(t, cover)
	hongguo := hongguoCardCover(t, c)
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(cover)
	}))
	defer cdn.Close()
	direct := c.env.ImageURL("", cdn.URL+"/cover.heic")
	const basic = "image/webp,image/jpeg,image/png;q=0.9"
	const heif = "image/heic,*/*;q=0.5"
	for _, tc := range []struct {
		name, url, accept, want string
	}{
		{"unsupported", hongguo, basic, "image/jpeg"},
		{"retry", hongguo + "&format=jpeg", heif, "image/jpeg"},
		{"direct", direct, basic, "image/jpeg"},
		{"direct retry", direct + "&format=%20JpG%20", heif, "image/jpeg"},
		{"legacy", hongguo, "", "image/heic"},
		{"supported", hongguo, heif, "image/heic"},
		{"direct supported", direct, "IMAGE/HEIF", "image/heic"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp, body := coverBytes(t, c, tc.url, tc.accept)
			if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != tc.want {
				t.Fatalf("cover: %d %q, want %q", resp.StatusCode, resp.Header.Get("Content-Type"), tc.want)
			}
			if resp.Header.Get("Vary") != "Accept" {
				t.Errorf("Vary = %q, want Accept", resp.Header.Get("Vary"))
			}
			if tc.want == "image/heic" {
				if !bytes.Equal(body, cover) {
					t.Fatal("original HEIC changed")
				}
				return
			}
			img, err := jpeg.Decode(bytes.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			if got := img.Bounds().Size(); got != image.Pt(32, 48) {
				t.Fatalf("JPEG size = %v, want 32x48", got)
			}
		})
	}
}

// A cover that is not HEIF is served as it is, even to a JPEG-only client.
func TestNonHEIFCoverUnchanged(t *testing.T) {
	trustImageHosts(t)
	var jpegIn bytes.Buffer
	if err := jpeg.Encode(&jpegIn, image.NewRGBA(image.Rect(0, 0, 4, 4)), nil); err != nil {
		t.Fatal(err)
	}
	c := hgCoverCore(t, jpegIn.Bytes())

	resp, body := coverBytes(t, c, hongguoCardCover(t, c), "image/webp,image/jpeg,image/png;q=0.9")
	if resp.Header.Get("Content-Type") != "image/jpeg" || !bytes.Equal(body, jpegIn.Bytes()) {
		t.Fatalf("cover: %q, %d bytes", resp.Header.Get("Content-Type"), len(body))
	}
}
