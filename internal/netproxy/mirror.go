package netproxy

import (
	"net/http"
)

// WithReleaseMirror tries acceleration mirrors for public JuStream release
// assets. Other URLs are left to the caller's transport unchanged.
func WithReleaseMirror(rt http.RoundTripper) http.RoundTripper {
	return &releaseMirror{rt: rt}
}

type releaseMirror struct {
	rt http.RoundTripper
}

func (m *releaseMirror) RoundTrip(req *http.Request) (*http.Response, error) {
	if isJuStreamRelease(req) {
		return m.getJuStreamRelease(req)
	}
	return m.rt.RoundTrip(req)
}
