package app

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"douyin/internal/companion"
	"douyin/internal/dy"
)

// Turning on 客厅伴侣服务 serves a TV that pairs by the code shown: it gets
// this machine's sign-ins, and the setting is saved.
func TestCompanionServiceServesAPairedTV(t *testing.T) {
	useConfigHome(t)
	root, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	sess := filepath.Join(root, "Douyin", "bilibili-session.json")
	if err := os.MkdirAll(filepath.Dir(sess), 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(sess, []byte(`{"SESSDATA":"desk"}`), 0o600)

	a := &app{settingsFile: filepath.Join(root, "Douyin", "settings.json")}
	a.setCompanion(true, false)
	defer a.setCompanion(false, false)
	if a.comp.srv == nil || !a.current().Companion {
		t.Fatalf("service not on: %q", a.comp.err)
	}
	code, _ := a.comp.srv.NewCode()
	tv := companion.NewClient(filepath.Join(t.TempDir(), "pair.json"), "tv-1", "客厅电视")
	ctx := context.Background()
	if _, err := tv.Pair(ctx, "127.0.0.1", a.comp.srv.Port(), code); err != nil {
		t.Fatal(err)
	}
	exp, err := tv.Export(ctx, companion.PartSessions)
	if err != nil {
		t.Fatal(err)
	}
	if len(exp.Files) != 1 || exp.Files[0].Path != "Douyin/bilibili-session.json" || string(exp.Files[0].Data) != `{"SESSDATA":"desk"}` {
		t.Fatalf("export = %+v", exp.Files)
	}
	a.setCompanion(false, false)
	if a.comp.srv != nil || a.current().Companion {
		t.Fatal("service still on")
	}
}

func TestCompanionAddressNote(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		addrs []string
		port  int
		want  string
	}{
		{"single LAN IP", []string{"192.168.31.88"}, 54321, "地址 192.168.31.88:54321"},
		{"multiple capped at 3", []string{"192.168.31.88", "10.0.0.5", "172.16.1.9", "172.16.2.9"}, 54321, "地址 192.168.31.88:54321 / 10.0.0.5:54321 / 172.16.1.9:54321"},
		{"fallback to port when no LAN IP", nil, 54321, "端口 54321"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := companionAddressNote(tc.addrs, tc.port); got != tc.want {
				t.Fatalf("companionAddressNote(%v, %d) = %q, want %q", tc.addrs, tc.port, got, tc.want)
			}
		})
	}
}

func TestCompanionServiceRebindsStablePortAcrossToggle(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	wantPort := ln.Addr().(*net.TCPAddr).Port
	ln.Close()

	dir := t.TempDir()
	a := &app{settingsFile: filepath.Join(dir, "settings.json")}
	t.Setenv("MYDOUYIN_COMPANION_PORT", strconv.Itoa(wantPort))
	a.setCompanion(true, false)
	if a.comp.srv == nil {
		t.Fatalf("first start failed: %q", a.comp.err)
	}
	if got := a.comp.srv.Port(); got != wantPort {
		a.setCompanion(false, false)
		t.Fatalf("first start port = %d, want %d", got, wantPort)
	}
	a.setCompanion(false, false)

	// Without env override, toggling back on must rebind the persisted port from companion.json.
	t.Setenv("MYDOUYIN_COMPANION_PORT", "")
	a.setCompanion(true, false)
	defer a.setCompanion(false, false)
	if a.comp.srv == nil {
		t.Fatalf("second start failed: %q", a.comp.err)
	}
	if got := a.comp.srv.Port(); got != wantPort {
		t.Fatalf("restarted port = %d, want persisted %d", got, wantPort)
	}
}

// Every Douyin account kept on the desktop goes with its export, each with
// its own session's login, so a phone synced from it can switch between
// them (#787). An account whose login ended stays behind.
func TestCompanionExportIncludesEveryDouyinAccount(t *testing.T) {
	useConfigHome(t)
	root, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	accounts := dy.Accounts{Current: "", List: []dy.Account{
		{Session: "", SecUID: "sec-a", Name: "Alice"},
		{Session: "acc-2", SecUID: "sec-b", Name: "Bob", Avatar: "https://p.example/b.jpg"},
		{Session: "acc-3", SecUID: "sec-c", Name: "Gone"},
	}}
	raw, _ := json.Marshal(accounts)
	if err := os.MkdirAll(filepath.Join(root, "Douyin"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Douyin", "accounts.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	old := douyinAccountCookies
	douyinAccountCookies = func(session string) ([]dy.Cookie, error) {
		if session == "acc-3" {
			return []dy.Cookie{{Name: "ttwid", Value: "x"}}, nil
		}
		return []dy.Cookie{{Name: "sessionid", Value: "sess-" + session}}, nil
	}
	t.Cleanup(func() { douyinAccountCookies = old })

	exp, err := companionExport(context.Background(), []string{companion.PartSessions})
	if err != nil {
		t.Fatal(err)
	}
	var logins []dy.SavedLogin
	for _, f := range exp.Files {
		if f.Path == "Douyin/"+dy.LoginsFile {
			logins = dy.ParseLogins(f.Data)
		}
	}
	if len(logins) != 2 || logins[0].SecUID != "sec-a" || dy.SessionOf(logins[0].Cookies) != "sess-" ||
		logins[1].Name != "Bob" || logins[1].Avatar != "https://p.example/b.jpg" || dy.SessionOf(logins[1].Cookies) != "sess-acc-2" {
		t.Fatalf("exported logins %+v", logins)
	}
}

func TestRetiredSettingsDesktop(t *testing.T) {
	useConfigHome(t)
	root, err := appUserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "Douyin", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	legacy := []byte(`{"fqTTS":{"apiKey":"secret"},"fqPageMode":"old","isolatedSearch":{"fanqie":true,"live":true},"danmakuByMode":{"ximalaya":true},"future":42}`)
	if err := os.WriteFile(path, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	check := func(raw []byte, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]json.RawMessage
		if json.Unmarshal(raw, &doc) != nil || string(doc["future"]) != "42" || !strings.Contains(string(doc["isolatedSearch"]), "live") {
			t.Fatalf("lost settings: %s", raw)
		}
		for _, s := range []string{"secret", "fqPageMode", "fanqie", "ximalaya"} {
			if strings.Contains(string(raw), s) {
				t.Fatalf("retired setting %s: %s", s, raw)
			}
		}
	}
	exp, err := companionExportFiles(context.Background(), []string{companion.PartConfig})
	if err != nil || len(exp.Files) != 1 {
		t.Fatalf("export: %v, %d files", err, len(exp.Files))
	}
	check(exp.Files[0].Data, nil)
	a := withRoots(&app{pages: []*page{stub("test", 1)}})
	a.loadSettings(path)
	bk, err := json.Marshal(backupFile{Format: settingsBackupFormat, Version: settingsBackupVersion, Settings: legacy})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.restoreSettings(bk); err != nil {
		t.Fatal(err)
	}
	check(os.ReadFile(path))
	check(os.ReadFile(settingsBackupPath(path)))
}
