package companiond

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"douyin/internal/companion"
)

func TestRetiredSettingsCompanion(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "Douyin", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	legacy := []byte(`{"tts":{"apiKey":"old-secret"},"FQTTS":{},"fqSidecarURL":"old","fqFontSize":24,"mode":"xmly","modeOrder":["fanqie","live"],"hiddenModes":["ximalaya"],"modeSpeeds":{"fanqie":2},"keyBindings":{"fq_find":"F"},"future":{"ok":true}}`)
	if err := os.WriteFile(path, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	check := func(raw []byte, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]json.RawMessage
		if json.Unmarshal(raw, &doc) != nil || doc["future"] == nil || !strings.Contains(string(raw), "live") {
			t.Fatalf("lost settings: %s", raw)
		}
		for _, s := range []string{"tts", "fq", "old", "fanqie", "ximalaya", "xmly"} {
			if strings.Contains(strings.ToLower(string(raw)), s) {
				t.Fatalf("retired setting %s: %s", s, raw)
			}
		}
	}
	srv := Server{dataDir: root}
	exp, err := srv.exportCompanionFiles(context.Background(), []string{companion.PartConfig})
	if err != nil || len(exp.Files) != 1 {
		t.Fatalf("export: %v, %d files", err, len(exp.Files))
	}
	check(exp.Files[0].Data, nil)
	st, err := openSettingsStore(path, "test")
	if err != nil {
		t.Fatal(err)
	}
	check(st.ExportBackupSettings())
	if err := st.MergeBackupSettings(legacy); err != nil {
		t.Fatal(err)
	}
	check(st.ExportBackupSettings())
	check(os.ReadFile(path))
}
