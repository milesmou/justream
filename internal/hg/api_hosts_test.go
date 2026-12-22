package hg

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/beilunyang/openhongguo/sdk"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAPIHostPoolOrderingAndCooldown(t *testing.T) {
	t.Parallel()
	hosts := []string{"a.fqnovel.com", "b.fqnovel.com", "c.fqnovel.com"}
	pool := newAPIHostPool(hosts)
	t0 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	if got := pool.ordered(t0); !slices.Equal(got, hosts) {
		t.Fatalf("initial order = %v, want %v", got, hosts)
	}

	// Failing a cools it down; succeeding b promotes b ahead of untested c.
	pool.recordFailure("a.fqnovel.com", t0)
	pool.recordSuccess("b.fqnovel.com", 400*time.Millisecond, t0.Add(time.Second))
	if got := pool.ordered(t0.Add(2 * time.Second)); !slices.Equal(got, []string{"b.fqnovel.com", "c.fqnovel.com", "a.fqnovel.com"}) {
		t.Fatalf("after fail(a) + ok(b): %v", got)
	}

	// If c proves faster than b, c takes #1.
	pool.recordSuccess("c.fqnovel.com", 120*time.Millisecond, t0.Add(3*time.Second))
	if got := pool.ordered(t0.Add(4 * time.Second)); !slices.Equal(got, []string{"c.fqnovel.com", "b.fqnovel.com", "a.fqnovel.com"}) {
		t.Fatalf("after faster ok(c): %v", got)
	}

	// After cooldown expires, a is eligible again (still behind proven c and b).
	if got := pool.ordered(t0.Add(apiHostCooldown + time.Second)); !slices.Equal(got, []string{"c.fqnovel.com", "b.fqnovel.com", "a.fqnovel.com"}) {
		t.Fatalf("after cooldown expiry: %v", got)
	}
}

func TestRawHTTPTransportParallelGETWinsFastAndCancelsOthers(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var queries []string
	var canceledCount atomic.Int32
	losersDone := make(chan struct{}, 2)

	tr := &rawHTTPTransport{
		client: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				mu.Lock()
				queries = append(queries, r.URL.RawQuery)
				mu.Unlock()
				switch r.URL.Host {
				case "api5-normal-sinfonlinec.fqnovel.com":
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     make(http.Header),
						Body:       io.NopCloser(strings.NewReader(`{"winner":"c"}`)),
					}, nil
				default:
					// Stalled peers must be canceled immediately once c responds.
					<-r.Context().Done()
					if errors.Is(r.Context().Err(), context.Canceled) {
						canceledCount.Add(1)
					}
					losersDone <- struct{}{}
					return nil, r.Context().Err()
				}
			}),
		},
		apiPool:        newAPIHostPool(defaultHGAPIHosts),
		regPool:        newAPIHostPool(defaultHGRegisterHosts),
		attemptTimeout: 5 * time.Second,
	}

	rawQuery := "tab_type=3&b=1%2B2&a=hello"
	reqURL := "https://api5-normal-sinfonlinea.fqnovel.com/reading/bookapi/bookmall/tab/v?" + rawQuery

	start := time.Now()
	resp, err := tr.Do(t.Context(), &sdk.Request{Method: http.MethodGet, URL: reqURL})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("parallel GET failed: %v", err)
	}
	if resp.StatusCode != http.StatusOK || string(resp.Body) != `{"winner":"c"}` {
		t.Fatalf("unexpected resp: status=%d body=%q", resp.StatusCode, resp.Body)
	}
	// Must return immediately without waiting for the 5s attemptTimeout.
	if elapsed > time.Second {
		t.Fatalf("parallel GET waited too long: %v", elapsed)
	}

	// Both stalled peers must have been canceled promptly.
	for range 2 {
		select {
		case <-losersDone:
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for losing peer requests to cancel")
		}
	}
	if canceledCount.Load() != 2 {
		t.Fatalf("canceled losers = %d, want 2", canceledCount.Load())
	}

	mu.Lock()
	for i, q := range queries {
		if q != rawQuery {
			t.Fatalf("attempt %d modified RawQuery: got %q, want %q", i, q, rawQuery)
		}
	}
	mu.Unlock()

	// Winning host c is promoted to #1 in the pool.
	if ordered := tr.apiPool.ordered(time.Now()); ordered[0] != "api5-normal-sinfonlinec.fqnovel.com" {
		t.Fatalf("ordered[0] = %q, want api5-normal-sinfonlinec.fqnovel.com (%v)", ordered[0], ordered)
	}
}

func TestRawHTTPTransportParallelGETAdvancesToSecondWaveOnFirstWaveFailure(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	seen := map[string]int{}

	tr := &rawHTTPTransport{
		client: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				mu.Lock()
				seen[r.URL.Host]++
				mu.Unlock()
				// First 3 hosts fail with 502; wave 2's host succeeds.
				if slices.Contains(defaultHGAPIHosts[:3], r.URL.Host) {
					return &http.Response{
						StatusCode: http.StatusBadGateway,
						Header:     make(http.Header),
						Body:       io.NopCloser(strings.NewReader("bad gateway")),
					}, nil
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader(`{"wave":2}`)),
				}, nil
			}),
		},
		apiPool:        newAPIHostPool(defaultHGAPIHosts),
		attemptTimeout: 200 * time.Millisecond,
	}

	reqURL := "https://api5-normal-sinfonlinea.fqnovel.com/reading/bookapi/bookmall/tab/v?a=1"
	resp, err := tr.Do(t.Context(), &sdk.Request{Method: http.MethodGet, URL: reqURL})
	if err != nil {
		t.Fatalf("wave 2 GET failed: %v", err)
	}
	if resp.StatusCode != http.StatusOK || string(resp.Body) != `{"wave":2}` {
		t.Fatalf("unexpected resp: status=%d body=%q", resp.StatusCode, resp.Body)
	}
}

func TestRawHTTPTransportPOSTStaysSequentialAndRemembersHealthyHost(t *testing.T) {
	t.Parallel()
	var hits []string

	tr := &rawHTTPTransport{
		client: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				hits = append(hits, r.URL.Host)
				if r.URL.Host == "log5-applog-lq.fqnovel.com" {
					return &http.Response{
						StatusCode: http.StatusBadGateway,
						Header:     make(http.Header),
						Body:       io.NopCloser(strings.NewReader("bad gateway")),
					}, nil
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
				}, nil
			}),
		},
		apiPool:        newAPIHostPool(defaultHGAPIHosts),
		regPool:        newAPIHostPool(defaultHGRegisterHosts),
		attemptTimeout: 100 * time.Millisecond,
	}

	reqURL := "https://log5-applog-lq.fqnovel.com/service/2/device_register/"
	resp, err := tr.Do(t.Context(), &sdk.Request{Method: http.MethodPost, URL: reqURL, Body: []byte(`{}`)})
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("POST failed: resp=%+v err=%v", resp, err)
	}
	want := []string{"log5-applog-lq.fqnovel.com", "log3-applog-lf.fqnovel.com"}
	if !slices.Equal(hits, want) {
		t.Fatalf("POST hits = %v, want %v", hits, want)
	}
}

func TestRawHTTPTransportDoesNotRewriteNonPoolHostsOrRetryCanceledContext(t *testing.T) {
	t.Parallel()
	var hits []string
	tr := &rawHTTPTransport{
		client: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				hits = append(hits, r.URL.Host)
				return nil, errors.New("boom")
			}),
		},
		apiPool:        newAPIHostPool(defaultHGAPIHosts),
		attemptTimeout: 50 * time.Millisecond,
	}

	if _, err := tr.Do(t.Context(), &sdk.Request{Method: http.MethodGet, URL: "http://127.0.0.1:9999/test"}); err == nil {
		t.Fatal("expected error for non-pool host")
	}
	if !slices.Equal(hits, []string{"127.0.0.1:9999"}) {
		t.Fatalf("non-pool host hits = %v, want [127.0.0.1:9999]", hits)
	}

	// Caller-canceled context must stop immediately without failing over.
	hits = nil
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := tr.Do(ctx, &sdk.Request{Method: http.MethodGet, URL: "https://api5-normal-sinfonlinea.fqnovel.com/reading/bookapi/bookmall/tab/v"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled ctx err = %v, want context.Canceled", err)
	}
	if len(hits) != 0 {
		t.Fatalf("canceled ctx still made %d requests: %v", len(hits), hits)
	}
}

func TestRawHTTPTransportWarmPoolStaggeredHedgingAvoidsAmplification(t *testing.T) {
	t.Parallel()
	var hits atomic.Int32
	pool := newAPIHostPool(defaultHGAPIHosts)
	// Warm the pool so host 0 is proven healthy and fast.
	pool.recordSuccess(defaultHGAPIHosts[0], 40*time.Millisecond, time.Now())

	tr := &rawHTTPTransport{
		client: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				hits.Add(1)
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
				}, nil
			}),
		},
		apiPool:        pool,
		attemptTimeout: 5 * time.Second,
	}

	resp, err := tr.Do(t.Context(), &sdk.Request{
		Method: http.MethodGet,
		URL:    "https://" + defaultHGAPIHosts[0] + "/reading/bookapi/bookmall/tab/v?a=1",
	})
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("warm GET failed: resp=%+v err=%v", resp, err)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("warm GET issued %d requests, want 1", got)
	}
}
