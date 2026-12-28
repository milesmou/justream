package tvbox

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"
	"time"
)

// TestExternalEngineLoopbackRelay verifies that when an external T3 engine on
// another host returns a loopback URL, MediaClient rewrites the request through
// <externalEngine>/_loopback/<port>/<path> while keeping the original request
// URL intact (#298, #312).
func TestExternalEngineLoopbackRelay(t *testing.T) {
	const file = "/proxy/play/夸父原/巴拿马文件/Papeles.2025.1080p.中字.mp4"
	movie := bytes.Repeat([]byte("panama"), 200)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != file || r.Header.Get("Referer") != "https://site.example/" {
			http.Error(w, "unexpected "+r.URL.String(), http.StatusTeapot)
			return
		}
		http.ServeContent(w, r, "movie.mp4", time.Time{}, bytes.NewReader(movie))
	}))
	defer proxy.Close()
	play := proxy.URL + file

	relayPrefix := "/" + LoopbackRelaySegment + "/"
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, relayPrefix) {
			rest := strings.TrimPrefix(r.URL.EscapedPath(), relayPrefix)
			port, tail, ok := strings.Cut(rest, "/")
			if !ok || port == "" {
				http.Error(w, "bad relay path", http.StatusBadRequest)
				return
			}
			target, _ := url.Parse("http://127.0.0.1:" + port)
			rp := httputil.NewSingleHostReverseProxy(target)
			r.URL.Path = "/" + tail
			r.URL.RawPath = "/" + tail
			if unescaped, err := url.PathUnescape("/" + tail); err == nil {
				r.URL.Path = unescaped
			}
			rp.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if r.URL.Path == "/health" {
			io.WriteString(w, `{"status":"ok"}`)
			return
		}
		io.WriteString(w, `{"code":0,"data":{"parse":0,"url":"`+play+`"}}`)
	}))
	defer engine.Close()

	c := New(Config{})
	dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		if host, port, _ := net.SplitHostPort(addr); host == "engine.lan" {
			addr = net.JoinHostPort("127.0.0.1", port)
		}
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}
	c.directTr.DialContext = dial
	c.companion().httpClient.Transport.(*http.Transport).DialContext = dial
	c.ConfigureCompanion("", "", strings.Replace(engine.URL, "127.0.0.1", "engine.lan", 1))

	site := Site{Key: "kuafu", Name: "夸父原", Type: SiteSpider, API: "csp_KuaFu"}
	res, err := c.Play(context.Background(), site, "夸父原", "巴拿马文件")
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodGet, res.URL, nil)
	req.Header.Set("Range", "bytes=0-5")
	req.Header.Set("Referer", "https://site.example/")
	resp, err := c.MediaClient().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent || string(body) != "panama" {
		t.Fatalf("relayed %s = %d %q, want 206 %q", res.URL, resp.StatusCode, body, "panama")
	}
	if resp.Request.URL.Path != file || !strings.HasPrefix(resp.Request.URL.String(), proxy.URL+"/") {
		t.Fatalf("response request = %s (path=%q), want %s", resp.Request.URL.String(), resp.Request.URL.Path, play)
	}
}
