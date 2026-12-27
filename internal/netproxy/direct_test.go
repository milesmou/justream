package netproxy

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func okResponse(r *http.Request, body string) *http.Response {
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     make(http.Header),
		Request:    r,
	}
}

func TestDirectTransportRetriesWithFreshBody(t *testing.T) {
	var normalBody, bypassBody string
	normal := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		normalBody = string(b)
		return nil, io.EOF
	})
	bypass := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		bypassBody = string(b)
		return okResponse(r, "ok"), nil
	})
	tr := &directTransport{
		normal: normal,
		bypass: bypass,
		fakeIP: func(context.Context, string) bool { return false },
	}
	req, err := http.NewRequest(http.MethodPost, "https://www.dongpian.ai/v1/test", strings.NewReader("payload"))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if normalBody != "payload" || bypassBody != "payload" {
		t.Fatalf("bodies normal=%q bypass=%q", normalBody, bypassBody)
	}
}

func TestDirectTransportUsesBypassForFakeIP(t *testing.T) {
	normalCalled := false
	normal := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		normalCalled = true
		return nil, errors.New("proxy refused connection")
	})
	bypass := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return okResponse(r, "direct"), nil
	})
	tr := &directTransport{
		normal: normal,
		bypass: bypass,
		fakeIP: func(context.Context, string) bool { return true },
	}
	req, err := http.NewRequest(http.MethodGet, "https://www.dongpian.ai/v1/browse/catalog", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if normalCalled || string(b) != "direct" {
		t.Fatalf("normalCalled=%v body=%q", normalCalled, b)
	}
}

func TestDirectTransportUsesNormalForRealIP(t *testing.T) {
	bypassCalled := false
	normal := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return okResponse(r, "normal"), nil
	})
	bypass := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		bypassCalled = true
		return nil, errors.New("unexpected")
	})
	tr := &directTransport{
		normal: normal,
		bypass: bypass,
		fakeIP: func(context.Context, string) bool { return false },
	}
	req, err := http.NewRequest(http.MethodGet, "https://www.dongpian.ai/v1/browse/catalog", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if bypassCalled {
		t.Fatal("bypass was used for a real IP")
	}
}

func TestDirectTransportAddressSelection(t *testing.T) {
	if !isFakeIP4(net.ParseIP("198.18.0.110")) || !isFakeIP4(net.ParseIP("198.19.1.2")) {
		t.Fatal("fake-IP range not recognized")
	}
	if isFakeIP4(net.ParseIP("192.168.1.122")) || isFakeIP4(net.ParseIP("23.224.2.34")) {
		t.Fatal("real IP treated as fake IP")
	}
	for _, name := range []string{"Mihomo", "clash-verge", "tun0", "tailscale0", "wg0", "vEthernet (WSL)", "VMware Network Adapter VMnet8", "VirtualBox Host-Only Network", "ZeroTier One"} {
		if !isVirtualInterfaceName(name) {
			t.Fatalf("%q should be treated as virtual", name)
		}
	}
	for _, name := range []string{"以太网", "Wi-Fi", "en0", "Ethernet"} {
		if isVirtualInterfaceName(name) {
			t.Fatalf("%q should be treated as physical", name)
		}
	}
}

func TestDirectTransportAllowsNonReplayableBodyOnNormal(t *testing.T) {
	var gotBody string
	bypassCalled := false
	tr := &directTransport{
		normal: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			b, _ := io.ReadAll(r.Body)
			gotBody = string(b)
			return okResponse(r, "streamed"), nil
		}),
		bypass: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			bypassCalled = true
			return nil, errors.New("unexpected bypass")
		}),
		fakeIP: func(context.Context, string) bool { return true },
	}
	req, err := http.NewRequest(http.MethodPost, "https://www.dongpian.ai/upload", io.NopCloser(strings.NewReader("streaming")))
	if err != nil {
		t.Fatal(err)
	}
	req.GetBody = nil
	resp, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatalf("non-replayable POST failed: %v", err)
	}
	resp.Body.Close()
	if gotBody != "streaming" || bypassCalled {
		t.Fatalf("gotBody=%q bypassCalled=%v", gotBody, bypassCalled)
	}
}

func TestFakeIPCacheCachesAndInvalidates(t *testing.T) {
	probes := 0
	cache := &fakeIPCache{
		entries: map[string]fakeIPCacheEntry{},
		probe: func(context.Context, string) bool {
			probes++
			return probes > 1
		},
		now: func() time.Time { return time.Unix(1000, 0) },
	}
	if cache.lookup(t.Context(), "cdn.example.com") {
		t.Fatal("first lookup should be false")
	}
	if cache.lookup(t.Context(), "cdn.example.com") {
		t.Fatal("cached lookup should remain false")
	}
	if probes != 1 {
		t.Fatalf("probes = %d, want 1", probes)
	}
	cache.invalidate("cdn.example.com")
	if !cache.lookup(t.Context(), "cdn.example.com") {
		t.Fatal("post-invalidate lookup should re-probe and return true")
	}
	if probes != 2 {
		t.Fatalf("probes = %d, want 2", probes)
	}
}

func TestDirectTransportNoDoubleBypassAndSkipsLoopback(t *testing.T) {
	bypassCalls := 0
	normalCalls := 0
	tr := &directTransport{
		normal: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			normalCalls++
			return nil, errors.New("normal down")
		}),
		bypass: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			bypassCalls++
			return nil, errors.New("bypass down")
		}),
		fakeIP: func(context.Context, string) bool { return true },
	}
	req, _ := http.NewRequest(http.MethodGet, "https://example.com/a", nil)
	if _, err := tr.RoundTrip(req); err == nil {
		t.Fatal("expected error when both bypass and normal fail")
	}
	if bypassCalls != 1 || normalCalls != 1 {
		t.Fatalf("bypassCalls=%d normalCalls=%d, want 1 and 1", bypassCalls, normalCalls)
	}

	bypassCalls, normalCalls = 0, 0
	for _, raw := range []string{"http://127.0.0.1:8080/x", "http://localhost:8080/x", "http://[::1]:8080/x"} {
		r, _ := http.NewRequest(http.MethodGet, raw, nil)
		_, _ = tr.RoundTrip(r)
	}
	if bypassCalls != 0 || normalCalls != 3 {
		t.Fatalf("loopback/IPv6 bypassCalls=%d normalCalls=%d, want 0 and 3", bypassCalls, normalCalls)
	}
}
