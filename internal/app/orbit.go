package app

import (
	"runtime"

	"time"

	"github.com/egoist/mygo/ui"
)

// orbitState holds desktop theme preference ("", "light", or "dark").
type orbitState struct {
	theme string // "", "light", or "dark"; "" follows system appearance
}

var (
	iconRefresh = strokeIcon(`<path d="M21 12a9 9 0 1 1-2.64-6.36"/><path d="M21 3v6h-6"/>`)
	iconEyeOff  = strokeIcon(`<path d="M10.6 5.6A10.4 10.4 0 0 1 12 5.5c6.5 0 10 6.5 10 6.5a17 17 0 0 1-3.3 4.2"/><path d="M6.6 6.6A17.6 17.6 0 0 0 2 12s3.5 6.5 10 6.5c1.5 0 2.9-.3 4.1-.9"/><path d="m3 3 18 18"/>`)
	iconShuffle = strokeIcon(`<path d="m18 14 4 4-4 4"/><path d="m18 2 4 4-4 4"/><path d="M2 18h2a4 4 0 0 0 3.3-1.7l5.4-8.6A4 4 0 0 1 16 6h6"/><path d="M2 6h2a4 4 0 0 1 3.6 2.2"/><path d="M22 18h-6a4 4 0 0 1-3.3-1.8l-.4-.5"/>`)
	iconTrend   = strokeIcon(`<path d="m21 7-7.5 7.5-4.5-4.5L3 16"/><path d="M16 7h5v5"/>`)
	iconSun     = strokeIcon(`<circle cx="12" cy="12" r="4"/><path d="M12 2v2"/><path d="M12 20v2"/><path d="m4.93 4.93 1.41 1.41"/><path d="m17.66 17.66 1.41 1.41"/><path d="M2 12h2"/><path d="M20 12h2"/><path d="m6.34 17.66-1.41 1.41"/><path d="m19.07 4.93-1.41 1.41"/>`)
	iconMoon    = strokeIcon(`<path d="M20.985 12.486a9 9 0 1 1-9.473-9.472c.405-.022.617.46.402.803a6 6 0 0 0 8.268 8.268c.344-.215.825-.004.803.401"/>`)
)

const (
	dockLeft                = float32(16)
	dockCollapsedW          = float32(58)
	dockExpandedW           = float32(124)
	dockEmbeddedW           = float32(64)
	dockEmbeddedPad         = float32(7)
	dockRowH                = float32(42) // a dock entry, its name beside the icon
	dockStackedH            = float32(52) // a dock entry with its name under the icon (#151)
	floatingDockContentLeft = dockLeft + dockCollapsedW + 14
	// dockAwayLeft is where it starts while the dock is away (pageLeft), and
	// dockEdgeW the strip along the window's left edge that brings it back.
	dockAwayLeft = float32(16)
	dockEdgeW    = float32(10)
	embeddedDock = runtime.GOOS == "windows"
)

var contentLeft = onOff(embeddedDock, dockEmbeddedW+8, floatingDockContentLeft)

type dockAwayMode string

const (
	dockAwayOff     = ""
	dockAwayPlaying = "playing"
	dockAwayAlways  = "always"
)

func normalizeDockAwayMode(mode string, legacyBool bool) string {
	switch mode {
	case dockAwayAlways, dockAwayPlaying:
		return mode
	case "":
		if legacyBool {
			return dockAwayPlaying
		}
	}
	return dockAwayOff
}

func (a *app) dockAway() bool {
	if a.mode == modeLive {
		return false
	}
	return a.dockAwayMode == dockAwayAlways || a.dockAwayMode == dockAwayPlaying && a.showsPlayer()
}

// pageDockAtEdge reports whether the active mode parks its left dock off-edge
// for hover slide-out: 播放时隐藏侧栏 (#331) or short-video theater playback (#548).
func (a *app) pageDockAtEdge() bool {
	if a.theater && a.showsPlayer() {
		return false
	}
	if a.mode == modeBili && a.biliPlaying() && a.biliImmersiveWatch() && !a.commentsBelow {
		return false
	}
	return a.dockAway()
}

// pageLeft is where a page's content starts: right of the dock at rest, or
// near the window's edge while the dock is away.
func (a *app) pageLeft() float32 { return onOff(a.dockAway(), dockAwayLeft, contentLeft) }

func (a *app) pinButton(c *ui.Context) ui.Element {
	pinned := a.alwaysOnTop
	label := onOff(pinned, "取消置顶", "窗口置顶")
	icon := onOff(pinned, iconPinFilled, iconPin)
	color := onOff(pinned, pal.accent, pal.muted)
	b := ui.ButtonBase(c.Key("pin")).Size(32, 32).Center().Radius(999).
		Label(tl(label)).TextColor(color).FocusRing(false)
	bg := ui.Transparent
	if pinned {
		bg = onOff(b.Hovered(), pal.accent.Alpha(0.22), pal.accent.Alpha(0.14))
	} else if b.Hovered() {
		bg = ui.RGBA(128, 128, 128, 0.2)
	}
	b.Background(b.AnimateColor("bg", bg, ui.Animation{Duration: 120 * time.Millisecond}))
	b.ContextMenu(func(m *ui.Menu) { // 透明度 at a click, the keys' steps (#15)
		for _, v := range seeThroughSteps {
			if m.Item(seeThroughLabel(v)).Radio(a.seeThrough == v).Chosen() {
				if a.pip == nil && v > 0.05 {
					a.alwaysOnTop = true
				}
				a.pickSeeThrough(v)
			}
		}
	})
	return b.Children(func() { pressedIcon(c, b, icon, 16) }).Tooltip(tl(label + " (" + pinKeyName + ")，右键调透明度"))
}

// nearby reports whether x, y is within pad of r.
func nearby(r ui.Rect, x, y, pad float32) bool {
	return x >= r.X-pad && x < r.X+r.W+pad && y >= r.Y-pad && y < r.Y+r.H+pad
}

// dockLook is how a dock's entries show their names: beside the icons as the
// pointer opens the dock, or always under them (设置 › 侧栏显示文字, #151),
// the dock then as narrow as at rest.
type dockLook struct {
	stacked    bool
	width      float32
	labelAlpha float32
}

type dockFrameMetrics struct {
	key    string
	top    float32
	bottom float32
	winH   float32
	atEdge bool
	shown  bool
}

type backToTopTarget struct {
	list   *ui.ListState
	scroll *ui.ScrollState
}

func (t backToTopTarget) scrolled() bool {
	switch {
	case t.list != nil:
		first, last := t.list.Visible()
		return last >= first && first > 0
	case t.scroll != nil:
		return t.scroll.Y > 180
	default:
		return false
	}
}

func (t backToTopTarget) scrollToTop() {
	switch {
	case t.list != nil:
		t.list.ScrollTo(0, ui.Start)
	case t.scroll != nil:
		t.scroll.ScrollTo(0, 0, ui.Smooth)
	}
}

func (a *app) beginDockBackToTop() {
	a.dockFrameRect = dockFrameMetrics{}
	a.backToTop = backToTopTarget{}
}

func (a *app) finishDockBackToTop(c *ui.Context) {
	if !a.dockBackToTopVisible {
		return
	}
	shown := a.dockFrameRect.shown && !a.dockFrameRect.atEdge && a.backToTop.scrolled()
	if !shown {
		a.dockBackToTopKey = a.dockFrameRect.key
		a.dockBackToTopVisible = false
		c.Invalidate()
	}
}

// registerBackToTopList and registerBackToTopScroll name the page's grid,
// for 回到顶部 and the middle button's autoscroll.
func (a *app) registerBackToTopList(l *ui.ListState) {
	if l != nil {
		a.backToTop = backToTopTarget{list: l}
		a.scrollables.addList(l)
	}
}

func (a *app) registerBackToTopScroll(s *ui.ScrollState) {
	if s != nil {
		a.backToTop = backToTopTarget{scroll: s}
		a.scrollables.addScroll(s)
	}
}

const (
	dockMinTop        = float32(topBarHeight + 10)
	dockBottomClear   = float32(16)
	dockBackToTopSize = float32(44)
	dockBackToTopGap  = float32(10)
)

// dockFrame starts a mode's left dock of rows entries and divs dividers,
// and tells its entries how to look.
func (a *app) dockFrame(c *ui.Context, key string, winH float32, rows, divs int) (ui.Element, dockLook) {
	look := dockLook{stacked: embeddedDock || a.dockLabels, width: dockCollapsedW}
	var dock ui.Element
	rowH := onOff(look.stacked, dockStackedH, dockRowH)
	estH := float32(16) + float32(rows)*rowH + float32(divs)*5
	if children := rows + divs; children > 1 {
		estH += float32(children-1) * 5
	}
	bottomReserve := dockBottomClear
	if a.dockBackToTopKey == key && a.dockBackToTopVisible {
		bottomReserve += dockBackToTopGap + dockBackToTopSize
	}
	maxH := max(rowH+16, winH-dockMinTop-bottomReserve)
	overflow := estH > maxH
	dockH := min(estH, maxH)
	top := max(dockMinTop, min((winH-dockH)/2, winH-bottomReserve-dockH))
	bottom := top + dockH
	if embeddedDock {
		bottom = winH - dockBottomClear - dockBackToTopSize - dockBackToTopGap
	}
	a.dockFrameRect = dockFrameMetrics{
		key:    key,
		top:    top,
		bottom: bottom,
		winH:   winH,
		atEdge: a.pageDockAtEdge(),
		shown:  true,
	}
	peekW := dockLeft + dockExpandedW
	if embeddedDock {
		look.width = dockEmbeddedW
		peekW = dockEmbeddedW
		dockBottom := float32(0)
		if a.dockBackToTopKey == key && a.dockBackToTopVisible {
			dockBottom = dockBottomClear + dockBackToTopSize + dockBackToTopGap
		}
		dock = ui.Scroll(c.Key(key)).Absolute().Left(0).Top(topBarHeight).Bottom(0).
			Padding(8, dockEmbeddedPad).Gap(4).AlignItems(ui.Stretch).Background(pal.bg).
			InsetShadow(-1, 0, 0, 0, pal.hairline).ScrollbarInsets(4, 1, 4, 0).ZIndex(35)
		if dockBottom > 0 {
			dock = dock.Bottom(dockBottom)
		}
	} else {
		if overflow {
			dock = ui.Scroll(c.Key(key)).Height(dockH).ScrollbarInsets(14, 2, 14, 0)
		} else {
			dock = ui.Column(c.Key(key))
		}
		dock.Absolute().Left(dockLeft).Top(top).
			Padding(8, 7).Gap(5).Radius(22).Clip().AlignItems(ui.Stretch).
			Background(pal.dockTint).Border(1, pal.dockBorder).
			InsetShadow(0, 1, 0, 0, pal.dockInset).Shadow(0, 16, 38, -8, pal.dockShadow).ZIndex(35)
	}
	if a.dockFrameRect.atEdge {
		// Away, it waits past the window's left edge: the pointer at that edge
		// brings it out over the page, until it leaves the dock.
		edge := ui.Box(c.Key(key + "-edge")).Absolute().Left(0).Top(topBarHeight).Bottom(0).ZIndex(34)
		out := edge.Hovered() || dock.Hovered()
		edge.Width(onOff(out, peekW, dockEdgeW))
		shown := dock.AnimateTo("away", onOff(out, float32(1), 0), ui.Snappy)
		dock.Translate(-(peekW+40)*(1-shown), 0)
	}
	if look.stacked {
		return dock.Width(look.width), look
	}
	progress := min(max(dock.AnimateTo("expand", onOff(dock.Hovered(), float32(1), 0), ui.Snappy), 0), 1)
	look.labelAlpha = min(max((progress-0.2)/0.8, 0), 1)
	open := dockExpandedW
	return dock.Width(dockCollapsedW + (open-dockCollapsedW)*progress), look
}

// renderDockBackToTop renders the standalone circular "回到顶部" button below
// the left navigation dock once the active video grid/list has scrolled past
// the top (#578).
func (a *app) renderDockBackToTop(c *ui.Context) {
	shown := a.dockFrameRect.shown && !a.dockFrameRect.atEdge && a.backToTop.scrolled()
	prevVisible := a.dockBackToTopVisible
	if a.dockBackToTopKey != a.dockFrameRect.key || prevVisible != shown {
		a.dockBackToTopKey = a.dockFrameRect.key
		a.dockBackToTopVisible = shown
		if shown || prevVisible {
			c.Invalidate()
		}
	}
	if !shown {
		return
	}
	left := onOff(embeddedDock, (dockEmbeddedW-dockBackToTopSize)/2, dockLeft+(dockCollapsedW-dockBackToTopSize)/2)
	top := min(a.dockFrameRect.bottom+dockBackToTopGap, a.dockFrameRect.winH-dockBottomClear-dockBackToTopSize)
	b := ui.ButtonBase(c.Key("dock-back-to-top")).Absolute().Left(left).Top(top).
		Size(dockBackToTopSize, dockBackToTopSize).Radius(dockBackToTopSize/2).
		Center().FocusRing(false).Label(tl("回到顶部")).Tooltip(tl("回到顶部")).
		Border(1, pal.dockBorder).
		InsetShadow(0, 1, 0, 0, pal.dockInset).
		Shadow(0, 10, 26, -6, pal.dockShadow).
		ZIndex(35)
	hoverBg := pal.dockHoverBg.Over(pal.dockTint).Alpha(float32(pal.dockTint.A) / 255)
	bg := onOff(b.Hovered(), hoverBg, pal.dockTint)
	b.Background(b.AnimateColor("bg", bg, ui.Animation{Duration: 140 * time.Millisecond, Oklab: true}))
	color := onOff(b.Hovered(), pal.strong, pal.muted)
	iconScale := float32(1)
	switch {
	case b.Pressed():
		iconScale = 0.9
	case b.Hovered():
		iconScale = 1.1
	}
	b.Children(func() {
		ui.Icon(c, iconBackToTop).Size(18, 18).TextColor(color).AnimatePose(ui.Pose{Scale: iconScale}, ui.Snappy)
	})
	if b.Clicked() {
		a.backToTop.scrollToTop()
	}
}

// dockRow draws one entry of a mode's left dock and reports whether it was
// clicked. A dot, when named, marks something new behind the entry.
func dockRow(c *ui.Context, key string, icon *ui.SVG, label string, on bool, activeText ui.Color, look dockLook, dot string) bool {
	b := ui.ButtonBase(c.Key(key)).Radius(14).AlignItems(ui.Center).FocusRing(false).Label(tl(label))
	if look.stacked {
		b.Column().Height(dockStackedH).Gap(3).Justify(ui.Center)
	} else {
		b.Row().Height(dockRowH).Padding(0, 6, 0, 11).Gap(10).Justify(ui.Start)
	}
	bg, color := ui.Transparent, pal.muted
	switch {
	case on:
		bg, color = pal.dockActiveBg, activeText
	case b.Hovered():
		bg, color = pal.dockHoverBg, pal.text
	}
	b.Background(b.AnimateColor("bg", bg, ui.Animation{Duration: 140 * time.Millisecond, Oklab: true}))
	iconScale := float32(1)
	switch {
	case b.Pressed():
		iconScale = 0.9
	case b.Hovered():
		iconScale = 1.1
	}
	b.Children(func() {
		ui.Icon(c, icon).Size(22, 22).TextColor(color).AnimatePose(ui.Pose{Scale: iconScale}, ui.Snappy)
		if dot != "" {
			ui.Box(c.Key(key+"-dot")).Absolute().Top(onOff(look.stacked, float32(6), 8)).Left(27).Size(8, 8).Radius(4).
				Background(pal.accent).Label(tl(dot))
		}
		switch {
		case look.stacked:
			ui.Text(c, tl(label)).FontSize(11).FontWeight(onOff(on, 600, 500)).TextColor(color).SingleLine()
		case look.labelAlpha > 0.01:
			ui.Text(c, tl(label)).FontSize(13.5).FontWeight(onOff(on, 600, 500)).
				TextColor(color).SingleLine().Opacity(look.labelAlpha).
				AnimatePose(ui.Pose{X: (1 - look.labelAlpha) * -6}, ui.Snappy)
		}
	})
	return b.Clicked()
}

// coverFade fades a cover in once loaded, rather than popping over its card.
var coverFade = ui.ElementTransition{Duration: 120 * time.Millisecond, Enter: &ui.Motion{Opacity: 0}}

func (a *app) windowTopControls(c *ui.Context, compact bool) {
	if !compact {
		a.updatePill(c)
	}
	dark := a.orbitIsDark()
	themeIcon := onOff(dark, iconSun, iconMoon)
	themeLabel := onOff(dark, "切换浅色主题", "切换深色主题")
	if iconButton(c.Key("theme"), themeIcon, 16, pal.muted, themeLabel).Clicked() {
		a.toggleOrbitTheme()
	}
	if a.pinButton(c).Clicked() {
		a.toggleAlwaysOnTop()
	}
	ui.Box(c.Key("settings-wrap")).Children(func() {
		if iconButton(c.Key("settings"), iconSettings, 16, onOff(a.settingsOpen, pal.strong, pal.muted), "设置").Clicked() {
			a.settingsOpen = true
		}
		if a.upd.found != nil && (a.upd.dismissed || compact) && !a.upd.busy {
			ui.Box(c).Absolute().Top(5).Right(5).Size(7, 7).Radius(4).Background(pal.accent).
				HitTest(func(float32, float32, ui.Rect) bool { return false })
		}
	})
}

func (a *app) topRight(c *ui.Context) {
	right := float32(18) + windowTitleBarRight(c)
	row := ui.Row(c.Key("top-right")).Absolute().Top(11).Right(right).Gap(6).AlignItems(ui.Center).ZIndex(30)
	w, _ := a.roomSize(c)
	if b := row.Bounds(); b.W > 0 {
		measured(c, &a.topRightX, b.X)
	} else if a.topRightX <= 0 {
		measured(c, &a.topRightX, w-right)
	}
	sv := c.Services()
	row.Draw(func(_ *ui.Painter, r ui.Rect) {
		if r.W > 0 {
			measuredServices(sv, &a.topRightX, r.X)
		}
	})
	availW := w - right
	var nameW float32
	switch {
	case availW >= 1080:
		nameW = 100
	case availW >= 920:
		nameW = 56
	}
	row.Children(func() {
		a.updatePill(c)
		ui.Box(c.Key("top-dl-wrap")).Children(func() {
			active := a.hasActiveDownloads()
			if iconButton(c.Key("top-downloads"), iconDownload, 16, onOff(active, pal.accent, pal.muted), "下载列表").Clicked() {
				a.openDownloadsList()
			}
			if active {
				ui.Box(c).Absolute().Top(5).Right(5).Size(7, 7).Radius(4).
					Background(pal.accent).
					HitTest(func(float32, float32, ui.Rect) bool { return false })
			}
		})
		dark := a.orbitIsDark()
		themeIcon := onOff(dark, iconSun, iconMoon)
		themeLabel := onOff(dark, "切换浅色主题", "切换深色主题")
		if iconButton(c.Key("theme"), themeIcon, 16, pal.muted, themeLabel).Clicked() {
			a.toggleOrbitTheme()
		}
		if a.pinButton(c).Clicked() {
			a.toggleAlwaysOnTop()
		}
		if a.mode == modeHongguo && a.hg != nil && a.hg.showsGrid() {
			// Smaller cards, about twice the dramas to a screen (#199).
			if iconButton(c.Key("hg-dense"), iconGridDense, 16, onOff(a.hgDenseGrid, pal.strong, pal.muted), onOff(a.hgDenseGrid, "标准排列", "紧凑排列")).Clicked() {
				a.hgDenseGrid = !a.hgDenseGrid
			}
		}
		if a.mode == modeHongguo && a.hg != nil {
			a.hgAccountCapsule(c, nameW)
		} else if a.mode == modeBili && a.bili != nil {
			b := a.bili
			if b.signedIn {
				btn := ui.ButtonBase(c.Key("bili-account")).Height(32).Padding(0, onOff(nameW > 0, float32(11), 5), 0, 5).Gap(7).Radius(16).
					AlignItems(ui.Center).FocusRing(false).Label(tl(biliFirstNonEmpty(b.account.Name, "B站账号")))
				on := b.accountOpen
				btn.Background(onOff(on || btn.Hovered(), pal.pillHoverBg, pal.pillBg)).
					Border(1, onOff(on || b.account.IsVIP(), pal.accent.Alpha(0.5), pal.pillBorder)).Children(func() {
					a.biliAvatar(c, b, b.account.Avatar, b.account.Name, 22)
					if nameW > 0 {
						ui.Text(c, tl(biliFirstNonEmpty(b.account.Name, "已登录"))).FontSize(12.5).FontWeight(onOff(on, 600, 500)).TextColor(pal.text).SingleLine().MaxWidth(nameW)
					}
				})
				if btn.Clicked() {
					b.accountOpen = !b.accountOpen
				}
			} else if b.svc != nil {
				btn := ui.ButtonBase(c.Key("bili-login")).Height(32).PaddingX(12).Gap(6).Radius(16).
					AlignItems(ui.Center).FocusRing(false).Label(tl("登录"))
				btn.Background(onOff(btn.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder).Children(func() {
					ui.Icon(c, iconUser).Size(14, 14).TextColor(pal.text)
					ui.Text(c, tl("登录")).FontSize(12.5).FontWeight(500).TextColor(pal.text)
				})
				if btn.Clicked() {
					a.biliOpenLogin()
				}
			}
		} else if a.mode == modeRenren && a.rr != nil {
			r := a.rr
			if r.signedIn {
				btn := ui.ButtonBase(c.Key("rr-account")).Height(32).Padding(0, onOff(nameW > 0, float32(11), 5), 0, 5).Gap(7).Radius(16).
					AlignItems(ui.Center).FocusRing(false).Label(tl(rrFirstNonEmpty(r.account.Nickname, "人人视频账号")))
				on := r.accountOpen
				btn.Background(onOff(on || btn.Hovered(), pal.pillHoverBg, pal.pillBg)).
					Border(1, onOff(on || r.account.IsVIP, pal.accent.Alpha(0.5), pal.pillBorder)).Children(func() {
					a.rrAvatar(c, r, r.account.Avatar, r.account.Nickname, 22)
					if nameW > 0 {
						ui.Text(c, tl(rrFirstNonEmpty(r.account.Nickname, "已登录"))).FontSize(12.5).FontWeight(onOff(on, 600, 500)).TextColor(pal.text).SingleLine().MaxWidth(nameW)
					}
				})
				if btn.Clicked() {
					r.accountOpen = !r.accountOpen
				}
			} else if r.svc != nil {
				btn := ui.ButtonBase(c.Key("rr-login")).Height(32).PaddingX(12).Gap(6).Radius(16).
					AlignItems(ui.Center).FocusRing(false).Label(tl("登录"))
				btn.Background(onOff(btn.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder).Children(func() {
					ui.Icon(c, iconUser).Size(14, 14).TextColor(pal.text)
					ui.Text(c, tl("登录")).FontSize(12.5).FontWeight(500).TextColor(pal.text)
				})
				if btn.Clicked() {
					a.rrOpenLogin()
				}
			}
		} else if a.mode == modeTVBox && a.tv != nil {
			t := a.tv
			btn := ui.ButtonBase(c.Key("tv-subs")).Height(32).PaddingX(12).Gap(6).Radius(16).
				AlignItems(ui.Center).FocusRing(false).Label(tl("片源"))
			on := t.subDialogOpen
			btn.Background(onOff(on || btn.Hovered(), pal.pillHoverBg, pal.pillBg)).
				Border(1, onOff(on, pal.accent.Alpha(0.5), pal.pillBorder)).Children(func() {
				ui.Icon(c, iconLayers).Size(14, 14).TextColor(onOff(on, pal.accent, pal.text))
				ui.Text(c, tl("片源")).FontSize(12.5).FontWeight(500).TextColor(pal.text).SingleLine()
			})
			if btn.Clicked() {
				a.tvOpenSubDialog()
			}
		} else if a.mode == modeLive && a.ml != nil {
			a.liveTopRight(c)
		}
		ui.Box(c.Key("settings-wrap")).Children(func() {
			if iconButton(c.Key("settings"), iconSettings, 16, onOff(a.settingsOpen, pal.strong, pal.muted), "设置").Clicked() {
				a.settingsOpen = true
			}
			if a.upd.found != nil && a.upd.dismissed && !a.upd.busy {
				ui.Box(c).Absolute().Top(5).Right(5).Size(7, 7).Radius(4).Background(pal.accent).
					HitTest(func(float32, float32, ui.Rect) bool { return false })
			}
		})
	})
}
