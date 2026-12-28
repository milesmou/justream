package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket/wsjson"
)

func TestTVBoxLocalT3ToggleAndMixedSites(t *testing.T) {
	swap(t, &enableTVBoxBuiltinDefaults, false)
	c := startCore(t, Config{ConfigDir: t.TempDir()})
	resp, err := http.Get(c.Info().APIBaseURL + "/api/v1/native/bridge")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatal(resp.StatusCode)
	}
	conn := dialWS(t, c, "/api/v1/native/bridge")
	var bad, good, resets atomic.Int32
	sub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/python" || r.URL.Path == "/scripts-first" {
			fmt.Fprint(w, `{"spider":"","sites":[`)
			for i := range 99 {
				if i > 0 {
					fmt.Fprint(w, ",")
				}
				if i == 0 && r.URL.Path == "/scripts-first" {
					fmt.Fprint(w, `{"key":"js","api":"index.js","jar":"./lib.jar","type":3}`)
					continue
				}
				fmt.Fprintf(w, `{"key":"py%d","api":"./py/%d.py","type":3}`, i, i)
			}
			if r.URL.Path == "/scripts-first" {
				fmt.Fprint(w, `,{"key":"dex","api":"csp_Good","jar":"lib.jar;md5;abcdef","type":3}`)
			}
			fmt.Fprint(w, `]}`)
			return
		}
		fmt.Fprint(w, `{"spider":"./lib.jar;md5;abcdef","sites":[{"key":"bad","name":"坏站","api":"csp_Bad","type":3}`)
		if r.URL.Path == "/slow" {
			fmt.Fprint(w, `,{"key":"slow","name":"慢站","api":"csp_Slow","type":3}`)
		}
		if r.URL.Path != "/only" {
			fmt.Fprint(w, `,{"key":"good","name":"好站","api":"csp_Good","type":3}`)
		}
		fmt.Fprint(w, `]}`)
	}))
	defer sub.Close()
	base := strings.Replace(sub.URL, "127.0.0.1", "localhost.", 1)
	ctx := context.Background()
	go func() {
		for {
			var req bridgeRequest
			if wsjson.Read(ctx, conn, &req) != nil {
				return
			}
			result := map[string]any{"code": 0}
			switch req.Method {
			case "/spider/call":
				p := req.Params.(map[string]any)
				if p["jar"] != base+"/lib.jar;md5;abcdef" {
					t.Errorf("jar %s", p["jar"])
				}
				if p["siteKey"] == "slow" {
					continue // deadline must release the results from other sites
				}
				if p["siteKey"] == "bad" {
					bad.Add(1)
					result = map[string]any{"code": 1, "stage": "init", "error": "LinkageError"}
				} else {
					good.Add(1)
					result["data"] = `{"list":[{"vod_id":"1","vod_name":"电影"}]}`
				}
			case "/spider/cancel":
			case "/spider/reset":
				resets.Add(1)
			case "/health":
				result["status"] = "ok"
			default:
				t.Errorf("unexpected %s", req.Method)
			}
			if wsjson.Write(ctx, conn, map[string]any{"id": req.ID, "result": result}) != nil {
				return
			}
		}
	}()
	a, err := c.mode(ModeTVBox)
	if err != nil {
		t.Fatal(err)
	}
	add := func(path string) {
		t.Helper()
		if st := call(t, c, "POST", "/api/v1/tvbox/sources", TVSourceInput{Kind: "sub", URL: base + path}, nil); st != 200 {
			t.Fatal(st)
		}
	}
	toggle := func(want bool) {
		t.Helper()
		var s Settings
		if call(t, c, "PUT", "/api/v1/settings", map[string]bool{"tvboxLocalT3": want}, &s) != 200 || s.TVBoxLocalT3 != want {
			t.Fatal("toggle")
		}
		if openSettings(filepath.Join(c.env.dataDir, "tv-settings.json")).Get().TVBoxLocalT3 != want {
			t.Fatal("not persisted")
		}
	}
	// need_local_t3 marks type-3 DEX sites this device can run once enabled (#747).
	requireEngine := func(code string) {
		t.Helper()
		_, libraryErr := a.Feed(ctx, FeedQuery{Channel: "library"})
		_, searchErr := a.Search(ctx, "电影", "")
		for _, err := range []error{libraryErr, searchErr} {
			var e *Error
			if !errors.As(err, &e) || e.Code != code || e.Action != ActionNone {
				t.Fatalf("expected %s: %v", code, err)
			}
		}
	}
	requireDesktop := func() { t.Helper(); requireEngine("need_engine") }
	add("/mixed")
	requireEngine("need_local_t3")
	if bad.Load()+good.Load()+resets.Load() != 0 {
		t.Fatal("native RPC while off")
	}
	toggle(true)
	page, err := a.Feed(ctx, FeedQuery{Channel: "library"})
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != "good::1" {
		t.Fatalf("library %v %v", page, err)
	}
	var response struct{ Sections []SearchSection }
	if call(t, c, "GET", "/api/v1/search?mode=tvbox&q=电影", nil, &response) != 200 || len(response.Sections) != 1 {
		t.Fatalf("search response %+v", response)
	}
	section := response.Sections[0]
	if len(section.Items) != 1 || section.Items[0].ID != "good::1" || good.Load() != 2 || bad.Load() != 1 {
		t.Fatalf("search %v", section)
	}
	if strings.Join(section.LocalType3, ",") != "好站" || strings.Join(section.SkippedType3, ",") != "坏站" {
		t.Fatalf("mixed search diagnostics %+v", section)
	}
	var sources struct {
		SkippedType3, LocalType3 []string
		Sites                    []tvboxSiteView
	}
	if call(t, c, "GET", "/api/v1/tvbox/sources", nil, &sources) != 200 || strings.Join(sources.SkippedType3, ",") != "坏站" || strings.Join(sources.LocalType3, ",") != "好站" || len(sources.Sites) != 1 || !sources.Sites[0].Searchable {
		t.Fatalf("sources %+v", sources)
	}
	toggle(false)
	requireEngine("need_local_t3")
	if resets.Load() != 1 || good.Load() != 2 || bad.Load() != 1 {
		t.Fatal("off did not reset and disable native engine")
	}
	// Scripts only: turning the local engine on would not help.
	add("/python")
	requireDesktop()
	toggle(true)
	_, libraryErr := a.Feed(ctx, FeedQuery{Channel: "library"})
	_, searchErr := a.Search(ctx, "电影", "")
	_, titleErr := a.(*tvboxMode).find(ctx, "电影")
	for _, err := range []error{libraryErr, searchErr, titleErr} {
		if err == nil || asError(err).Code != "unsupported" || !strings.Contains(err.Error(), "Python") {
			t.Fatalf("script-only subscription: %v", err)
		}
	}
	add("/scripts-first")
	section, err = a.Search(ctx, "电影", "")
	if err != nil || len(section.Items) != 1 || section.Items[0].ID != "dex::1" || len(section.SkippedType3) != 99 || good.Load() != 3 {
		t.Fatalf("scripts crowded out relative JAR: %+v %v", section, err)
	}
	add("/only")
	for range 2 {
		_, err := a.Search(ctx, "电影", "")
		if err == nil || asError(err).Action != ActionRetry || !strings.Contains(err.Error(), "本机") || !strings.Contains(err.Error(), "init：LinkageError") {
			t.Fatalf("local failure: %v", err)
		}
	}
	if bad.Load() != 2 {
		t.Fatalf("failed site calls: %d", bad.Load())
	}

	add("/slow")
	limited, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	section = c.searchMode(limited, ModeTVBox, "电影", "")
	if len(section.Items) != 1 || section.Items[0].ID != "good::1" || strings.Join(section.SkippedType3, ",") != "坏站,慢站" {
		t.Fatalf("slow site suppressed good hits: %+v", section)
	}
	add("/only")

	// An external engine configured via SetExternalEngine serves T3 sites
	// once reachable.
	var ready atomic.Bool
	desktop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !ready.Load() {
			http.Error(w, "unavailable", http.StatusBadGateway)
		} else if r.URL.Path == "/health" {
			fmt.Fprint(w, `{"status":"ok"}`)
		} else {
			fmt.Fprint(w, `{"code":0,"data":{"list":[{"vod_id":"desktop","vod_name":"电影"}]}}`)
		}
	}))
	defer desktop.Close()
	if err := a.(*tvboxMode).SetExternalEngine(desktop.URL); err != nil {
		t.Fatal(err)
	}
	requireDesktop()
	ready.Store(true)
	section, err = a.Search(ctx, "电影", "")
	if err != nil || len(section.Items) != 1 || section.Items[0].ID != "bad::desktop" || bad.Load() != 2 {
		t.Fatalf("external engine recovery %v %v, local calls %d", section, err, bad.Load())
	}
}

// A shelled spider an external JVM engine cannot load (it needs Android's
// DexClassLoader) answers need_local_t3 when 本机解析 T3 is off, keeping the
// reason and original exception (#1058).
func TestTVBoxDexLoaderFailureOffersLocalT3(t *testing.T) {
	swap(t, &enableTVBoxBuiltinDefaults, false)
	c := startCore(t, Config{ConfigDir: t.TempDir()})
	sub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"spider":"./lib.jar","sites":[{"key":"db","name":"豆瓣","api":"csp_Douban","type":3}]}`)
	}))
	defer sub.Close()
	nas := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			fmt.Fprint(w, `{"status":"ok"}`)
			return
		}
		fmt.Fprint(w, `{"code":-1,"stage":"call","error":"站点暂不可用","detail":"com.github.catvod.spider.Init: java.lang.NoClassDefFoundError: dalvik/system/DexClassLoader"}`)
	}))
	defer nas.Close()

	a, err := c.mode(ModeTVBox)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.(*tvboxMode).SetExternalEngine(nas.URL); err != nil {
		t.Fatal(err)
	}
	if st := call(t, c, "POST", "/api/v1/tvbox/sources", TVSourceInput{Kind: "sub", URL: strings.Replace(sub.URL, "127.0.0.1", "localhost.", 1)}, nil); st != 200 {
		t.Fatal(st)
	}

	_, err = a.Feed(context.Background(), FeedQuery{Channel: "library"})
	e := asError(err)
	if e == nil || e.Code != codeNeedLocalT3 || e.Action != ActionNone ||
		!strings.Contains(e.Message, "dalvik.system.DexClassLoader") || !strings.Contains(e.Message, "NoClassDefFoundError: dalvik/system/DexClassLoader") {
		t.Fatalf("external engine dex failure: %+v", e)
	}
}

// The device's own engine shows no dialogs, so a play that wants a netdisk
// login says so at once and leaves the config center's login card, whose
// dialog crashed the engine, alone (#1611).
func TestTVBoxLocalT3LoginNeedsDesktop(t *testing.T) {
	swap(t, &enableTVBoxBuiltinDefaults, false)
	c := startCore(t, Config{ConfigDir: t.TempDir()})
	conn := dialWS(t, c, "/api/v1/native/bridge")
	ctx := context.Background()
	var actions atomic.Int32
	go func() {
		for {
			var req bridgeRequest
			if wsjson.Read(ctx, conn, &req) != nil {
				return
			}
			result := map[string]any{"code": 0, "data": "{}"}
			if req.Method == "/spider/call" {
				switch req.Params.(map[string]any)["method"] {
				case "homeContent":
					result["data"] = `{"list":[{"vod_id":"x","vod_name":"登入自己网盘","action":"LoginShow"}]}`
				case "detailContent":
					result["data"] = `{"list":[{"vod_id":"7","vod_name":"三体","vod_play_from":"优汐智1","vod_play_url":"第1集$pan/7"}]}`
				case "playerContent":
					result["data"] = `{"parse":0,"url":"","msg":"未扫码登录无法播放"}`
				case "action":
					actions.Add(1)
				}
			}
			if wsjson.Write(ctx, conn, map[string]any{"id": req.ID, "result": result}) != nil {
				return
			}
		}
	}()
	sub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"spider":"./lib.jar","sites":[{"key":"seed","name":"种子","api":"csp_SeedhubGuard","type":3},{"key":"MDrive","name":"我的云盘","api":"csp_MyDriveGuard","type":3}]}`)
	}))
	defer sub.Close()
	a, err := c.mode(ModeTVBox)
	if err != nil {
		t.Fatal(err)
	}
	if st := call(t, c, "PUT", "/api/v1/settings", map[string]bool{"tvboxLocalT3": true}, nil); st != 200 {
		t.Fatal(st)
	}
	if st := call(t, c, "POST", "/api/v1/tvbox/sources", TVSourceInput{Kind: "sub", URL: strings.Replace(sub.URL, "127.0.0.1", "localhost.", 1)}, nil); st != 200 {
		t.Fatal(st)
	}
	limited, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err = a.Play(limited, nil, PlayRequest{Source: ModeTVBox, ID: "seed::7"})
	if err == nil || !strings.Contains(err.Error(), "不能在本机静默解析") || !strings.Contains(err.Error(), "切换其他片源") {
		t.Errorf("play: %v", err)
	}
	if n := actions.Load(); n != 0 {
		t.Errorf("%d login dialogs opened on the device", n)
	}
}
