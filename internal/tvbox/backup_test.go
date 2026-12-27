package tvbox

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBackupStateStripsLibraryCredentialsAndSecrets(t *testing.T) {
	st := State{
		ActiveSubID:       "sub1",
		Subscriptions:     []Subscription{{ID: "sub1", Name: "Demo", URL: "https://example.com/sub.json"}},
		CompanionDir:      "/local/engine",
		CompanionJavaPath: "/usr/bin/java",
		CompanionURL:      "http://127.0.0.1:9999",
		TMDBKey:           "tmdb-secret-key",
		PanCookies:        map[string]string{"quark": "cookie-secret"},
		DanmakuSource:     "https://danmaku.example.com/api?token=dm-secret",
		Libraries: []RemoteLibrary{
			{
				ID:       "lib1",
				Kind:     RemoteWebDAV,
				Name:     "NAS",
				BaseURL:  "https://nas.example.com/dav",
				Username: "alice",
				Password: "nas-password-secret",
				Token:    "nas-token-secret",
			},
		},
	}

	raw, err := BackupState(st)
	if err != nil {
		t.Fatalf("BackupState: %v", err)
	}
	text := string(raw)
	for _, secret := range []string{"tmdb-secret-key", "cookie-secret", "dm-secret", "nas-password-secret", "nas-token-secret", "/local/engine"} {
		if strings.Contains(text, secret) {
			t.Fatalf("BackupState leaked secret %q in:\n%s", secret, text)
		}
	}
	// Caller slice must not be mutated.
	if st.Libraries[0].Password != "nas-password-secret" || st.Libraries[0].Token != "nas-token-secret" {
		t.Fatalf("BackupState mutated caller Libraries slice: %+v", st.Libraries[0])
	}
	var decoded State
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal backup: %v", err)
	}
	if len(decoded.Libraries) != 1 || decoded.Libraries[0].BaseURL != "https://nas.example.com/dav" || decoded.Libraries[0].Username != "alice" {
		t.Fatalf("unexpected libraries in backup: %+v", decoded.Libraries)
	}
}
