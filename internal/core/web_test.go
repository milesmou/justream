package core

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket/wsjson"

	"douyin/internal/dy"
	"douyin/internal/tiktok"
)

func TestWebDouyinPastedLoginReachesBothDouyinHosts(t *testing.T) {
	e := &env{profileDir: t.TempDir()}
	tr := &http.Transport{}
	tr.RegisterProtocol("https", roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header),
			Body: io.NopCloser(strings.NewReader(`{"status_code":0,"user":{"sec_uid":"test-user"}}`))}, nil
	}))
	client, err := dy.NewAt(e.profileDir, tr)
	if err != nil {
		t.Fatal(err)
	}
	m := &dyMode{e: e, c: client}
	if _, err := m.ImportAuth(t.Context(), []byte("Cookie: sessionid=example; ttwid=device")); err != nil {
		t.Fatal(err)
	}
	check := func(want int) {
		t.Helper()
		seeds := e.seedCookies("douyin", webHome["douyin"])
		if len(seeds) != want {
			t.Fatalf("got %d cookies, want %d", len(seeds), want)
		}
		for _, cookie := range seeds {
			if cookie.Domain != ".douyin.com" {
				t.Fatalf("pasted login has wrong domain %q", cookie.Domain)
			}
		}
	}
	check(2)
	// Older imports used the shared header parser's default domain.
	legacy, err := tiktok.ParseImportedCookies("sessionid=old")
	if err != nil {
		t.Fatal(err)
	}
	if err := client.SaveCookies(legacy); err != nil {
		t.Fatal(err)
	}
	check(1)
}

type desktopLogin struct {
	fakeCompanionOffloader
	session string
	posts   int
}

func (d *desktopLogin) WebEval(_ context.Context, _, op, _, _ string) (WebResult, error) {
	if op == "cookies" {
		return WebResult{Cookies: []webCookie{{Name: "sessionid", Value: d.session, Domain: ".douyin.com"}}}, nil
	}
	d.posts++
	return WebResult{Value: []byte(`true`)}, nil
}

func TestPairedDouyinUsesTheWebViewThatLoggedIn(t *testing.T) {
	desktop := &desktopLogin{session: "other"}
	e := &env{profileDir: t.TempDir(), bridge: &bridge{}, offload: desktop, paired: func() bool { return true }}
	w := e.Web("douyin")
	set := func(data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(e.profileDir, "cookies.json"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	set(`[{"name":"sessionid","value":"synced"}]`)
	if _, err := w.Eval(t.Context(), "return true"); err == nil || desktop.posts != 0 {
		t.Error("used a different desktop login")
	}
	desktop.session = "synced"
	desktop.posts = 0
	if _, err := w.Eval(t.Context(), "return true"); err != nil || desktop.posts != 1 {
		t.Fatalf("synced session failed: %v", err)
	}
	set(`[{"name":"sessionid","value":"phone","localWeb":true}]`)
	if _, err := w.Eval(t.Context(), "return true"); err == nil || desktop.posts != 1 {
		t.Error("sent a local login to the desktop while its own WebView was offline")
	}
}

func TestWebBridgeSeedsCurrentLoginOnlyOnLocalPlatformPage(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	c := startCore(t, Config{})
	conn := dialWS(t, c, "/api/v1/native/bridge")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for !c.env.bridge.Connected() && ctx.Err() == nil {
		time.Sleep(time.Millisecond)
	}
	writeCookies := func(dir, data string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "cookies.json"), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(w *brokerWeb, want string) {
		t.Helper()
		done := make(chan error, 1)
		go func() {
			_, err := w.Eval(ctx, "return true")
			done <- err
		}()
		var req struct {
			ID     string
			Method string
			Params struct{ SeedCookies []webCookie }
		}
		if err := wsjson.Read(ctx, conn, &req); err != nil {
			t.Fatal(err)
		}
		if err := wsjson.Write(ctx, conn, map[string]any{"id": req.ID, "result": map[string]any{"value": true}}); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		cs := req.Params.SeedCookies
		if req.Method != "webview.eval" || (want == "" && cs != nil) || (want != "" && (len(cs) != 1 || cs[0].Value != want)) {
			t.Errorf("%s: %s sent %d seeds, unexpected login", w.platform, req.Method, len(cs))
		}
	}
	douyin := &brokerWeb{e: c.env, platform: "douyin"}
	writeCookies(c.env.profileDir, `[{"name":"ttwid","value":"visitor"}]`)
	check(douyin, "")
	writeCookies(c.env.profileDir, `[{"name":"sessionid","value":"first","domain":".douyin.com","path":"/"}]`)
	check(douyin, "first")
	writeCookies(c.env.profileDir, `[{"name":"sessionid","value":"second"}]`)
	check(douyin, "second")
	check(&brokerWeb{e: c.env, platform: "douyin", pageURL: "https://www.douyin.com.example.org/"}, "")
	writeCookies(filepath.Join(filepath.Dir(c.env.profileDir), "TikTok"), `[{"name":"sid_tt","value":"other"}]`)
	check(&brokerWeb{e: c.env, platform: "tiktok"}, "other")
	c.env.paired = func() bool { return true }
	if _, err := douyin.Eval(ctx, "return true"); err == nil || ctx.Err() != nil {
		t.Fatal("paired offline Douyin should refuse local evaluation immediately")
	}
	writeCookies(c.env.profileDir, `[{"name":"sessionid","value":"phone","localWeb":true}]`)
	c.env.setOffload(fakeCompanionOffloader{val: "true"})
	check(douyin, "phone")
}
