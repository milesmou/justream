package core

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/tvbox"
)

func TestTVBoxAutoSite(t *testing.T) {
	var hits, hidden atomic.Int32
	slow := make(chan struct{})
	stopped := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/slow":
			close(slow)
			<-r.Context().Done()
			close(stopped)
		case "/empty":
			fmt.Fprint(w, `{"list":[]}`)
		case "/good":
			hits.Add(1)
			select {
			case <-slow:
			case <-r.Context().Done():
				return
			}
			fmt.Fprint(w, `{"list":[{"vod_id":"42","vod_name":"测试","vod_pic":"cover.jpg"}]}`)
		default:
			hidden.Add(1)
			http.Error(w, "hidden", 500)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	a, err := newTVBoxMode(&env{profileDir: dir, cacheDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	m := a.(*tvboxMode)
	defer m.Close()
	cfg := &tvbox.LoadedConfig{}
	for _, key := range []string{"slow", "empty", "good", "hidden"} {
		cfg.Sites = append(cfg.Sites, tvbox.Site{Key: key, Name: key, API: srv.URL + "/" + key, Type: tvbox.SiteCMSJSON})
	}
	cfg.Sites[3].Hide = 1
	m.setConfig("test", cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	site, home, err := m.selectHome(ctx, cfg, "", false)
	if err != nil || site.Key != "good" || len(home.Items) != 1 {
		t.Fatalf("winner %s, %v", site.Key, err)
	}
	select {
	case <-stopped:
	case <-ctx.Done():
		t.Fatal("losing request was not canceled")
	}
	filters := m.libraryFilters(cfg, cfg.Sites, site, home, tvbox.Category{})
	if opt := filters[0].Options[0]; opt.Value != "good" || !strings.Contains(opt.Label, " ms") {
		t.Fatalf("winner not displayed: %+v", opt)
	}
	if got, cached, err := m.selectHome(ctx, cfg, "", false); err != nil || got.Key != "good" || cached != home {
		t.Fatalf("cache miss: %s %v", got.Key, err)
	}
	if hits.Load() != 1 || hidden.Load() != 0 || m.store.LoadState().ActiveSiteKey != "" {
		t.Fatal("extra probes or automatic choice persisted")
	}
	// Do not send a category or pagination cursor to a different site.
	if _, _, err := m.selectHome(ctx, cfg, "empty", true); err == nil {
		t.Fatal("pinned category silently changed site")
	}
	if _, _, err := m.selectHome(ctx, cfg, "good", false); err != nil || m.store.LoadState().ActiveSiteKey != "good" {
		t.Fatal("manual preference was not saved")
	}
	// Remove the previous winner and reuse its key with a different endpoint.
	next := &tvbox.LoadedConfig{Sites: []tvbox.Site{
		{Key: "good", API: srv.URL + "/empty", Type: tvbox.SiteCMSJSON},
		{Key: "backup", API: srv.URL + "/good", Type: tvbox.SiteCMSJSON},
	}}
	m.setConfig("next", next)
	got, _, err := m.selectHome(ctx, next, "", false)
	if err != nil || got.Key != "backup" || m.store.LoadState().ActiveSiteKey != "good" {
		t.Fatalf("failover %s: %v", got.Key, err)
	}
	// An all-failed round must not cache the error or leak a previous choice.
	unavailable := &tvbox.LoadedConfig{Sites: []tvbox.Site{
		{Key: "a", API: srv.URL + "/empty", Type: tvbox.SiteCMSJSON},
		{Key: "b", API: srv.URL + "/empty", Type: tvbox.SiteCMSJSON},
	}}
	m.setConfig("offline", unavailable)
	if _, _, err := m.selectHome(ctx, unavailable, "", false); err == nil {
		t.Fatal("empty sites counted as available")
	}
	m.mu.Lock()
	if m.chosen != "" || len(m.homes) != 0 {
		t.Error("failed round left cached results")
	}
	m.mu.Unlock()
}
