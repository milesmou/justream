package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"douyin/internal/media"
	"douyin/internal/plugin"
)

func TestDongpianProbesDirectLinesConcurrently(t *testing.T) {
	t.Parallel()
	slowStarted := make(chan struct{})
	slowCanceled := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "bytes=0-1023" || r.Header.Get("Referer") != "https://www.dongpian.ai/" {
			t.Error("probe did not send the expected request headers")
		}
		switch r.URL.Path {
		case "/slow":
			close(slowStarted)
			<-r.Context().Done()
			close(slowCanceled)
		case "/fast":
			// This line can only respond while the slow line is in flight.
			select {
			case <-slowStarted:
				w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
				fmt.Fprint(w, "#EXTM3U\n")
			case <-r.Context().Done():
			}
		default:
			t.Errorf("unexpected probe of %s", r.URL.Path)
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	lines := []plugin.LineOption{
		{ID: "current", URL: srv.URL + "/current"},
		{ID: "official", URL: srv.URL + "/official", ResolveRequired: true},
		{ID: "watermark", ProviderID: "xinlang", URL: srv.URL + "/ad"},
		{ID: "slow", URL: srv.URL + "/slow"},
		{ID: "slow-alias", URL: srv.URL + "/slow"},
		{ID: "fast", URL: srv.URL + "/fast"},
	}
	winner, ok := fastestDongpianLine(context.Background(), lines, lines[0].URL, media.StreamOptions{
		Client: srv.Client(), Headers: map[string]string{"Referer": "https://www.dongpian.ai/"},
	})
	if !ok || winner.ID != "fast" {
		t.Fatalf("winner = %q, ok = %v; want fast", winner.ID, ok)
	}
	select {
	case <-slowCanceled:
	case <-time.After(3 * time.Second):
		t.Fatal("the slow probe was not canceled")
	}
}

func TestDongpianDisablingAdsPrunesOpenMenuAndCache(t *testing.T) {
	ad := plugin.LineOption{ProviderID: "xinlang", URL: "https://example.org/ad"}
	clean := plugin.LineOption{ProviderID: "mgzy", URL: "https://example.org/clean"}
	pl := &pluginPlayer{}
	p := &pluginApp{id: "dongpian", player: pl}
	a := &app{plugins: map[string]*pluginApp{"dongpian": p}, allowAdSources: true}
	pl.stream.Lines = []plugin.LineOption{ad, clean}
	pl.setLines(p, pl.stream.Lines)
	pl.cacheResolvedLine("ticket", ad)
	a.setAllowAdSources(false)
	if len(pl.lines) != 1 || pl.lines[0] != clean || len(pl.stream.Lines) != 1 || len(pl.resolvedLines) != 0 {
		t.Fatalf("stale menu or cache: %+v, %+v, %+v", pl.lines, pl.stream.Lines, pl.resolvedLines)
	}
}
