package netproxy

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
)

// releaseHost and releasePath are where MyDouyin publishes its signed
// release files (Cloudflare R2). Some mainland networks reset or blackhole
// connections to it (#87, #446), so a GET of a known file that stalls, fails,
// or returns an HTTP 4xx/5xx status is tried again on GitHub, where every
// release is published too. Signatures and SHA-256 sums are checked by the
// callers, so the file's origin does not matter.
const (
	releaseHost          = "dl.imclawd.tech"
	releasePath          = "/mydouyin/"
	primaryHeaderTimeout = 5 * time.Second
	primaryCooldown      = time.Minute
)

// releaseMirrors maps a file name prefix to the GitHub repository whose
// latest release carries the same file.
var releaseMirrors = []struct{ prefix, repo string }{
	{"update-", "milesmou/JuStream"},
	{"mydouyin-", "milesmou/JuStream"},
	{"SHA256SUMS", "milesmou/JuStream"}, // the TV's update check (#304)
	{"tvbox-engine", "margbug01/xiugou-tv"},
}

// WithReleaseMirror tries acceleration mirrors for public JuStream release
// assets and retains the legacy R2 fallback for older release URLs.
func WithReleaseMirror(rt http.RoundTripper) http.RoundTripper {
	return &releaseMirror{rt: rt}
}

type releaseMirror struct {
	rt               http.RoundTripper
	skipPrimaryUntil atomic.Int64
}

func (m *releaseMirror) RoundTrip(req *http.Request) (*http.Response, error) {
	if isJuStreamRelease(req) {
		return m.getJuStreamRelease(req)
	}
	if req.Method != http.MethodGet || req.Context().Err() != nil {
		return m.rt.RoundTrip(req)
	}
	alt := githubMirror(req.URL)
	if alt == nil {
		return m.rt.RoundTrip(req)
	}
	noCache := isMutableReleaseManifest(req.URL)
	if time.Now().UnixNano() < m.skipPrimaryUntil.Load() {
		return m.roundTripMirror(req, alt, noCache)
	}
	timeout := primaryHeaderTimeout
	if deadline, ok := req.Context().Deadline(); ok {
		if half := time.Until(deadline) / 2; half > 0 && half < timeout {
			timeout = half
		}
	}
	primaryCtx, cancelPrimary := context.WithCancel(req.Context())
	timer := time.AfterFunc(timeout, cancelPrimary)
	primaryReq := req.Clone(primaryCtx)
	if noCache {
		setNoCacheHeaders(primaryReq)
	}
	resp, err := m.rt.RoundTrip(primaryReq)
	timer.Stop()
	if err == nil && primaryCtx.Err() == nil && resp.StatusCode < http.StatusBadRequest {
		resp.Body = cancelOnCloseBody{ReadCloser: resp.Body, cancel: cancelPrimary}
		return resp, nil
	}
	cancelPrimary()
	if req.Context().Err() != nil {
		return resp, err
	}
	if err != nil || resp.StatusCode >= http.StatusInternalServerError {
		m.skipPrimaryUntil.Store(time.Now().Add(primaryCooldown).UnixNano())
	}
	if resp != nil && resp.Body != nil {
		resp.Body.Close()
	}
	return m.roundTripMirror(req, alt, noCache)
}

func (m *releaseMirror) roundTripMirror(req *http.Request, alt *url.URL, noCache bool) (*http.Response, error) {
	r := req.Clone(req.Context())
	r.URL, r.Host = alt, ""
	if noCache {
		setNoCacheHeaders(r)
	}
	return m.rt.RoundTrip(r)
}

func setNoCacheHeaders(req *http.Request) {
	req.Header.Set("Cache-Control", "no-cache")
	req.Header.Set("Pragma", "no-cache")
}

func isMutableReleaseManifest(u *url.URL) bool {
	if u.Host != releaseHost || !strings.HasPrefix(u.Path, releasePath) {
		return false
	}
	name := strings.TrimPrefix(u.Path, releasePath)
	return name == "SHA256SUMS" || (strings.HasPrefix(name, "update-") && strings.HasSuffix(name, ".json"))
}

type cancelOnCloseBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b cancelOnCloseBody) Close() error {
	err := b.ReadCloser.Close()
	b.cancel()
	return err
}

func githubMirror(u *url.URL) *url.URL {
	if u.Host != releaseHost || !strings.HasPrefix(u.Path, releasePath) {
		return nil
	}
	name := strings.TrimPrefix(u.Path, releasePath)
	if name == "" || strings.Contains(name, "/") {
		return nil
	}
	for _, m := range releaseMirrors {
		if strings.HasPrefix(name, m.prefix) {
			return &url.URL{Scheme: "https", Host: "github.com", Path: "/" + m.repo + "/releases/latest/download/" + name}
		}
	}
	return nil
}
