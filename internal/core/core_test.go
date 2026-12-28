package core

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"douyin/internal/hub"
)

func startCore(t *testing.T, cfg Config) *Core {
	t.Helper()
	dataDir := t.TempDir()
	t.Setenv("APPDATA", dataDir) // os.UserConfigDir uses APPDATA on Windows.
	c, err := Start(dataDir, t.TempDir(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Stop)
	return c
}

// call does an API request and decodes the answer into out (nil skips).
func call(t *testing.T, c *Core, method, path string, body any, out any) int {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.Info().APIBaseURL+path, rd)
	req.Header.Set("Authorization", "Bearer "+c.Info().Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
	}
	return resp.StatusCode
}

func dialWS(t *testing.T, c *Core, path string) *websocket.Conn {
	t.Helper()
	u := strings.Replace(c.Info().APIBaseURL, "http://", "ws://", 1) + path + "?token=" + c.Info().Token
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, u, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.CloseNow() })
	return conn
}

func readEvent(t *testing.T, conn *websocket.Conn, typ string) map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		var ev struct {
			Type    string         `json:"type"`
			Payload map[string]any `json:"payload"`
		}
		if err := wsjson.Read(ctx, conn, &ev); err != nil {
			t.Fatalf("waiting for %s: %v", typ, err)
		}
		if ev.Type == typ {
			return ev.Payload
		}
	}
}

func TestAPIRequiresTheTokenAndAnswersTheEnvelope(t *testing.T) {
	c := startCore(t, Config{})
	resp, err := http.Get(c.Info().APIBaseURL + "/api/v1/health")
	if err != nil {
		t.Fatal(err)
	}
	var env struct {
		Error Error `json:"error"`
	}
	json.NewDecoder(resp.Body).Decode(&env)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized || env.Error.Code != "unauthorized" || env.Error.Action != ActionNone {
		t.Fatalf("no token: %d %+v", resp.StatusCode, env.Error)
	}
	if len(c.Info().Token) != 64 || !strings.HasPrefix(c.Info().MediaBaseURL, "http://127.0.0.1:") {
		t.Fatalf("info = %+v", c.Info())
	}
	var health map[string]any
	if call(t, c, "GET", "/api/v1/health", nil, &health) != 200 || health["ok"] != true {
		t.Fatalf("health = %v", health)
	}
	var ms struct{ Modes []ModeInfo }
	call(t, c, "GET", "/api/v1/modes", nil, &ms)
	if len(ms.Modes) != 5 || ms.Modes[0].ID != ModeTVBox || ms.Modes[0].AccentColor != "#0EA5E9" || ms.Modes[4].ID != ModeLive {
		t.Fatalf("modes = %+v", ms.Modes)
	}
	for _, mode := range []string{"nope", "douyin", "youtube", "tiktok", "dongpian"} {
		if st := call(t, c, "GET", "/api/v1/modes/"+mode+"/feed", nil, &env); st != 404 || env.Error.Code != "not_found" {
			t.Fatalf("mode %s: %d %+v", mode, st, env.Error)
		}
	}
}

// After a restart only the mode opened is built; a saved login of another
// mode still shows in the mode list and the accounts (#8).
func TestSavedLoginShowsBeforeModeIsOpened(t *testing.T) {
	c := startCore(t, Config{})
	path := filepath.Join(filepath.Dir(c.env.profileDir), "Douyin", "hongguo-session.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"cookie":"sessionid=fixture"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var ms struct{ Modes []ModeInfo }
	call(t, c, "GET", "/api/v1/modes", nil, &ms)
	for _, m := range ms.Modes {
		if m.SignedIn != (m.ID == ModeHongguo) {
			t.Fatalf("%s signedIn = %v", m.ID, m.SignedIn)
		}
	}
	var auth struct{ Modes map[Mode]AuthState }
	call(t, c, "GET", "/api/v1/auth/status", nil, &auth)
	if !auth.Modes[ModeHongguo].SignedIn || auth.Modes[ModeBili].SignedIn {
		t.Fatalf("auth = %+v", auth.Modes)
	}
	if c.modes[ModeBili].loaded() != nil {
		t.Fatal("listing logins built a mode never signed in")
	}
}

func TestSettingsPatch(t *testing.T) {
	c := startCore(t, Config{})
	var s Settings
	call(t, c, "PUT", "/api/v1/settings", map[string]any{"danmakuArea": 0.5}, &s)
	if s.DanmakuArea != 0.5 || !s.AutoNext {
		t.Fatalf("patched = %+v", s)
	}
	call(t, c, "GET", "/api/v1/settings", nil, &s)
	if s.DanmakuArea != 0.5 {
		t.Fatalf("persisted = %+v", s)
	}
}

// Danmaku can be held to a few rows on a big TV screen (#748).
func TestSettingsDanmakuLines(t *testing.T) {
	c := startCore(t, Config{})
	var s Settings
	call(t, c, "GET", "/api/v1/settings", nil, &s)
	if s.DanmakuLines != 0 {
		t.Fatalf("default danmakuLines = %d, want 0 (fill the area)", s.DanmakuLines)
	}
	call(t, c, "PUT", "/api/v1/settings", map[string]any{"danmakuLines": 2}, &s)
	for _, bad := range []int{-1, 99} {
		if st := call(t, c, "PUT", "/api/v1/settings", map[string]any{"danmakuLines": bad}, nil); st != 400 {
			t.Fatalf("danmakuLines %d: HTTP %d, want 400", bad, st)
		}
	}
	call(t, c, "GET", "/api/v1/settings", nil, &s)
	if s.DanmakuLines != 2 {
		t.Fatalf("danmakuLines = %d, want 2", s.DanmakuLines)
	}
}

func TestProgressGoesToHistoryAndDeleteHidesIt(t *testing.T) {
	c := startCore(t, Config{})
	card := MediaCard{Source: ModeBili, ID: "BV1xx411c7mD", Title: "标题", Cover: c.env.ImageURL(ModeBili, "https://i0.hdslb.com/a.jpg")}
	call(t, c, "POST", "/api/v1/play/progress", ProgressReport{Card: card, PositionSec: 145, DurationSec: 620}, nil)
	var h struct{ Items []MediaCard }
	call(t, c, "GET", "/api/v1/hub/history?limit=10", nil, &h)
	if len(h.Items) != 1 || h.Items[0].ProgressSec != 145 || h.Items[0].WatchedAt == nil ||
		!strings.Contains(h.Items[0].Cover, "/api/v1/image?") || !strings.Contains(h.Items[0].Cover, "hdslb.com") {
		t.Fatalf("history = %+v", h.Items)
	}
	if got := c.env.hub.Recent(0)[0].Cover; got != "https://i0.hdslb.com/a.jpg" {
		t.Fatalf("hub keeps %q, want the site's cover", got)
	}
	call(t, c, "DELETE", "/api/v1/hub/history?source=bili&id=BV1xx411c7mD", nil, nil)
	call(t, c, "GET", "/api/v1/hub/history", nil, &h)
	if len(h.Items) != 0 {
		t.Fatalf("after delete: %+v", h.Items)
	}
}

func TestHistoryFiltersUnknownHubSources(t *testing.T) {
	c := startCore(t, Config{})
	now := time.Now()
	c.env.hub.RecordBatch([]hub.Item{
		{Source: hub.Source("manga"), ID: "9001", Title: "漫画", WatchedAt: now},
		{Source: hub.Source("fanqie"), ID: "src:mysrc:7001", Title: "自定义书源", WatchedAt: now},
		{Source: hub.Hongguo, ID: "7300000000000000001", Title: "短剧", WatchedAt: now.Add(-time.Minute)},
	})
	for _, path := range []string{"/api/v1/hub/history", "/api/v1/hub/history?limit=1"} {
		var h struct{ Items []MediaCard }
		if st := call(t, c, "GET", path, nil, &h); st != http.StatusOK {
			t.Fatalf("%s: status %d", path, st)
		}
		if len(h.Items) != 1 || h.Items[0].Source != ModeHongguo || h.Items[0].ID != "7300000000000000001" {
			t.Fatalf("%s: items = %+v, want only hongguo item", path, h.Items)
		}
	}
}

func BenchmarkMergedHistory(b *testing.B) {
	c, err := Start(b.TempDir(), b.TempDir(), Config{})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(c.Stop)
	const total = 1000
	base := time.Now()
	items := make([]hub.Item, total)
	for i := range items {
		src := hubSource(AllModes[i%len(AllModes)])
		if i%4 == 0 {
			src = hub.Source("fanqie")
		}
		items[i] = hub.Item{
			Source:    src,
			ID:        fmt.Sprintf("item-%d", i),
			Title:     fmt.Sprintf("title-%d", i),
			WatchedAt: base.Add(-time.Duration(i) * time.Second),
		}
	}
	c.env.hub.RecordBatch(items)
	if err := c.env.hub.Flush(); err != nil {
		b.Fatal(err)
	}
	ctx := context.Background()
	b.ResetTimer()
	for b.Loop() {
		got, _ := c.mergedHistory(ctx)
		if len(got) == 0 {
			b.Fatal("empty mergedHistory")
		}
	}
}

// A live play releases every older live session so pullers never stack up.
func TestLivePlayReleasesOlderLiveSessions(t *testing.T) {
	c := startCore(t, Config{})
	var mu sync.Mutex
	var released []string
	c.modes[ModeLive] = &lazyMode{a: &stubLiveAdapter{
		playFn: func(ctx context.Context, scope *PlayScope, req PlayRequest) (PlaySession, error) {
			scope.OnRelease(func() {
				mu.Lock()
				released = append(released, req.ID)
				mu.Unlock()
			})
			return PlaySession{ID: req.ID, IsLive: true, StreamURL: "http://127.0.0.1/" + req.ID}, nil
		},
	}}
	for i := 1; i <= 3; i++ {
		req := PlayRequest{Source: ModeLive, ID: fmt.Sprintf("room-%d", i)}
		if code := call(t, c, "POST", "/api/v1/play", req, nil); code != http.StatusOK {
			t.Fatalf("play %s: HTTP %d", req.ID, code)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{"room-1", "room-2"}
	if !slices.Equal(released, want) {
		t.Fatalf("released %v, want %v", released, want)
	}
}

func TestStartRedirectsWindowsUserDirs(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("APPDATA and LOCALAPPDATA are Windows user directories")
	}
	t.Setenv("APPDATA", t.TempDir())
	data, cache := t.TempDir(), t.TempDir()
	c, err := Start(data, cache, Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Stop()
	if got := os.Getenv("APPDATA"); got != data {
		t.Fatalf("APPDATA = %q, want %q", got, data)
	}
	if got := os.Getenv("LOCALAPPDATA"); got != cache {
		t.Fatalf("LOCALAPPDATA = %q, want %q", got, cache)
	}
}
