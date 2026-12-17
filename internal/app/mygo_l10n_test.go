package app

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

func expectedTextInputContextMenu() []string {
	switch runtime.GOOS {
	case "darwin":
		return []string{"剪切", "复制", "粘贴", "-", "全选"}
	case "windows":
		return []string{"撤销", "-", "剪切", "复制", "粘贴", "删除", "-", "全选"}
	default:
		return []string{"剪切", "复制", "粘贴", "删除", "-", "全选"}
	}
}

// #501: MyGo's built-in text-input right-click menu and controls stay in
// Simplified Chinese regardless of the OS locale or legacy lang settings.
func TestTextInputContextMenuLocalization(t *testing.T) {
	if got := i18n.Locale(); got != "zh-Hans" {
		t.Fatalf("default i18n.Locale() = %q, want %q", got, "zh-Hans")
	}

	// Ensure syncing locale does not write a locale file under PathUserData.
	userData := t.TempDir()
	mygo.App.SetPath(mygo.PathUserData, userData)
	t.Cleanup(func() { mygo.App.SetPath(mygo.PathUserData, "") })

	val := "hello"
	openFind := true
	query := "missing"
	curMatch := 0
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(16).Gap(8).Children(func() {
			ui.TextInput(c, &val).Width(240).Label("输入框")
			ui.FindBar(c, &openFind, &query, 0, &curMatch)
		})
	}, 600, 240)

	tt.SetLocale(i18n.Locale())
	if err := tt.RightClick("输入框"); err != nil {
		t.Fatalf("right-click: %v", err)
	}
	want := expectedTextInputContextMenu()
	if got := tt.Menu(); !slices.Equal(got, want) {
		t.Fatalf("TextInput context menu = %q, want %q", got, want)
	}
	if !tt.HasText("无匹配项") || !tt.HasText("完成") {
		t.Errorf("FindBar texts missing: %q", tt.Texts())
	}
	if err := tt.ChooseMenuItem("全选"); err != nil {
		t.Fatalf("choose 全选: %v", err)
	}

	// Legacy settings containing lang:"en" must not leave Simplified Chinese.
	settingsPath := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(settingsPath, []byte(`{"lang":"en"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(settingsPath)
	if got := i18n.Locale(); got != "zh-Hans" {
		t.Fatalf("after loading legacy English setting, i18n.Locale() = %q, want %q", got, "zh-Hans")
	}
	tt.SetLocale(i18n.Locale())
	if err := tt.RightClick("输入框"); err != nil {
		t.Fatalf("right-click after loading legacy setting: %v", err)
	}
	if got := tt.Menu(); !slices.Equal(got, want) {
		t.Fatalf("TextInput context menu after load = %q, want %q", got, want)
	}
	tt.CloseMenu()

	// Verify no locale file was created in PathUserData during tests.
	if _, err := os.Stat(filepath.Join(userData, "locale")); !os.IsNotExist(err) {
		t.Errorf("expected no locale file in PathUserData, stat err = %v", err)
	}
}
