package netproxy

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestJuStreamReleaseFallsBackThroughMirrorsAndRedirects(t *testing.T) {
	const asset = "https://github.com/milesmou/JuStream/releases/download/v0.2.93/test%20asset.zip"
	const cdn = "https://release-assets.githubusercontent.com/test.zip"
	var got []string
	client := http.Client{Transport: WithReleaseMirror(roundTripFunc(func(req *http.Request) (*http.Response, error) {
		got = append(got, req.URL.String())
		resp := &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("asset"))}
		switch req.URL.Host {
		case "gh-proxy.com":
			resp.StatusCode = http.StatusFound
			resp.Header.Set("Location", cdn)
		case "release-assets.githubusercontent.com":
			resp.StatusCode = http.StatusBadGateway
		case "ghproxy.net":
			resp.Header.Set("Content-Type", "text/html; charset=utf-8")
		}
		return resp, nil
	}))}
	resp, err := client.Get(asset)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	want := []string{"https://gh-proxy.com/" + asset, cdn, "https://ghproxy.net/" + asset, asset}
	if resp.StatusCode != http.StatusOK || !slices.Equal(got, want) {
		t.Fatalf("status = %d, requests = %v, want %v", resp.StatusCode, got, want)
	}
}

func TestJuStreamReleasePassesThroughPrivateRequests(t *testing.T) {
	const asset = "https://github.com/milesmou/JuStream/releases/latest/download/SHA256SUMS"
	for _, header := range []string{"Authorization", "Cookie", "Proxy-Authorization"} {
		req, err := http.NewRequest(http.MethodGet, asset, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set(header, "credential")
		if isJuStreamRelease(req) {
			t.Errorf("request with %s would be forwarded to a mirror", header)
		}
	}
}

func TestReleaseMirrorLeavesOtherURLsAlone(t *testing.T) {
	var got []string
	client := http.Client{Transport: WithReleaseMirror(roundTripFunc(func(req *http.Request) (*http.Response, error) {
		got = append(got, req.URL.String())
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("ok")), Request: req}, nil
	}))}
	resp, err := client.Get("https://example.com/file.zip")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if want := []string{"https://example.com/file.zip"}; !slices.Equal(got, want) {
		t.Fatalf("requests = %v, want %v", got, want)
	}
}

func TestJuStreamReleaseHeaderTimeoutDoesNotLimitDownloadBody(t *testing.T) {
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://github.com/milesmou/JuStream/releases/latest/download/SHA256SUMS", nil)
	if err != nil {
		t.Fatal(err)
	}
	const timeout = 20 * time.Millisecond
	m := &releaseMirror{rt: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}
	if _, err := m.getReleaseFrom(req, "gh-proxy.com", timeout); err == nil || !strings.Contains(err.Error(), "no release response") {
		t.Fatalf("expected header timeout, got %v", err)
	}
	var bodyCtx context.Context
	m.rt = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		bodyCtx = r.Context()
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("asset"))}, nil
	})
	resp, err := m.getReleaseFrom(req, "gh-proxy.com", 5*timeout)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	select {
	case <-bodyCtx.Done():
		t.Fatal("request canceled before the response body was closed")
	case <-time.After(6 * timeout):
	}
	resp.Body.Close()
	if bodyCtx.Err() == nil {
		t.Fatal("closing the response did not cancel its context")
	}
}
