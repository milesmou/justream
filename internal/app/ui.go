package app

import (
	"fmt"
	"log"
	"math"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// The window is laid out as Douyin's own, with less in it: a floating dock
// down the left (引力场, 精选, 推荐, 关注…), the search field centered along
// the top, and under it a grid of covers or the video playing. The components
// are MySpotify's: its buttons, its rows, its type sizes.

const (
	// barGutter is the room a scroll keeps clear for its bar, which MyGo
	// draws over the content 3 to 9 DIPs in from the edge: a list whose rows
	// keep this much clear themselves needs none.
	barGutter    = 12
	topBarHeight = 56
)

// pal is the window's colors, light or dark as the user chose (a.view sets
// it as each frame starts); vid is what sits over a video, always dark.
var pal, vid = darkPal, palette{
	bg:       ui.Hex("#161823"),
	raised:   ui.Hex("#21232e"),
	popover:  ui.Hex("#252632"),
	text:     ui.RGBA(255, 255, 255, 0.92),
	muted:    ui.RGBA(255, 255, 255, 0.6),
	faint:    ui.RGBA(255, 255, 255, 0.36),
	strong:   white,
	hairline: ui.RGBA(255, 255, 255, 0.08),
	hover:    ui.RGBA(255, 255, 255, 0.06),
	press:    ui.RGBA(255, 255, 255, 0.1),
	accent:   ui.Hex("#fe2c55"),
}

var systemUIFont = func() string {
	switch runtime.GOOS {
	case "darwin":
		return "system-ui"
	case "windows":
		return "system-ui, Microsoft YaHei UI"
	default:
		return "system-ui, Noto Sans CJK SC, Noto Sans SC"
	}
}()

var appFont = func() string {
	if runtime.GOOS == "darwin" {
		return "system-ui"
	}
	return "MiSans, HarmonyOS Sans SC, PingFang SC, Noto Sans SC, Source Han Sans SC, " + systemUIFont
}()

type uiFontPreset struct {
	value    string   // persisted in settings.UIFont ("" = default)
	label    string   // shown in Settings -> Appearance dropdown
	family   string   // primary comma-separated family list
	prefixes []string // family prefixes for variant matching on Windows single-weight packs
}

const uiFontCustomLabel = "自定义字体"

var uiFontPresets = []uiFontPreset{
	{value: "", label: "默认"},
	{value: "system-ui", label: "跟随系统", family: systemUIFont},
	{value: "HarmonyOS Sans SC", label: "HarmonyOS Sans SC", family: "HarmonyOS Sans SC, HarmonyOS Sans", prefixes: []string{"HarmonyOS Sans SC", "HarmonyOS Sans"}},
	{value: "MiSans", label: "MiSans", family: "MiSans, MiSans VF, MiSans Normal", prefixes: []string{"MiSans"}},
	{value: "LXGW WenKai", label: "霞鹜文楷", family: "LXGW WenKai, 霞鹜文楷, LXGW WenKai Screen, LXGW WenKai GB, LXGW WenKai GB Screen", prefixes: []string{"LXGW WenKai"}},
	{value: "Noto Sans SC", label: "思源黑体 / Noto Sans SC", family: "Noto Sans SC, Noto Sans CJK SC, Source Han Sans SC, Source Han Sans CN, 思源黑体", prefixes: []string{"Noto Sans SC", "Noto Sans CJK SC", "Source Han Sans SC", "Source Han Sans CN"}},
	{value: "PingFang SC", label: "苹方 / PingFang SC", family: "PingFang SC, PingFang, PingFangSC, 苹方-简, Hiragino Sans GB", prefixes: []string{"PingFang SC", "PingFangSC", "PingFang"}},
	{value: "Microsoft YaHei UI", label: "微软雅黑", family: "Microsoft YaHei UI, Microsoft YaHei", prefixes: []string{"Microsoft YaHei UI", "Microsoft YaHei"}},
}

type uiFontResolution struct {
	stack   string // comma-separated family stack passed to ui.Theme.Font
	matched string // first installed family matched in the system font list
	missing bool   // true when system fonts are known and chosen font matched none
}

var (
	sysFontsMu     sync.RWMutex
	sysFontsLoaded bool
	sysFontsStart  sync.Once
	sysFontsNames  []string
)

func isGenericFontFamily(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "system-ui", "sans-serif", "serif", "monospace", "ui-sans-serif", "ui-serif", "ui-monospace":
		return true
	default:
		return false
	}
}

func hasNonASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return true
		}
	}
	return false
}

func isUIFontPreset(value string) bool {
	value = strings.TrimSpace(value)
	for _, p := range uiFontPresets {
		if strings.EqualFold(p.value, value) {
			return true
		}
	}
	return false
}

func appendFontFallback(primary, fallback string) string {
	var out []string
	seen := map[string]bool{}
	add := func(list string) {
		for _, part := range strings.Split(list, ",") {
			name := strings.TrimSpace(part)
			if name == "" {
				continue
			}
			key := strings.ToLower(name)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, name)
		}
	}
	add(primary)
	add(fallback)
	return strings.Join(out, ", ")
}

func uiFontVariantScore(suffix string) int {
	s := strings.ToLower(strings.TrimSpace(suffix))
	switch {
	case s == "" || s == "regular" || s == "normal" || s == "vf":
		return 0
	case s == "sc" || s == "sc regular" || s == "sc normal" || s == "cn" || s == "cn regular":
		return 1
	case s == "medium" || s == "sc medium" || s == "screen" || s == "gb" || s == "gb screen":
		return 2
	case strings.Contains(s, "italic") || strings.Contains(s, "oblique"):
		return 6
	case strings.Contains(s, "thin") || strings.Contains(s, "extralight") || strings.Contains(s, "ultralight") ||
		strings.Contains(s, "heavy") || strings.Contains(s, "black") || strings.Contains(s, "bold"):
		return 5
	case strings.Contains(s, "light") || strings.Contains(s, "demibold") || strings.Contains(s, "semibold"):
		return 4
	default:
		return 3
	}
}

func matchInstalledFontVariant(prefixes, installed []string) string {
	best := ""
	bestScore := 999
	for _, pref := range prefixes {
		lp := strings.ToLower(strings.TrimSpace(pref))
		if lp == "" {
			continue
		}
		for _, fam := range installed {
			lf := strings.ToLower(fam)
			if !strings.HasPrefix(lf, lp) || len(lf) <= len(lp) {
				continue
			}
			sep := lf[len(lp)]
			if sep != ' ' && sep != '-' {
				continue
			}
			score := uiFontVariantScore(lf[len(lp)+1:])
			if best == "" || score < bestScore || (score == bestScore && (len(fam) < len(best) || (len(fam) == len(best) && fam < best))) {
				best = fam
				bestScore = score
			}
		}
		if best != "" {
			return best
		}
	}
	return ""
}

func resolveUIFontWithInstalled(choice string, installed []string) uiFontResolution {
	choice = strings.TrimSpace(choice)
	var byLower map[string]string
	if len(installed) > 0 {
		byLower = make(map[string]string, len(installed))
		for _, fam := range installed {
			name := strings.TrimSpace(fam)
			if name == "" {
				continue
			}
			key := strings.ToLower(name)
			if _, exists := byLower[key]; !exists {
				byLower[key] = name
			}
		}
	}
	findExactBeforeGeneric := func(list string) string {
		if len(byLower) == 0 {
			return ""
		}
		for _, part := range strings.Split(list, ",") {
			name := strings.TrimSpace(part)
			if name == "" {
				continue
			}
			if isGenericFontFamily(name) {
				return ""
			}
			if matched, ok := byLower[strings.ToLower(name)]; ok {
				return matched
			}
		}
		return ""
	}
	if choice == "" {
		return uiFontResolution{
			stack:   appFont,
			matched: findExactBeforeGeneric(appFont),
		}
	}
	for _, p := range uiFontPresets {
		if p.value == "" || !strings.EqualFold(p.value, choice) {
			continue
		}
		if p.value == "system-ui" {
			return uiFontResolution{stack: systemUIFont}
		}
		matched := findExactBeforeGeneric(p.family)
		if matched == "" && len(byLower) > 0 {
			matched = matchInstalledFontVariant(p.prefixes, installed)
		}
		primary := p.family
		if matched != "" {
			primary = matched + ", " + p.family
		}
		return uiFontResolution{
			stack:   appendFontFallback(primary, systemUIFont),
			matched: matched,
			missing: len(byLower) > 0 && matched == "",
		}
	}
	var matched string
	hasGeneric := false
	hasLocalized := false
	for _, part := range strings.Split(choice, ",") {
		name := strings.TrimSpace(part)
		if name == "" {
			continue
		}
		if isGenericFontFamily(name) {
			hasGeneric = true
			continue
		}
		if hasNonASCII(name) {
			hasLocalized = true
		}
		if matched == "" && len(byLower) > 0 {
			if m, ok := byLower[strings.ToLower(name)]; ok {
				matched = m
			}
		}
	}
	return uiFontResolution{
		stack:   appendFontFallback(choice, systemUIFont),
		matched: matched,
		missing: len(byLower) > 0 && matched == "" && !hasGeneric && !hasLocalized,
	}
}

func resolveUIFont(choice string) string {
	return resolveUIFontWithInstalled(choice, nil).stack
}

func (a *app) installedUIFonts() []string {
	if a.uiFontListFn != nil {
		return a.uiFontListFn()
	}
	if a.win == nil {
		return nil
	}
	sysFontsMu.RLock()
	if sysFontsLoaded {
		out := sysFontsNames
		sysFontsMu.RUnlock()
		return out
	}
	sysFontsMu.RUnlock()
	sysFontsStart.Do(func() {
		go func() {
			fams := ui.FontFamilies()
			names := make([]string, 0, len(fams))
			for _, f := range fams {
				if name := strings.TrimSpace(f.Name); name != "" {
					names = append(names, name)
				}
			}
			sysFontsMu.Lock()
			sysFontsNames = names
			sysFontsLoaded = true
			sysFontsMu.Unlock()
			a.post(func() { a.redraw() })
		}()
	})
	return nil
}

func (a *app) resolveCurrentUIFont() uiFontResolution {
	return resolveUIFontWithInstalled(a.uiFont, a.installedUIFonts())
}

func (a *app) effectiveUIFont() string {
	return a.resolveCurrentUIFont().stack
}

// themeFont is the font a window's theme takes. Bullet comments are shaped
// apart from the theme, so they take it up here, and those shaped in the font
// before go: a pick in the settings changes it, and so does the list of
// installed fonts once it has loaded (#1480).
func (a *app) themeFont() string {
	if font := a.effectiveUIFont(); font != a.dmFont {
		a.dmFont = font
		a.dmShapes = danmakuShapeCache{}
		a.clearDanmakuCanvases()
	}
	return a.dmFont
}

func (a *app) setUIFont(raw string) {
	v := strings.TrimSpace(raw)
	for _, p := range uiFontPresets {
		if p.value != "" && strings.EqualFold(v, p.value) {
			v = p.value
			break
		}
	}
	a.uiFont = v
	a.uiFontDraft = v
	a.uiFontCustom = v != "" && !isUIFontPreset(v)
}

func (a *app) uiFontSelectLabel() string {
	if a.uiFontCustom {
		return uiFontCustomLabel
	}
	v := strings.TrimSpace(a.uiFont)
	for _, p := range uiFontPresets {
		if strings.EqualFold(p.value, v) {
			return p.label
		}
	}
	if v != "" {
		return uiFontCustomLabel
	}
	return uiFontPresets[0].label
}

func (a *app) applyCustomUIFont(raw string) {
	v := strings.TrimSpace(raw)
	if v == "" {
		a.setUIFont("")
		a.toast = "界面字体已恢复默认"
		return
	}
	a.setUIFont(v)
	if res := a.resolveCurrentUIFont(); res.missing {
		a.toast = fmt.Sprintf("系统未找到字体「%s」，已回退到系统默认字体", a.uiFont)
		return
	}
	a.toast = "界面字体已切换：" + a.uiFont
}

var (
	white     = ui.RGB(255, 255, 255)
	baseDark  = *ui.DarkTheme()
	baseLight = *ui.LightTheme()
)

func (a *app) view(c *ui.Context) {
	pal = a.paletteFor(a.orbitIsDark(), a.mode)
	t := onOff(pal.dark, baseDark, baseLight)
	t.Background, t.Text, t.TextMuted = ui.Color{}, pal.text, pal.muted
	if a.win != nil && a.winBg != pal.bgHex { // what shows as the window resizes, before a frame
		a.winBg = pal.bgHex
		a.win.SetBackgroundColor(pal.bgHex)
	}
	c.SetZoom(a.fitZoom())
	a.syncMinSize(c)
	a.clearStage = false
	defer a.syncWindowButtons()
	defer a.refreshTrayMenu()
	if a.bili != nil && a.bili.player != nil && (!a.biliPlaying() || len(a.bili.player.chapters) == 0) {
		a.bili.player.chaptersOpen = false
	}
	a.mainVideo.begin(a.win)
	a.videoRotation.show(a.rotationVideo())
	a.mainVideo.rotation = &a.videoRotation
	defer a.mainVideo.end()
	switch a.mode {
	case modeHongguo:
		a.mainVideo.off = !a.hgPlaying() || a.settingsOpen || a.upd.dialogOpen || a.hgModalOpen() || a.picViewer.open
	case modeBili:
		a.mainVideo.off = !(a.biliPlaying() || a.biliLivePlaying()) || a.settingsOpen || a.upd.dialogOpen || a.biliModalOpen() || a.picViewer.open
	case modeRenren:
		a.mainVideo.off = !a.rrPlaying() || a.settingsOpen || a.upd.dialogOpen || a.rrModalOpen() || a.picViewer.open
	case modeTVBox:
		a.mainVideo.off = !(a.tvPlaying() || a.tvLivePlaying()) || a.settingsOpen || a.upd.dialogOpen || a.tvModalOpen() || a.picViewer.open
	case modeLive:
		a.mainVideo.off = true
	}
	a.syncAwake()
	a.syncNowPlaying()
	t.Accent, t.AccentText = pal.accent, white
	t.Inverse, t.InverseText = onOff(pal.dark, white, ui.Hex("#11141e")), onOff(pal.dark, ui.Hex("#11141e"), white) // toasts': by default the text is the Background, clear here
	t.Selection = pal.accent.Alpha(0.35)
	t.Font = a.themeFont()
	c.SetTheme(&t)
	defer a.sweepModeImages(a.hubUI.open)
	defer a.saveSettings()

	settingsInputFocused := c.Focused(a.settingsSearchBox) || c.Focused(a.settingsKeyBox) || c.Focused(a.hgSignerURLBox) || c.Focused(a.hgSignerTokenBox) || c.Focused(a.dmBlockBox) || c.Focused(a.uiFontBox)
	hgSearchFocused := a.mode == modeHongguo && a.hg != nil && c.Focused(a.hg.searchBox)
	biliSearchFocused := a.mode == modeBili && a.bili != nil && c.Focused(a.bili.searchBox)
	biliPlayerInputFocused := a.mode == modeBili && a.bili != nil &&
		((a.bili.player != nil && (c.Focused(a.bili.player.dmInputBox) || c.Focused(a.bili.player.cmInputBox))) ||
			(a.bili.live != nil && c.Focused(a.bili.live.chatBox)))
	rrInputFocused := a.mode == modeRenren && a.rr != nil &&
		(c.Focused(a.rr.searchBox) || c.Focused(a.rr.mobileBox) || c.Focused(a.rr.smsCodeBox))
	tvInputFocused := a.mode == modeTVBox && a.tv != nil && a.tv.inputFocused(c)
	mlInputFocused := a.mode == modeLive && a.ml != nil && a.ml.inputFocused(c)
	modalOpen := a.quitConfirmOpen || a.settingsOpen || a.upd.dialogOpen || a.picViewer.open || a.hgModalOpen() || a.biliModalOpen() || a.rrModalOpen() || a.tvModalOpen() || a.liveModalOpen() || a.hubUI.open || a.dl.open
	pageSearch := c.Focused(a.searchBox) || hgSearchFocused || biliSearchFocused ||
		rrInputFocused && c.Focused(a.rr.searchBox) || tvInputFocused && c.Focused(a.tv.searchBox) ||
		mlInputFocused && c.Focused(a.ml.searchBox)
	composerFocused := settingsInputFocused || biliPlayerInputFocused
	// Any other field taking text keeps the keys too, as Hongguo's 弹幕 bar (#1222): no list of boxes stays whole.
	otherInput := !pageSearch && (rrInputFocused || tvInputFocused || mlInputFocused || c.FocusTakesText())
	textFocused := composerFocused || pageSearch || otherInput
	if !modalOpen && !composerFocused && !otherInput {
		groups := a.visibleModeGroups()
		for idx := range min(9, len(groups)) {
			i := idx
			c.OnShortcut(ui.Cmd, ui.Key1+ui.Key(i), func() { a.triggerModeGroupKey(i) })
		}
	}
	if !modalOpen && !textFocused {
		for _, k := range a.bound(actCycleMode).combos {
			if a.mode == modeLive && a.livePlaying() && k.mods == 0 && k.key == ui.KeyM {
				continue // M mutes the focused cell while MyLive has a stream loaded
			}
			c.OnShortcut(k.mods, k.key, func() {
				if !c.ShortcutRepeated() {
					a.cycleMode()
				}
			})
		}
		if a.hgPlaying() && a.hg.player != nil {
			a.hgPickerKeys(c) // before ↑/↓, the seek keys and Escape, which it takes while 选集 picks
		}
	}
	if a.hgPlaying() && !modalOpen && !textFocused {
		onArrow(c, ui.KeyDown, true, func() { a.hgSwipe(1) })
		onArrow(c, ui.KeyUp, true, func() { a.hgSwipe(-1) })
	}
	if a.biliPlaying() && !modalOpen && !textFocused {
		onArrow(c, ui.KeyDown, true, func() { a.biliStepPart(1) })
		onArrow(c, ui.KeyUp, true, func() { a.biliStepPart(-1) })
		if bp := a.bili.player; bp != nil && len(bp.chapters) > 0 {
			c.OnShortcut(0, ui.KeyO, func() {
				if !c.ShortcutRepeated() {
					a.biliToggleChaptersMenu(bp)
				}
			})
		}
	}
	if a.rrPlaying() && !modalOpen && !textFocused {
		onArrow(c, ui.KeyDown, true, func() { a.rrStepEpisode(1) })
		onArrow(c, ui.KeyUp, true, func() { a.rrStepEpisode(-1) })
	}
	if a.tvPlaying() && !modalOpen && !textFocused {
		onArrow(c, ui.KeyDown, true, func() { a.tvStepEpisode(1) })
		onArrow(c, ui.KeyUp, true, func() { a.tvStepEpisode(-1) })
	}
	if a.autoScroll.on() {
		// Before the page's Esc, which would go back too.
		c.OnShortcut(0, ui.KeyEscape, a.autoScroll.stop)
	}
	c.OnShortcut(0, ui.KeyEscape, func() {
		if a.biliCloseChaptersOnEscape() {
			return
		}
		a.escape()
	})
	a.playerKeys(c, modalOpen || textFocused, false)
	// A mouse's back button goes back, after the player's keys: bound to an
	// action there (#331), the first shortcut registered takes it.
	c.OnShortcut(0, ui.KeyBack, a.escape)
	// F5 reloads MyBili's list showing (#351), after the player's keys so
	// an action bound to F5 there keeps it.
	if a.mode == modeBili && !modalOpen && !textFocused {
		c.OnShortcut(0, ui.KeyF5, func() {
			if !c.ShortcutRepeated() {
				a.biliRefreshKey()
			}
		})
	}
	if a.mode == modeLive && !modalOpen && !textFocused {
		a.liveKeys(c)
	}
	c.OnWindowShortcut(ui.Cmd|ui.Shift, ui.KeyT, func() {
		if !c.ShortcutRepeated() {
			a.toggleAlwaysOnTop()
		}
	})
	c.OnWindowShortcut(ui.Cmd|ui.Shift, ui.KeyBracketLeft, func() { a.pickSeeThrough(a.seeThrough - 0.1) })
	c.OnWindowShortcut(ui.Cmd|ui.Shift, ui.KeyBracketRight, func() { a.pickSeeThrough(a.seeThrough + 0.1) })
	c.OnWindowShortcut(ui.Cmd, ui.KeyEqual, func() { a.stepZoom(1) })
	c.OnWindowShortcut(ui.Cmd|ui.Shift, ui.KeyEqual, func() { a.stepZoom(1) }) // ⌘+ where + takes Shift
	c.OnWindowShortcut(ui.Cmd, ui.KeyMinus, func() { a.stepZoom(-1) })
	c.OnWindowShortcut(ui.Cmd, ui.Key0, func() { a.stepZoom(0) })
	root := ui.Box(c).Fill().Font(t.Font)
	root.ObserveInput(func(ev ui.InputEvent) { a.autoScrollInput(c, ev) })
	shortVideoBlocked := modalOpen || textFocused
	if toggle := a.playPause(modalOpen || textFocused, shortVideoBlocked); toggle != nil {
		// 播放/暂停 works wherever the focus is, as in MySpotify: on the box
		// around everything it comes before a button the pointer focused,
		// which would take Space as a click; on the window, as nothing has
		// the focus.
		for _, k := range a.bound(actPlayPause).combos {
			fn := toggle
			root.OnShortcut(k.mods, k.key, fn)
			c.OnShortcut(k.mods, k.key, fn)
		}
	}
	content := func() {
		a.beginDockBackToTop()
		defer a.finishDockBackToTop(c)
		if a.mode == modeHongguo {
			a.hgView(c)
			return
		}
		if a.mode == modeBili {
			a.biliView(c)
			return
		}
		if a.mode == modeRenren {
			a.rrView(c)
			return
		}
		if a.mode == modeTVBox {
			a.tvView(c)
			return
		}
		if a.mode == modeLive {
			a.liveView(c)
			return
		}
	}
	root.Children(func() {
		content()
		a.autoScrollFrame(c, root)
	})
	if !modalOpen {
		a.searchKeys(c, textFocused || c.FocusTakesText())
	}
	if a.mode == modeHongguo && a.hg != nil && c.Focused(a.hg.searchBox) && !a.isHGOrbit() {
		a.hgSearchList(c)
	}
	if a.mode == modeBili && a.bili != nil && c.Focused(a.bili.searchBox) {
		a.biliSearchList(c)
	}
	if a.mode == modeRenren && a.rr != nil && c.Focused(a.rr.searchBox) {
		a.rrSearchList(c)
	}
	a.brandMenu(c, a.brandMenuLeft())
	a.settingsDialog(c)
	a.updateDialog(c)
	a.picViewerDialog(c) // comment pictures, of whichever mode
	a.downloadsDialog(c)
	if a.mode == modeHongguo {
		a.hgLoginDialog(c)
		a.hgAccountDialog(c)
	}
	if a.mode == modeBili {
		a.biliLoginDialog(c)
		a.biliAccountDialog(c)
		a.biliFavDialog(c)
	}
	if a.mode == modeRenren {
		a.rrLoginDialog(c)
		a.rrAccountDialog(c)
	}
	if a.mode == modeTVBox {
		a.tvSiteMenu(c)
		a.tvSubDialog(c)
	}
	if a.mode == modeLive {
		a.liveDialogs(c)
	}
	a.hubOverlay(c) // 历史 / 全部来源搜索, over whichever mode shows
	a.quitConfirmDialog(c)
	a.indicatorElsewhere(c)
	a.settleSpeed(c)
	if a.toast != "" {
		log.Printf("toast: %s", a.toast)
		c.Toast(tl(a.toast))
		a.toast = ""
	}
	a.flushSaveToasts(c)
	if a.mode == modeHongguo && a.pip != nil { // 小窗 follows what this window plays
		a.pip.Invalidate()
	}
	a.biliInvalidateWindows()
	a.liveInvalidateWindows()
}

type saveProgressToast struct {
	id    string
	title string
}

// flushSaveToasts drains queued download progress and outcome toasts.
// In-flight updates (Timeout < 0) mutate saveProgress in place instead of
// calling c.AddToast on every progress tick, which resets mygo's toast age and
// restarts its fade-in animation (causing strobing on fast downloads, #1246).
// Final outcomes (Timeout >= 0) clear the active progress pill and show via
// mygo's standard timed toast.
func (a *app) flushSaveToasts(c *ui.Context) {
	if len(a.saveToasts) > 0 {
		queued := a.saveToasts
		a.saveToasts = nil
		for _, t := range queued {
			if t.Timeout < 0 && t.ID != "" {
				if i := slices.IndexFunc(a.saveProgress, func(p saveProgressToast) bool { return p.id == t.ID }); i >= 0 {
					a.saveProgress[i].title = t.Title
				} else {
					a.saveProgress = append(a.saveProgress, saveProgressToast{id: t.ID, title: t.Title})
					c.CloseToast(t.ID)
				}
				continue
			}
			if t.ID != "" {
				a.saveProgress = slices.DeleteFunc(a.saveProgress, func(p saveProgressToast) bool { return p.id == t.ID })
			}
			c.AddToast(t)
		}
	}
	if len(a.saveProgress) == 0 {
		return
	}
	a.renderSaveProgressViewport(c)
}

// renderSaveProgressViewport shares the bottom toast viewport between any
// timed mygo toasts and steady in-flight download progress pills so they stack
// cleanly without overlapping or re-triggering entrance animations.
func (a *app) renderSaveProgressViewport(c *ui.Context) {
	t := c.Theme()
	fill, text := t.Inverse, t.InverseText
	if fill == ui.Transparent {
		fill = t.Text
	}
	if text == ui.Transparent {
		text = t.Background
	}
	w, _ := c.Size()
	maxW := max(0, w-t.Space(12))
	const fade = 200 * time.Millisecond
	ui.ToastViewportBase(c, func(viewport ui.Element, toasts []ui.Toast) {
		viewport.Bottom(t.Space(6)).AlignItems(ui.Center).Gap(t.Space(2))
		for _, ts := range toasts {
			p := ui.ToastBase(c, ts)
			box := p.Root.Row().AlignItems(ui.Center).Gap(t.Space(4)).
				Padding(t.Space(2.5), t.Space(4)).Radius(t.Space(2)).MaxWidth(maxW).
				Background(fill).TextColor(text).
				Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.25))
			if left := p.Left(); left > 0 {
				if left < fade {
					box.Opacity(float32(left) / float32(fade))
					c.AnimationFrame()
				} else {
					c.After(left - fade)
				}
			}
			box.Children(func() {
				if ts.Description == "" {
					rawText(c, ts.Title)
				} else {
					ui.Column(c).Shrink(1).Gap(t.Space(0.5)).Children(func() {
						rawText(c, ts.Title).FontWeight(600)
						rawText(c, ts.Description).TextColor(text.Alpha(0.75))
					})
				}
				if ts.Action == "" {
					return
				}
				b := p.ActionButton().Padding(t.Space(1), t.Space(2.5)).Radius(t.Radius).
					TextColor(t.Accent.Mix(text, 0.35)).FontWeight(600)
				if b.Hovered() {
					b.Background(text.Alpha(0.12))
				}
				b.Children(func() { rawText(c, ts.Action) })
			})
		}
		start := max(0, len(a.saveProgress)-3)
		for _, sp := range a.saveProgress[start:] {
			ui.Row(c.Key("save-progress:"+sp.id)).Role(ui.RoleStatus).
				AlignItems(ui.Center).Gap(t.Space(4)).
				Padding(t.Space(2.5), t.Space(4)).Radius(t.Space(2)).MaxWidth(maxW).
				Background(fill).TextColor(text).
				Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.25)).
				Children(func() {
					rawText(c, sp.title).FontFeatures(digitFeatures(c))
				})
		}
	})
}
// The search field's room in the top bar, between what is at its left (back
// and the title, or the brand) and the buttons at the right, each as laid out
// the frame before: the buttons are as many and as wide as the mode, the
// login, the update and the OS make them, which no number kept here knows.
const (
	topGap      = 12  // the least between the field and either side
	searchMinW  = 200 // the field's least, which a long title gives way to
	searchMaxW  = 460
	searchIconW = 250 // narrower, its 搜索 button an icon alone
)

// searchField is where the search field sits in the window: its left edge
// and width, centered over the content where it has the room, else as wide as
// the room allows, against the buttons at the right.
func (a *app) searchField(c *ui.Context) (left, width float32) {
	w, _ := a.roomSize(c)
	l, r := a.topLeftEnd, a.topRightX
	if l <= 0 { // not laid out yet: the brand's width
		l = brandBarLeft() + 150
	}
	if r <= 0 {
		r = w - 330
	}
	l, r = l+topGap, r-topGap
	mid := (w + a.pageLeft()) / 2
	if width = min(searchMaxW, 2*min(mid-l, r-mid)); width >= 220 {
		return mid - width/2, width
	}
	width = max(0, min(searchMaxW, r-l))
	return r - width, width
}

// topLeftMax is the most the top bar's left group (back and the title) takes,
// so that the search field keeps enough width without forcing the fixed-width
// brand switcher and refresh button to overflow under the search field.
func (a *app) topLeftMax(c *ui.Context) float32 {
	w, _ := a.roomSize(c)
	r := a.topRightX
	if r <= 0 {
		r = w - 330
	}
	minSearch := min(float32(searchMinW), max(180, r-brandBarLeft()-210))
	return max(80, r-2*topGap-minSearch-brandBarLeft())
}

// measured keeps v, a size laid out last frame that the next one lays out
// by, and has that frame come once it changed.
func measured(c *ui.Context, at *float32, v float32) {
	measuredServices(c.Services(), at, v)
}

func measuredServices(sv ui.Services, at *float32, v float32) {
	if math.Abs(float64(*at-v)) > 0.05 {
		*at = v
		sv.Invalidate()
	}
}

// topLeft is the top bar's left group, its right edge measured for the
// search field.
func (a *app) topLeft(c *ui.Context, key string, children func()) {
	g := ui.Row(c.Key(key)).Gap(4).AlignItems(ui.Center).Shrink(1).MinWidth(0).MaxWidth(a.topLeftMax(c))
	if b := g.Bounds(); b.W > 0 {
		measured(c, &a.topLeftEnd, b.X+b.W)
	}
	sv := c.Services()
	g.Draw(func(_ *ui.Painter, r ui.Rect) {
		if r.W > 0 {
			measuredServices(sv, &a.topLeftEnd, r.X+r.W)
		}
	})
	g.Children(children)
}

// searchButton is the field's 搜索, an icon alone in a narrow field.
func searchButton(c *ui.Context, key string, fieldW float32) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Height(34).PaddingX(14).Gap(6).AlignItems(ui.Center).FocusRing(false).Label(tl("搜索按钮")).Radius(0, 10, 10, 0)
	if b.Hovered() {
		b.Background(pal.hover)
	}
	return b.Children(func() {
		ui.Icon(c, iconSearch).Size(15, 15).TextColor(pal.text)
		if fieldW >= searchIconW {
			ui.Text(c, tl("搜索")).FontSize(13.5).FontWeight(600).TextColor(pal.text)
		}
	})
}

// coverShape is the shape Douyin crops a list's covers to, which the grid's
// cards take whole rather than crop them again: Douyin's 横封面 in 精选,
// search and series; its 竖封面 in a profile's lists (作品, 喜欢, 收藏, 观看历史,
// 稍后再看); a live room's own picture in 直播.
type coverShape uint8

const (
	landscapeCovers coverShape = iota // 4:3
	portraitCovers                    // 3:4
	liveCovers                        // 16:9
)

// ratio is a card's cover, width over height.
func (s coverShape) ratio() float32 {
	switch s {
	case portraitCovers:
		return 3.0 / 4
	case liveCovers:
		return 16.0 / 9
	}
	return 4.0 / 3
}

// minWidth is a card's narrowest: an upright one shows as much as a wide
// one does narrower, and a row holds more of them.
func (s coverShape) minWidth() float32 {
	if s == portraitCovers {
		return 200
	}
	return 260
}

// bigSpan is how many of cols columns colW wide 精选's big card spans, h
// high: those that make it the nearest to 16:9, two at least and one left
// for the cards beside it, which a window of the usual size shows with it.
func bigSpan(cols int, colW, h float32) int {
	off := func(n int) float32 { d := spanWidth(n, colW) - h*16/9; return max(d, -d) }
	best := 2
	for n := 3; n < cols; n++ {
		if off(n) < off(best) {
			best = n
		}
	}
	return best
}

// spanWidth is n columns colW wide and the gaps between them.
func spanWidth(n int, colW float32) float32 { return float32(n)*colW + 16*float32(n-1) }

// pickHoverDelay is how long the pointer rests on a B 站 cover before its
// preview plays, so passing over the grid opens no stream.
const pickHoverDelay = 350 * time.Millisecond

// previewControls are the playing card's 暂停/播放 at its bottom left and
// 声音 at its bottom right (#210).
func previewControls(c *ui.Context, paused, sound *bool, changed func()) {
	ui.Row(c.Key("preview-controls")).Absolute().Left(6).Right(6).Bottom(6).AlignItems(ui.Center).Children(func() {
		if iconButton(c.Key("preview-play"), onOff(*paused, iconPlay, iconPause), 14, white, onOff(*paused, "播放预览", "暂停预览")).
			Background(ui.RGBA(0, 0, 0, 0.45)).Clicked() {
			*paused = !*paused
			changed()
		}
		ui.Box(c).Grow(1)
		if iconButton(c.Key("preview-sound"), onOff(*sound, iconVolume, iconMuted), 14, white, onOff(*sound, "预览静音", "预览打开声音")).
			Background(ui.RGBA(0, 0, 0, 0.45)).Clicked() {
			*sound = !*sound
			changed()
		}
	})
}

// controlsHideAfter is how long the bottom playback bar stays visible after
// pointer activity or switching to a video before fading out during playback.
const controlsHideAfter = 2500 * time.Millisecond

const doubleClickWait = 250 * time.Millisecond

const likeHeartTime = 500 * time.Millisecond

// stageTopOverlay draws the top-left 退出网页全屏 back button over the
// short-video stage in 网页全屏 (#549), matching biliStageTopOverlay. It fades
// with the stage HUD, clears the OS window buttons, and keeps the HUD pinned
// while hovered.
func (a *app) stageTopOverlay(c *ui.Context, alpha float32, active bool) bool {
	if alpha <= 0.01 && !active {
		return false
	}
	padL, padR := a.windowButtonsInset(c, 16)
	padR = stageClock(c, padR, alpha)
	row := ui.Row(c.Key("stage-top")).Absolute().Top(0).Left(0).Right(0).Padding(14, padR, 28, padL).Gap(10).
		AlignItems(ui.Center).Opacity(alpha).PassThrough().
		Gradient(ui.RGBA(0, 0, 0, 0.56), ui.RGBA(0, 0, 0, 0), 180)
	hovered := false
	row.Children(func() {
		back := iconButton(c.Key("theater-back"), iconBack, 18, white, "退出网页全屏")
		if !active {
			back.PassThrough()
		}
		if active && back.Hovered() {
			hovered = true
		}
		if back.Clicked() {
			a.setFullScreen(false)
		}
	})
	return hovered
}

func (a *app) playbackCover(c *ui.Context, bmp *ui.Bitmap, fit ui.Fit) {
	// Keep the cover above the native layer until that layer can display a frame.
	ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Background(ui.RGB(0, 0, 0)).PassThrough().Children(func() {
		if bmp != nil {
			ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(fit).PassThrough()
		}
	})
}

const slideTime = 320 * time.Millisecond

// slideIn draws the step to what shows, to, whose cover from img is cover,
// over the picture (whose native layer cannot move) and h tall, until it is
// over; then the picture shows as it is.
func (a *app) slideIn(c *ui.Context, to any, cover string, img *images, h float32) {
	a.slideInFit(c, to, cover, img, h, ui.Contain)
}

func (a *app) slideInFit(c *ui.Context, to any, cover string, img *images, h float32, fit ui.Fit) {
	sl := a.slide
	if sl == nil || h <= 0 {
		return
	}
	if sl.to != to {
		a.slide = nil
		return
	}
	box := ui.Box(c.Key(fmt.Sprint("slide", sl.n))).Absolute().Top(0).Left(0).Right(0).Bottom(0).Clip().PassThrough()
	if started := ui.Local(box, "started", func() bool { return false }); !*started {
		box.Jump("t", 0)
		*started = true
	}
	t := box.AnimateTo("t", 1, ui.Animation{Duration: slideTime, Ease: func(x float32) float32 { return 1 - (1-x)*(1-x)*(1-x) }})
	if t >= 0.999 {
		a.slide = nil
		return
	}
	off := h * float32(sl.dir)
	box.Background(ui.RGB(0, 0, 0)).Children(func() {
		for _, it := range []struct {
			url string
			y   float32
		}{{sl.from, -off * t}, {cover, off * (1 - t)}} {
			page := ui.Box(c).Absolute().Left(0).Right(0).Top(it.y).Height(h)
			if bmp := img.get(it.url); bmp != nil {
				page.Children(func() { ui.Image(c, bmp).Fill().Fit(fit) })
			}
		}
	})
}

// listFade is how tall the foot of a list in a panel fades, and the room
// the list keeps at its end, so its last row scrolls clear of the fade.
const listFade = 24

// listFoot fades the foot of the list filling its parent into the panel's
// color, rather than cutting the row there in a hard line at the panel's
// edge. The scroll bar beside the list stays clear of it.
func listFoot(c *ui.Context) {
	ui.Box(c).Absolute().Left(0).Right(barGutter).Bottom(0).Height(listFade).ZIndex(1).
		Gradient(pal.raised.Alpha(0), pal.raised, 180).PassThrough()
}

var captionShade = ui.RGBA(0, 0, 0, 0.55)

func captionToggleButton(c *ui.Context, key, label string, hovered *bool) bool {
	btn := ui.ButtonBase(c.Key(key)).Height(22).PaddingX(8).Radius(6).AlignItems(ui.Center).
		AlignSelf(ui.Start).FocusRing(false).Label(tl(label))
	over := btn.Hovered()
	if over && hovered != nil {
		*hovered = true
	}
	btn.Background(ui.RGBA(255, 255, 255, onOff[float32](over, 0.24, 0.14))).Children(func() {
		ui.Text(c, tl(label)).FontSize(12).FontWeight(600).TextColor(white).
			TextShadow(0, 1, 2, ui.RGBA(0, 0, 0, 0.9)).SingleLine()
	})
	return btn.Clicked()
}

func (a *app) barMore(c *ui.Context, extra []func()) {
	if len(extra) == 0 {
		a.barMoreOpen = false
		return
	}
	b := iconButton(c.Key("bar-more"), iconMore, 16, onOff(a.barMoreOpen, vid.accent, white), "更多播放选项").Tooltip(tl("更多"))
	if b.Clicked() {
		a.barMoreOpen = !a.barMoreOpen
	}
	barMenu(c, "bar-more-menu", b, &a.barMoreOpen, 356, func() {
		ui.Row(c).Wrap().Gap(6).Padding(4).AlignItems(ui.Center).Children(func() {
			for _, draw := range extra {
				draw()
			}
		})
	})
}

// danmakuField is where a bullet comment is written, Douyin's and 红果's:
// Enter or 发送 calls send, which posts *text where the video plays, for
// everyone watching to see.
func danmakuField(c *ui.Context, key string, text *string, box *ui.Handle, send func()) ui.Element {
	field := ui.Row(c.Key(key+"-bar")).Width(260).Height(30).Radius(8).PaddingStart(10).Gap(4).AlignItems(ui.Center).Background(ui.RGBA(255, 255, 255, 0.12)).Margin(0, 0, 0, 4)
	return field.Children(func() {
		in := ui.TextInputBase(c.Key(key+"-input"), text).Bind(box).Grow(1).Placeholder(tl("发一条友好的弹幕吧")).PlaceholderColor(vid.faint).TextColor(vid.text).FontSize(12.5).Label(tl("弹幕内容"))
		if in.Submitted() {
			send()
		}
		b := ui.ButtonBase(c.Key(key+"-send")).Height(30).PaddingX(12).Radius(0, 8, 8, 0).Center().FocusRing(false).Label(tl("发送弹幕"))
		ready := strings.TrimSpace(*text) != ""
		b.Background(onOff(ready, vid.accent, ui.RGBA(255, 255, 255, 0.08))).Children(func() {
			ui.Text(c, tl("发送")).FontSize(12.5).FontWeight(600).TextColor(onOff(ready, white, ui.RGBA(255, 255, 255, 0.5)))
		})
		if b.Clicked() {
			send()
		}
	})
}

// inPip is where the main window's player was while 小窗 plays it: the
// cover, dimmed, and a way back.
func (a *app) inPip(c *ui.Context, cover *ui.Bitmap) {
	if cover != nil {
		ui.Image(c, cover).Fill().Fit(ui.Contain).Opacity(0.3)
	}
	ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Gap(14).Children(func() {
		ui.Icon(c, iconPip).Size(44, 44).TextColor(white)
		ui.Text(c, tl("小窗播放中")).FontSize(15).FontWeight(600).TextColor(white)
		if ui.Button(c.Key("pip-back"), tl("回到这里播放")).Clicked() {
			a.setPip(false)
		}
	})
}

// pipView is 小窗: the current video alone, 红果's episode (#150) or B 站's
// video, 番剧 or live room (#297), which
// drags the window, with its bullet comments as the main window would show
// them. Under the pointer the progress, the previous and next video or
// episode, a play button, 回到主窗口 and a close one, which pauses as it
// leaves the main window minimized (#177), as a browser's
// picture-in-picture does (#178). Escape is 回到主窗口.
func (a *app) pipView(c *ui.Context) {
	var hp *hgPlayer
	if a.mode == modeHongguo && a.hg != nil {
		hp = a.hg.player
	}
	// B 站's video, 番剧 or live room (#297), as the player page shows it.
	var (
		bp *biliPlayer
		lp *biliLivePlayer
	)
	switch {
	case a.biliPlaying() && a.bili.player != nil:
		bp = a.bili.player
	case a.biliLivePlaying() && a.bili.live != nil:
		lp = a.bili.live
	}
	// MyLive's cell, the wheel and ↑/↓ going through the cells playing.
	ls, lcell := a.livePipCell()
	var toggle func()
	switch {
	case a.mode == modeHongguo:
		toggle = a.hgTogglePlay
	case bp != nil:
		toggle = a.biliTogglePlay
	case lp != nil:
		toggle = a.biliToggleLivePlay
	case lcell != nil:
		toggle = func() { a.liveToggleCellPlay(ls) }
	}
	c.OnShortcut(0, ui.KeyEscape, func() { a.leavePip(); a.redraw() })
	for _, k := range a.bound(actPlayPause).combos {
		c.OnShortcut(k.mods, k.key, func() { toggle(); a.redraw() })
	}
	var nav func(d int) // 上一个 and 下一个's step, which the wheel and ↑/↓ take too (#371)
	for key, d := range map[ui.Key]int{ui.KeyDown: 1, ui.KeyUp: -1} {
		onArrow(c, key, true, func() {
			if nav != nil {
				a.pipStep(nav, d)
			}
		})
	}
	a.playerKeys(c, false, true)
	if lcell != nil {
		a.volumeKeys(c, false, func(d float64) { a.liveNudgeCellVolume(ls, d) })
	}
	c.OnShortcut(ui.Cmd|ui.Shift, ui.KeyT, func() {
		if !c.ShortcutRepeated() {
			a.togglePipAlwaysOnTop()
		}
	})
	c.OnShortcut(ui.Cmd|ui.Shift, ui.KeyBracketLeft, func() { a.pickSeeThrough(a.seeThrough - 0.1); a.redraw() })
	c.OnShortcut(ui.Cmd|ui.Shift, ui.KeyBracketRight, func() { a.pickSeeThrough(a.seeThrough + 0.1); a.redraw() })
	t := *ui.DarkTheme()
	t.Inverse, t.InverseText = t.Text, t.Background // keep tooltip text opaque over the transparent video surface
	t.Background = ui.Color{}
	t.Font = a.themeFont()
	c.SetTheme(&t)
	a.syncAwake() // paused here while the main window builds no frame
	a.pipVideo.begin(a.pip)
	defer a.pipVideo.end()
	box := ui.Box(c).Fill().Font(t.Font).HandleInput(func(ev ui.InputEvent) bool {
		delta, ok := wheelVolume(ev)
		if !ok {
			return false
		}
		if ev.Mods&ui.Alt != 0 {
			switch {
			case lcell != nil:
				a.liveNudgeCellVolume(ls, delta)
			case bp != nil && bp.owner != nil:
				bp.owner.nudgeVolume(delta)
			case hp != nil || bp != nil || lp != nil:
				a.nudgeVolume(delta)
			default:
				return false
			}
			a.redraw()
			return true
		}
		if nav == nil {
			return false
		}
		if ev.Precise { // a trackpad's swipe: one step
			same := ev.Time.Sub(a.swipeAt) < 200*time.Millisecond
			a.swipeAt = ev.Time
			if same {
				return true
			}
		}
		a.pipStep(nav, onOff(ev.DY > 0, 1, -1))
		return true
	})
	box.Children(func() {
		a.pipVideo.background(c, ui.RGB(0, 0, 0))
		// Over the background, which takes the wheel: it comes up to box
		// whatever shows, as the next video loads too.
		ui.Box(c.Key("pip-wheel")).Absolute().Top(0).Left(0).Right(0).Bottom(0)
		paused, title := a.paused, ""
		// What the bar has for what plays: the progress, the step to the
		// previous (-1) or next (+1) one, and the comments flying at w×h.
		var (
			progress             func()
			step                 func(d int)
			canPrev, canNext     bool
			prevLabel, nextLabel = "上一个", "下一个"
			fly                  func(w, h float32, late time.Duration) ([]dmFlying, time.Duration)
		)
		var waiting string
		defer func() { nav = step }() // set below for 红果 and B 站
		switch {
		case hp != nil:
			vp := hp.displayVP()
			if vp != nil {
				a.pipVideo.video(c, vp, false, ui.Element{}, 0).Fill().Fit(ui.Contain)
				a.fitPip(vp.Size())
			}
			if videoPictureReady(hp.pl.vp) {
				hp.poster = ""
			} else if !videoPictureReady(vp) {
				a.hgPlaybackCover(c, a.hg, hp.stageCover())
				waiting = onOff(hp.errInfo.Message == "" && hp.listErr.Message == "", "正在加载…", "视频暂时无法播放")
			}
			paused, title = hp.paused, hp.series.Title
			if _, ok := hp.currentEpisode(); ok {
				title += fmt.Sprintf(" · 第%d集", hp.episodeNumber(hp.epIdx))
			}
			progress = func() { a.hgProgress(c, hp, hp.at(), hp.duration()) }
			step = func(d int) {
				hp.lastNav = time.Time{}
				a.hgStepEpisode(d)
			}
			canPrev, canNext = hp.epIdx > 0, hp.epIdx+1 < len(hp.episodes)
			prevLabel, nextLabel = "上一集", "下一集"
			fly = func(w, h float32, late time.Duration) ([]dmFlying, time.Duration) {
				return a.hgFly(hp, w, h, late, dmPointer{})
			}
		case bp != nil:
			paused, title = bp.paused, biliPipTitle(bp)
			if bp.pl.vp != nil {
				a.pipVideo.video(c, bp.pl.vp, false, ui.Element{}, 0).Fill().Fit(ui.Contain)
				a.fitPip(bp.pl.vp.Size())
			}
			if !videoPictureReady(bp.pl.vp) { // the next part or episode loading, not nothing to play
				a.biliPipWaiting(c, bp.video.Cover, "正在解析 B 站播放流…")
			}
			at, dur := bp.at(), bp.duration()
			progress = func() { a.biliProgress(c, bp, at, dur) }
			if hasPrev, hasNext, hasMulti := bp.episodeNav(); hasMulti {
				step = a.biliStepPart
				canPrev, canNext = hasPrev, hasNext
				prevLabel, nextLabel = "上一集", "下一集"
			}
			fly = func(w, h float32, late time.Duration) ([]dmFlying, time.Duration) {
				return a.biliFly(bp, w, h, late, dmPointer{})
			}
		case lp != nil:
			paused, title = lp.paused, lp.room.Title
			if lp.pl.vp != nil {
				a.pipVideo.video(c, lp.pl.vp, false, ui.Element{}, 0).Fill().Fit(ui.Contain)
				a.fitPip(lp.pl.vp.Size())
			}
			if !videoPictureReady(lp.pl.vp) {
				a.biliPipWaiting(c, lp.room.Cover, "正在连接 B 站直播流…")
			}
			fly = func(w, h float32, late time.Duration) ([]dmFlying, time.Duration) {
				return a.biliLiveFly(lp, w, h, late, dmPointer{})
			}
		case lcell != nil:
			a.liveTick(nil) // as the stage does, which the minimized window builds none of
			paused, title = lcell.paused, fmt.Sprintf("#%d %s", ls+1, lcell.displayTitle())
			if lcell.pl.vp != nil {
				a.pipVideo.video(c, lcell.pl.vp, false, ui.Element{}, 0).Fill().Fit(ui.Contain)
				a.fitPip(lcell.pl.vp.Size())
			}
			if !videoPictureReady(lcell.pl.vp) {
				waiting = onOff(lcell.paused, "已暂停", "正在连接直播流…")
			}
			if len(a.ml.visibleRoomSlots()) > 1 {
				step = a.liveStepPip
				canPrev, canNext = true, true
				prevLabel, nextLabel = "上一格", "下一格"
			}
			if a.ml.showsDanmaku(lcell) {
				fly = func(w, h float32, late time.Duration) ([]dmFlying, time.Duration) {
					return a.liveCellFly(lcell, w, h, late, dmPointer{})
				}
			}
		default:
			box.Center().Children(func() {
				ui.Text(c, tl(onOff(a.mode == modeHongguo, "在主窗口里选一部剧播放", "在主窗口里选一个视频播放"))).FontSize(13).TextColor(vid.muted)
			})
			return
		}
		if waiting != "" {
			ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().PassThrough().Children(func() {
				ui.Text(c, tl(waiting)).FontSize(13).TextColor(white).PassThrough()
			})
		}
		dmShown := true // a MyLive cell's fly comes only while its own 弹 is on
		switch {
		case hp != nil:
			dmShown = !a.dmHidden(modeHongguo)
		case bp != nil:
			dmShown = !a.dmHidden(modeBili) && !a.clear
		}
		if fly != nil && dmShown {
			a.danmakuLayer(c, "pip-danmaku", !paused, func(w, h float32, late time.Duration, _ dmPointer) ([]dmFlying, time.Duration) {
				return fly(w, h, late)
			})
		}
		canSpeed := hp != nil || bp != nil
		speedOpen := ui.Local(box, "pip-speed-open", func() bool { return false })
		if canSpeed {
			a.boostBadge(c)
		} else {
			*speedOpen = false
		}
		// Popovers pass outside presses through. The first click should only dismiss the menu.
		if !*speedOpen {
			ui.Box(c.Key("pip-picture")).Absolute().Top(0).Left(0).Right(0).Bottom(0).HandleInput(func(ev ui.InputEvent) bool {
				return a.pipPictureInput(ev, toggle, startPipSystemDrag)
			})
		}
		if !box.Hovered() && !paused && !*speedOpen {
			return
		}
		ui.Column(c).Absolute().Left(0).Right(0).Bottom(0).Gradient(ui.RGBA(0, 0, 0, 0), ui.RGBA(0, 0, 0, 0.6), 180).Children(func() {
			if progress != nil {
				progress()
			}
			ui.Row(c).Wrap().Padding(2, 6).GapX(4).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				stepButton := func(key string, icon *ui.SVG, label string, can bool, d int) {
					b := iconButton(c.Key(key), icon, 15, onOff(can, white, vid.faint), label)
					if !can {
						b.Disabled(true)
					} else if b.Clicked() {
						step(d)
						a.redraw()
					}
				}
				if step != nil {
					stepButton("pip-prev", iconBack, prevLabel, canPrev, -1)
				}
				if iconButton(c.Key("pip-toggle"), onOff(paused, iconPlay, iconPause), 16, white, onOff(paused, "播放", "暂停")).Clicked() {
					toggle()
					a.redraw()
				}
				if step != nil {
					stepButton("pip-next", iconNext, nextLabel, canNext, 1)
				}
				ui.Text(c, tl(title)).FontSize(12).TextColor(ui.RGBA(255, 255, 255, 0.85)).SingleLine().Basis(0).Grow(1).MinWidth(0)
				if canSpeed {
					a.pipSpeedButton(c, bp, speedOpen)
				}
				ui.Row(c).Wrap().GapX(4).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
					a.pipShapeButton(c)
					pipPinLabel := onOff(a.pipPinned(), "取消置顶", "窗口置顶")
					if iconButton(c.Key("pip-pin"), onOff(a.pipPinned(), iconPinFilled, iconPin), 16, onOff(a.pipPinned(), vid.accent, white), pipPinLabel).
						Tooltip(tl(pipPinLabel)).Clicked() {
						a.togglePipAlwaysOnTop()
					}
					if iconButton(c.Key("pip-stealth"), iconEyeOff, 16, onOff(a.stealth.on, vid.accent, white), onOff(a.stealth.on, "关闭隐身模式", "隐身模式")).Clicked() {
						a.toggleStealth()
						a.redraw()
					}
					if iconButton(c.Key("pip-back"), iconPipBack, 16, white, "回到主窗口").Clicked() {
						a.leavePip()
						a.redraw()
					}
					if iconButton(c.Key("pip-close"), iconClose, 15, white, "关闭小窗").Clicked() {
						if !paused {
							toggle()
						}
						a.setPip(false)
						a.redraw()
					}
				})
			})
		})
	})
}

type pipPress struct {
	x, y          float32
	down, dragged bool
	clicked       bool // the OS counts presses even when the first one was a drag
}

// Keep presses in the client for clicks and double clicks under 4 px (#620).
// At 4 px, hand the drag to the OS for snapping (#643), falling back to
// SetPosition where native dragging is unavailable.
func (a *app) pipPictureInput(ev ui.InputEvent, toggle func(), startDrag func(*mygo.Window) bool) bool {
	p := &a.pipPress
	if ev.Button != 0 {
		return false
	}
	if ev.Kind == ui.InputPointerDown {
		p.x, p.y, p.down, p.dragged = ev.X, ev.Y, true, false
		return true
	}
	if !p.down || (ev.Kind != ui.InputPointerMove && ev.Kind != ui.InputPointerUp) {
		return false
	}
	dx, dy := ev.X-p.x, ev.Y-p.y
	if !p.dragged && dx*dx+dy*dy >= 16 {
		p.dragged, p.clicked = true, false
		if ev.Kind == ui.InputPointerMove {
			// ReleaseCapture can synchronously send a canceled pointer up.
			drag := *p
			*p = pipPress{}
			if startDrag(a.pip) {
				return true
			}
			*p = drag
		}
	}
	if ev.Kind == ui.InputPointerUp {
		p.down = false
		double := p.clicked && ev.Clicks == 2
		p.clicked = !p.dragged && !ev.Canceled
		if p.clicked {
			toggle() // the second click undoes the first before returning
			if double {
				a.leavePip()
			}
			a.redraw()
		}
	} else if p.dragged && a.pip != nil {
		x, y := a.pip.Position()
		a.pip.SetPosition(x+int(math.Round(float64(dx))), y+int(math.Round(float64(dy))))
	}
	return true
}

// pipShapeButton is 小窗方向 in 小窗's bar (#371): 自动, 竖屏 or 横屏, a
// click on it the next of them.
func (a *app) pipShapeButton(c *ui.Context) {
	i := 0
	for j, p := range pipShapes {
		if p.value == a.pipShape {
			i = j
		}
	}
	label := pipShapes[i].label
	if pipChip(c.Key("pip-shape"), label, "小窗方向："+label, "小窗方向：自动跟随视频 / 固定竖屏 / 固定横屏，点一下切换").Clicked() {
		a.setPipShape(pipShapes[(i+1)%len(pipShapes)].value)
	}
}

func (a *app) pipSpeedButton(c *ui.Context, bp *biliPlayer, open *bool) {
	base := a.playSpeed()
	if bp != nil {
		base = a.biliSpeedFor(bp)
	}
	label := strings.TrimSuffix(fmt.Sprintf("%.2f", base), "0") + "x"
	if a.fwd.boosted {
		label = fmt.Sprintf("%gx", a.boostRateValue())
	}
	b := pipChip(c.Key("pip-speed"), label, "倍速："+label, "倍速")
	if a.fwd.boosted {
		b.Background(vid.accent)
	}
	if b.Clicked() {
		*open = !*open
	}
	// Fit both minimum shapes, 240×135 and 135×240.
	w, _ := c.Size()
	const cellW = 54
	cols := onOff(w >= 240, 4, 2)
	barMenu(c, "pip-speed-menu", b, open, float32(cols*cellW+12), func() {
		ui.Row(c).Wrap().GapY(1).Children(func() {
			for _, rate := range speeds {
				item := choice(c, fmt.Sprintf("%gx", rate), rate == base).Size(cellW, 26).PaddingX(3)
				if !item.Clicked() {
					continue
				}
				*open = false
				if bp != nil {
					a.biliSetSpeedFor(bp, rate)
				} else {
					a.setSpeed(a.mode, rate)
				}
				a.redraw()
			}
		})
	})
}

func pipChip(c *ui.Context, text, label, tip string) ui.Element {
	b := ui.ButtonBase(c).Height(22).PaddingX(7).Radius(6).Center().FocusRing(false).Label(tl(label)).Tooltip(tl(tip))
	if b.Hovered() {
		b.Background(ui.RGBA(255, 255, 255, 0.16))
	}
	return b.Children(func() {
		ui.Text(c, tl(text)).FontSize(11.5).FontWeight(600).TextColor(white).SingleLine()
	})
}

// redraw has both windows build again, after a change in the other one.
func (a *app) redraw() {
	a.refreshTrayMenu()
	if a.win != nil {
		a.win.Invalidate()
	}
	if a.pip != nil {
		a.pip.Invalidate()
	}
	a.biliInvalidateWindows()
	a.liveInvalidateWindows()
}

// The window's least size: what the dock, bars and rails need, or while a
// video plays, what the video alone and its bar need (网页全屏), so that a
// vertical drama can take a window as narrow as itself (#12).
const (
	minWinW, minWinH         = 960, 620
	launchWinW, launchWinH   = 1280, 820 // a first launch's, before window-state.json has one
	theaterMinW, theaterMinH = 400, 200  // a side panel, 360, floats in it
)

// theaterSide is a panel w wide in 网页全屏, the comments or the episodes: beside
// the video where the window leaves it theaterVideoW, else over it at the
// right, as a phone's sheet, the window as narrow as the user made it.
func (a *app) theaterSide(c *ui.Context, key string, w float32, panel func()) ui.Element {
	// Inset 16 all round: apart from the video beside it as from the window's
	// edges. Where the window's own buttons sit over its top (Windows' on the
	// right, or macOS's when the window leaves no room left of it), it starts
	// below them, so its own close button stays in reach.
	winW, _ := a.roomSize(c)
	top := float32(16)
	if bar := c.TitleBar(); bar.Right > 0 || winW-16-w < bar.Left {
		top = max(top, bar.Bottom+8)
	}
	box := ui.Row(c.Key(key)).Padding(top, 16, 16, 16).AlignItems(ui.Stretch)
	if !panelBeside(winW, w) {
		box.Absolute().Top(0).Right(0).Bottom(0).ZIndex(40)
	}
	return box.Children(panel)
}

// theaterVideoW is the least the video keeps beside a panel in 网页全屏: room
// for a bar's always-shown controls and 去黑边.
const theaterVideoW = 360

// dialogCaptionSafeTop returns the top inset a centered DialogBase backdrop
// needs so the dialog panel (and its top-right close button) sits below native
// top-right window caption buttons (Windows/Linux minimize/maximize/close).
func dialogCaptionSafeTop(c *ui.Context) float32 {
	if bar := c.TitleBar(); bar.Right > 0 {
		return max(bar.Bottom, bar.Height, float32(36)) + 8
	}
	if runtime.GOOS == "windows" {
		return topBarHeight + 8
	}
	return 0
}

// dialogSafeSize computes a centered DialogBase panel's size and backdrop top
// padding so the panel stays inside compact viewports and clears native
// top-right window caption buttons.
func dialogSafeSize(c *ui.Context, wantW, wantH, marginX, marginY float32) (panelW, panelH, topPad float32) {
	w, h := c.Size()
	topPad = dialogCaptionSafeTop(c)
	availW := max(float32(160), w-marginX)
	panelW = min(wantW, availW)
	bottomPad := float32(0)
	if topPad > 0 {
		bottomPad = 16
	}
	availH := max(float32(160), h-max(marginY, topPad+bottomPad))
	panelH = min(wantH, availH)
	return panelW, panelH, topPad
}

// panelBeside tells whether theaterSide lays a panel w wide beside the video
// in a window winW wide, rather than over it.
func panelBeside(winW, w float32) bool { return winW >= theaterVideoW+w+32 }

// commentsMinH is the least the comments keep under the video, for their
// tabs and a comment or two (#207).
const commentsMinH = 160

// belowSplit lays stage over panel, the comments or live chat under the
// video while 互动面板位置 is 下方 (#207, #325): the divider between them
// sizes the panel, its height kept in a.commentsH for every mode, and a
// double click on it puts back the default. stageMin is the least the video
// side keeps. The panel fills its pane's width (panelWidth): a width of its
// own, as the last frame's, would hold the page that wide as the window
// narrows.
func (a *app) belowSplit(c *ui.Context, key string, stageMin float32, stage func(), panel func()) {
	_, roomH := a.roomSize(c)
	def := max(commentsMinH, float32(math.Round(float64(roomH*0.42))))
	if a.commentsH <= 0 {
		a.commentsH = def
	}
	// Each pane is a row, as the stage and the panel are laid out beside each
	// other: they take the room's width, not their content's, which a stage
	// first laid out sizes to all its bar's buttons (barFit).
	ui.SplitVertical(c, &a.commentsH, func() {
		ui.Row(c.Key(key + "-stage")).Fill().MinWidth(0).AlignItems(ui.Stretch).Children(stage)
	}, func() {
		ui.Row(c.Key(key + "-pane")).Fill().MinWidth(0).AlignItems(ui.Stretch).Children(panel)
	}).SplitSecond().SplitReset(def).SplitLimits(ui.SplitLimits{FirstMin: stageMin, SecondMin: commentsMinH}).
		SplitGap(12).Label(tl("互动面板分隔条")).Grow(1).AlignSelf(ui.Stretch).MinWidth(0).MinHeight(0)
}

// theaterBelow is belowSplit in 网页全屏: the video over the panel, which
// keeps 16 from the window's edges.
func (a *app) theaterBelow(c *ui.Context, key string, stage, panel func()) {
	a.belowSplit(c, key, theaterMinH, stage, func() {
		ui.Row(c).Fill().Padding(0, 16, 16, 16).AlignItems(ui.Stretch).Children(panel)
	})
}

// panelWidth sizes a comments or chat panel: w wide beside the video, or its
// pane's whole width under it (belowSplit).
func (a *app) panelWidth(panel ui.Element, w float32) ui.Element {
	if a.commentsBelow {
		return panel.Grow(1).MinWidth(0)
	}
	return panel.Width(w)
}

// theaterDragH is how far down a player's stage moves the window in 网页全屏,
// which draws no top bar.
const theaterDragH = 44

// modeMinSize returns the non-player minimum window size for the active mode.
func (a *app) modeMinSize() (int, int) {
	return minWinW, minWinH
}

// syncMinSize fits the window's least size, and 网页全屏, to what it shows.
// While a video plays the window shrinks past what the dock, bars and rails
// need, and the video then fills it on its own (#16); grown back, the
// regular layout returns. Out of 网页全屏 by hand while that small, or with
// the video gone, the window takes back the size the regular layout last had.
func (a *app) syncMinSize(c *ui.Context) {
	var win sizedWindow
	if a.win != nil {
		win = a.win
	}
	w, h := c.Size()
	a.syncWindowSize(win, w, h, c.Zoom())
}

// sizedWindow is what syncWindowSize does with a window: *mygo.Window.
type sizedWindow interface {
	IsMaximized() bool
	IsFullScreen() bool
	IsMinimized() bool
	Bounds() mygo.Rectangle
	ContentBounds() mygo.Rectangle
	SetMinimumSize(width, height int)
	SetContentSize(width, height int)
}

// leastSizeSlack is how far under its least size, in the window's units, a
// view may be at the window's own: the frame, the sizes and their pixels are
// each rounded to whole ones.
const leastSizeSlack = 2

// syncWindowSize is syncMinSize for win, nil without a window, whose view
// is w by h, zoomed by z. Only a normal window has a size of the layout's:
// a maximized, full-screen or minimized one has the system's, which is
// neither kept as the regular size nor sized (#1007). Kept, a maximized
// frame came back as the bounds of a normal window too small for the
// layout, out of 网页全屏, its edges past the screen where no drag could
// reach them; sized, a maximized window lost its maximized state. The least
// size counts the window's frame, which on Windows has invisible borders
// that the view, w by h, does not: without them the view was too small at
// the window's least size, and sized back every frame of a drag, so that
// the window followed the pointer (#1417).
func (a *app) syncWindowSize(win sizedWindow, w, h, z float32) {
	player := a.showsPlayer()
	minW, minH := a.modeMinSize()
	minGrew := a.lastMinW > 0 && minW > a.lastMinW
	a.lastMinW = minW
	normal := !a.winFS
	if win != nil {
		normal = !win.IsMaximized() && !win.IsFullScreen() && !win.IsMinimized()
	}
	small := w*z < float32(minW)*z-leastSizeSlack || h*z < float32(minH)*z-leastSizeSlack
	switch {
	case a.autoTheater && !a.theater: // left by hand
		a.autoTheater = false
	case a.autoTheater && (!small || !player):
		a.theater, a.autoTheater = false, false
	case !a.theater && player && small && !a.wasSmall && !minGrew: // shrunk just now
		a.theater, a.autoTheater = true, true
	}
	a.wasSmall = small
	videoOnly := a.theater && player
	if !videoOnly && !small && normal {
		a.regularSize = [2]int{int(w), int(h)}
	}
	if win == nil {
		return
	}
	// The window's sizes are in its own units, z times the view's.
	zoomed := func(w, h int) [2]int {
		return [2]int{int(math.Ceil(float64(float32(w) * z))), int(math.Ceil(float64(float32(h) * z)))}
	}
	least := zoomed(minW, minH)
	if player {
		least = zoomed(theaterMinW, theaterMinH)
	}
	if normal {
		b, cb := win.Bounds(), win.ContentBounds()
		a.winFrame = [2]int{b.Width - cb.Width, b.Height - cb.Height}
	}
	least[0], least[1] = least[0]+a.winFrame[0], least[1]+a.winFrame[1]
	if least != a.minSize {
		a.minSize = least
		win.SetMinimumSize(least[0], least[1])
	}
	if !videoOnly && small && normal {
		size := zoomed(max(a.regularSize[0], minW), max(a.regularSize[1], minH))
		win.SetContentSize(size[0], size[1])
	}
}

// uiScales are 界面大小's steps (#37): the whole view zooms, text, icons
// and spacing alike, as a browser zooms a page.
var uiScales = []float32{0.9, 1, 1.1, 1.25, 1.5}

// zoomScale is 界面大小, 1 unless chosen.
func (a *app) zoomScale() float32 { return onOff(a.uiScale > 0, a.uiScale, 1) }

// stepZoom moves 界面大小 d steps; 0 puts it back to 100%.
func (a *app) stepZoom(d int) {
	z := float32(1)
	if d != 0 {
		i := 1
		for j, s := range uiScales {
			if s == a.zoomScale() {
				i = j
			}
		}
		z = uiScales[min(len(uiScales)-1, max(0, i+d))]
	}
	a.uiScale = z
	a.toast = fmt.Sprintf("界面大小 %d%%", int(math.Round(float64(z)*100)))
}

// installZoomMenu makes the zoom items of macOS's 显示 menu step 界面大小.
// The default menu's items zoom web pages only and do nothing here, yet
// take ⌘= ⌘- ⌘0 before the view sees them. Elsewhere there is no menu and
// the view's own shortcuts take the keys.
func (a *app) installZoomMenu() {
	if runtime.GOOS != "darwin" {
		return
	}
	zoom := func(d int) func(*mygo.MenuItem, *mygo.Window) {
		return func(*mygo.MenuItem, *mygo.Window) { a.post(func() { a.stepZoom(d) }) }
	}
	mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Role: mygo.RoleFileMenu},
		{Role: mygo.RoleEditMenu},
		{Role: mygo.RoleViewMenu, Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleToggleDevTools},
			mygo.Separator(),
			{Role: mygo.RoleResetZoom, Click: zoom(0)},
			{Role: mygo.RoleZoomIn, Click: zoom(1)},
			{Role: mygo.RoleZoomOut, Click: zoom(-1)},
			mygo.Separator(),
			{Role: mygo.RoleToggleFullScreen},
		}},
		{Role: mygo.RoleWindowMenu},
	}))
}

// fitZoom is the zoom the view takes: 界面大小, but no larger than lets the
// regular layout fit on the window's screen.
func (a *app) fitZoom() float32 {
	z := a.zoomScale()
	if z <= 1 || a.win == nil {
		return z
	}
	b, cb := a.win.Bounds(), a.win.ContentBounds()
	work := mygo.Screen.DisplayMatching(b).WorkArea
	room := min(float32(work.Width-(b.Width-cb.Width))/minWinW, float32(work.Height-(b.Height-cb.Height))/minWinH)
	return max(1, min(z, room))
}

// showsPlayer tells whether the mode plays a video, which 网页全屏 fills.
func (a *app) showsPlayer() bool {
	switch a.mode {
	case modeHongguo:
		return a.hgPlaying()
	case modeBili:
		return a.biliPlaying() || a.biliLivePlaying()
	case modeRenren:
		return a.rrPlaying()
	case modeTVBox:
		return a.tvPlaying() || a.tvLivePlaying()
	case modeLive:
		return a.livePlaying()
	}
	return false
}

// canFit tells whether 贴合视频 shows: in 网页全屏, where the window is the
// video's to size.
func (a *app) canFit() bool { return a.theater && !a.fullScreen() }

// fitButtonW is what 去黑边 takes of a bar, with the gap before it.
const fitButtonW float32 = 80

// theaterPanel is the panel theaterSide shows beside the video, which
// 去黑边 plans around: w wide while open, 0 while closed, and how it closes.
type theaterPanel struct {
	w     float32
	close func()
}

// sidePanel is the theaterPanel w wide that open shows.
func sidePanel(open *bool, w float32) theaterPanel {
	return theaterPanel{w: onOff(*open, w, 0), close: func() { *open = false }}
}

// drawerPanel is sidePanel for a panel 互动面板位置 can put under the video,
// where 去黑边 plans for the video alone (#325).
func (a *app) drawerPanel(open *bool, w float32) theaterPanel {
	if a.commentsBelow {
		return theaterPanel{}
	}
	return sidePanel(open, w)
}

// fitPlan is what 去黑边 does: the window's content size it takes, in the
// view's units, and whether the panel closes first, as at that size it would
// float over the picture.
type fitPlan struct {
	w, h       float32
	closePanel bool
}

// pixels is the plan's content size in the window's DIPs, the view zoomed by z.
func (p fitPlan) pixels(z float32) (int, int) {
	return int(math.Round(float64(p.w * z))), int(math.Round(float64(p.h * z)))
}

// planFit is 去黑边 for a window win (content, in the view's units) in
// 网页全屏, a picture of shape r on its stage and a panel side wide beside it
// (0 while closed), with room for the content on the screen: the stage takes
// the picture's shape, the window kept within theaterMinW×theaterMinH, by
// growing the other way, and room. The panel stays where it leaves the
// picture theaterVideoW beside it, else closes. gain is how many px of black
// bars it takes away.
func planFit(win [2]float32, r, side float32, room [2]float32) (p fitPlan, gain float32) {
	beside := float32(0)
	if side > 0 && panelBeside(win[0], side) {
		beside = side + 32
	}
	sw, sh := win[0]-beside, win[1]
	tw, th := sw, sh
	if sw > sh*r {
		tw = sh * r
	} else {
		th = sw / r
	}
	if side > 0 && (beside == 0 || tw < theaterVideoW) {
		p.closePanel, beside = true, 0
	}
	if tw+beside < theaterMinW {
		tw = theaterMinW - beside
		th = tw / r
	}
	if th < theaterMinH {
		th = theaterMinH
		tw = th * r
	}
	tw, th = min(tw, room[0]-beside), min(th, room[1])
	p.w, p.h = tw+beside, th
	return p, blackBars(sw, sh, r) - blackBars(tw, th, r)
}

// blackBars is how many px a stage w×h leaves beside or above a picture of
// shape r.
func blackBars(w, h, r float32) float32 { return max(w-h*r, h-w/r) }

// fitFor is 去黑边 for a bar under a stage sw wide whose always-shown
// controls take base, beside side: nil while it does not show, which is
// outside 网页全屏, where it would take away less than 8 px of black bars,
// and where the bar has no room for it.
func (a *app) fitFor(c *ui.Context, vp videoPlayer, sw, base float32, side theaterPanel) *fitAction {
	if vp == nil {
		return nil
	}
	vw, vh := vp.Size()
	vw, vh = rotatedVideoSize(vw, vh, a.videoRotation.angle(vp))
	return a.fitSize(c, vw, vh, sw, base, side)
}

// fitSize is fitFor for a picture vw by vh, as a 图文 post's shown.
func (a *app) fitSize(c *ui.Context, vw, vh int, sw, base float32, side theaterPanel) *fitAction {
	if !a.canFit() || sw-base < fitButtonW {
		return nil
	}
	winW, winH := a.roomSize(c) // in 网页全屏 the stage is the window's height
	if vw <= 0 || vh <= 0 || winW <= 0 || winH <= 0 {
		return nil
	}
	win := [2]float32{winW, winH}
	p, gain := planFit(win, float32(vw)/float32(vh), side.w, a.contentRoom(c, win))
	if gain < 8 {
		return nil
	}
	return &fitAction{fitPlan: p, close: side.close}
}

// fitAction is a 去黑边 that shows: its plan, and how the panel closes.
type fitAction struct {
	fitPlan
	close func()
}

// width is what 去黑边 takes of its bar: nothing while it does not show.
func (f *fitAction) width() float32 { return onOff(f != nil, fitButtonW, 0) }

// contentRoom is the most content the window can have on its screen, in the
// view's units: the screen's work area less the window's frame, never less
// than win, the content now. Without a screen to ask, it is win.
func (a *app) contentRoom(c *ui.Context, win [2]float32) [2]float32 {
	if a.win == nil {
		return win
	}
	b, cb := a.win.Bounds(), a.win.ContentBounds()
	work := mygo.Screen.DisplayMatching(b).WorkArea
	z := c.Zoom()
	return [2]float32{
		max(win[0], float32(work.Width-(b.Width-cb.Width))/z),
		max(win[1], float32(work.Height-(b.Height-cb.Height))/z),
	}
}

// fitButton is 去黑边 in a bar, while fit shows: it sizes the window so that
// the stage takes the picture's shape, the black bars gone. Named for what it
// does and there only when it can, so that it says what it is for.
func (a *app) fitButton(c *ui.Context, key string, fit *fitAction) {
	if fit == nil {
		return
	}
	b := ui.ButtonBase(c.Key(key)).Height(26).PaddingX(9).Gap(5).Radius(13).AlignItems(ui.Center).
		FocusRing(false).Label(tl("去黑边：窗口贴合视频比例"))
	b.Background(ui.RGBA(255, 255, 255, onOff(b.Hovered(), float32(0.26), 0.14))).Children(func() {
		ui.Icon(c, iconFitVideo).Size(14, 14).TextColor(white)
		ui.Text(c, tl("去黑边")).FontSize(12).FontWeight(600).TextColor(white).SingleLine()
	})
	if b.Clicked() {
		a.fitWindow(c.Zoom(), fit)
	}
}

// fitWindow carries out fit, the view zoomed by z.
func (a *app) fitWindow(z float32, fit *fitAction) {
	if fit.closePanel {
		fit.close()
	}
	if a.win == nil {
		return
	}
	if a.win.IsMaximized() {
		a.win.Unmaximize()
	}
	a.win.SetContentSize(fit.pixels(z))
}

// fullScreen tells whether the window fills the screen.
func (a *app) fullScreen() bool {
	if a.win != nil {
		return a.win.IsFullScreen()
	}
	return a.winFS
}

// toggleFullScreen enters full screen, or leaves it for the layout it came
// from: 网页全屏, its window fitted to the video, stays so (#24). Escape and
// the back buttons leave both, through setFullScreen.
//
// Whether to enter is told by the video, not the window: a window the user
// made full screen shows the page around it still (#1544). Left, such a
// window has no 网页全屏 to go back to.
func (a *app) toggleFullScreen() {
	on, took := !a.videoFull(), a.tookScreen
	if on {
		a.theaterPrev = a.theater
	}
	a.takeScreen(on)
	a.theater = on || took && a.theaterPrev
}

// videoFull tells whether the video fills the screen: 全屏.
func (a *app) videoFull() bool { return a.theater && a.fullScreen() }

// enlarged tells whether 网页全屏 or 全屏 is on, for Escape or closing the
// player to leave. The user's own full-screen window is neither (#1544).
func (a *app) enlarged() bool { return a.theater || a.tookScreen && a.fullScreen() }

// takeScreen makes the window full screen for the player, or gives back
// what that took: a window the user had full screen before stays so (#1544).
func (a *app) takeScreen(on bool) {
	if on == a.fullScreen() || !on && !a.tookScreen {
		return
	}
	a.tookScreen = on
	a.setWindowFull(on)
}

// setWindowFull makes the window full screen, or not, whoever had it so.
func (a *app) setWindowFull(on bool) {
	if a.win != nil {
		if on && a.fullScreenMaximized && !a.win.IsMaximized() {
			a.win.Maximize()
		}
		a.win.SetFullScreen(on)
	} else {
		a.winFS = on
	}
}

func volumeWheel(nudge func(float64)) func(ui.InputEvent) bool {
	return func(ev ui.InputEvent) bool {
		delta, ok := wheelVolume(ev)
		if ok {
			nudge(delta)
		}
		return ok
	}
}

// wheelVolume is how much a turn of the wheel, or a trackpad's swipe, ev
// turns the sound up (above 0) or down; false for an event that turns none.
func wheelVolume(ev ui.InputEvent) (float64, bool) {
	if ev.Kind != ui.InputScroll || ev.DY == 0 || ev.Momentum {
		return 0, false
	}
	const step = 0.1
	if ev.Precise {
		return min(step, max(-step, -float64(ev.DY)*step/40)), true
	}
	return math.Copysign(step, -float64(ev.DY)), true
}

// videoInput is what the pointer does over a long video's picture (#194): a
// click plays or pauses it; a double click goes full screen or back, the
// first click's pause undone; the wheel turns the sound up or down rather
// than going to another episode.
func (a *app) videoInput(toggle func()) func(ui.InputEvent) bool {
	return func(ev ui.InputEvent) bool {
		switch {
		case ev.Kind == ui.InputPointerDown && ev.Button == 0:
			a.blurClick.onPointerDown(a.clockNow(), ev.Clicks, a.blurResume != nil)
			return true
		case ev.Kind == ui.InputPointerUp && ev.Button == 0:
			suppressed := a.blurClick.onPointerUp(a.clockNow(), ev.Clicks, ev.Canceled, true)
			if !ev.Canceled {
				if !suppressed {
					toggle()
				}
				if ev.Clicks == 2 {
					a.toggleFullScreen()
				}
			}
			return true
		}
		if d, ok := wheelVolume(ev); ok {
			a.nudgeVolume(d)
			return true
		}
		return false
	}
}

// setFullScreen has the video fill the screen, or not: the window full
// screen, and the video filling it.
func (a *app) setFullScreen(on bool) {
	a.takeScreen(on)
	a.theater = on
}

// progressFPS is how often the bar's fill moves on as the video plays: a few
// px a second, smooth at it.
const progressFPS = 30

// toggleChip is a switch of the bar with its name, as Douyin's 连播 and 清屏.
func toggleChip(c *ui.Context, label string, on bool) ui.Element {
	b := ui.ButtonBase(c).Height(28).PaddingX(6).Gap(6).Radius(8).AlignItems(ui.Center).FocusRing(false).Label(tl(label)).Role(ui.RoleSwitch).Checked(on)
	if b.Hovered() {
		b.Background(ui.RGBA(255, 255, 255, 0.1))
	}
	return b.Children(func() {
		track := onOff(on, vid.accent, ui.RGBA(255, 255, 255, 0.3))
		ui.Box(c).Width(26).Height(15).Draw(func(p *ui.Painter, r ui.Rect) {
			// Laid out as two boxes, the track's and the knob's edges each
			// round to a device pixel of their own: at 2x with 界面大小 110%
			// the knob sat half a pixel low (#1192). The knob goes in from
			// the track's rounded edges by whole pixels instead.
			s := p.Scale()
			px := func(v float32) float32 { return float32(math.Round(float64(v*s))) / s }
			x0, y0, x1, y1 := px(r.X), px(r.Y), px(r.X+r.W), px(r.Y+r.H)
			p.Fill(ui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}, track, (y1-y0)/2)
			inset := px(2)
			d := y1 - y0 - 2*inset
			p.Fill(ui.Rect{X: onOff(on, x1-inset-d, x0+inset), Y: y0 + inset, W: d, H: d}, white, d/2)
		})
		ui.Text(c, tl(label)).FontSize(12.5).FontWeight(500).TextColor(onOff(on, white, ui.RGBA(255, 255, 255, 0.75)))
	})
}

// barMenu is a menu that rises from a chip of the bar.
func barMenu(c *ui.Context, key string, anchor ui.Element, open *bool, width float32, items func()) ui.Element {
	return barMenuRect(c, key, anchor, open, width, items, nil)
}

// barMenuRect is barMenu with an optional report of the panel's box, as laid
// out last, so a menu that opens on hover can treat its anchor and itself as
// one target.
func barMenuRect(c *ui.Context, key string, anchor ui.Element, open *bool, width float32, items func(), rect *ui.Rect) ui.Element {
	return ui.PopoverBase(c.Key(key), anchor, open, func(panel ui.Element) {
		panel.AttachTo(anchor, ui.AnchorTop, ui.AnchorBottom).Margin(0, 0, 8, 0).Padding(5).Gap(1).Width(width).
			Radius(10).Background(ui.Hex("#2b2b2e")).Border(0.5, ui.RGBA(255, 255, 255, 0.14)).Shadow(0, 8, 24, -4, ui.RGBA(0, 0, 0, 0.4)).
			Role(ui.RoleMenu).FocusGroup(ui.Vertical).
			Transition(ui.ElementTransition{Animation: &ui.Snappy, Enter: &ui.Motion{Scale: 0.96, Y: 4}, Exit: &ui.Motion{Scale: 0.98}})
		if rect != nil && panel.Bounds().W > 0 {
			*rect = panel.Bounds()
		}
		panel.Children(items)
	})
}

// choice is an item of a bar's menu, marked while chosen.
func choice(c *ui.Context, label string, on bool) ui.Element {
	b := ui.ButtonBase(c.Key(label)).Role(ui.RoleMenuItemRadio).Checked(on).Label(tl(label)).Height(30).PaddingX(10).Radius(7).
		AlignItems(ui.Center).Justify(ui.Center).FocusRing(false)
	if b.Hovered() || b.FocusVisible() {
		b.Background(vid.press)
	}
	return b.Children(func() {
		// One line, cut short where the menu is too narrow: a wrapped label
		// would spill over the items under it.
		ui.Text(c, tl(label)).FontSize(13).FontWeight(onOff(on, 700, 500)).TextColor(onOff(on, vid.accent, vid.text)).
			SingleLine().Shrink(1).MinWidth(0)
	})
}

// speedMenu chooses the speed: 3x down to 0.75x.
func (a *app) speedMenu(c *ui.Context) {
	label := "倍速"
	if a.playSpeed() != 1 {
		label = strconv.FormatFloat(a.playSpeed(), 'f', -1, 64) + "x"
	}
	b := chip(c.Key("speed"), label, a.playSpeed() != 1)
	b.Label(tl("倍速：" + label))
	if b.Clicked() {
		a.speedOpen = !a.speedOpen
		if a.speedOpen {
			a.chaptersOpen, a.scaleOpen = false, false
		}
	}
	barMenu(c, "speed-menu", b, &a.speedOpen, 84, func() {
		for _, sp := range speeds {
			name := strconv.FormatFloat(sp, 'f', -1, 64) + "x"
			if choice(c, name, sp == a.playSpeed()).Clicked() {
				a.speedOpen = false
				a.setSpeed(a.mode, sp)
			}
		}
	})
}

func (a *app) speakerButton(c *ui.Context) ui.Element {
	// Silent is muted, or a slider dragged to zero: either way the speaker
	// offers sound, and a click brings it back.
	silent := a.muted || a.volume == 0
	b := iconButton(c.Key("volume"), onOff(silent, iconMuted, iconVolume), 17, white, onOff(silent, "取消静音", "静音")).
		HandleInput(volumeWheel(a.nudgeVolume))
	if b.Clicked() {
		if silent {
			if a.volume == 0 {
				a.volume = 0.5
			}
			a.setVolume(a.volume, false)
		} else {
			a.setVolume(a.volume, true)
		}
	}
	return b
}

// The speaker and slider hover as one so the gap between them stays open.
func (a *app) volumeButton(c *ui.Context) {
	b := a.speakerButton(c)
	a.volumeOpen = volumeHovered(b, a.volumeRect, a.volumeHeld)
	if !a.volumeOpen {
		a.volumeRect, a.volumeHeld = ui.Rect{}, false
	}
	barMenuRect(c, "volume-menu", b, &a.volumeOpen, 48, func() {
		v := a.loudness()
		ui.Text(c, tl(fmt.Sprint(int(math.Round(v*100))))).FontSize(12).TextColor(vid.text).AlignSelf(ui.Center).Margin(4, 0)
		if volumeSlider(c.Key("volume-slider"), &v, 1, 0.01, "音量大小", &a.volumeHeld) {
			a.setVolume(v, false)
		}
	}, &a.volumeRect)
}

// Bridge the gap between speaker and panel, and keep a drag alive outside it.
func volumeHovered(b ui.Element, panel ui.Rect, held bool) bool {
	if held || b.Hovered() {
		return true
	}
	bb := b.Bounds()
	if bb.W == 0 || panel.W == 0 {
		return false
	}
	px, py, _ := b.PointerPosition()
	return nearby(panel, bb.X+px, bb.Y+py, 12)
}

func volumeSlider(c *ui.Context, value *float64, maxVolume, step float64, label string, held *bool) bool {
	const knob, track = 14, 4
	sl := ui.SliderBase(c, value, 0, maxVolume).Vertical().Size(knob+12, 110).PaddingY(knob / 2).Step(step).
		AlignSelf(ui.Center).FocusRing(false).Label(tl(label))
	_, *held = sl.PressedButton()
	v := *value
	sl.Draw(func(p *ui.Painter, r ui.Rect) {
		top, foot := r.Y+knob/2, r.Y+r.H-knob/2
		x := r.X + (r.W-track)/2
		y := foot - (foot-top)*float32(v/maxVolume)
		p.Fill(ui.Rect{X: x, Y: top - track/2, W: track, H: foot - top + track}, ui.RGBA(255, 255, 255, 0.2), track/2)
		p.Fill(ui.Rect{X: x, Y: y, W: track, H: foot - y + track/2}, vid.accent, track/2)
		p.Fill(ui.Rect{X: r.X + (r.W-knob)/2, Y: y - knob/2, W: knob, H: knob}, white, knob/2)
	})
	return sl.Changed()
}

// railAction is a button of the rail: its icon in a circle, and its count
// under it, which a press on takes too, as Douyin's.
func railAction(c *ui.Context, key string, ic *ui.SVG, icon float32, label, text string, color ui.Color) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Column().Gap(2).AlignItems(ui.Center).Label(tl(label)).TextColor(color).FocusRing(false)
	bg := ui.Transparent
	if b.Hovered() {
		bg = ui.RGBA(128, 128, 128, 0.2)
	}
	bg = b.AnimateColor("bg", bg, ui.Animation{Duration: 120 * time.Millisecond})
	return b.Children(func() {
		ui.Box(c).Size(icon+16, icon+16).Center().Radius(999).Background(bg).Children(func() { pressedIcon(c, b, ic, icon) })
		if text != "" {
			ui.Text(c, tl(text)).FontSize(14).FontWeight(600).TextColor(ui.RGBA(255, 255, 255, 0.9)).TextShadow(0, 1, 3, ui.RGBA(0, 0, 0, 0.45)).SingleLine()
		}
	})
}

// menuItem is an item of a dropdown: an icon and its label, MySpotify's.
func menuItem(c *ui.Context, ic *ui.SVG, label string) ui.Element {
	b := ui.ButtonBase(c.Key(label)).Role(ui.RoleMenuItem).Label(tl(label)).Height(32).PaddingX(9).Gap(9).Radius(7).
		AlignItems(ui.Center).Justify(ui.Start).FocusRing(false)
	if b.Hovered() || b.FocusVisible() {
		b.Background(vid.press)
	}
	return b.Children(func() {
		ui.Icon(c, ic).Size(15, 15).TextColor(vid.muted)
		ui.Text(c, tl(label)).FontSize(13).TextColor(vid.text)
	})
}

// copyText writes text to the clipboard; a test puts its own.
var copyText = func(text string) error { return mygo.Clipboard.Write(transfer.TextData(text)) }

// commentsMinW and commentsMaxW bound how wide comments are beside the video
// as their edge is dragged (#226): their tabs stay on one line, and the video
// remains the main part of the page.
const commentsMinW, commentsMaxW = 300, 720

var videoSheetMotion = ui.ElementTransition{
	Duration: 180 * time.Millisecond,
	Ease:     smoothstep,
	Position: true,
	Enter:    &ui.Motion{X: 16, XPercent: 100},
	Exit:     &ui.Motion{X: 16, XPercent: 100},
}

// commentsBelowMotion brings the comments up from under the video, as
// videoSheetMotion brings them in from its right (#207).
var commentsBelowMotion = ui.ElementTransition{
	Duration: 180 * time.Millisecond,
	Ease:     smoothstep,
	Position: true,
	Enter:    &ui.Motion{Y: 16, YPercent: 100},
	Exit:     &ui.Motion{Y: 16, YPercent: 100},
}

// The one scale 红果 and B 站 comment lists draw in: a comment, the replies
// under it, and the small print about them.
const (
	cmAvatar      = 36
	cmReplyAvatar = 24
	cmText        = 15
	cmReplyText   = 14
	cmSmall       = 12   // when and where from, 回复, like counts
	cmLink        = 12.5 // 展开, 共 N 条回复, 加载更多
	cmLineHeight  = 1.55
	cmPadX        = 16
	cmGap         = 12 // from the avatar to the text
	cmReplyIndent = cmPadX + cmAvatar + cmGap
)

// emojiName finds what may name an emoji in a comment, as [捂脸].
var emojiName = regexp.MustCompile(`\[[^\[\]]{1,8}\]`)

// worksSeekPages caps how many pages 正在播放 fetches looking for the video
// playing: a page is about 18, so some 500 videos back.
const worksSeekPages = 30

// starColor is a saved video's star, as Douyin's.
var starColor = ui.Hex("#ffb802")

// refreshSpinAnim turns a refresh glyph one full circle after a click.
var refreshSpinAnim = ui.Animation{Duration: 480 * time.Millisecond, Ease: ui.EaseInOut}

// refreshSpin is the accumulated turn of a refresh button. MyGo can build a
// frame more than once after a click; last filters the repeats so one click
// is one turn.
type refreshSpin struct {
	turn float32
	last time.Time
}

// spinningRefresh draws icon in b, turning it a full circle on each click.
// The angle accumulates, so a second click adds another turn instead of
// undoing the first. Every refresh button uses it, so the feedback is the
// same on 换一换, 刷新, 换一批 and the rest.
func spinningRefresh(c *ui.Context, b ui.Element, icon *ui.SVG, size float32) ui.Element {
	s := ui.Local(b, "refresh-spin", func() refreshSpin { return refreshSpin{} })
	if n := b.Clicks(); n > 0 && time.Since(s.last) > 100*time.Millisecond {
		s.turn += float32(n) * 360
		s.last = time.Now()
	}
	pose := ui.Pose{Rotate: s.turn}
	if b.Pressed() {
		pose.Scale = 0.88
	}
	return ui.Icon(c, icon).Size(size, size).AnimatePose(pose, refreshSpinAnim)
}

// refreshIconButton is iconButton for iconRefresh, whose icon turns a full
// circle when clicked.
func refreshIconButton(c *ui.Context, size float32, color ui.Color, label string) ui.Element {
	return iconButtonWith(c, iconRefresh, size, color, label, spinningRefresh)
}

// ago is when something was posted, as Douyin says it: minutes, hours or
// days ago within a week, then the day, with the year if not this one.
func ago(t, now time.Time) string {
	d := now.Sub(t)
	switch {
	case t.IsZero() || t.Unix() <= 0:
		return ""
	case d < time.Hour:
		return fmt.Sprintf("%d分钟前", max(1, int(d.Minutes())))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d小时前", int(d.Hours()))
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%d天前", int(d.Hours()/24))
	case t.Year() == now.Year():
		return fmt.Sprintf("%d月%d日", t.Month(), t.Day())
	default:
		return fmt.Sprintf("%d年%d月%d日", t.Year(), t.Month(), t.Day())
	}
}

// playerTime is a player's "at / of", at padded to of's h:mm:ss so the
// text keeps its length while it plays (#782).
func playerTime(at, of string) string {
	if strings.Count(of, ":") > strings.Count(at, ":") {
		at = "0:" + at
	}
	return at + " / " + of
}

// digitFeatures is "tnum", digits of one width, or "" in an interface font
// whose tnum draws every digit as the box of a missing glyph, as some
// converted fonts' does (#1547).
func digitFeatures(c *ui.Context) string {
	family := c.Theme().Font
	if f, ok := digitFeaturesOf.Load(family); ok {
		return f.(string)
	}
	width := func(text, features string) float32 {
		w, _ := ui.ShapeText(text, ui.Font{Family: family, Size: 100, Features: features}, 0).Size()
		return w
	}
	// No font has U+10FFFF: DirectWrite draws the family's own box for it.
	// Core Text draws another font's, so this finds no such font on macOS.
	f := "tnum"
	if one := width("1", f); one != width("1", "") && one == width("\U0010FFFF", "") {
		f = ""
	}
	digitFeaturesOf.Store(family, f)
	return f
}

var digitFeaturesOf sync.Map // font family list -> digitFeatures

// playerClock is a player bar's time in tabular digits: a ticking second
// never resizes it and nudges the controls after it (#782).
func playerClock(c *ui.Context, at, of string) ui.Element {
	return ui.Text(c, tl(playerTime(at, of))).FontSize(12).FontWeight(500).FontFeatures(digitFeatures(c)).
		TextColor(ui.RGBA(255, 255, 255, 0.85)).SingleLine()
}

// clock is a length as 07:24, or 1:02:03 past an hour.
func clock(d time.Duration) string {
	s := int(max(0, d).Round(time.Second) / time.Second)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%02d:%02d", s/60, s%60)
}

func count(n int) string {
	if n >= 10000 {
		return fmt.Sprintf("%.1f万", float64(n)/10000)
	}
	return fmt.Sprint(n)
}

// Icons on a 24-point grid in the color of the text, as MySpotify's: the
// play marks, the heart and the star filled, the rest in a 1.75-point stroke.
func strokeIcon(paths string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round">` + paths + `</svg>`))
}

func fillIcon(paths string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor">` + paths + `</svg>`))
}

const (
	heartPath   = `<path d="M19 14c1.5-1.5 3-3.2 3-5.5A5.5 5.5 0 0 0 16.5 3c-1.8 0-3 .5-4.5 2-1.5-1.5-2.7-2-4.5-2A5.5 5.5 0 0 0 2 8.5c0 2.3 1.5 4 3 5.5l7 7z"/>`
	pinHeadPath = `<path d="M9 10.76a2 2 0 0 1 -1.11 1.79l-1.78 .9A2 2 0 0 0 5 15.24V16a1 1 0 0 0 1 1h12a1 1 0 0 0 1 -1v-.76a2 2 0 0 0 -1.11 -1.79l-1.78 -.9A2 2 0 0 1 15 10.76V7a1 1 0 0 1 1 -1a2 2 0 0 0 0 -4H8a2 2 0 0 0 0 4a1 1 0 0 1 1 1z"/>`
)

var (
	iconPlay           = fillIcon(`<path d="M7 4.6v14.8c0 .8.9 1.3 1.6.9l12-7.4c.6-.4.6-1.3 0-1.7l-12-7.4C7.9 3.3 7 3.8 7 4.6z"/>`)
	iconPause          = fillIcon(`<rect x="5.5" y="4" width="4.5" height="16" rx="1.4"/><rect x="14" y="4" width="4.5" height="16" rx="1.4"/>`)
	iconHeartFill      = fillIcon(heartPath)
	iconHeart          = strokeIcon(heartPath)
	iconStar           = fillIcon(`<path d="M12 2.8l2.8 5.7 6.3.9-4.6 4.4 1.1 6.3L12 17.1l-5.6 3 1.1-6.3L2.9 9.4l6.3-.9z"/>`)
	iconSearch         = strokeIcon(`<circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/>`)
	iconLogout         = strokeIcon(`<path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/><path d="m16 17 5-5-5-5"/><path d="M21 12H9"/>`)
	iconGridDense      = strokeIcon(`<rect x="3.5" y="3.5" width="4.5" height="4.5" rx="1"/><rect x="9.75" y="3.5" width="4.5" height="4.5" rx="1"/><rect x="16" y="3.5" width="4.5" height="4.5" rx="1"/><rect x="3.5" y="9.75" width="4.5" height="4.5" rx="1"/><rect x="9.75" y="9.75" width="4.5" height="4.5" rx="1"/><rect x="16" y="9.75" width="4.5" height="4.5" rx="1"/><rect x="3.5" y="16" width="4.5" height="4.5" rx="1"/><rect x="9.75" y="16" width="4.5" height="4.5" rx="1"/><rect x="16" y="16" width="4.5" height="4.5" rx="1"/>`)
	iconGrid           = strokeIcon(`<rect x="3.5" y="3.5" width="7" height="7" rx="1.5"/><rect x="13.5" y="3.5" width="7" height="7" rx="1.5"/><rect x="3.5" y="13.5" width="7" height="7" rx="1.5"/><rect x="13.5" y="13.5" width="7" height="7" rx="1.5"/>`)
	iconSpark          = strokeIcon(`<path d="M12 3v4"/><path d="M12 17v4"/><path d="M3 12h4"/><path d="M17 12h4"/><path d="m6 6 2.5 2.5"/><path d="m15.5 15.5 2.5 2.5"/><path d="m6 18 2.5-2.5"/><path d="m15.5 8.5 2.5-2.5"/>`)
	iconBack           = strokeIcon(`<path d="m15 18-6-6 6-6"/>`)
	iconBackToTop      = strokeIcon(`<path d="M5 5h14"/><path d="M12 19V9"/><path d="m7 14 5-5 5 5"/>`)
	iconComment        = fillIcon(`<path d="M12 3C6.5 3 2 6.8 2 11.5c0 2.6 1.4 4.9 3.6 6.5L5 21.5l4-2c.9.2 1.9.3 3 .3 5.5 0 10-3.8 10-8.5S17.5 3 12 3z"/>`)
	iconDownload       = strokeIcon(`<path d="M12 3v12"/><path d="m7 10 5 5 5-5"/><path d="M5 21h14"/>`)
	iconCheck          = strokeIcon(`<path d="M20 6 9 17l-5-5"/>`)
	iconMinus          = strokeIcon(`<path d="M5 12h14"/>`)
	iconCompass        = strokeIcon(`<circle cx="12" cy="12" r="9"/><path d="m15.5 8.5-2 5-5 2 2-5z"/>`)
	iconFollow         = strokeIcon(`<circle cx="9" cy="8" r="4"/><path d="M2 20c0-3.5 3-6 7-6 1.3 0 2.5.3 3.5.8"/><path d="m15 17 2 2 4-4"/>`)
	iconFriends        = strokeIcon(`<circle cx="9" cy="8" r="4"/><path d="M2 20c0-3.5 3-6 7-6s7 2.5 7 6"/><path d="M16 4.2a4 4 0 0 1 0 7.6"/><path d="M19 14.5c1.8.9 3 2.9 3 5.5"/>`)
	iconSettings       = strokeIcon(`<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z"/>`)
	iconUser           = strokeIcon(`<circle cx="12" cy="8" r="4"/><path d="M4 21c0-4 3.6-7 8-7s8 3 8 7"/>`)
	iconLive           = strokeIcon(`<circle cx="12" cy="12" r="2"/><path d="M8.5 8.5a5 5 0 0 0 0 7"/><path d="M15.5 8.5a5 5 0 0 1 0 7"/><path d="M5.6 5.6a9 9 0 0 0 0 12.8"/><path d="M18.4 5.6a9 9 0 0 1 0 12.8"/>`)
	iconDrama          = strokeIcon(`<rect x="4" y="3" width="16" height="18" rx="2"/><path d="m10 9 5 3-5 3z"/>`)
	iconLater          = strokeIcon(`<path d="M4 6h12"/><path d="M4 12h8"/><path d="M4 18h6"/><circle cx="17" cy="16" r="4"/><path d="M17 14.5V16l1 1"/>`)
	iconLaterOn        = strokeIcon(`<path d="M4 6h12"/><path d="M4 12h8"/><path d="M4 18h6"/><path d="m14 16 2 2 4-4"/>`)
	iconHistory        = strokeIcon(`<path d="M3 12a9 9 0 1 0 2.7-6.4"/><path d="M3 4v5h5"/><path d="M12 8v4l3 2"/>`)
	iconPip            = strokeIcon(`<rect x="3" y="5" width="18" height="14" rx="2"/><rect x="12" y="12" width="7" height="5" rx="1"/>`)
	iconSwap           = strokeIcon(`<path d="M7 4 3 8l4 4"/><path d="M3 8h14"/><path d="m17 20 4-4-4-4"/><path d="M21 16H7"/>`)
	iconPipBack        = strokeIcon(`<rect x="3" y="5" width="18" height="14" rx="2"/><path d="m15 15-6-6"/><path d="M9 13V9h4"/>`)
	iconVolume         = strokeIcon(`<path d="M11 5 6 9H3v6h3l5 4z"/><path d="M15.5 8.5a5 5 0 0 1 0 7"/><path d="M18.5 5.5a9 9 0 0 1 0 13"/>`)
	iconMuted          = strokeIcon(`<path d="M11 5 6 9H3v6h3l5 4z"/><path d="m22 9-6 6"/><path d="m16 9 6 6"/>`)
	iconFillWindow     = strokeIcon(`<rect x="3" y="5" width="18" height="14" rx="2"/><path d="M8 10V8h2"/><path d="M16 14v2h-2"/>`)
	iconUnfill         = strokeIcon(`<rect x="3" y="5" width="18" height="14" rx="2"/><path d="M10 8v2H8"/><path d="M14 16v-2h2"/>`)
	iconExpand         = strokeIcon(`<path d="M4 9V4h5"/><path d="M20 9V4h-5"/><path d="M4 15v5h5"/><path d="M20 15v5h-5"/>`)
	iconShrink         = strokeIcon(`<path d="M9 4v5H4"/><path d="M15 4v5h5"/><path d="M9 20v-5H4"/><path d="M15 20v-5h5"/>`)
	iconLayers         = strokeIcon(`<path d="m12 3 9 5-9 5-9-5z"/><path d="m3 13 9 5 9-5"/>`)
	iconShare          = fillIcon(`<path d="M13.5 4.5v3.6C7.2 8.8 3.6 12.7 3 19.5c2.3-3.2 5.4-4.9 10.5-5v3.9L21 11z"/>`)
	iconHeadphones     = strokeIcon(`<path d="M3 18v-6a9 9 0 0 1 18 0v6"/><path d="M21 19a2 2 0 0 1-2 2h-1a2 2 0 0 1-2-2v-3a2 2 0 0 1 2-2h3zM3 19a2 2 0 0 0 2 2h1a2 2 0 0 0 2-2v-3a2 2 0 0 0-2-2H3z"/>`)
	iconMore           = fillIcon(`<circle cx="5" cy="12" r="2"/><circle cx="12" cy="12" r="2"/><circle cx="19" cy="12" r="2"/>`)
	iconLink           = strokeIcon(`<path d="M10 13a5 5 0 0 0 7.5.5l3-3a5 5 0 0 0-7-7l-1.7 1.7"/><path d="M14 11a5 5 0 0 0-7.5-.5l-3 3a5 5 0 0 0 7 7l1.7-1.7"/>`)
	iconGlobe          = strokeIcon(`<circle cx="12" cy="12" r="9"/><path d="M3 12h18"/><path d="M12 3a14 14 0 0 1 0 18 14 14 0 0 1 0-18z"/>`)
	iconChat           = strokeIcon(`<path d="M22 2 11 13"/><path d="M22 2 15 22l-4-9-9-4z"/>`)
	iconBell           = strokeIcon(`<path d="M6 8a6 6 0 0 1 12 0c0 7 3 9 3 9H3s3-2 3-9"/><path d="M10.3 21a1.94 1.94 0 0 0 3.4 0"/>`)
	iconClose          = strokeIcon(`<path d="M18 6 6 18"/><path d="m6 6 12 12"/>`)
	iconNext           = strokeIcon(`<path d="m9 18 6-6-6-6"/>`)
	iconZoomIn         = strokeIcon(`<circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/><path d="M11 8v6"/><path d="M8 11h6"/>`)
	iconLivePhoto      = strokeIcon(`<circle cx="12" cy="12" r="2" fill="currentColor"/><circle cx="12" cy="12" r="5.5"/><circle cx="12" cy="12" r="9.25" stroke-dasharray="1.6 2.4"/>`)
	iconZoomOut        = strokeIcon(`<circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/><path d="M8 11h6"/>`)
	iconCopy           = strokeIcon(`<rect x="9" y="9" width="11" height="11" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/>`)
	iconAt             = strokeIcon(`<circle cx="12" cy="12" r="4"/><path d="M16 8v5a3 3 0 0 0 6 0v-1a10 10 0 1 0-4 8"/>`)
	iconSmile          = strokeIcon(`<circle cx="12" cy="12" r="9"/><path d="M8.5 14.5c1 1.5 2.2 2.2 3.5 2.2s2.5-.7 3.5-2.2"/><circle cx="9" cy="9.5" r=".8" fill="currentColor"/><circle cx="15" cy="9.5" r=".8" fill="currentColor"/>`)
	iconImages         = strokeIcon(`<rect x="7" y="7" width="14" height="14" rx="2"/><path d="M17 3H5a2 2 0 0 0-2 2v12"/>`)
	iconImage          = strokeIcon(`<rect x="3" y="4" width="18" height="16" rx="2"/><circle cx="8.5" cy="9.5" r="1.5"/><path d="m21 16-5-5-6 6-2-2-5 5"/>`)
	iconPlus           = strokeIcon(`<path d="M12 5v14"/><path d="M5 12h14"/>`)
	iconChevronDown    = strokeIcon(`<path d="m6 9 6 6 6-6"/>`)
	iconFitVideo       = strokeIcon(`<path d="M3 4v16M21 4v16"/><path d="M7 12h4m-2-2 2 2-2 2"/><path d="M17 12h-4m2-2-2 2 2 2"/>`)
	iconPin            = strokeIcon(pinHeadPath + `<path d="M12 17v5"/>`)
	iconPinFilled      = fillIcon(pinHeadPath + `<rect x="11.1" y="16.5" width="1.8" height="5.5" rx="0.9"/>`)
	iconExternalWindow = strokeIcon(`<path d="M15 3h6v6"/><path d="M10 14 21 3"/><path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"/>`)
)

func rawText(c *ui.Context, s string) ui.Element {
	return ui.Text(c, s)
}

func rawStr(s string) string {
	return s
}

func loadOnListEnd(list *ui.ListState, enabled bool, more func()) {
	list.NearEnd = 2
	list.EndReached = nil
	if enabled && more != nil {
		list.EndReached = func(int) { more() }
	}
}

type commentScroll struct {
	ui.ScrollState
	lastY float32
}

func (s *commentScroll) reachedEnd() bool {
	down := s.Y > s.lastY
	s.lastY = s.Y
	return down && s.MaxY > 0 && s.MaxY-s.Y <= 160
}

func iconButton(c *ui.Context, icon *ui.SVG, size float32, color ui.Color, label string) ui.Element {
	return iconButtonWith(c, icon, size, color, label, pressedIcon)
}

func iconButtonWith(c *ui.Context, icon *ui.SVG, size float32, color ui.Color, label string, draw func(*ui.Context, ui.Element, *ui.SVG, float32) ui.Element) ui.Element {
	b := ui.ButtonBase(c).Size(size+16, size+16).Center().Radius(999).Label(tl(label)).TextColor(color).FocusRing(false)
	bg := ui.Transparent
	if b.Hovered() {
		bg = ui.RGBA(128, 128, 128, 0.2)
	}
	b.Background(b.AnimateColor("bg", bg, ui.Animation{Duration: 120 * time.Millisecond}))
	return b.Children(func() { draw(c, b, icon, size) })
}

func pressedIcon(c *ui.Context, b ui.Element, icon *ui.SVG, size float32) ui.Element {
	pose := ui.Pose{}
	if b.Pressed() {
		pose.Scale = 0.88
	}
	return ui.Icon(c, icon).Size(size, size).AnimatePose(pose, ui.Snappy)
}

func onOff[T any](on bool, yes, no T) T {
	if on {
		return yes
	}
	return no
}

func chip(c *ui.Context, label string, on bool) ui.Element {
	b := ui.ButtonBase(c).Height(28).PaddingX(10).Radius(8).Center().FocusRing(false).Label(tl(label))
	if b.Hovered() {
		b.Background(ui.RGBA(255, 255, 255, 0.12))
	}
	color := ui.RGBA(255, 255, 255, 0.55)
	if on {
		color = white
	}
	return b.Children(func() { ui.Text(c, tl(label)).FontSize(12.5).FontWeight(600).TextColor(color) })
}

func sideRow(c *ui.Context, key, title string, hasCover bool, cover *ui.Bitmap, length string, panelW float32, active bool, sub func()) ui.Element {
	thumbW := float32(int(min(max((panelW-36)*0.46, 132), 184)))
	btn := ui.ButtonBase(c.Key(key)).Row().FillWidth().Padding(8, 10).Gap(12).Radius(8).
		AlignItems(ui.Start).Justify(ui.Start).FocusRing(false).Label(tl(title))
	switch {
	case active:
		btn.Background(pal.accent.Alpha(0.10))
	case btn.Hovered():
		btn.Background(pal.hover)
	}
	btn.Children(func() {
		if hasCover {
			ui.Box(c).Size(thumbW, thumbW*9/16).Shrink(0).Radius(6).Clip().Background(pal.press).Children(func() {
				if cover != nil {
					ui.Image(c, cover).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
				}
				if length != "" {
					ui.Box(c).Absolute().Right(5).Bottom(5).Padding(1, 5).Radius(4).Background(ui.RGBA(0, 0, 0, 0.72)).Children(func() {
						ui.Text(c, tl(length)).FontSize(11).FontWeight(600).TextColor(white).SingleLine()
					})
				}
			})
		}
		ui.Column(c).Gap(5).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			tc := pal.text
			switch {
			case active:
				tc = pal.accent
			case btn.Hovered():
				tc = pal.strong
			}
			ui.Text(c, tl(title)).FontSize(14).FontWeight(onOff(active, 600, 400)).LineHeight(1.4).TextColor(tc).MaxLines(2)
			sub()
		})
	})
	return btn
}

func liveBadge(c *ui.Context) {
	ui.Row(c).Absolute().Top(8).Left(8).Height(20).PaddingX(7).Gap(4).Radius(5).AlignItems(ui.Center).Background(pal.accent).Children(func() {
		ui.Box(c).Size(5, 5).Radius(3).Background(white)
		ui.Text(c, tl("直播中")).FontSize(11).FontWeight(700).TextColor(white)
	})
}

func smoothstep(x float32) float32 { return x * x * (3 - 2*x) }

type slide struct {
	n    int    // which step, keying its element
	from string // the cover of the video left
	to   any    // what was stepped to, a *slot or a Hongguo episode's key: another showing, the slide is stale
	dir  int
}

func sideW(winW float32) float32 {
	switch {
	case winW >= 1500:
		return 420
	case winW > 0 && winW < 1200:
		return 340
	}
	return 380
}

type sideDrag struct {
	on            bool
	startW, moved float32
}

func sideResizer(c *ui.Context, key, label string, w *float32, d *sideDrag, panelW float32) bool {
	strip := ui.Box(c.Key(key)).Absolute().Left(0).Top(0).Bottom(0).Width(8).ZIndex(10).
		Cursor(ui.CursorResizeEW).Label(tl(label))
	if strip.DoubleClicked() {
		*w = 0
	}
	dx, _, ok := strip.Dragged()
	if !ok {
		if d.on && *w > panelW { // let go past the room the video leaves: keep what shows
			*w = panelW
		}
		d.on = false
		return strip.Pressed()
	}
	if !d.on {
		*d = sideDrag{on: true, startW: panelW}
	}
	if dx != 0 {
		d.moved += dx
		*w = min(max(d.startW-d.moved, commentsMinW), commentsMaxW)
	}
	return strip.Pressed()
}

type emojiPics map[int]*ui.Bitmap

func (e emojiPics) draw(p *ui.Painter, at int, r ui.Rect) { p.Image(e[at], r, ui.Contain) }

type emojiKey struct {
	text   string
	size   float32
	weight int
}

type emojiCached struct {
	spans []ui.Span
}

func (a *app) emojiSpans(text string, size float32, weight int) ([]ui.Span, emojiPics) {
	return []ui.Span{{Text: text, Size: size, Weight: weight}}, nil
}
