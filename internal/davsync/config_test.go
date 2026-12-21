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
