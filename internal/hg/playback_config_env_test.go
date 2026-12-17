package hg

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestPlaybackConfigStoreEnvironmentOverride(t *testing.T) {
	t.Setenv(PlaybackConfigURLEnv, "")
	t.Setenv(PlaybackConfigPublicKeyEnv, "")

	_, priv, pubB64 := generateTestEd25519Keypair(t)
	want := DefaultPlaybackConfig()
	want.Revision = 2
	want.Routes = []PlaybackRoute{RouteVideoTab, RouteLegacy}
	raw, err := SignPlaybackConfig(want, priv)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(raw)
	}))
	defer srv.Close()

	t.Setenv(PlaybackConfigURLEnv, srv.URL)
	t.Setenv(PlaybackConfigPublicKeyEnv, pubB64)
	path := filepath.Join(t.TempDir(), playbackConfigFile)
	store := newPlaybackConfigStore("", "", path, srv.Client())
	got, err := store.RefreshNow(t.Context())
	if err != nil || !got.Equal(want) {
		t.Fatalf("environment-backed refresh = %+v, %v, want %+v", got, err, want)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("signed cache not written: %v", err)
	}

	disabled := newPlaybackConfigStore("-", "", "", nil)
	if disabled.url != "" || !disabled.Current().Equal(DefaultPlaybackConfig()) {
		t.Fatalf("explicit disable was overridden by environment: url=%q config=%+v", disabled.url, disabled.Current())
	}
}
