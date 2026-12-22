package davsync

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStoredConfigRoundTripAndCorruptFallback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "webdav.json")
	if got := LoadStoredConfig(path); got != (StoredConfig{}) {
		t.Fatalf("missing file returned %+v, want zero", got)
	}
	want := StoredConfig{
		URL:        "https://dav.example.com/dav/",
		Dir:        "home",
		User:       "alice",
		Password:   "secret-pass",
		Passphrase: "eight-char-passphrase",
	}
	if err := SaveStoredConfig(path, want); err != nil {
		t.Fatalf("SaveStoredConfig: %v", err)
	}
	if got := LoadStoredConfig(path); got != want {
		t.Fatalf("LoadStoredConfig = %+v, want %+v", got, want)
	}
	if c := want.Config(); c.URL != want.URL || c.Dir != want.Dir || c.User != want.User || c.Password != want.Password {
		t.Fatalf("Config() mismatch: %+v", c)
	}
	if err := os.WriteFile(path, []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := LoadStoredConfig(path); got != (StoredConfig{}) {
		t.Fatalf("corrupt file returned %+v, want zero", got)
	}
}

func TestIsAccountPathAllowlist(t *testing.T) {
	allowed := []string{
		"Douyin/bilibili-session.json",
		"Douyin/bilibili-device.json",
		"Douyin/hongguo-session.json",
		"Douyin/hongguo-device.json",
		"Douyin/renren-session.json",
		"Douyin/huya-cookies.json",
		"Douyin/douyu-cookies.json",
		"Douyin/dongpian-session.json",
	}
	for _, p := range allowed {
		if !IsAccountPath(p) {
			t.Errorf("IsAccountPath(%q) = false, want true", p)
		}
	}
	rejected := []string{
		"Douyin/cookies.json",
		"Douyin/douyin-session.json",
		"Douyin/douyin-accounts-cookies.json",
		"Douyin/youtube-cookies.json",
		"Douyin/tiktok-cookies.json",
		"Douyin/twitch-cookies.json",
		"Douyin/ximalaya-session.json",
		"Douyin/fanqie-session.json",
		"Douyin/../settings.json",
		"settings.json",
	}
	for _, p := range rejected {
		if IsAccountPath(p) {
			t.Errorf("IsAccountPath(%q) = true, want false", p)
		}
	}
}
