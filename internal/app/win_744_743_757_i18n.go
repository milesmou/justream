package app

// Register English translations for the Windows full-screen form setting
// (#757) without touching i18n_en.go.
func init() {
	entries := map[string]string{
		"全屏时使用最大化窗口形态": "Full screen as a maximized window",
		"全屏画面不变，但窗口按系统最大化处理，灵动岛、顶部状态栏等工具仍可从屏幕顶边呼出；下次进入全屏时生效": "Full screen looks the same, but Windows treats the window as maximized, so islands, top status bars and similar tools still open from the top edge; applies the next time you enter full screen",
	}
	for zh, en := range entries {
		if _, exists := enText[zh]; !exists {
			enText[zh] = en
		}
	}
}
