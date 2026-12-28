package tvbox

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestStoreSubscriptionUserAgentPersistence(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	s := NewStore(dir)

	sub, st, err := s.AddSubscriptionWithUA("测试源", "https://sub.example/config.json", "  AptvPlayer/1.4.10  ")
	if err != nil {
		t.Fatalf("AddSubscriptionWithUA: %v", err)
	}
	if sub.UserAgent != "AptvPlayer/1.4.10" || len(st.Subscriptions) != 1 {
		t.Fatalf("sub=%+v st=%+v", sub, st)
	}

	// Plain AddSubscription preserves existing UserAgent.
	again, _, err := s.AddSubscription("测试源2", "https://sub.example/config.json")
	if err != nil {
		t.Fatalf("AddSubscription: %v", err)
	}
	if again.ID != sub.ID || again.UserAgent != "AptvPlayer/1.4.10" {
		t.Fatalf("plain AddSubscription lost UA: %+v", again)
	}

	// Reload from disk.
	reloaded := NewStore(dir).LoadState()
	if len(reloaded.Subscriptions) != 1 || reloaded.Subscriptions[0].UserAgent != "AptvPlayer/1.4.10" {
		t.Fatalf("reloaded state = %+v", reloaded)
	}

	// SetSubscriptionUserAgent updates and clears.
	updated, _, err := s.SetSubscriptionUserAgent(sub.ID, "CustomPlayer/2.0")
	if err != nil || updated.UserAgent != "CustomPlayer/2.0" {
		t.Fatalf("SetSubscriptionUserAgent update: sub=%+v err=%v", updated, err)
	}
	cleared, _, err := s.SetSubscriptionUserAgent(sub.ID, "   ")
	if err != nil || cleared.UserAgent != "" {
		t.Fatalf("SetSubscriptionUserAgent clear: sub=%+v err=%v", cleared, err)
	}
	if got := NewStore(dir).LoadState().Subscriptions[0].UserAgent; got != "" {
		t.Fatalf("cleared UA persisted as %q", got)
	}
}

func TestLoadSubscriptionCustomUserAgent(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var mu sync.Mutex
	seenUA := ""

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seenUA = r.Header.Get("User-Agent")
		mu.Unlock()
		if r.Header.Get("User-Agent") != "SubCustomUA/1.0" {
			http.Error(w, "forbidden ua", http.StatusForbidden)
			return
		}
		fmt.Fprint(w, `{"sites":[{"key":"k","name":"K","type":1,"api":"https://k.example/api.php/provide/vod"}]}`)
	}))
	defer srv.Close()

	c := New(Config{ProfileDir: t.TempDir()})
	cfg, err := c.LoadSubscription(context.Background(), Subscription{URL: srv.URL + "/sub.json", UserAgent: "SubCustomUA/1.0"}, "")
	if err != nil {
		t.Fatalf("LoadSubscription(sub.json): %v", err)
	}
	if len(cfg.Sites) != 1 || cfg.Sites[0].Key != "k" {
		t.Fatalf("sites = %+v", cfg.Sites)
	}
	mu.Lock()
	defer mu.Unlock()
	if seenUA != "SubCustomUA/1.0" {
		t.Fatalf("recorded upstream UA = %q, want SubCustomUA/1.0", seenUA)
	}
}
