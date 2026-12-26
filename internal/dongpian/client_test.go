package dongpian

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/tvbox"
)

func verifySignedRequest(r *http.Request, secret string) error {
	if got := r.Header.Get("X-AI-Movie-Site-Host"); got != defaultSiteHost {
		return fmt.Errorf("site host = %q", got)
	}
	if got := r.Header.Get("x-ai-movie-client-name"); got != defaultClientName {
		return fmt.Errorf("client name = %q", got)
	}
	if got := r.Header.Get("x-ai-movie-client-version"); got != defaultClientVersion {
		return fmt.Errorf("client version = %q", got)
	}
	if got := r.Header.Get("x-ai-movie-protocol-version"); got != defaultProtocol {
		return fmt.Errorf("protocol version = %q", got)
	}
	timestamp := r.Header.Get("x-ai-movie-timestamp")
	nonce := r.Header.Get("x-ai-movie-nonce")
	signature := r.Header.Get("x-ai-movie-signature")
	if timestamp == "" || len(nonce) != 32 || len(signature) != 64 {
		return fmt.Errorf("invalid auth headers")
	}
	pathAndQuery := r.URL.EscapedPath()
	if r.URL.RawQuery != "" {
		pathAndQuery += "?" + r.URL.RawQuery
	}
	canonical := canonicalRequest(r.Method, pathAndQuery, timestamp, nonce)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(canonical))
	want := hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(signature), []byte(want)) {
		return fmt.Errorf("signature mismatch: got %s want %s", signature, want)
	}
	return nil
}

func TestHMACSignatureRotation(t *testing.T) {
	const rotatedSecret = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	var bundleCalls atomic.Int32
	var apiCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			_, _ = io.WriteString(w, `<!doctype html><script src="/assets/movie-card-runtime-test.js"></script>`)
		case "/assets/movie-card-runtime-test.js":
			bundleCalls.Add(1)
			_, _ = fmt.Fprintf(w, `const h="x-ai-movie-signature",s="%s";`, rotatedSecret)
		case "/v1/browse/catalog":
			apiCalls.Add(1)
			if err := verifySignedRequest(r, rotatedSecret); err != nil {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = io.WriteString(w, `{"error":{"code":"invalid_request_signature","message":"Invalid request signature."}}`)
				return
			}
			_, _ = io.WriteString(w, `{"cards":[{"id":"av_one","title":"测试影片"}],"pagination":{"page":1,"has_more":false}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := New(Config{BaseURL: server.URL, HTTPClient: server.Client(), Now: func() time.Time {
		return time.UnixMilli(1766000000123)
	}})
	page, err := client.BrowseCatalog(context.Background(), BrowseQuery{Query: "测试"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Cards) != 1 || page.Cards[0].ID != "av_one" {
		t.Fatalf("unexpected page: %+v", page)
	}
	if bundleCalls.Load() != 1 || apiCalls.Load() != 2 {
		t.Fatalf("bundle=%d api=%d, want 1 and 2", bundleCalls.Load(), apiCalls.Load())
	}
	if _, err := client.BrowseCatalog(context.Background(), BrowseQuery{Query: "再次"}); err != nil {
		t.Fatal(err)
	}
	if bundleCalls.Load() != 1 || apiCalls.Load() != 3 {
		t.Fatalf("rotated secret was not reused: bundle=%d api=%d", bundleCalls.Load(), apiCalls.Load())
	}
}

func TestCatalogPlaybackGuestSessionAndSourcePolicy(t *testing.T) {
	var anonCalls atomic.Int32
	var resolveCalls atomic.Int32
	var serverURL string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/") {
			if err := verifySignedRequest(r, defaultHMACSecret); err != nil {
				http.Error(w, err.Error(), http.StatusUnauthorized)
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/feed/home":
			_, _ = io.WriteString(w, `{"sections":[{"id":"hot","title":"热播","cards":[{"id":"av_show","title":"示例剧","year":2026,"poster_url":"https://img/cover.jpg","remarks":"全2集"}]}]}`)
		case "/v1/browse/catalog":
			_, _ = io.WriteString(w, `{"cards":[{"id":"av_show","title":"示例剧","year":2026}],"pagination":{"page":1,"has_more":true}}`)
		case "/v1/catalog/av_show/detail":
			_, _ = io.WriteString(w, `{"card":{"id":"av_show","title":"示例剧","year":2026},"description":"剧情简介","episode_progress_text":"全2集"}`)
		case "/v1/catalog/av_show/episodes":
			_, _ = io.WriteString(w, `{"episodes":[{"id":"ep1","number":1,"title":"第1集","token":"tok1"},{"id":"ep2","number":2,"title":"第2集","token":"tok2"}],"episode_pagination":{"offset":0,"limit":48,"total_count":2,"has_more":false}}`)
		case "/v1/playback/resolve/tok1":
			_, _ = io.WriteString(w, `{"current_episode":{"id":"ep1","token":"tok1","display_name":"第1集"},"line_options":[{"id":"l_ad","provider_id":"xinlang","label":"新浪资源","url":"https://cdn/ad.m3u8","url_kind":"m3u8"},{"id":"l_official","provider_id":"bytevod-lv3","label":"1080P-官方S","url":"resolve://ticket1","url_kind":"resolve_ticket","resolve_required":true},{"id":"l_clean","provider_id":"mgzy","label":"MG资源网","url":"https://cdn/clean.mp4","url_kind":"mp4"}]}`)
		case "/v1/users/anonymous":
			anonCalls.Add(1)
			http.SetCookie(w, &http.Cookie{Name: sessionCookieName, Value: "guest_token", Path: "/"})
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"session_token":"guest_token","user":{"id":"guest"}}`)
		case "/v1/playback/resolve-line":
			resolveCalls.Add(1)
			cookie, err := r.Cookie(sessionCookieName)
			if err != nil || cookie.Value == "" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = io.WriteString(w, `{"code":"playback_user_session_required","message":"User session is required."}`)
				return
			}
			var request struct {
				Ticket string `json:"ticket"`
			}
			_ = json.NewDecoder(r.Body).Decode(&request)
			_, _ = fmt.Fprintf(w, `{"line":{"id":"l_official","provider_id":"bytevod-lv3","label":"1080P-官方S","url":%q,"url_kind":"mp4"}}`, serverURL+"/cdn/"+request.Ticket+".mp4")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	serverURL = server.URL

	profileDir := t.TempDir()
	client := New(Config{
		BaseURL: server.URL, HTTPClient: server.Client(), ProfileDir: profileDir,
		Now: func() time.Time { return time.UnixMilli(1766000000123) },
	})
	ctx := context.Background()
	home, err := client.HomeFeed(ctx, "")
	if err != nil || len(home.Sections) != 1 || home.Sections[0].Cards[0].ID != "av_show" {
		t.Fatalf("home=%+v err=%v", home, err)
	}
	page, err := client.BrowseCatalog(ctx, BrowseQuery{Query: "示例", Page: 1})
	if err != nil || len(page.Cards) != 1 || !page.HasMore {
		t.Fatalf("browse=%+v err=%v", page, err)
	}
	detail, err := client.Detail(ctx, "av_show")
	if err != nil || detail.Card.Title != "示例剧" || detail.EpisodeProgressText != "全2集" {
		t.Fatalf("detail=%+v err=%v", detail, err)
	}
	episodes, err := client.AllEpisodes(ctx, "av_show")
	if err != nil || len(episodes) != 2 || episodes[1].Token != "tok2" {
		t.Fatalf("episodes=%+v err=%v", episodes, err)
	}
	menu, err := client.ResolveEpisode(ctx, "tok1")
	if err != nil {
		t.Fatal(err)
	}
	if len(menu.Lines) != 2 || menu.Lines[0].ProviderID != "bytevod-lv3" || menu.Lines[1].ProviderID != "mgzy" {
		t.Fatalf("filtered lines = %+v", menu.Lines)
	}
	stream, err := client.ResolvePlayable(ctx, "tok1", "")
	if err != nil {
		t.Fatal(err)
	}
	if stream.ProviderID != "bytevod-lv3" || stream.StreamURL != serverURL+"/cdn/ticket1.mp4" {
		t.Fatalf("stream = %+v", stream)
	}
	if anonCalls.Load() != 1 || resolveCalls.Load() != 2 {
		t.Fatalf("anonymous=%d resolve-line=%d", anonCalls.Load(), resolveCalls.Load())
	}
	if _, err := client.ResolvePlayable(ctx, "tok1", "xinlang"); err == nil {
		t.Fatal("expected blocked manual source to fail")
	}

	client.allowAds = func() bool { return true }
	page, err = client.BrowseCatalog(ctx, BrowseQuery{})
	if err != nil || len(page.Cards) != 1 {
		t.Fatalf("browse after policy toggle: %+v %v", page, err)
	}
	menu, _ = client.ResolveEpisode(ctx, "tok1")
	if len(menu.Lines) != 3 || !IsWatermarkLine(menu.Lines[2]) {
		t.Fatalf("enabled ad lines = %+v", menu.Lines)
	}
	stream, err = client.ResolvePlayable(ctx, "tok1", "xinlang")
	if err != nil || stream.StreamURL != "https://cdn/ad.m3u8" {
		t.Fatalf("manual ad line = %+v, %v", stream, err)
	}
}

func TestTVBoxBackendRoundTrip(t *testing.T) {
	var serverURL string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/feed/home":
			_, _ = io.WriteString(w, `{"sections":[{"cards":[{"id":"av_1","title":"影片"}]}]}`)
		case "/v1/browse/catalog":
			_, _ = io.WriteString(w, `{"cards":[{"id":"av_1","title":"影片"}],"pagination":{"page":2,"has_more":true}}`)
		case "/v1/catalog/av_1/detail":
			_, _ = io.WriteString(w, `{"card":{"id":"av_1","title":"影片"}}`)
		case "/v1/catalog/av_1/episodes":
			_, _ = io.WriteString(w, `{"episodes":[{"id":"ep1","number":1,"title":"第1集","token":"tok1"}],"episode_pagination":{"has_more":false}}`)
		case "/v1/playback/resolve/tok1":
			_, _ = jsonEncode(w, map[string]any{
				"current_episode": map[string]any{"id": "ep1", "token": "tok1", "display_name": "第1集"},
				"line_options": []map[string]any{
					{"id": "l_clean", "provider_id": "mgzy", "label": "MG资源网", "url": serverURL + "/stream.mp4", "url_kind": "mp4"},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	serverURL = server.URL

	client := New(Config{BaseURL: server.URL, HTTPClient: server.Client()})
	backend := NewTVBoxBackend(client)
	service := tvbox.New(tvbox.Config{})
	service.SetBuiltinBackend(backend)
	site := tvbox.BuiltinDongpianSite()
	home, err := service.Home(context.Background(), site)
	if err != nil || len(home.Categories) != 5 || len(home.Items) != 1 {
		t.Fatalf("home=%+v err=%v", home, err)
	}
	detail, err := service.Detail(context.Background(), site, "av_1")
	if err != nil || len(detail.Routes) != 1 || detail.Routes[0].Episodes[0].URL != "tok1" {
		t.Fatalf("detail=%+v err=%v", detail, err)
	}
	play, err := service.Play(context.Background(), site, detail.Routes[0].Flag, "tok1")
	if err != nil || play.URL != serverURL+"/stream.mp4" {
		t.Fatalf("play=%+v err=%v", play, err)
	}
}

func TestSignedRequestKeepsRotatedSecretAcross502Retry(t *testing.T) {
	const rotatedSecret = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/feed/home":
			n := attempts.Add(1)
			switch n {
			case 1:
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = io.WriteString(w, `{"code":"invalid_request_signature"}`)
			case 2:
				if err := verifySignedRequest(r, rotatedSecret); err != nil {
					w.WriteHeader(http.StatusUnauthorized)
					_, _ = io.WriteString(w, `{"code":"invalid_request_signature"}`)
					return
				}
				w.WriteHeader(http.StatusBadGateway)
			default:
				if err := verifySignedRequest(r, rotatedSecret); err != nil {
					w.WriteHeader(http.StatusUnauthorized)
					_, _ = io.WriteString(w, `{"code":"invalid_request_signature"}`)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"sections":[{"cards":[{"id":"av_1","title":"影片"}]}]}`)
			}
		case "/":
			_, _ = io.WriteString(w, `<script src="/assets/movie-card-runtime-test.js"></script>`)
		case "/assets/movie-card-runtime-test.js":
			_, _ = io.WriteString(w, `const h="x-ai-movie-signature",s="`+rotatedSecret+`";`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := New(Config{BaseURL: server.URL, HTTPClient: server.Client()})
	client.mu.Lock()
	client.secret = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
	client.mu.Unlock()
	if _, err := client.HomeFeed(context.Background(), ""); err != nil {
		t.Fatalf("HomeFeed after 401 rotation + 502 retry failed: %v", err)
	}
	if attempts.Load() != 3 {
		t.Fatalf("attempts = %d, want 3", attempts.Load())
	}
}

func jsonEncode(w http.ResponseWriter, value any) (int, error) {
	return 0, json.NewEncoder(w).Encode(value)
}

func TestHomeFeedPaginationMode(t *testing.T) {
	var modes, cursors []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/feed/home" {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		modes = append(modes, q.Get("mode"))
		cursors = append(cursors, q.Get("cursor"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"sections":[{"id":"hot","title":"热播","cards":[{"id":"av_1","title":"影片"}]}],"has_more":true,"next_cursor":"cur-2"}`)
	}))
	defer server.Close()

	client := New(Config{BaseURL: server.URL, HTTPClient: server.Client()})
	if _, err := client.HomeFeed(context.Background(), ""); err != nil {
		t.Fatalf("first HomeFeed: %v", err)
	}
	if _, err := client.HomeFeed(context.Background(), "cur-2"); err != nil {
		t.Fatalf("paged HomeFeed: %v", err)
	}
	if len(modes) != 2 || modes[0] != "preview" || cursors[0] != "" {
		t.Fatalf("first page mode=%q cursor=%q, want preview / empty", modes[0], cursors[0])
	}
	if modes[1] != "page" || cursors[1] != "cur-2" {
		t.Fatalf("second page mode=%q cursor=%q, want page / cur-2", modes[1], cursors[1])
	}
}
