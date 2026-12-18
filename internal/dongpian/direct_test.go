package dongpian

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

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
	for _, name := range []string{"Mihomo", "clash-verge", "tun0", "tailscale0", "wg0"} {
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
