package main

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"douyin/internal/tvbox"
)

type discoveryFetchFunc func(context.Context, string, http.Header, int64) (fetchedDocument, error)

func (f discoveryFetchFunc) Get(ctx context.Context, rawURL string, headers http.Header, limit int64) (fetchedDocument, error) {
	return f(ctx, rawURL, headers, limit)
}

func TestDiscovererFindsSubscriptionsFromGitHubAndBing(t *testing.T) {
	const (
		githubAPI = "https://github.test"
		githubRaw = "https://raw.test"
		bing      = "https://bing.test/search"
	)
	repositoryConfig := `{"sites":[{"key":"repo","name":"Repo","type":1,"api":"https://api.repo.example/vod","searchable":1},{"key":"repo2","name":"Repo 2","type":1,"api":"https://api.repo2.example/vod","searchable":1},{"key":"repo3","name":"Repo 3","type":1,"api":"https://api.repo3.example/vod","searchable":1},{"key":"bad","name":"AV集中淫","type":1,"api":"https://api.bad.example/vod","searchable":1}]}`
	cdnConfig := `{"sites":[{"key":"cdn","name":"CDN","type":1,"api":"https://api.cdn.example/vod","searchable":1}]}`
	fetcher := discoveryFetchFunc(func(_ context.Context, rawURL string, _ http.Header, _ int64) (fetchedDocument, error) {
		switch {
		case strings.HasPrefix(rawURL, githubAPI+"/search/repositories"):
			return fetchedDocument{
				finalURL: rawURL,
				body:     []byte(`{"items":[{"full_name":"owner/repo","default_branch":"main"}]}`),
			}, nil
		case strings.HasPrefix(rawURL, githubAPI+"/repos/owner/repo/git/trees/main"):
			return fetchedDocument{
				finalURL: rawURL,
				body:     []byte(`{"truncated":false,"tree":[{"path":"config.json","type":"blob"},{"path":"README.md","type":"blob"}]}`),
			}, nil
		case rawURL == githubRaw+"/owner/repo/main/config.json":
			return fetchedDocument{finalURL: rawURL, body: []byte(repositoryConfig)}, nil
		case strings.HasPrefix(rawURL, bing+"?"):
			feed := `<rss><channel><item><link>https://pages.test/tvbox-guide</link><description>TVBox config</description></item></channel></rss>`
			return fetchedDocument{finalURL: rawURL, body: []byte(feed)}, nil
		case rawURL == "https://pages.test/tvbox-guide":
			return fetchedDocument{
				finalURL: rawURL,
				body:     []byte(`<a href="https://cdn.test/tvbox.json">配置</a>`),
			}, nil
		case rawURL == "https://cdn.test/tvbox.json":
			return fetchedDocument{finalURL: rawURL, body: []byte(cdnConfig)}, nil
		default:
			return fetchedDocument{}, errors.New("unexpected URL")
		}
	})
	d := &discoverer{
		fetcher:       fetcher,
		parser:        tvbox.New(tvbox.Config{}),
		bingURL:       bing,
		githubAPIURL:  githubAPI,
		githubRawURL:  githubRaw,
		siteValidator: func(context.Context, string) bool { return true },
		maxFetches:    20,
	}
	opt := options{
		discover:      true,
		providers:     "github,bing",
		discoverSites: 4,
		discoverSubs:  5,
		discoverLimit: 20,
		discoverTime:  5 * time.Second,
	}
	result := d.discover(context.Background(), opt)
	if len(result.sites) != 3 || result.report.Sites != 3 {
		t.Fatalf("sites = %+v, report = %+v", result.sites, result.report)
	}
	if len(result.report.Subscriptions) != 2 {
		t.Fatalf("subscriptions = %+v", result.report.Subscriptions)
	}
	for _, subscription := range result.report.Subscriptions {
		if subscription.URL != "" {
			t.Fatalf("URL shown without request: %+v", subscription)
		}
	}
	for _, site := range result.sites {
		if !strings.HasPrefix(site.Key, "net-") || !strings.HasPrefix(site.Name, "网络发现 · ") {
			t.Fatalf("site was not namespaced: %+v", site)
		}
		if strings.Contains(site.Name, "Repo 3") || strings.Contains(site.Name, "AV集中淫") {
			t.Fatalf("per-subscription cap or content filter failed: %+v", site)
		}
	}
}

func TestDiscoveryManifestResolvesDepots(t *testing.T) {
	refs, ok := discoveryManifestURLs(
		`{"urls":[{"name":"child","url":"./child.json"},"https://other.example/list.json"]}`,
		"https://configs.example/tvbox/main.json",
	)
	if !ok || len(refs) != 2 {
		t.Fatalf("refs = %+v, ok = %v", refs, ok)
	}
	if refs[0] != "https://configs.example/tvbox/child.json" ||
		refs[1] != "https://other.example/list.json" {
		t.Fatalf("refs = %+v", refs)
	}
}

func TestDecodeDiscoveryTextBase64(t *testing.T) {
	raw := base64.RawStdEncoding.EncodeToString([]byte(`{"sites":[]}`))
	if got := decodeDiscoveryText(raw); got != `{"sites":[]}` {
		t.Fatalf("decoded = %q", got)
	}
}

func TestPublicAddressFilter(t *testing.T) {
	for _, raw := range []string{
		"127.0.0.1",
		"10.0.0.2",
		"100.64.0.1",
		"169.254.1.1",
		"198.18.0.10",
		"192.168.1.2",
		"224.0.0.1",
	} {
		if isPublicInternetIP(net.ParseIP(raw)) {
			t.Fatalf("%s was treated as public", raw)
		}
	}
	for _, raw := range []string{"8.8.8.8", "1.1.1.1", "2606:4700:4700::1111"} {
		if !isPublicInternetIP(net.ParseIP(raw)) {
			t.Fatalf("%s was treated as private", raw)
		}
	}
	if !isDiscoveryFakeIP(net.ParseIP("198.18.0.13")) || !isDiscoveryFakeIP(net.ParseIP("198.19.2.3")) {
		t.Fatal("fake-IP range was not recognized")
	}
}

func TestAllowedDiscoveredSiteRejectsAdultAndGambling(t *testing.T) {
	for _, name := range []string{"夜夜撸", "成人电影", "澳门赌场", "线上娱乐城"} {
		if allowedDiscoveredSite(tvbox.Site{Name: name}) {
			t.Fatalf("%q was allowed", name)
		}
	}
	for _, name := range []string{"非凡资源", "暴风资源", "电影天堂"} {
		if !allowedDiscoveredSite(tvbox.Site{Name: name}) {
			t.Fatalf("%q was blocked", name)
		}
	}
}

func TestValidateDiscoveryURLRejectsPrivateAndUnusualPorts(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		raw string
		ok  bool
	}{
		{"https://8.8.8.8/config.json", true},
		{"http://8.8.8.8:8080/config.json", true},
		{"http://127.0.0.1/config.json", false},
		{"http://198.18.0.10/config.json", false},
		{"https://8.8.8.8:22/config.json", false},
		{"file:///tmp/config.json", false},
	}
	for _, tc := range cases {
		parsed, err := url.Parse(tc.raw)
		if err != nil {
			t.Fatal(err)
		}
		err = validateDiscoveryURL(ctx, parsed)
		if (err == nil) != tc.ok {
			t.Fatalf("validate %q err = %v, want ok=%v", tc.raw, err, tc.ok)
		}
	}
}

func TestDiscoveryFetchLimit(t *testing.T) {
	fetcher := discoveryFetchFunc(func(context.Context, string, http.Header, int64) (fetchedDocument, error) {
		return fetchedDocument{}, io.EOF
	})
	d := &discoverer{fetcher: fetcher, maxFetches: 1}
	if _, err := d.get(context.Background(), "https://example.com/a", nil, 1024); !errors.Is(err, io.EOF) {
		t.Fatalf("first error = %v", err)
	}
	if _, err := d.get(context.Background(), "https://example.com/b", nil, 1024); !errors.Is(err, errDiscoveryBudget) {
		t.Fatalf("second error = %v", err)
	}
}

func TestSaveUsableSubscriptionsOnlyWritesResolvedSources(t *testing.T) {
	store := tvbox.NewStore(t.TempDir())
	existing, state, err := store.AddSubscription("已有订阅", "https://existing.example/config.json")
	if err != nil {
		t.Fatal(err)
	}
	subscriptions := []discoveredSubscription{
		{Host: "good.example", configURL: "https://good.example/config.json", siteKeys: []string{"net-good"}},
		{Host: "broken.example", configURL: "https://broken.example/config.json", siteKeys: []string{"net-broken"}},
		{Host: "existing.example", configURL: "https://existing.example/config.json", siteKeys: []string{"net-existing"}},
	}
	rep := report{
		Sources: []sourceResult{
			{SiteKey: "net-good", Routes: []routeResult{{Status: "resolved", Resolved: true}}},
			{SiteKey: "net-broken", Routes: []routeResult{{Status: "failed"}}},
			{SiteKey: "net-existing", Routes: []routeResult{{Status: "resolved", Resolved: true}}},
		},
	}
	validated := 0
	result := saveUsableSubscriptions(context.Background(), store, subscriptions, rep, func(context.Context, string) error {
		validated++
		return nil
	})
	if result.Saved != 1 || result.Existing != 1 || result.Skipped != 1 || validated != 1 {
		t.Fatalf("writeback = %+v, validated = %d", result, validated)
	}
	after := store.LoadState()
	if len(after.Subscriptions) != 2 {
		t.Fatalf("subscriptions = %+v", after.Subscriptions)
	}
	if after.ActiveSubID != state.ActiveSubID || after.ActiveSubID != existing.ID {
		t.Fatalf("active subscription changed: before=%s after=%s", state.ActiveSubID, after.ActiveSubID)
	}
	found := false
	for _, subscription := range after.Subscriptions {
		if subscription.URL == "https://good.example/config.json" {
			found = true
		}
	}
	if !found {
		t.Fatalf("usable subscription was not saved: %+v", after.Subscriptions)
	}
}

func TestSaveUsableSubscriptionsRejectsUnloadableConfig(t *testing.T) {
	store := tvbox.NewStore(t.TempDir())
	subscriptions := []discoveredSubscription{{
		Host:      "bad.example",
		configURL: "https://bad.example/config.json",
		siteKeys:  []string{"net-bad"},
	}}
	rep := report{Sources: []sourceResult{{
		SiteKey: "net-bad",
		Routes:  []routeResult{{Status: "resolved", Resolved: true}},
	}}}
	result := saveUsableSubscriptions(context.Background(), store, subscriptions, rep, func(context.Context, string) error {
		return errors.New("load failed")
	})
	if result.Saved != 0 || result.Skipped != 1 || len(result.Errors) != 1 {
		t.Fatalf("writeback = %+v", result)
	}
	if got := len(store.LoadState().Subscriptions); got != 0 {
		t.Fatalf("saved %d subscriptions", got)
	}
}
