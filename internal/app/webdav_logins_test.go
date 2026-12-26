package app

import (
	"bytes"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"douyin/internal/bili"
	"douyin/internal/companion"
	"douyin/internal/davsync"
	"douyin/internal/davsync/davtest"
)

// 上传备份 with an account passphrase seals this computer's logins beside
// its settings; another computer, or one whose settings were lost, restores
// them with the logins a phone added, platform by platform (#779). The
// passphrase stays in webdav.json.
func TestWebDAVLoginsRoundTrip(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	root, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "Douyin")
	for name, data := range map[string]string{
		"settings.json":         `{"autoNext":true}`,
		"bilibili-session.json": "bili-desktop",
		"renren-session.json":   "rr-desktop",
	} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	dav := davtest.New("/dav/")
	srv := httptest.NewServer(dav)
	defer srv.Close()
	const pass = "correct horse"
	cfg := webdavConfig{URL: srv.URL + "/dav/", Dir: "home", User: davtest.User, Password: davtest.Password, Passphrase: pass}

	from := &app{}
	from.loadSettings(filepath.Join(dir, "settings.json"))
	from.backup.dav = cfg
	from.posted = make(chan func(), 1)
	from.webdavUpload()
	select {
	case done := <-from.posted:
		done()
	case <-time.After(30 * time.Second):
		t.Fatal("the upload never finished")
	}
	if !strings.Contains(from.toast, "登录账号已加密上传") {
		t.Fatalf("upload toast %q", from.toast)
	}
	sealed, ok := dav.File("/dav/home/" + davsync.AccountsName)
	backup, _ := dav.File("/dav/home/" + webdavBackupName)
	saved, _ := os.ReadFile(from.settingsFile)
	if !ok || bytes.Contains(sealed, []byte("bili-desktop")) {
		t.Fatalf("the logins went up in the clear, or not at all: %q", sealed)
	}
	for _, b := range [][]byte{sealed, backup, saved} {
		if bytes.Contains(b, []byte(pass)) {
			t.Fatalf("the passphrase left webdav.json: %q", b)
		}
	}

	// The phone uploads its Hongguo login and a newer Renren one.
	phone := davsync.Client{Config: davsync.Config{URL: cfg.URL, Dir: cfg.Dir, User: cfg.User, Password: cfg.Password}, HTTP: srv.Client()}
	if _, err := phone.UploadAccounts(t.Context(), []davsync.File{
		{Path: "Douyin/hongguo-session.json", Data: []byte("hg-phone")},
		{Path: "Douyin/renren-session.json", Data: []byte("rr-phone")},
	}, "android", pass, time.Now()); err != nil {
		t.Fatal(err)
	}

	to := settingsApp(t, `{"autoNext":false}`)
	toDir := filepath.Dir(to.settingsFile)
	os.WriteFile(filepath.Join(toDir, "live-sessions.json"), []byte("live-own"), 0o600)
	got, err := davClient{cfg: cfg, http: srv.Client()}.downloadAll(t.Context(), true, pass)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := to.restoreWebDAVBundle(got); err != nil {
		t.Fatal(err)
	}
	if !to.current().AutoNext {
		t.Fatal("the settings were not restored")
	}
	for name, want := range map[string]string{
		"bilibili-session.json": "bili-desktop",
		"hongguo-session.json":  "hg-phone",
		"renren-session.json":   "rr-phone",
		"live-sessions.json":    "live-own", // not in the backup: this computer's stays
	} {
		if b, _ := os.ReadFile(filepath.Join(toDir, name)); string(b) != want {
			t.Errorf("%s = %q, want %q", name, b, want)
		}
	}

	// Without the passphrase the settings come back and the logins wait.
	locked, err := davClient{cfg: webdavConfig{URL: cfg.URL, Dir: cfg.Dir, User: cfg.User, Password: cfg.Password}, http: srv.Client()}.downloadAll(t.Context(), true, "")
	if err != nil || !locked.loginsLocked || len(locked.logins) > 0 || len(locked.settings) == 0 {
		t.Fatalf("without a passphrase: locked=%v logins=%d settings=%d err=%v", locked.loginsLocked, len(locked.logins), len(locked.settings), err)
	}

	// A folder only a phone uploaded to restores its logins alone.
	phone.Dir = "phone"
	if _, err := phone.UploadAccounts(t.Context(), []davsync.File{{Path: "Douyin/renren-session.json", Data: []byte("rr-phone")}}, "android", pass, time.Now()); err != nil {
		t.Fatal(err)
	}
	only := cfg
	only.Dir = "phone"
	got, err = davClient{cfg: only, http: srv.Client()}.downloadAll(t.Context(), true, pass)
	if err != nil || len(got.settings) != 0 {
		t.Fatalf("logins alone: settings=%d err=%v", len(got.settings), err)
	}
	if _, _, err := to.restoreWebDAVBundle(got); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(toDir, "renren-session.json")); string(b) != "rr-phone" || !to.current().AutoNext {
		t.Fatalf("logins-only restore: %q autoNext=%v", b, to.current().AutoNext)
	}
}

// Every account of a platform signed in to more than once goes up, comes down
// beside this computer's own, and rides in the companion's export and the
// encrypted session file too (#758).
func TestWebDAVLoginsKeepEveryAccount(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	root, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	session := func(mid, name string) string {
		return `{"sessdata":"sd-` + mid + `","dede_user_id":"` + mid + `","account":{"mid":` + mid + `,"name":"` + name + `"}}`
	}
	list := func(entries [][2]string) string {
		var out []string
		for _, e := range entries {
			out = append(out, `{"mid":"`+e[0]+`","name":"`+e[1]+`","session":`+session(e[0], e[1])+`}`)
		}
		return `{"active_mid":"` + entries[0][0] + `","accounts":[` + strings.Join(out, ",") + `]}`
	}
	accounts := func(dir string) string {
		var out []string
		for _, a := range bili.New(bili.Config{ProfileDir: dir}).Accounts() {
			out = append(out, onOff(a.Active, "*", "")+a.Name)
		}
		slices.Sort(out)
		return strings.Join(out, " ")
	}
	writeKV := func(dir string, kv ...string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < len(kv); i += 2 {
			if err := os.WriteFile(filepath.Join(dir, kv[i]), []byte(kv[i+1]), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	dir := filepath.Join(root, "Douyin")
	writeKV(dir, "bilibili-session.json", session("101", "alice"), "bilibili-accounts.json", list([][2]string{{"101", "alice"}, {"102", "bob"}}))

	exp, err := companionExport(t.Context(), []string{companion.PartSessions})
	if err != nil {
		t.Fatal(err)
	}
	dav := httptest.NewServer(davtest.New("/dav/"))
	defer dav.Close()
	cfg := webdavConfig{URL: dav.URL + "/dav/", Dir: "home", User: davtest.User, Password: davtest.Password, Passphrase: "correct horse"}
	d := davClient{cfg: cfg, http: dav.Client()}
	if _, err := d.dav().UploadAccounts(t.Context(), exp.Files, "darwin/arm64", cfg.Passphrase, time.Now()); err != nil {
		t.Fatal(err)
	}
	got, err := d.downloadAll(t.Context(), true, cfg.Passphrase)
	if err != nil {
		t.Fatal(err)
	}
	to := settingsApp(t, `{}`)
	toDir := filepath.Dir(to.settingsFile)
	writeKV(toDir, "bilibili-session.json", session("103", "carol"), "bilibili-accounts.json", list([][2]string{{"103", "carol"}}))
	if _, _, err := to.restoreWebDAVBundle(got); err != nil {
		t.Fatalf("WebDAV restore: %v", err)
	}
	if got := accounts(toDir); got != "*alice bob carol" {
		t.Errorf("WebDAV: accounts %q, want alice in use beside bob and carol", got)
	}
}
