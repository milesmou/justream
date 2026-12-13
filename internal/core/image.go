package core

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"douyin/internal/netproxy"
	"github.com/gen2brain/h265/heic"
	"golang.org/x/image/draw"
)

// imageReferer is the Referer each built-in site's image CDN wants; plugins
// configure theirs via Manifest.Network.ImageReferer.
var imageReferer = map[Mode]string{
	ModeBili:     "https://www.bilibili.com/",
	ModeDouyin:   "https://www.douyin.com/",
	ModeTikTok:   "https://www.tiktok.com/",
	ModeFanqie:   "https://fanqienovel.com/",
	ModeXimalaya: "https://www.ximalaya.com/",
}

const maxImageBytes = 12 << 20

// imageClient fetches covers the modes leave to the plain fetch directly.
var imageClient = &http.Client{Timeout: 20 * time.Second, Transport: netproxy.NewTransport()}

// image is GET /api/v1/image: the mode fetches a cover it guards, else a
// plain GET with its site's Referer. Both paths negotiate HEIC before caching.
func (c *Core) image(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	raw := q.Get("url")
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		writeError(w, errBadRequest("图片地址无效"))
		return
	}
	w.Header().Add("Vary", "Accept")
	m, _ := c.parseMode(q.Get("source"))
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if m != "" {
		if a, err := c.mode(m); err == nil {
			data, ct, ok, err := a.Image(ctx, raw)
			if err != nil {
				writeError(w, asError(err))
				return
			}
			if ok {
				data, ct = maybeTranscodeHEIC(r, ct, data)
				writeImage(w, ct, data)
				return
			}
		}
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 12) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	ref := imageReferer[m]
	if pm, ok := c.pluginManifest(m); ok {
		ref = strings.TrimSpace(pm.Network.ImageReferer)
	}
	if ref != "" {
		req.Header.Set("Referer", ref)
	}
	resp, err := imageClient.Do(req)
	if err != nil {
		writeError(w, ErrUpstream(err))
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		writeError(w, &Error{Status: http.StatusBadGateway, Code: "upstream", Message: "图片加载失败：" + resp.Status, Action: ActionRetry})
		return
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes))
	if err != nil {
		writeError(w, ErrUpstream(err))
		return
	}
	data, ct := maybeTranscodeHEIC(r, resp.Header.Get("Content-Type"), data)
	writeImage(w, ct, data)
}

func writeImage(w http.ResponseWriter, ct string, data []byte) {
	if ct == "" {
		ct = http.DetectContentType(data)
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	_, _ = w.Write(data)
}

func maybeTranscodeHEIC(r *http.Request, ct string, data []byte) ([]byte, string) {
	if strings.EqualFold(ct, "image/heic") || strings.EqualFold(ct, "image/heif") || hgImageType(data) == "image/heic" {
		ct = "image/heic"
		if !acceptsHEIF(r) {
			if jpg := heicToJPEG(data); jpg != nil {
				return jpg, "image/jpeg"
			}
		}
	}
	return data, ct
}

// An explicit retry overrides Accept. Legacy clients without Accept keep the original.
func acceptsHEIF(r *http.Request) bool {
	format := strings.TrimSpace(r.URL.Query().Get("format"))
	if strings.EqualFold(format, "jpeg") || strings.EqualFold(format, "jpg") {
		return false
	}
	accept := strings.ToLower(r.Header.Get("Accept"))
	return accept == "" || strings.Contains(accept, "image/heic") || strings.Contains(accept, "image/heif")
}

// maxCoverPixels bounds the picture heicToJPEG decodes, 64 MB as RGBA, as
// decodeNativeImage bounds the desktop's: the core runs on the TV.
const maxCoverPixels = 16 << 20

// heicToJPEG re-encodes a HEIC cover as JPEG, or returns nil when it does not
// decode, and the route serves the original bytes as before.
func heicToJPEG(data []byte) []byte {
	cfg, err := heic.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > maxCoverPixels {
		return nil
	}
	img, err := heic.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	// Decode gives NRGBA; jpeg encodes RGBA without going through At per pixel.
	b := img.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Copy(rgba, image.Point{}, img, b, draw.Src, nil)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, rgba, &jpeg.Options{Quality: 82}); err != nil {
		return nil
	}
	return buf.Bytes()
}
