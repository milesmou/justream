package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func settingsApp(t *testing.T, json string) *app {
	t.Helper()
	file := filepath.Join(t.TempDir(), "Douyin", "settings.json")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(json), 0o644); err != nil {
		t.Fatal(err)
	}
	a := &app{}
	a.loadSettings(file)
	return a
}

// Local export/restore carries portable settings while keeping machine-local
// secrets and paths intact, and stripping retired companion keys (#189).
func TestSettingsLocalBackupAndRestore(t *testing.T) {
	t.Parallel()
	from := settingsApp(t, `{"autoNext":true,"danmaku":false,"danmakuBlock":["剧透"],"volume":0.5,"hgSignerToken":"from-token","companion":true}`)
	data, err := from.settingsBackupJSON(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"from-token", "companion"} {
		if strings.Contains(string(data), secret) {
			t.Fatalf("the backup carries %q:\n%s", secret, data)
		}
	}

	to := settingsApp(t, `{"autoNext":false,"danmaku":true,"volume":1,"hgSignerToken":"to-token"}`)
	if _, err := to.restoreSettings(data); err != nil {
		t.Fatal(err)
	}
	again := &app{}
	again.loadSettings(to.settingsFile)
	for _, b := range []*app{to, again} {
		s := b.current()
		if !s.AutoNext || s.Danmaku || s.Volume != 0.5 || !slices.Equal(s.DanmakuBlock, []string{"剧透"}) {
			t.Fatalf("restored settings: %+v", s)
		}
		if s.HGSignerToken != "to-token" {
			t.Fatalf("this computer's own token changed: %q", s.HGSignerToken)
		}
	}
}

// A restore refuses what is not a backup, a damaged one and a newer format,
// and leaves the settings as they were; a setting the backup is older than
// starts at its default.
func TestSettingsRestoreRefusesAndFillsDefaults(t *testing.T) {
	t.Parallel()
	a := settingsApp(t, `{"autoNext":true,"volume":0.3}`)
	before, _ := os.ReadFile(a.settingsFile)
	for name, b := range map[string]string{
		"not json":   `{"format":"mydouyin-settings",`,
		"other json": `{"autoNext":false}`,
		"damaged":    `{"format":"mydouyin-settings","version":1,"settings":"oops"}`,
		"newer":      `{"format":"mydouyin-settings","version":2,"settings":{"autoNext":false}}`,
	} {
		if _, err := a.restoreSettings([]byte(b)); err == nil {
			t.Fatalf("%s: restored", name)
		}
		if now, _ := os.ReadFile(a.settingsFile); string(now) != string(before) || !a.autoNext {
			t.Fatalf("%s: the settings changed", name)
		}
	}

	if _, err := a.restoreSettings([]byte(`{"format":"mydouyin-settings","version":1,"settings":{"autoNext":false}}`)); err != nil {
		t.Fatal(err)
	}
	if s := a.current(); s.AutoNext || s.Volume != 1 || !s.Danmaku || s.HGNextSeason != nil {
		t.Fatalf("an older backup's missing settings: %+v", s)
	}
}
