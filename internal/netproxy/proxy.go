// Package netproxy provides direct HTTP transports and release-mirror
// fallbacks for JuStream.
package netproxy

import (
	"crypto/tls"
	"net"
	"net/http"
	"sync"
	"time"
)

var legacyCipherSuites = sync.OnceValue(func() []uint16 {
	base := tls.CipherSuites()
	out := make([]uint16, 0, len(base)+2)
	for _, cs := range base {
		out = append(out, cs.ID)
	}
	// Legacy CDN and danmaku edges (e.g. Douyu) negotiate TLS 1.2 RSA-GCM
	// suites disabled by Go 1.22+ defaults.
	return append(out,
		tls.TLS_RSA_WITH_AES_128_GCM_SHA256,
		tls.TLS_RSA_WITH_AES_256_GCM_SHA384,
	)
})

// LegacyCipherSuites returns Go's default TLS cipher suites plus TLS 1.2 RSA-GCM
// suites required by legacy live CDN and danmaku edges.
func LegacyCipherSuites() []uint16 {
	return legacyCipherSuites()
}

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
