// Package netproxy provides direct HTTP transports and release-mirror
// fallbacks for JuStream.
package netproxy

import (
	"net"
	"net/http"
	"sync"
	"time"
)

// NewTransport builds a direct http.Transport tuned for API and media traffic.
// Callers that need to customize transport fields (TLSClientConfig, DialContext,
// etc.) should use NewTransport; callers that only need standard direct HTTP
// pooling should use SharedTransport or SharedClient.
func NewTransport() *http.Transport {
	return &http.Transport{
		Proxy: nil,
		DialContext: (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     true,
		ResponseHeaderTimeout: 20 * time.Second,
		MaxIdleConns:          32,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       60 * time.Second,
	}
}

var sharedTransport = sync.OnceValue(func() *http.Transport {
	tr := NewTransport()
	tr.MaxIdleConns = 64
	return tr
})

// SharedTransport returns a process-wide pooled direct http.Transport for
// standard API, WebDAV, and media requests. Callers must not mutate it.
func SharedTransport() *http.Transport {
	return sharedTransport()
}

// SharedClient returns an http.Client backed by SharedTransport with the given
// timeout (0 disables client-level timeouts, relying on request contexts).
func SharedClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Transport: SharedTransport(),
		Timeout:   timeout,
	}
}
