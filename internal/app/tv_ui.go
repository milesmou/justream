package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/tvbox"
)

const tvFilterRowsFolded = 2

// tvView renders MyTV: the floating glass dock, the top bar with the brand,
// site selector and search, and the active root or pushed page.
func (a *app) tvView(c *ui.Context) {
	t := a.ensureTV()
	a.tvApplyProbeFallback(t)
	a.tvEnsureActiveLoaded()

	_, winH := a.roomSize(c)
	playing := a.tvPlaying()
	root := ui.Box(c.Key("tv-root")).Fill()
	if tp := t.player; tp != nil && a.tvPlaying() {
		a.coverMenu(root, t.img, tp.vod.CoverURL, "MyTV", tp.vod.Title, tp.vod.ID)
	}
	root.Children(func() {
		a.mainVideo.background(c, pal.bg)
		if a.theater && playing {
			ui.Row(c.Key("tv-theater-row")).Fill().AlignItems(ui.Stretch).Children(func() {
				a.tvPlayerView(c, t)
			})
			return
		}
		hideDock := playing
		if !hideDock {
			a.tvDock(c, t, winH)
		}
		a.topRight(c)
		ui.Column(c.Key("tv-shell")).Fill().Children(func() {
			a.tvTopBar(c, t)
			bodyPad := a.pageLeft()
			if hideDock {
				bodyPad = dockAwayLeft
			}
			ui.Column(c.Key("tv-main-body")).Grow(1).MinHeight(0).PaddingStart(bodyPad).Children(func() {
				if top := t.top(); top != nil {
					if top.kind == tvPageSearch {
						a.tvSearchView(c, t, top.search)
					} else {
						a.tvPlayerView(c, t)
					}
					return
				}
				if t.root.needsConfig() {
					if t.loaded == nil {
						a.tvConfigState(c, t)
						return
					}
					a.tvDiagBanner(c, t)
				}
				switch t.root {
				case tvRootDiscover:
					a.tvDiscoverView(c, t)
				case tvRootMine:
					a.tvMineView(c, t)
				default:
					a.tvVodView(c, t)
				}
			})
		})
		a.renderDockBackToTop(c)
	})
}

func (a *app) tvDock(c *ui.Context, t *tvApp, winH float32) {
	items := []struct {
		key   string
		icon  *ui.SVG
		label string
		root  tvRootKind
	}{
		{"discover", iconCompass, "发现", tvRootDiscover},
		{"vod", iconGrid, "片库", tvRootVod},
		{"mine", iconUser, "我的", tvRootMine},
	}
	dock, look := a.dockFrame(c, "tv-dock", winH, len(items)+2, 2) // 历史, 片源 and their dividers
	dock.Children(func() {
		if dockRow(c, "tv-dock:hist", iconHistory, "历史", a.hubUI.open, pal.accent, look, "") {
			a.openHubHistory()
		}
		ui.Box(c.Key("tv-div-hist")).Height(1).Margin(2, 10).Background(pal.hairline)
		for _, it := range items {
			on := len(t.stack) == 0 && t.root == it.root
			if dockRow(c, "tv-dock:"+it.key, it.icon, it.label, on, pal.accent, look, "") {
				a.tvSelectRoot(it.root)
			}
		}
		ui.Box(c.Key("tv-div-subs")).Height(1).Margin(2, 10).Background(pal.hairline)
		if dockRow(c, "tv-dock:subs", iconLayers, "片源", t.subDialogOpen, pal.accent, look, "") {
			a.tvOpenSubDialog()
		}
	})
}

func (a *app) tvTopBar(c *ui.Context, t *tvApp) {
	ui.Row(c.Key("tv-topbar")).Height(topBarHeight).Padding(0, 8, 0, brandBarLeft()).Gap(4).AlignItems(ui.Center).DragWindow().Children(func() {
		a.topLeft(c, "tv-top-left", func() {
			if top := t.top(); top != nil {
				if iconButton(c.Key("tv-back"), iconBack, 18, pal.muted, "返回").Clicked() {
					a.tvPop()
				}
				if top.title != "" {
					ui.Text(c, tl(top.title)).FontSize(15).FontWeight(600).TextColor(pal.text).SingleLine().Shrink(1).MinWidth(0).MaxWidth(240)
				}
				return
			}
			a.brandSwitcher(c)
			a.tvSitePill(c, t)
		})

		left, fieldW := a.searchField(c)
		focused := c.Focused(t.searchBox)
		field := ui.Row(c.Key("tv-search-field")).Absolute().Top(10).Left(left).Width(fieldW).Height(36).
			Radius(10).Padding(0, 4, 0, 14).Gap(6).AlignItems(ui.Center).
			Background(onOff(focused, pal.searchFocus, pal.searchTint)).
			Border(1, onOff(focused, pal.focusBorder, pal.searchBorder)).
			Shadow(0, 6, 18, -8, pal.searchShadow)
		t.searchFieldEl = field
		field.Children(func() {
			in := ui.TextInputBase(c.Key("tv-search"), &a.query).Bind(&t.searchBox).Grow(1).MinWidth(0).
				Placeholder(tl("搜索全站影视…")).FontSize(13.5).Label(tl("搜索影视"))
			if in.Submitted() {
				a.tvSearch(a.query)
			}
			if a.query != "" && iconButton(c.Key("tv-search-clear"), iconClose, 12, pal.muted, "清空搜索").Clicked() {
				a.query = ""
			}
			ui.Box(c).Width(1).Height(16).Background(pal.hairline)
			goBtn := ui.ButtonBase(c.Key("tv-go")).Height(30).PaddingX(12).Gap(5).Radius(7).
				AlignItems(ui.Center).FocusRing(false).Label(tl("搜索按钮"))
			if goBtn.Hovered() {
				goBtn.Background(pal.hover)
			}
			goBtn.Children(func() {
				ui.Icon(c, iconSearch).Size(14, 14).TextColor(onOff(goBtn.Hovered(), pal.accent, pal.text))
				if fieldW >= searchIconW {
					ui.Text(c, tl("搜索")).FontSize(13).FontWeight(600).TextColor(onOff(goBtn.Hovered(), pal.accent, pal.text)).SingleLine()
				}
			})
			if goBtn.Clicked() {
				a.tvSearch(a.query)
			}
		})
	})
}

// tvSitePill opens the site popover; it names the active site.
func (a *app) tvSitePill(c *ui.Context, t *tvApp) {
	sites := t.sites()
	if len(sites) == 0 {
		return
	}
	name := "选择站点"
	var badge string
	if s, ok := t.activeSite(); ok {
		name, badge = s.Name, s.Type.Label()
	}
	b := ui.ButtonBase(c.Key("tv-site-pill")).Row().Height(30).Padding(0, 8, 0, 11).Gap(6).Radius(15).
		AlignItems(ui.Center).FocusRing(false).Shrink(1).MinWidth(0).Label(tl("切换站点：" + name))
	b.Background(onOff(t.siteMenuOpen || b.Hovered(), pal.pillHoverBg, pal.pillBg)).
		Border(1, onOff(t.siteMenuOpen, pal.accent.Alpha(0.5), pal.pillBorder))
	if bd := b.Bounds(); bd.W > 0 {
		t.siteMenuX = bd.X
	}
	b.Children(func() {
		ui.Text(c, tl(name)).FontSize(12.5).FontWeight(600).TextColor(pal.text).SingleLine().Shrink(1).MinWidth(0).MaxWidth(140)
		if badge != "" {
			tvProtoBadge(c, badge)
		}
		ui.Icon(c, iconChevronDown).Size(12, 12).TextColor(pal.muted)
	})
	if b.Clicked() {
		t.siteMenuOpen = !t.siteMenuOpen
	}
}

var (
	tvGreen = ui.Hex("#2fb36b")
	tvAmber = ui.Hex("#e0a21b")
	tvRed   = ui.Hex("#d9534f")
)

// tvLatencyLabel is a probed site's badge text and color: green under 200 ms,
// amber above, muted red when it did not answer.
func tvLatencyLabel(p tvbox.SiteProbe) (string, ui.Color) {
	switch {
	case !p.OK && p.Failure == tvbox.ProbeNotRun:
		return "未测", pal.muted
	case !p.OK && p.Failure == tvbox.ProbeTimeout:
		return "超时", tvRed.Alpha(0.8)
	case !p.OK:
		return "失败", tvRed.Alpha(0.8)
	case p.LatencyMs < 200:
		return fmt.Sprintf("%d ms", p.LatencyMs), tvGreen
	}
	return fmt.Sprintf("%d ms", p.LatencyMs), tvAmber
}

func tvLatencyBadge(c *ui.Context, t *tvApp, siteKey string) {
	p, ok := t.probes[siteKey]
	if !ok {
		if t.probing {
			ui.Text(c, tl("测速中")).FontSize(10.5).TextColor(pal.faint).SingleLine()
		}
		return
	}
	label, col := tvLatencyLabel(p)
	ui.Row(c).Height(16).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
		badge := ui.Row(c).Height(16).PaddingX(6).Radius(8).AlignItems(ui.Center).Background(col.Alpha(0.14)).Shrink(0)
		if !p.OK && p.Failure == tvbox.ProbeError && p.Err != "" {
			badge.Tooltip(tl(strings.TrimPrefix(p.Err, "tvbox: ")))
		}
		badge.Children(func() {
			ui.Text(c, tl(label)).FontSize(10).FontWeight(700).TextColor(col).SingleLine()
		})
		if p.AdSuspected {
			ui.Row(c).Height(16).PaddingX(6).Radius(8).AlignItems(ui.Center).Background(tvAmber.Alpha(0.14)).Shrink(0).
				Label(tl("疑似广告")).Tooltip(tl("首页元数据命中广告关键词")).Children(func() {
				ui.Text(c, tl("疑似广告")).FontSize(10).FontWeight(700).TextColor(tvAmber).SingleLine()
			})
		}
	})
}

// tvProbeButton starts 一键测速 over the subscription's sites.
func (a *app) tvProbeButton(c *ui.Context, t *tvApp, key string) {
	if t.cine() == nil || len(t.sites()) == 0 {
		return
	}
	label := onOff(t.probing, fmt.Sprintf("测速中 %d/%d", len(t.probes), len(t.sites())), "一键测速")
	b := ui.ButtonBase(c.Key(key)).Row().Height(24).PaddingX(9).Gap(5).Radius(12).AlignItems(ui.Center).FocusRing(false).Label(tl("一键测速"))
	b.Background(onOff(b.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder).Children(func() {
		ui.Icon(c, iconSpark).Size(12, 12).TextColor(pal.accent)
		ui.Text(c, tl(label)).FontSize(11.5).FontWeight(600).TextColor(pal.text).SingleLine()
	})
	if b.Clicked() {
		a.tvProbeSites()
	}
}

func tvProtoBadge(c *ui.Context, label string) {
	ui.Row(c).Height(16).PaddingX(5).Radius(4).AlignItems(ui.Center).Background(pal.accent.Alpha(0.14)).Shrink(0).Children(func() {
		ui.Text(c, tl(label)).FontSize(9.5).FontWeight(700).TextColor(pal.accent).SingleLine()
	})
}

// tvSiteMenu is the site switcher popover, with the multi-repo depot picker.
func (a *app) tvSiteMenu(c *ui.Context) {
	t := a.tv
	if a.mode != modeTVBox || t == nil || !t.siteMenuOpen || t.loaded == nil {
		return
	}
	ui.Box(c.Key("tv-site-backdrop")).Absolute().Top(0).Left(0).Right(0).Bottom(0).ZIndex(70).
		HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputPointerDown {
				t.siteMenuOpen = false
				return true
			}
			return false
		})
	_, winH := a.roomSize(c)
	ui.Column(c.Key("tv-site-menu")).Absolute().Top(50).Left(max(t.siteMenuX, 12)).Width(300).MaxHeight(winH-80).
		Padding(6).Gap(4).Radius(14).Background(pal.popover).Border(1, pal.popoverBd).
		Shadow(0, 14, 34, -6, pal.cardShadow).ZIndex(75).Children(func() {
		// tvSelectDepot drops t.loaded; the pills after the clicked one still
		// draw from this snapshot.
		if cfg := t.loaded; len(cfg.Depots) > 1 {
			ui.Text(c, tl("仓库")).FontSize(11.5).FontWeight(600).TextColor(pal.faint).Margin(6, 10, 2, 10)
			ui.Row(c).Wrap().Gap(6).Padding(2, 8, 6, 8).Children(func() {
				for i, d := range cfg.Depots {
					if a.rrPill(c, fmt.Sprintf("tv-depot-m:%d", i), tvFirst(d.Name, fmt.Sprintf("仓库 %d", i+1)), d.URL == cfg.ActiveDepot) {
						t.siteMenuOpen = false
						a.tvSelectDepot(d.URL)
					}
				}
			})
			ui.Box(c).Height(1).Margin(0, 8).Background(pal.hairline)
		}
		ui.Row(c.Key("tv-site-head")).Margin(4, 6, 0, 10).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl(fmt.Sprintf("站点 · %d", len(t.sites())))).FontSize(11.5).FontWeight(600).TextColor(pal.faint).Grow(1)
			a.tvProbeButton(c, t, "tv-site-probe")
		})
		if n, why := t.probeVerdict(); n > 0 {
			ui.Column(c.Key("tv-site-verdict")).Margin(0, 6, 4, 6).Padding(8, 10).Gap(3).Radius(9).Background(tvRed.Alpha(0.1)).Shrink(0).Children(func() {
				ui.Text(c, tl(fmt.Sprintf("%d 个站点因为同一个原因打不开：", n))).FontSize(11.5).FontWeight(600).TextColor(pal.text)
				ui.Text(c, tl(strings.TrimPrefix(why, "tvbox: "))).FontSize(11.5).TextColor(pal.muted).MaxLines(6)
			})
		}
		ui.Scroll(c.Key("tv-site-scroll")).Shrink(1).MinHeight(0).TrackScroll(&t.siteScroll).Gap(2).Children(func() {
			for _, s := range t.sites() {
				active := s.Key == t.activeSiteKey
				b := ui.ButtonBase(c.Key("tv-site:" + s.Key)).Row().Height(36).PaddingX(10).Gap(8).Radius(9).
					AlignItems(ui.Center).FocusRing(false).Label(tl(s.Name))
				switch {
				case b.Hovered():
					b.Background(pal.hover)
				case active:
					b.Background(pal.press)
				}
				b.Children(func() {
					ui.Text(c, tl(s.Name)).FontSize(13).FontWeight(onOff(active, 700, 500)).
						TextColor(onOff(active, pal.strong, pal.text)).SingleLine().Grow(1).Shrink(1).MinWidth(0)
					if !s.CanSearch() {
						ui.Text(c, tl("不可搜")).FontSize(10.5).TextColor(pal.faint).SingleLine()
					}
					tvLatencyBadge(c, t, s.Key)
					tvProtoBadge(c, s.Type.Label())
					ui.Box(c).Size(14, 14).Center().Children(func() {
						if active {
							ui.Icon(c, iconCheck).Size(14, 14).TextColor(pal.accent)
						}
					})
				})
				if b.Clicked() {
					a.tvSelectSite(s.Key)
				}
			}
		})
	})
}

// tvConfigState is what 片库 and 直播 show before a config is loaded: the
// onboarding card, the loading line, or the error.
func (a *app) tvConfigState(c *ui.Context, t *tvApp) {
	ui.Column(c.Key("tv-config-state")).Grow(1).Center().Padding(32).Children(func() {
		switch {
		case t.configLoading:
			ui.Text(c, tl("正在载入订阅「"+tvFirst(t.activeSub.Name, t.activeSub.URL)+"」…")).FontSize(13).TextColor(pal.faint)
		case t.configErr != "":
			ui.Column(c).Width(460).Padding(24, 26).Gap(12).Radius(16).AlignItems(ui.Center).
				Background(pal.raised).Border(1, pal.cardBorder).Children(func() {
				ui.Text(c, tl("订阅载入失败")).FontSize(16).FontWeight(700).TextColor(pal.strong)
				ui.Text(c, tl(t.configErr)).FontSize(13).TextColor(pal.muted).TextAlign(ui.Center).MaxLines(4)
				ui.Row(c).Gap(10).Children(func() {
					if tvPrimaryButton(c, "tv-cfg-retry", "重试", 34) {
						a.tvRefreshConfig()
					}
					if ui.Button(c.Key("tv-cfg-manage"), tl("管理片源")).Clicked() {
						a.tvOpenSubDialog()
					}
				})
			})
		default:
			a.tvOnboarding(c, t)
		}
	})
}

// tvFormats is 支持哪些格式？: what a subscription address can be and
// what the desktop cannot run, folded until asked, as only someone holding an
// address from elsewhere needs it.
func (a *app) tvFormats(c *ui.Context, t *tvApp, key string) {
	ui.Column(c.Key(key)).Gap(8).AlignItems(ui.Stretch).Children(func() {
		b := ui.ButtonBase(c.Key(key + "-toggle")).Row().Gap(4).AlignSelf(ui.Start).AlignItems(ui.Center).FocusRing(false).Label(tl("支持哪些格式？"))
		b.Children(func() {
			ui.Text(c, tl("支持哪些格式？")).FontSize(12).TextColor(onOff(b.Hovered(), pal.accent, pal.muted))
			ui.Icon(c, iconChevronDown).Size(11, 11).TextColor(pal.muted).Rotate(onOff(t.formatsOpen, float32(180), 0))
		})
		if b.Clicked() {
			t.formatsOpen = !t.formatsOpen
		}
		if !t.formatsOpen {
			return
		}
		ui.Row(c).Wrap().Gap(6).Children(func() {
			for _, s := range []string{"TVBox 订阅链接（JSON）", "alist-tvbox 的 /t4/{token} 地址", "CMS 接口（JSON / XML）", "名称|接口地址，一行一个"} {
				tvTag(c, s, pal.text)
			}
		})
		for _, s := range []string{
			"安卓 JAR / 脚本站点（type 3）要先在「设置 → MyTV」装好安卓源引擎",
			"PG 订阅（/sub/pg）大多是安卓站点，装好安卓源引擎就能用；alist-tvbox 用户也可以用后台「系统配置 → T4 接口」里的 /t4/{token} 地址，不用装引擎",
		} {
			ui.Text(c, tl("· "+s)).FontSize(11.5).LineHeight(1.5).TextColor(pal.faint)
		}
	})
}

// tvOrDivider is a hairline with label in its middle, between two ways in.
func tvOrDivider(c *ui.Context, label string) {
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Height(1).Grow(1).Background(pal.hairline)
		ui.Text(c, tl(label)).FontSize(11.5).TextColor(pal.faint).SingleLine()
		ui.Box(c).Height(1).Grow(1).Background(pal.hairline)
	})
}

func (a *app) tvOnboarding(c *ui.Context, t *tvApp) {
	ui.Column(c.Key("tv-onboard")).Width(540).Padding(28, 30).Gap(14).Radius(20).AlignItems(ui.Stretch).
		Background(pal.raised).Border(1, pal.cardBorder).Shadow(0, 18, 44, -14, pal.cardShadow).Children(func() {
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Image(c, tvboxLogo).Size(44, 44).Radius(11)
			ui.Column(c).Gap(4).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, tl("先添加一个片源")).FontSize(18).FontWeight(700).TextColor(pal.strong)
				ui.Text(c, tl("MyTV 自己不带影片，添加片源后就能看片与搜索")).FontSize(12.5).TextColor(pal.muted)
			})
		})
		ui.Column(c.Key("tv-onboard-builtin")).Gap(10).Padding(16, 18).Radius(14).AlignItems(ui.Stretch).
			Background(pal.accent.Alpha(0.08)).Border(1, pal.accent.Alpha(0.28)).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tl("第一次用？一键就好")).FontSize(14).FontWeight(700).TextColor(pal.strong)
				tvProtoBadge(c, "推荐")
			})
			ui.Text(c, tl("内置 9 个影视站（电影天堂、非凡、360、暴风、爱奇艺、猫眼等），不用找订阅地址")).FontSize(12).LineHeight(1.45).TextColor(pal.muted)
			if tvPrimaryButton(c, "tv-onboard-cineflow", onOff(t.subSubmitting, "接入中…", "一键接入内置片源"), 38) && !t.subSubmitting {
				a.tvUseBuiltinCineFlow()
			}
		})
		tvOrDivider(c, "或者，我有订阅地址")
		a.tvSubForm(c, t, "tv-onboard", "添加", &t.onboardBoxes)
		a.tvFormats(c, t, "tv-onboard-formats")
	})
}

// tvSubForm is the name + URL inputs and submit button of the onboarding card
// and of 片源管理, each with its own boxes: they share the typed draft, and
// both show when the dialog opens over an empty 片库.
func (a *app) tvSubForm(c *ui.Context, t *tvApp, key, submit string, boxes *tvSubBoxes) {
	ui.Column(c.Key(key + "-form")).Gap(8).AlignItems(ui.Stretch).Children(func() {
		tvField(c, key+"-name", &t.subName, &boxes.name, "名称（可选）")
		ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
			focused := c.Focused(boxes.url)
			ui.Row(c.Key(key+"-url-box")).Grow(1).MinWidth(0).MinHeight(36).Radius(10).Padding(9, 12).
				Background(onOff(focused, pal.searchFocus, pal.searchTint)).
				Border(1, onOff(focused, pal.focusBorder, pal.searchBorder)).Children(func() {
				const ph = "粘贴订阅链接（http:// 或 https:// 开头），也可以粘贴整段配置"
				ui.TextAreaBase(c.Key(key+"-url"), &t.subURL).Bind(&boxes.url).Grow(1).MinWidth(0).MaxHeight(110).
					Placeholder(tl(ph)).FontSize(13).Label(tl(ph))
			})
			label := onOff(t.subSubmitting, "导入中…", submit)
			if tvPrimaryButton(c, key+"-submit", label, 36) && !t.subSubmitting {
				a.tvAddSubscriptionOrTextWithUA(t.subName, t.subURL, t.subUA)
			}
		})
		tvField(c, key+"-ua", &t.subUA, &boxes.ua, "自定义 User-Agent（可选）")
		if t.subErr != "" {
			ui.Text(c, tl(t.subErr)).FontSize(12).TextColor(tvErrColor).MaxLines(3)
		}
	})
}

func tvField(c *ui.Context, key string, value *string, h *ui.Handle, placeholder string) ui.Element {
	row, _ := tvFieldOpts(c, key, value, h, placeholder, false)
	return row
}

// tvFieldOpts is tvField, masked when secret, also giving the input itself.
func tvFieldOpts(c *ui.Context, key string, value *string, h *ui.Handle, placeholder string, secret bool) (row, in ui.Element) {
	focused := c.Focused(*h)
	row = ui.Row(c.Key(key+"-box")).Height(36).Radius(10).PaddingX(12).AlignItems(ui.Center).MinWidth(0).
		Background(onOff(focused, pal.searchFocus, pal.searchTint)).
		Border(1, onOff(focused, pal.focusBorder, pal.searchBorder))
	row.Children(func() {
		in = ui.TextInputBase(c.Key(key), value).Bind(h).Grow(1).MinWidth(0).Placeholder(tl(placeholder)).FontSize(13).Label(tl(placeholder))
		if secret {
			in.Password()
		}
	})
	return row, in
}

var iconInfo = strokeIcon(`<circle cx="12" cy="12" r="9"/><path d="M12 16v-4"/><circle cx="12" cy="8.2" r=".6" fill="currentColor"/>`)

func (a *app) tvDiagBanner(c *ui.Context, t *tvApp) {
	d := t.loaded.Diag
	if t.diagDismissed || (d.SkippedType3 == 0 && d.Hint == "") {
		return
	}
	msg := d.Hint
	if msg == "" {
		msg = fmt.Sprintf("已跳过 %d 个不支持的安卓站点（type 3），请使用 CMS / T4 或内置片源", d.SkippedType3)
	}
	winW, _ := a.roomSize(c)
	inset := pageMargin(winW - a.pageLeft())
	ui.Row(c.Key("tv-diag")).Margin(8, inset+barGutter, 0, inset).Padding(8, 8, 8, 14).Gap(10).Radius(12).AlignItems(ui.Center).
		Background(pal.accent.Alpha(0.08)).Border(1, pal.accent.Alpha(0.24)).Children(func() {
		ui.Icon(c, iconInfo).Size(15, 15).TextColor(pal.accent)
		ui.Text(c, tl(msg)).FontSize(12.5).TextColor(pal.text).MaxLines(3).Grow(1).Shrink(1).MinWidth(0)
		if iconButton(c.Key("tv-diag-close"), iconClose, 12, pal.muted, "不再提示").Clicked() {
			t.diagDismissed = true
		}
	})
}

// --- 片库 ---

func (a *app) tvVodView(c *ui.Context, t *tvApp) {
	winW, _ := a.roomSize(c)
	inset := pageMargin(winW - a.pageLeft())
	if len(t.sites()) == 0 {
		a.tvEmpty(c, "这个订阅没有桌面端可用的点播站点", "可以在片源管理里换一个仓库或订阅")
		return
	}
	if t.homeErr != "" && !t.homeLoaded {
		ui.Column(c.Key("tv-home-err")).Padding(16, inset+barGutter, 12, inset).Children(func() {
			a.rrErrorBanner(c, "tv-home", t.homeErr, a.tvLoadHome)
		})
		return
	}
	if !t.homeLoaded {
		a.tvEmpty(c, "正在载入站点首页…", "")
		return
	}
	ui.ScrollHorizontal(c.Key("tv-cats")).Height(34+barGutter).Padding(10, inset+barGutter, barGutter, inset).Gap(6).AlignItems(ui.Center).Children(func() {
		if len(t.homeItems) > 0 && a.rrPill(c, "tv-cat:", "推荐", t.catID == "") {
			a.tvSelectCategory("")
		}
		for _, cat := range t.categories {
			if a.rrPill(c, "tv-cat:"+cat.ID, cat.Name, cat.ID == t.catID) {
				a.tvSelectCategory(cat.ID)
			}
		}
	})
	if len(t.folders) > 0 {
		a.tvFolderCrumbs(c, t, inset)
		a.tvVodGrid(c, t, "folder:"+t.listTID(), t.vodList, &t.vodList.list, "这个文件夹是空的", func() { a.tvLoadCategory(false) }, func() { a.tvLoadCategory(len(t.vodList.items) == 0) })
		return
	}
	if cat, ok := t.activeCategory(); ok && len(cat.Filters) > 0 {
		a.tvFilterRows(c, t, cat, inset)
	}
	if t.catID == "" {
		a.tvVodGrid(c, t, "home", &tvVodList{items: t.homeItems, loaded: true}, &t.vodList.list, "站点首页没有推荐内容", nil, nil)
		return
	}
	a.tvVodGrid(c, t, "cat:"+t.catID, t.vodList, &t.vodList.list, "这个分类下暂无影片", func() { a.tvLoadCategory(false) }, func() { a.tvLoadCategory(len(t.vodList.items) == 0) })
}

// tvFolderCrumbs is the path of the folders opened in 片库: 上一级, then the
// category and each folder, every one but the last going back to it.
func (a *app) tvFolderCrumbs(c *ui.Context, t *tvApp, inset float32) {
	ui.ScrollHorizontal(c.Key("tv-folder-crumbs")).Height(30+barGutter).Padding(2, inset+barGutter, barGutter, inset).Gap(2).AlignItems(ui.Center).Children(func() {
		if a.rrPill(c, "tv-folder-up", "‹ 上一级", false) {
			a.tvFolderUp(len(t.folders) - 1)
		}
		ui.Box(c).Width(6)
		crumb := func(key, label string, n int, last bool) {
			b := ui.ButtonBase(c.Key(key)).Height(26).PaddingX(8).Radius(7).Center().FocusRing(false).Label(tl(label))
			b.Background(onOff(b.Hovered() && !last, pal.hover, ui.Transparent)).Children(func() {
				ui.Text(c, tl(label)).FontSize(12.5).FontWeight(onOff(last, 700, 500)).TextColor(onOff(last, pal.strong, pal.muted)).SingleLine().MaxWidth(220)
			})
			if b.Clicked() && !last {
				a.tvFolderUp(n)
			}
		}
		root := "推荐"
		if cat, ok := t.activeCategory(); ok {
			root = cat.Name
		}
		crumb("tv-folder:root", root, 0, false)
		for i, f := range t.folders {
			ui.Text(c, "›").FontSize(13).TextColor(pal.faint)
			crumb(fmt.Sprintf("tv-folder:%d", i), tvFirst(f.Title, f.ID), i+1, i == len(t.folders)-1)
		}
	})
}

func (a *app) tvFilterRows(c *ui.Context, t *tvApp, cat tvbox.Category, inset float32) {
	rows := cat.Filters
	folded := len(rows) > tvFilterRowsFolded && !t.filtersOpen
	if folded {
		rows = rows[:tvFilterRowsFolded]
	}
	ui.Column(c.Key("tv-filters")).Padding(4, inset+barGutter, 6, inset).Gap(4).Children(func() {
		for ri, f := range rows {
			sel, chosen := t.filterSel[f.Key]
			ui.Row(c.Key(fmt.Sprintf("tv-frow:%d:%s", ri, f.Key))).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tl(f.Name)).FontSize(12).FontWeight(600).TextColor(pal.faint).Width(44).SingleLine()
				ui.ScrollHorizontal(c.Key("tv-fopts:"+f.Key)).Grow(1).Height(28+barGutter).Padding(0, 0, barGutter, 0).Gap(4).AlignItems(ui.Center).Children(func() {
					for oi, o := range f.Options {
						on := (chosen && o.Value == sel) || (!chosen && oi == 0)
						if tvFilterChip(c, fmt.Sprintf("tv-fopt:%s:%d", f.Key, oi), o.Name, on) {
							a.tvSelectFilter(f.Key, o.Value)
						}
					}
				})
			})
		}
		if len(cat.Filters) > tvFilterRowsFolded {
			b := ui.ButtonBase(c.Key("tv-filters-more")).Height(24).PaddingX(8).Gap(4).Radius(6).AlignSelf(ui.Start).
				AlignItems(ui.Center).FocusRing(false).Label(tl(onOff(t.filtersOpen, "收起筛选", "更多筛选")))
			b.Background(onOff(b.Hovered(), pal.hover, ui.Transparent)).Children(func() {
				ui.Text(c, tl(onOff(t.filtersOpen, "收起筛选", fmt.Sprintf("更多筛选 (%d)", len(cat.Filters)-tvFilterRowsFolded)))).FontSize(11.5).TextColor(pal.muted)
				ui.Icon(c, iconChevronDown).Size(11, 11).TextColor(pal.muted).Rotate(onOff(t.filtersOpen, float32(180), 0))
			})
			if b.Clicked() {
				t.filtersOpen = !t.filtersOpen
			}
		}
	})
}

func tvFilterChip(c *ui.Context, key, label string, on bool) bool {
	b := ui.ButtonBase(c.Key(key)).Height(26).PaddingX(10).Radius(7).Center().FocusRing(false).Label(tl(label))
	switch {
	case on:
		b.Background(pal.accent.Alpha(0.14))
	case b.Hovered():
		b.Background(pal.hover)
	}
	b.Children(func() {
		ui.Text(c, tl(label)).FontSize(12.5).FontWeight(onOff(on, 600, 400)).TextColor(onOff(on, pal.accent, pal.muted)).SingleLine()
	})
	return b.Clicked()
}

func (a *app) tvEmpty(c *ui.Context, title, desc string) {
	ui.Column(c.Key("tv-empty")).Grow(1).Center().Padding(32).Gap(8).Children(func() {
		ui.Text(c, tl(title)).FontSize(14).FontWeight(600).TextColor(pal.muted).TextAlign(ui.Center)
		if desc != "" {
			ui.Text(c, tl(desc)).FontSize(12.5).TextColor(pal.faint).TextAlign(ui.Center)
		}
	})
}

// tvVodGrid is the responsive 2:3 poster grid, loading more near its end.
// list is the grid's scroll state, kept where it outlives the frame: the
// wheel moves it between frames.
func (a *app) tvVodGrid(c *ui.Context, t *tvApp, key string, l *tvVodList, list *ui.ListState, emptyText string, onMore, onRetry func()) {
	winW, _ := a.roomSize(c)
	inset := pageMargin(winW - a.pageLeft())
	if l.err != "" && len(l.items) == 0 {
		ui.Column(c.Key("tv-grid-err:"+key)).Padding(18, inset+barGutter, 32, inset).Gap(10).AlignItems(ui.Center).Children(func() {
			a.rrErrorBanner(c, "tv-"+key, l.err, onRetry)
		})
		return
	}
	cols := a.rrPosterCols(winW, inset)
	nRows := (len(l.items) + cols - 1) / cols
	list.KeepOffset = true
	list.Key = func(row int) any {
		if row == nRows {
			return "tv-grid-foot"
		}
		return fmt.Sprintf("%d:%d", cols, row)
	}
	a.registerBackToTopList(list)
	ui.List(c.Key("tv-grid:"+key), list, nRows+1, func(row int) {
		if row >= nRows-2 && l.hasMore && !l.loading && l.err == "" && onMore != nil {
			onMore()
		}
		if row == nRows {
			ui.Column(c.Key("tv-grid-foot")).Padding(18, inset, 32, inset).AlignItems(ui.Center).Children(func() {
				if l.err != "" {
					var deferred func()
					if onRetry != nil {
						deferred = func() { a.post(onRetry) }
					}
					a.rrErrorBanner(c, "tv-"+key, l.err, deferred)
					return
				}
				txt := ""
				switch {
				case l.loading:
					txt = "载入中…"
				case l.loaded && len(l.items) == 0:
					txt = emptyText
				case l.loaded && !l.hasMore && len(l.items) > 0:
					txt = "没有更多了"
				}
				if txt != "" {
					ui.Text(c, tl(txt)).FontSize(12.5).TextColor(pal.faint)
				}
			})
			return
		}
		ui.Row(c).Padding(0, inset+barGutter, 24, inset).Gap(rrPosterGap).AlignItems(ui.Start).Children(func() {
			for j := range cols {
				if idx := row*cols + j; idx < len(l.items) {
					v := l.items[idx]
					a.tvVodCard(c.Key(fmt.Sprintf("%d:%s", idx, tvVodKey(v))), t, v, false).Grow(1).Basis(0).MinWidth(0)
				} else {
					ui.Box(c).Grow(1).Basis(0).MinWidth(0)
				}
			}
		})
	}).Grow(1).Padding(12, 0, 0, 0)
}

// tvVodCard is one 2:3 poster with its remarks badge, title and meta; with
// siteBadge it names the site, as search mixes them.
func (a *app) tvVodCard(c *ui.Context, t *tvApp, v tvbox.Vod, siteBadge bool) ui.Element {
	wrap := ui.Column(c).AlignItems(ui.Stretch)
	wrap.Children(func() { a.tvVodCardBody(c, t, v, siteBadge) })
	return wrap
}

func (a *app) tvVodCardBody(c *ui.Context, t *tvApp, v tvbox.Vod, siteBadge bool) {
	a.tvPosterButton(c, t, tvPoster{
		title: v.Title, cover: v.CoverURL, badge: onOff(siteBadge, v.SiteName, ""),
		remarks: v.Remarks, score: v.Score, meta: tvJoin(v.Year, v.Area, v.TypeName, onOff(siteBadge, "", v.SiteName)),
	}, func() { a.tvOpenVod(v) })
}

// --- 聚合搜索 ---

func (a *app) tvSearchView(c *ui.Context, t *tvApp, s *tvSearchState) {
	winW, _ := a.roomSize(c)
	inset := pageMargin(winW - a.pageLeft())
	hits := s.allHits()
	n := 0
	for _, h := range hits {
		n += len(h.Items)
	}
	ui.Row(c.Key("tv-search-head")).Padding(10, inset+barGutter, 4, inset).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl(fmt.Sprintf("%d 部影片 · %d 个片源结果", len(s.merged()), n))).FontSize(12.5).TextColor(pal.muted).SingleLine().Grow(1)
		if s.running {
			ui.Text(c, tl(fmt.Sprintf("正在搜索 %d 个片源… %d/%d", s.total, s.done, s.total))).FontSize(12).TextColor(pal.faint).SingleLine()
		}
	})
	if s.total == 0 {
		a.tvNoSources(c, "还没有可搜索的片源", "导入 TVBox 订阅或使用内置片源后，就能在这里全网搜片")
		return
	}
	a.tvMergedGrid(c, t, s)
}

// tvNoSources is the empty state pointing at the two ways to add a source.
func (a *app) tvNoSources(c *ui.Context, title, desc string) {
	t := a.ensureTV()
	ui.Column(c.Key("tv-no-sources")).Grow(1).Center().Padding(32).Gap(10).Children(func() {
		ui.Text(c, tl(title)).FontSize(14).FontWeight(600).TextColor(pal.muted).TextAlign(ui.Center)
		ui.Text(c, tl(desc)).FontSize(12.5).TextColor(pal.faint).TextAlign(ui.Center).MaxWidth(460)
		ui.Row(c).Gap(10).Margin(4, 0, 0, 0).Children(func() {
			if tvPrimaryButton(c, "tv-ns-cineflow", onOff(t.subSubmitting, "接入中…", "一键接入内置片源"), 32) && !t.subSubmitting {
				a.tvUseBuiltinCineFlow()
			}
			if a.rrPill(c, "tv-ns-sub", "添加订阅", false) {
				a.tvOpenSubDialog()
			}
		})
	})
}

// tvMergedGrid is 同片归并: one poster per title, badged with its source count.
func (a *app) tvMergedGrid(c *ui.Context, t *tvApp, s *tvSearchState) {
	ms := s.merged()
	winW, _ := a.roomSize(c)
	inset := pageMargin(winW - a.pageLeft())
	cols := a.rrPosterCols(winW, inset)
	nRows := (len(ms) + cols - 1) / cols
	s.list.KeepOffset = true
	a.registerBackToTopList(&s.list)
	ui.List(c.Key("tv-merged-grid"), &s.list, nRows+1, func(row int) {
		if row == nRows {
			ui.Column(c.Key("tv-merged-foot")).Padding(18, inset, 32, inset).AlignItems(ui.Center).Children(func() {
				switch {
				case s.running && len(ms) == 0:
					ui.Text(c, tl("搜索中…")).FontSize(12.5).TextColor(pal.faint)
				case !s.running && len(ms) == 0:
					ui.Text(c, tl("没有找到相关影片")).FontSize(12.5).TextColor(pal.faint)
					a.tvSearchHistory(c, t, s.query)
				}
			})
			return
		}
		ui.Row(c).Padding(0, inset+barGutter, 24, inset).Gap(rrPosterGap).AlignItems(ui.Start).Children(func() {
			for j := range cols {
				if idx := row*cols + j; idx < len(ms) {
					a.tvMergedCard(c.Key(fmt.Sprintf("m%d:%s", idx, ms[idx].Key)), t, ms[idx]).Grow(1).Basis(0).MinWidth(0)
				} else {
					ui.Box(c).Grow(1).Basis(0).MinWidth(0)
				}
			}
		})
	}).Grow(1).Padding(8, 0, 0, 0)
}

func (a *app) tvMergedCard(c *ui.Context, t *tvApp, m tvbox.MergedVod) ui.Element {
	badge := fmt.Sprintf("%d 个片源", len(m.Hits))
	if len(m.Hits) == 1 {
		badge = m.Hits[0].SiteName
	}
	wrap := ui.Column(c).AlignItems(ui.Stretch)
	wrap.Children(func() {
		a.tvPosterButton(c, t, tvPoster{
			title: m.Title, cover: m.CoverURL, badge: badge, multi: len(m.Hits) > 1,
			remarks: m.Remarks, score: m.Score, meta: tvJoin(m.Year, m.Area),
		}, func() { a.tvOpenMergedVod(m) })
	})
	return wrap
}

// tvPoster is what one 2:3 poster card shows.
type tvPoster struct {
	title, cover   string
	badge          string // top-left: the site, or N 个片源
	multi          bool   // badge counts sources: violet
	remarks, score string
	meta           string
}

// tvPosterButton is the 2:3 poster card of search, 发现 and merged results.
func (a *app) tvPosterButton(c *ui.Context, t *tvApp, p tvPoster, onClick func()) {
	btn := ui.ButtonBase(c.Key("open")).Column().AlignItems(ui.Stretch).Justify(ui.Start).Gap(8).FocusRing(false).Label(tl(p.title))
	hovered := btn.Hovered()
	btn.Children(func() {
		cover := ui.Box(c).AspectRatio(2.0/3.0).Radius(10).Clip().Background(pal.well).
			Border(1, onOff(hovered, pal.cardHoverBd, pal.cardBorder)).
			AnimatePose(ui.Pose{Y: onOff(hovered, float32(-2), 0)}, ui.Snappy)
		if hovered {
			cover.Shadow(0, 10, 24, -8, pal.cardShadow)
		}
		cover.Children(func() {
			if t.img != nil && p.cover != "" {
				if bmp := t.img.getSized(p.cover, coverEdge); bmp != nil {
					ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Transition(t.img.coverFadeFor(bmp))
				}
			} else {
				ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Children(func() {
					ui.Icon(c, iconDrama).Size(26, 26).TextColor(pal.faint)
				})
			}
			if p.badge != "" {
				bg := onOff(p.multi, tvViolet, pal.accent.Alpha(0.9))
				ui.Box(c).Absolute().Top(6).Left(6).Padding(2, 7).Radius(5).Background(bg).Children(func() {
					ui.Text(c, tl(p.badge)).FontSize(10).FontWeight(700).TextColor(white).SingleLine().MaxWidth(110)
				})
			}
			if rrHasScore(p.score) && strings.TrimSpace(p.remarks) == "" {
				ui.Box(c).Absolute().Top(6).Right(6).Padding(2, 6).Radius(5).Background(ui.RGBA(0, 0, 0, 0.62)).Children(func() {
					ui.Text(c, tl("★ "+p.score)).FontSize(10.5).FontWeight(700).TextColor(ui.Hex("#ffd166")).SingleLine()
				})
			}
			if r := strings.TrimSpace(p.remarks); r != "" {
				ui.Row(c).Absolute().Left(0).Right(0).Bottom(0).Padding(24, 8, 7, 8).
					Gradient(ui.RGBA(0, 0, 0, 0), ui.RGBA(0, 0, 0, 0.78), 180).Children(func() {
					ui.Text(c, tl(r)).FontSize(11).FontWeight(600).TextColor(white).SingleLine().Grow(1).Shrink(1).MinWidth(0)
					if rrHasScore(p.score) {
						ui.Text(c, tl(p.score)).FontSize(12).FontWeight(700).TextColor(ui.Hex("#ffd166")).SingleLine()
					}
				})
			}
		})
		ui.Box(c).MinHeight(38).Children(func() {
			ui.Text(c, tl(p.title)).FontSize(13.5).FontWeight(600).LineHeight(1.38).TextColor(onOff(hovered, pal.accent, pal.text)).MaxLines(2)
		})
		if p.meta != "" {
			ui.Text(c, tl(p.meta)).FontSize(11.5).TextColor(pal.faint).SingleLine()
		}
	})
	// A long press searches every source for the title; the
	// click that ends a long press opens nothing.
	clicked := btn.Clicked()
	id := p.title + "\x00" + p.cover
	if lp := &t.posterPress; btn.Pressed() {
		if lp.id != id {
			*lp = tvLongPress{id: id, since: c.Now()}
		}
		if !lp.fired {
			remaining := tvLongPressDelay - c.Now().Sub(lp.since)
			if remaining <= 0 {
				lp.fired = true
				a.tvSearch(p.title)
			} else {
				c.After(remaining)
			}
		}
	} else if lp.id == id {
		if lp.fired {
			clicked = false
		}
		*lp = tvLongPress{}
	}
	if clicked {
		onClick()
	}
	if strings.TrimSpace(p.cover) != "" {
		btn.ContextMenu(func(m *ui.Menu) {
			if m.Item(tl("搜索同名影片")).Chosen() {
				a.tvSearch(p.title)
			}
			if m.Item(tl("下载封面")).Chosen() {
				a.downloadCover(p.cover, "MyTV", p.title, "", t.img.fetch)
			}
		})
	} else if btn.RightClicked() {
		a.tvSearch(p.title)
	}
}

// tvLongPress tracks the one poster the mouse holds down.
type tvLongPress struct {
	id    string
	since time.Time
	fired bool
}

const tvLongPressDelay = 500 * time.Millisecond

var tvViolet = ui.Hex("#7c5cff")

// tvVodGridMixed is tvVodGrid for search, its cards tagged with their site.
func (a *app) tvVodGridMixed(c *ui.Context, t *tvApp, l *tvVodList, list *ui.ListState) {
	winW, _ := a.roomSize(c)
	inset := pageMargin(winW - a.pageLeft())
	cols := a.rrPosterCols(winW, inset)
	nRows := (len(l.items) + cols - 1) / cols
	list.KeepOffset = true
	a.registerBackToTopList(list)
	ui.List(c.Key("tv-search-grid"), list, nRows+1, func(row int) {
		if row == nRows {
			ui.Column(c.Key("tv-search-foot")).Padding(18, inset, 32, inset).AlignItems(ui.Center).Children(func() {
				switch {
				case l.loading:
					ui.Text(c, tl("搜索中…")).FontSize(12.5).TextColor(pal.faint)
				case l.loaded && len(l.items) == 0:
					ui.Text(c, tl("没有找到相关影片")).FontSize(12.5).TextColor(pal.faint)
				}
			})
			return
		}
		ui.Row(c).Padding(0, inset+barGutter, 24, inset).Gap(rrPosterGap).AlignItems(ui.Start).Children(func() {
			for j := range cols {
				if idx := row*cols + j; idx < len(l.items) {
					v := l.items[idx]
					a.tvVodCard(c.Key(fmt.Sprintf("s%d:%s", idx, tvVodKey(v))), t, v, true).Grow(1).Basis(0).MinWidth(0)
				} else {
					ui.Box(c).Grow(1).Basis(0).MinWidth(0)
				}
			}
		})
	}).Grow(1).Padding(8, 0, 0, 0)
}

// --- 发现 ---

var (
	iconFolder = strokeIcon(`<path d="M3 7.5A2.5 2.5 0 0 1 5.5 5H9l2 2.5h7.5A2.5 2.5 0 0 1 21 10v7.5a2.5 2.5 0 0 1-2.5 2.5h-13A2.5 2.5 0 0 1 3 17.5z"/>`)
	iconFilm   = strokeIcon(`<rect x="3" y="5" width="18" height="14" rx="2.5"/><path d="M10 9.5v5l4.5-2.5z"/>`)
)

func tvDiscoverSource(src string) string {
	return "豆瓣"
}

func (a *app) tvDiscoverView(c *ui.Context, t *tvApp) {
	winW, _ := a.roomSize(c)
	inset := pageMargin(winW - a.pageLeft())
	if !t.hasSources() && !t.discHintGone {
		ui.Row(c.Key("tv-disc-hint")).Margin(8, inset+barGutter, 0, inset).Padding(7, 8, 7, 14).Gap(10).Radius(12).AlignItems(ui.Center).
			Background(pal.accent.Alpha(0.08)).Border(1, pal.accent.Alpha(0.24)).Children(func() {
			ui.Icon(c, iconInfo).Size(15, 15).TextColor(pal.accent)
			ui.Text(c, tl("还没有片源，现在只能浏览片单。添加片源后，点海报就能直接播放")).FontSize(12.5).TextColor(pal.text).SingleLine().Grow(1).Shrink(1).MinWidth(0)
			if tvPrimaryButton(c, "tv-disc-hint-sub", onOff(t.subSubmitting, "接入中…", "一键接入内置片源"), 28) && !t.subSubmitting {
				a.tvUseBuiltinCineFlow()
			}
			if a.rrPill(c, "tv-disc-hint-more", "其他方式", false) {
				a.tvOpenSubDialog()
			}
			if iconButton(c.Key("tv-disc-hint-close"), iconClose, 12, pal.muted, "关闭提示").Clicked() {
				t.discHintGone = true
			}
		})
	}
	if cats := tvbox.DiscoverCategories(); len(cats) > 0 {
		ui.ScrollHorizontal(c.Key("tv-disc-cats")).Height(34+barGutter).Padding(10, inset+barGutter, barGutter, inset).Gap(6).AlignItems(ui.Center).Children(func() {
			for _, cat := range cats {
				if a.rrPill(c, "tv-dcat:"+cat.ID, cat.Name, t.discMood == "" && cat.ID == t.discCatID) {
					a.tvSelectDiscoverCat(cat.ID)
				}
			}
		})
	}
	if moods := tvbox.MoodPresets(); len(moods) > 0 {
		ui.Row(c.Key("tv-disc-moods")).Padding(2, inset+barGutter, 4, inset).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl("心情 / 场景")).FontSize(12).FontWeight(600).TextColor(pal.faint).SingleLine().Shrink(0)
			ui.ScrollHorizontal(c.Key("tv-disc-mood-row")).Grow(1).Height(28+barGutter).Padding(0, 0, barGutter, 0).Gap(4).AlignItems(ui.Center).Children(func() {
				for i, m := range moods {
					if tvFilterChip(c, fmt.Sprintf("tv-mood:%d", i), m.Label, t.discMood == m.Label) {
						a.tvPickMood(m)
					}
				}
			})
		})
	}
	if len(t.state.SearchHistory) > 0 {
		ui.Row(c.Key("tv-disc-history")).Padding(2, inset+barGutter, 4, inset).Children(func() {
			a.tvSearchHistory(c, t, "")
		})
	}
	items := t.discItems
	cols := a.rrPosterCols(winW, inset)
	nRows := (len(items) + cols - 1) / cols
	t.discList.KeepOffset = true
	a.registerBackToTopList(&t.discList)
	ui.List(c.Key("tv-disc-grid:"+t.discCatID+":"+t.discMood), &t.discList, nRows+1, func(row int) {
		if row >= nRows-2 && t.discHasMore && t.discLoaded && !t.discLoading && t.discErr == "" {
			a.tvLoadDiscover(false)
		}
		if row == nRows {
			ui.Column(c.Key("tv-disc-foot")).Padding(18, inset, 32, inset).AlignItems(ui.Center).Children(func() {
				switch {
				case t.discErr != "":
					a.rrErrorBanner(c, "tv-disc", t.discErr, func() { a.tvLoadDiscover(len(t.discItems) == 0) })
				case t.discLoading:
					ui.Text(c, tl("载入片单中…")).FontSize(12.5).TextColor(pal.faint)
				case t.discLoaded && len(items) == 0:
					ui.Text(c, tl("这个片单暂时没有内容")).FontSize(12.5).TextColor(pal.faint)
				case t.discLoaded && !t.discHasMore:
					ui.Text(c, tl("没有更多了")).FontSize(12.5).TextColor(pal.faint)
				}
			})
			return
		}
		ui.Row(c).Padding(0, inset+barGutter, 24, inset).Gap(rrPosterGap).AlignItems(ui.Start).Children(func() {
			for j := range cols {
				idx := row*cols + j
				if idx >= len(items) {
					ui.Box(c).Grow(1).Basis(0).MinWidth(0)
					continue
				}
				it := items[idx]
				genres := it.Genres[:min(len(it.Genres), 2)]
				ui.Column(c.Key(fmt.Sprintf("d%d:%s", idx, tvDiscoverKey(it)))).AlignItems(ui.Stretch).Grow(1).Basis(0).MinWidth(0).Children(func() {
					a.tvPosterButton(c, t, tvPoster{
						title: it.Title, cover: it.CoverURL, badge: tvJoin(tvDiscoverSource(it.Source), onOff(it.IsTV, "剧集", "")),
						score: it.Score, meta: tvJoin(append([]string{it.Year, it.Area}, genres...)...),
					}, func() { a.tvOpenDiscoverItem(it) })
				})
			}
		})
	}).Grow(1).Padding(10, 0, 0, 0)
}

const tvSearchHistoryShown = 12

// tvSearchHistory is the latest searches as a tag cloud, but skip: a tag
// searches again, its × forgets it, 清空 forgets them all.
func (a *app) tvSearchHistory(c *ui.Context, t *tvApp, skip string) {
	var qs []string
	for _, q := range t.state.SearchHistory {
		if q != skip && len(qs) < tvSearchHistoryShown {
			qs = append(qs, q)
		}
	}
	if len(qs) == 0 {
		return
	}
	ui.Row(c.Key("tv-search-history")).Grow(1).Wrap().Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl("搜索历史")).FontSize(12).FontWeight(600).TextColor(pal.faint).SingleLine().Margin(0, 4, 0, 0)
		for _, q := range qs {
			tag := ui.Row(c.Key("tv-sh:"+q)).Height(26).Padding(0, 4, 0, 10).Gap(2).Radius(13).AlignItems(ui.Center).
				Background(pal.pillBg).Border(1, pal.pillBorder)
			hot := tag.Hovered()
			if hot {
				tag.Background(pal.pillHoverBg)
			}
			tag.Children(func() {
				b := ui.ButtonBase(c.Key("tv-sh-go:" + q)).Height(24).Center().FocusRing(false).Label(tl(q))
				b.Children(func() {
					ui.Text(c, tl(q)).FontSize(12.5).TextColor(pal.text).SingleLine().MaxWidth(180)
				})
				if b.Clicked() {
					a.tvSearch(q)
				}
				x := iconButton(c.Key("tv-sh-x:"+q), iconClose, 10, onOff(hot, pal.muted, pal.faint), "删除搜索记录 "+q)
				if x.Clicked() {
					a.tvForgetSearch(q)
				}
			})
		}
		clr := ui.ButtonBase(c.Key("tv-sh-clear")).Height(26).PaddingX(8).Radius(13).Center().FocusRing(false).Label(tl("清空搜索历史"))
		if clr.Hovered() {
			clr.Background(pal.hover)
		}
		clr.Children(func() {
			ui.Text(c, tl("清空")).FontSize(12).TextColor(pal.muted).SingleLine()
		})
		if clr.Clicked() {
			a.tvForgetSearch("")
		}
	})
}

// tvChannelRows renders MyTV's source management & ad-filter rows in 设置 → 各模式专属.
func (a *app) tvChannelRows(c *ui.Context, row func(string, string, func())) {
	t := a.tv
	if t == nil && a.mode == modeTVBox {
		t = a.ensureTV()
	}
	if t == nil {
		row("MyTV 片源", "管理订阅源", func() {
			if ui.Button(c.Key("tv-set-subs"), tl("管理片源")).Clicked() {
				a.settingsOpen = false
				a.ensureTV()
				a.tvOpenSubDialog()
			}
		})
		return
	}
	row("MyTV 片源", fmt.Sprintf("已添加 %d 个订阅", len(t.state.Subscriptions)), func() {
		if ui.Button(c.Key("tv-set-subs"), tl("管理片源")).Clicked() {
			a.settingsOpen = false
			a.tvOpenSubDialog()
		}
	})
	row("片源体检", tvProbeSummary(t), func() {
		ui.Row(c).Wrap().Gap(6).AlignItems(ui.Center).Justify(ui.End).Children(func() {
			if a.rrPill(c, "tv-set-probe", onOff(t.probing, "体检中…", "检测片源"), t.probing) && !t.probing {
				a.tvProbeSites()
			}
			if len(t.state.HiddenSiteKeys) > 0 && a.rrPill(c, "tv-set-probe-restore", "恢复隐藏片源", false) {
				a.tvRestoreHiddenSites()
			}
		})
	})
	row("启动时自动体检", "进入 MyTV 时后台检测片源，至少间隔 6 小时", func() {
		on := t.state.ProbeOnStartEnabled()
		if ui.Switch(c.Key("tv-set-probe-start"), &on).Label(tl("启动时自动体检开关")).Changed() {
			a.tvToggleProbeOnStart()
		}
	})
	row("体检后隐藏失效源", "至少一个源可用时生效，隐藏项不再参与自动搜索", func() {
		on := t.state.ProbeHideFailedEnabled()
		if ui.Switch(c.Key("tv-set-probe-hide"), &on).Label(tl("体检后隐藏失效源开关")).Changed() {
			a.tvToggleProbeHideFailed()
		}
	})
	row("自定义弹幕源", "弹弹play 兼容服务地址或 XML / JSON 直链，留空清除", func() {
		if !t.dmSourceEdited {
			t.dmSourceDraft = t.state.DanmakuSource
		}
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			field, in := tvFieldOpts(c, "tv-dm-source", &t.dmSourceDraft, &t.dmSourceBox, "弹幕源地址", false)
			field.Width(186)
			if in.Changed() {
				t.dmSourceEdited = true
			}
			if ui.Button(c.Key("tv-dm-save"), tl("保存弹幕源")).Clicked() || in.Submitted() {
				a.tvSaveDanmakuSource(t)
			}
		})
	})
	row("MyTV 去除插播广告", "跳过点播视频里插入的几秒广告，下一集起生效", func() {
		on := t.state.AdsFiltered()
		if ui.Switch(c.Key("tv-set-ads"), &on).Label(tl("去除插播广告开关")).Changed() {
			a.tvToggleFilterAds()
		}
	})
}

func tvProbeSummary(t *tvApp) string {
	total := len(t.sites())
	if total == 0 {
		return tl("当前订阅没有可检测的片源")
	}
	if t.probing {
		return fmt.Sprintf(tl("正在体检 %d/%d"), len(t.probes), total)
	}
	if t.state.ProbeAt.IsZero() && len(t.probes) == 0 {
		return tl("尚未体检，可检测可用性、延迟与疑似广告源")
	}
	okCount, adCount := 0, 0
	for _, s := range t.sites() {
		if p, exists := t.probes[s.Key]; exists {
			if p.OK {
				okCount++
			}
			if p.AdSuspected {
				adCount++
			}
		}
	}
	parts := []string{fmt.Sprintf(tl("上次体检 %s"), t.state.ProbeAt.Local().Format("2006-01-02 15:04"))}
	parts = append(parts, fmt.Sprintf(tl("%d/%d 可用"), okCount, total))
	if hidden := len(t.state.HiddenSiteKeys); hidden > 0 {
		parts = append(parts, fmt.Sprintf(tl("已隐藏 %d 个"), hidden))
	}
	if adCount > 0 {
		parts = append(parts, fmt.Sprintf(tl("疑似广告 %d 个"), adCount))
	}
	return strings.Join(parts, " · ")
}

var (
	tvOKColor   = ui.Hex("#34c759")
	tvWarnColor = ui.Hex("#ff9f0a")
	tvErrColor  = ui.Hex("#ff453a")
)

// --- 我的 ---

func (a *app) tvMineView(c *ui.Context, t *tvApp) {
	winW, _ := a.roomSize(c)
	inset := pageMargin(winW - a.pageLeft())
	cols := a.rrPosterCols(winW, inset)
	var hist []tvbox.HistoryEntry
	var favs []tvbox.FavoriteEntry
	if t.store != nil {
		hist, favs = t.store.History(), t.store.Favorites()
	}
	a.registerBackToTopScroll(&t.mineScroll)
	ui.Scroll(c.Key("tv-mine")).Grow(1).TrackScroll(&t.mineScroll).Padding(14, inset+barGutter, 32, inset).Gap(26).Children(func() {
		a.tvShelfHead(c, "继续观看", len(hist), func() {
			if t.store != nil {
				_ = t.store.ClearHistory()
			}
		})
		if len(hist) == 0 {
			ui.Text(c, tl("看过的影片会出现在这里")).FontSize(12.5).TextColor(pal.faint)
		} else {
			a.tvCardRows(c, "hist", len(hist), cols, func(i int) {
				h := hist[i]
				a.tvHistoryCard(c.Key("h:"+h.SiteKey+":"+h.VodID), t, h).Grow(1).Basis(0).MinWidth(0)
			})
		}
		a.tvShelfHead(c, "我的收藏", len(favs), nil)
		if len(favs) == 0 {
			ui.Text(c, tl("在播放页点「收藏」，影片会留在这里")).FontSize(12.5).TextColor(pal.faint)
		} else {
			a.tvCardRows(c, "fav", len(favs), cols, func(i int) {
				f := favs[i]
				v := tvbox.Vod{SiteKey: f.SiteKey, SiteName: f.SiteName, ID: f.VodID, Title: f.Title, CoverURL: f.CoverURL, Remarks: f.Remarks}
				a.tvVodCard(c.Key("f:"+f.SiteKey+":"+f.VodID), t, v, false).Grow(1).Basis(0).MinWidth(0)
			})
		}
		a.tvShelfHead(c, "设置", 0, nil)
		ui.Row(c.Key("tv-mine-settings")).Gap(8).Children(func() {
			if a.rrPill(c, "tv-mine-subs", "管理片源", false) {
				a.tvOpenSubDialog()
			}
			if a.rrPill(c, "tv-mine-prefs", "播放与高级设置", false) {
				a.openModeSettings(modeTVBox)
			}
		})
	})
}

func (a *app) tvShelfHead(c *ui.Context, title string, n int, onClear func()) {
	ui.Row(c.Key("tv-shelf:"+title)).Gap(8).AlignItems(ui.Center).Margin(0, 0, -12, 0).Children(func() {
		ui.Text(c, tl(title)).FontSize(16).FontWeight(700).TextColor(pal.strong)
		if n > 0 {
			ui.Text(c, tl(fmt.Sprint(n))).FontSize(12).TextColor(pal.faint)
		}
		ui.Spacer(c)
		if onClear != nil && n > 0 {
			b := ui.ButtonBase(c.Key("tv-clear:" + title)).Height(26).PaddingX(10).Radius(7).Center().FocusRing(false).Label(tl("清空" + title))
			b.Background(onOff(b.Hovered(), pal.hover, ui.Transparent)).Border(1, pal.hairline).Children(func() {
				ui.Text(c, tl("清空")).FontSize(12).TextColor(pal.muted)
			})
			if b.Clicked() {
				onClear()
			}
		}
	})
}

func (a *app) tvCardRows(c *ui.Context, key string, n, cols int, card func(int)) {
	ui.Column(c.Key("tv-rows:" + key)).Gap(22).Children(func() {
		for start := 0; start < n; start += cols {
			ui.Row(c).Gap(rrPosterGap).AlignItems(ui.Start).Children(func() {
				for j := range cols {
					if i := start + j; i < n {
						card(i)
					} else {
						ui.Box(c).Grow(1).Basis(0).MinWidth(0)
					}
				}
			})
		}
	})
}

func (a *app) tvHistoryCard(c *ui.Context, t *tvApp, h tvbox.HistoryEntry) ui.Element {
	wrap := ui.Column(c).AlignItems(ui.Stretch).Gap(6)
	wrap.Children(func() {
		btn := ui.ButtonBase(c.Key("open")).Column().AlignItems(ui.Stretch).Gap(8).FocusRing(false).Label(tl("继续观看 " + h.Title))
		a.coverMenu(btn, t.img, h.CoverURL, "MyTV", h.Title, "")
		hovered := btn.Hovered()
		btn.Children(func() {
			ui.Box(c).AspectRatio(2.0/3.0).Radius(10).Clip().Background(pal.well).
				Border(1, onOff(hovered, pal.cardHoverBd, pal.cardBorder)).Children(func() {
				if t.img != nil && h.CoverURL != "" {
					if bmp := t.img.getSized(h.CoverURL, coverEdge); bmp != nil {
						ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Transition(t.img.coverFadeFor(bmp))
					}
				}
				ui.Column(c).Absolute().Left(0).Right(0).Bottom(0).Padding(24, 8, 8, 8).Gap(6).
					Gradient(ui.RGBA(0, 0, 0, 0), ui.RGBA(0, 0, 0, 0.8), 180).Children(func() {
					ui.Text(c, tl(tvFirst(h.EpisodeName, fmt.Sprintf("第%d集", h.EpisodeIdx+1)))).FontSize(11).FontWeight(600).TextColor(white).SingleLine()
					if h.Duration > 0 {
						f := min(1, float32(h.Position)/float32(h.Duration))
						ui.Box(c).Height(3).Radius(2).Background(ui.RGBA(255, 255, 255, 0.3)).Children(func() {
							ui.Box(c).Absolute().Top(0).Left(0).Bottom(0).WidthPercent(f * 100).Radius(2).Background(pal.accent)
						})
					}
				})
				if hovered {
					ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Background(ui.RGBA(0, 0, 0, 0.18)).PassThrough().Children(func() {
						ui.Icon(c, iconPlay).Size(36, 36).TextColor(white)
					})
				}
			})
			ui.Text(c, tl(h.Title)).FontSize(13.5).FontWeight(600).TextColor(onOff(hovered, pal.accent, pal.text)).MaxLines(2)
			ui.Text(c, tl(tvJoin(h.SiteName, biliClock(h.Position)))).FontSize(11.5).TextColor(pal.faint).SingleLine()
		})
		if btn.Clicked() {
			a.tvOpenVodAt(h.SiteKey, tvbox.Vod{SiteKey: h.SiteKey, SiteName: h.SiteName, ID: h.VodID, Title: h.Title, CoverURL: h.CoverURL}, h.EpisodeIdx, h.RouteFlag, h.Position)
		}
		rm := ui.ButtonBase(c.Key("rm")).Row().Height(24).PaddingX(8).Gap(4).Radius(6).AlignItems(ui.Center).Justify(ui.Center).
			FocusRing(false).Label(tl("移除记录"))
		rm.Background(onOff(rm.Hovered(), pal.hover, ui.Transparent)).Border(1, pal.hairline).Children(func() {
			ui.Icon(c, iconClose).Size(10, 10).TextColor(pal.muted)
			ui.Text(c, tl("移除")).FontSize(11).TextColor(pal.muted).SingleLine()
		})
		if rm.Clicked() && t.store != nil {
			_ = t.store.RemoveHistory(h.SiteKey, h.VodID)
		}
	})
	return wrap
}

// --- 片源管理 dialog ---

// tvSubDialog draws MyTV's 片源管理 dialog.
func (a *app) tvSubDialog(c *ui.Context) {
	t := a.tv
	if a.mode != modeTVBox || t == nil {
		return
	}
	wasOpen := t.subDialogOpen
	if t.subDialogOpen {
		a.tvSubsPanel(c, t)
	}
	if wasOpen && !t.subDialogOpen && !t.subSubmitting && !t.configLoading {
		t.pendingSearch = ""
	}
}

func (a *app) tvSubsPanel(c *ui.Context, t *tvApp) {
	_, winH := a.roomSize(c)
	ui.DialogBase(c.Key("tv-subs"), &t.subDialogOpen, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.45))
		panel.Width(560).MaxHeight(winH-80).Padding(20, 22).Gap(14).Radius(18).AlignItems(ui.Stretch).
			Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 18, 44, -10, pal.cardShadow).Label(tl("片源管理"))
		dlgTheme := *c.Theme()
		dlgTheme.Background = pal.popover
		ui.Themed(c, &dlgTheme).FillWidth().Shrink(1).MinHeight(0).AlignItems(ui.Stretch).Gap(14).Background(ui.Transparent).Children(func() {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Shrink(0).Children(func() {
				ui.Image(c, tvboxLogo).Size(30, 30).Radius(8)
				ui.Text(c, tl("片源管理")).FontSize(16).FontWeight(700).TextColor(pal.strong).Grow(1)
				if iconButton(c.Key("tv-subs-close"), iconClose, 16, pal.muted, "关闭").Clicked() {
					t.subDialogOpen = false
				}
			})
			ui.Scroll(c.Key("tv-subs-body")).Shrink(1).MinHeight(0).TrackScroll(&t.subScroll).Gap(12).Children(func() {
				if len(t.state.Subscriptions) > 0 {
					tvSectionLabel(c, "我的订阅")
					ui.Column(c.Key("tv-subs-list")).Gap(6).Children(func() {
						for _, s := range t.state.Subscriptions {
							a.tvSubRow(c, t, s)
						}
					})
				}
				if t.loaded != nil {
					d := t.loaded.Diag
					summary := fmt.Sprintf("支持 %d 个站源", len(t.sites()))
					if d.SkippedType3 > 0 {
						summary += fmt.Sprintf(" · 已跳过 %d 个 T3 站点", d.SkippedType3)
					}
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, tl(summary)).FontSize(12.5).TextColor(pal.muted).Grow(1).Shrink(1).MinWidth(0)
						a.tvProbeButton(c, t, "tv-subs-probe")
					})
					if len(t.probes) > 0 || t.probing {
						ui.Row(c.Key("tv-subs-probes")).Wrap().Gap(6).Children(func() {
							for _, s := range t.sites() {
								ui.Row(c.Key("tv-probe:"+s.Key)).Height(24).Padding(0, 4, 0, 9).Gap(6).Radius(12).AlignItems(ui.Center).
									Background(pal.raised).Border(1, pal.cardBorder).Children(func() {
									ui.Text(c, tl(s.Name)).FontSize(11.5).TextColor(pal.text).SingleLine().MaxWidth(120)
									tvLatencyBadge(c, t, s.Key)
								})
							}
						})
					}
					if cfg := t.loaded; len(cfg.Depots) > 1 { // snapshot: tvSelectDepot drops t.loaded
						ui.Column(c).Gap(6).Children(func() {
							ui.Text(c, tl("多仓库")).FontSize(11.5).FontWeight(600).TextColor(pal.faint)
							ui.Row(c).Wrap().Gap(6).Children(func() {
								for i, d := range cfg.Depots {
									if a.rrPill(c, fmt.Sprintf("tv-depot:%d", i), tvFirst(d.Name, fmt.Sprintf("仓库 %d", i+1)), d.URL == cfg.ActiveDepot) {
										a.tvSelectDepot(d.URL)
									}
								}
							})
						})
					}
				} else if t.configLoading {
					ui.Text(c, tl("正在载入订阅…")).FontSize(12.5).TextColor(pal.faint)
				}
				tvSectionLabel(c, "添加片源")
				if !t.hasBuiltinCineFlow() {
					tvAddCard(c, "tv-subs-builtin", "内置片源（推荐）", "9 个影视站（电影天堂、非凡、360、暴风、爱奇艺、猫眼等），不用找订阅地址", func() {
						if tvPrimaryButton(c, "tv-subs-cineflow", onOff(t.subSubmitting, "接入中…", "一键接入"), 30) && !t.subSubmitting {
							a.tvUseBuiltinCineFlow()
						}
					}, nil)
				}
				tvAddCard(c, "tv-subs-addr", "订阅地址", "别人分享的 TVBox 订阅链接，也可以粘贴整段配置", nil, func() {
					a.tvSubForm(c, t, "tv-subs", "添加", &t.dialogBoxes)
					a.tvFormats(c, t, "tv-subs-formats")
				})
				ui.Row(c.Key("tv-subs-prefs")).Gap(8).AlignItems(ui.Center).Margin(4, 0, 0, 0).Children(func() {
					ui.Icon(c, iconSettings).Size(14, 14).TextColor(pal.faint)
					ui.Text(c, tl("片源体检与去广告都在「设置 → 各模式专属 → 影视剧集」")).FontSize(12).TextColor(pal.faint).Grow(1).Shrink(1).MinWidth(0)
					if a.rrPill(c, "tv-subs-open-prefs", "打开设置", false) {
						t.subDialogOpen = false
						a.openModeSettings(modeTVBox)
					}
				})
			})
		})
	})
}

// tvSectionLabel heads a part of 片源管理.
func tvSectionLabel(c *ui.Context, s string) {
	ui.Text(c, tl(s)).FontSize(12).FontWeight(600).TextColor(pal.faint).Margin(6, 2, 0, 2)
}

// tvAddCard is one way of adding a source in 片源管理: its name and what
// it takes, an action beside them and a body under them, either of which may
// be nil.
func tvAddCard(c *ui.Context, key, title, desc string, action, body func()) {
	ui.Column(c.Key(key)).Gap(10).Padding(14, 16).Radius(14).AlignItems(ui.Stretch).
		Background(pal.raised).Border(1, pal.cardBorder).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Gap(3).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, tl(title)).FontSize(13.5).FontWeight(700).TextColor(pal.strong)
				ui.Text(c, tl(desc)).FontSize(11.5).LineHeight(1.4).TextColor(pal.muted)
			})
			if action != nil {
				action()
			}
		})
		if body != nil {
			body()
		}
	})
}

func (a *app) tvSubRow(c *ui.Context, t *tvApp, s tvbox.Subscription) {
	active := s.ID == t.activeSubID
	editing := t.editUASubID == s.ID
	ui.Column(c.Key("tv-sub-wrap:" + s.ID)).Gap(6).AlignItems(ui.Stretch).Children(func() {
		row := ui.Row(c.Key("tv-sub:"+s.ID)).Padding(10, 8, 10, 12).Gap(10).Radius(10).AlignItems(ui.Center).
			Background(onOff(active, pal.accent.Alpha(0.08), pal.raised)).Border(1, onOff(active, pal.accent.Alpha(0.35), pal.cardBorder))
		row.Children(func() {
			ui.Box(c).Size(16, 16).Center().Shrink(0).Children(func() {
				if active {
					ui.Icon(c, iconCheck).Size(15, 15).TextColor(pal.accent)
				}
			})
			ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
					ui.Text(c, tl(tvFirst(s.Name, "未命名订阅"))).FontSize(13.5).FontWeight(600).TextColor(pal.text).SingleLine().Shrink(1).MinWidth(0)
					if s.UserAgent != "" {
						tvProtoBadge(c, "UA")
					}
				})
				ui.Text(c, tl(s.URL)).FontSize(11.5).TextColor(pal.faint).SingleLine()
			})
			if a.rrPill(c, "tv-sub-ua:"+s.ID, onOff(s.UserAgent != "", "编辑 UA", "设置 UA"), editing) {
				if editing {
					t.editUASubID, t.editUA = "", ""
				} else {
					t.editUASubID, t.editUA = s.ID, s.UserAgent
				}
			}
			if !active {
				if ui.Button(c.Key("tv-sub-use:"+s.ID), tl("使用")).Clicked() {
					a.tvActivateSub(s)
				}
			} else if refreshIconButton(c.Key("tv-sub-refresh:"+s.ID), 14, pal.muted, "刷新订阅").Clicked() {
				a.tvRefreshConfig()
			}
			if iconButton(c.Key("tv-sub-del:"+s.ID), iconClose, 13, pal.muted, "删除订阅").Clicked() {
				if editing {
					t.editUASubID, t.editUA = "", ""
				}
				a.tvRemoveSubscription(s.ID)
			}
		})
		if editing {
			ui.Row(c.Key("tv-sub-ua-editor:"+s.ID)).Gap(6).Padding(8, 10).Radius(10).AlignItems(ui.Center).
				Background(pal.raised).Border(1, pal.cardBorder).Children(func() {
				tvField(c, "tv-sub-ua-input-"+s.ID, &t.editUA, &t.editUABox, "自定义 User-Agent（留空使用默认）").Grow(1)
				if tvPrimaryButton(c, "tv-sub-ua-save:"+s.ID, "保存", 32) {
					a.tvUpdateSubscriptionUA(s.ID, t.editUA)
				}
				if s.UserAgent != "" && a.rrPill(c, "tv-sub-ua-clear:"+s.ID, "清除", false) {
					a.tvUpdateSubscriptionUA(s.ID, "")
				}
				if a.rrPill(c, "tv-sub-ua-cancel:"+s.ID, "取消", false) {
					t.editUASubID, t.editUA = "", ""
				}
			})
		}
	})
}
