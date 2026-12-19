package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
	"douyin/internal/rr"
)

func TestModeShortcutInSearch(t *testing.T) {
	a, tt, _ := newBiliTestApp(t, &stubBiliService{})
	a.newHGService = func(hg.Config) (hg.Service, error) { return &stubHGService{}, nil }
	a.newRRService = func(rr.Config) rr.Service { return &stubRRService{} }
	a.switchMode(modeHongguo)
	tt.Frame()
	for _, step := range []struct {
		key   ui.Key
		want  appMode
		query string
	}{{ui.Key2, modeBili, "m123"}, {ui.Key3, modeRenren, "b456"}} {
		if err := tt.Click("搜索"); err != nil {
			t.Fatal(err)
		}
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(step.query)
		tt.Frame()
		if a.query != step.query || a.mode == step.want {
			t.Fatalf("typing in search: mode=%v query=%q", a.mode, a.query)
		}
		tt.Key(ui.Cmd, step.key)
		tt.Frame()
		if a.mode != step.want || a.query != step.query {
			t.Fatalf("mode shortcut: mode=%v want=%v query=%q", a.mode, step.want, a.query)
		}
	}
	a.settingsOpen = true
	tt.Frame()
	tt.Key(ui.Cmd, ui.Key2)
	tt.Frame()
	if a.mode != modeRenren || !a.settingsOpen {
		t.Fatal("mode shortcut escaped settings")
	}
}
