package app

import (
	"context"
	"strings"
	"time"

	"douyin/internal/tvbox"
	"github.com/egoist/mygo/ui"
)

type tvDanmakuService interface {
	SearchDanmaku(context.Context, string, string) ([]tvbox.DanmakuEpisode, error)
	LoadDanmaku(context.Context, string, string) ([]tvbox.Danmaku, error)
}

type tvDanmaku struct {
	open     bool
	query    string
	input    ui.Handle
	matches  []tvbox.DanmakuEpisode
	list     ui.ListState
	msg      string
	cancel   context.CancelFunc
	selected tvbox.DanmakuEpisode
	bullets  []dmBullet
	field    dmField
}

func (d *tvDanmaku) stop() {
	if d.cancel != nil {
		d.cancel()
		d.cancel = nil
		d.msg = ""
	}
}

func (t *tvApp) resetDanmakuSource() {
	t.dmSourceEdited = false
	if tp := t.player; tp != nil {
		tp.dm.stop()
		tp.dm = tvDanmaku{}
	}
}

func (a *app) tvSaveDanmakuSource(t *tvApp) {
	if t.store == nil {
		return
	}
	st, err := t.store.SetDanmakuSource(t.dmSourceDraft)
	if err != nil {
		a.toast = err.Error()
		return
	}
	if st.DanmakuSource != t.state.DanmakuSource {
		t.resetDanmakuSource()
	}
	t.state = st
	t.dmSourceEdited = false
	a.toast = "弹幕源已保存"
}

// A nil episode searches. A selection with no ID loads the URL itself.
func (a *app) tvRequestDanmaku(tp *tvPlayer, source string, episode *tvbox.DanmakuEpisode) {
	svc, ok := a.tv.svc.(tvDanmakuService)
	d := &tp.dm
	d.stop()
	if !ok {
		d.msg = "弹幕源不可用"
		return
	}
	query := strings.TrimSpace(d.query)
	ctx, cancel := context.WithCancel(context.Background())
	d.cancel = cancel
	d.msg = "正在加载弹幕…"
	if episode == nil {
		d.matches = nil
		d.msg = "正在搜索弹幕…"
	}
	go func() {
		var matches []tvbox.DanmakuEpisode
		var bullets []dmBullet
		var err error
		if episode == nil {
			matches, err = svc.SearchDanmaku(ctx, source, query)
		} else {
			var items []tvbox.Danmaku
			items, err = svc.LoadDanmaku(ctx, source, episode.ID)
			bullets = make([]dmBullet, len(items))
			for i, v := range items {
				bullets[i] = dmBullet{At: v.At, Text: v.Text, Mode: v.Mode, Color: v.Color}
			}
		}
		a.post(func() {
			defer cancel()
			if ctx.Err() != nil || a.tv == nil || a.tv.player != tp {
				return
			}
			d.cancel = nil
			d.msg = ""
			if err != nil {
				d.msg = err.Error()
				return
			}
			if episode == nil {
				d.matches = matches
				d.list = ui.ListState{}
				if len(matches) == 0 {
					d.msg = "没有匹配的剧集"
				}
				return
			}
			d.bullets, d.field, d.selected = bullets, dmField{}, *episode
			a.setDanmakuHidden(modeTVBox, false)
			d.open = false
		})
	}()
}

func (a *app) tvDanmakuMenu(c *ui.Context, tp *tvPlayer, inline bool) {
	d := &tp.dm
	btn := chip(c.Key("tv-danmaku"), "弹幕", len(d.bullets) > 0 && !a.dmHidden(modeTVBox)).Label(tl("选择弹幕"))
	if !inline {
		// Mirror the skip control above the timeline when the bar is full.
		btn.Absolute().Left(12).Bottom(66).Background(ui.RGBA(0, 0, 0, onOff(btn.Hovered(), float32(0.8), 0.55)))
	}
	if btn.Clicked() {
		open := !d.open
		a.tvCloseMenus(tp)
		d.open = open
		if open && d.query == "" {
			d.query = tp.title()
		}
	}
	barMenu(c, "tv-danmaku-picker", btn, &d.open, 360, func() {
		source := a.tv.state.DanmakuSource
		ui.Row(c).Gap(6).Padding(4).AlignItems(ui.Center).Children(func() {
			if chip(c.Key("toggle"), onOff(a.dmHidden(modeTVBox), "开启弹幕", "关闭弹幕"), true).Clicked() {
				a.toggleDanmaku(modeTVBox)
				d.field = dmField{}
			}
			ui.Box(c).Grow(1)
			if chip(c.Key("clear"), "清除弹幕", true).Clicked() {
				d.stop()
				d.bullets = nil
				d.selected = tvbox.DanmakuEpisode{}
				d.field = dmField{}
				d.msg = ""
			}
		})
		if len(d.bullets) > 0 {
			ui.Text(c, rawStr(tvJoin(d.selected.Work, d.selected.Title))).FontSize(12).TextColor(vid.accent).PaddingX(10).SingleLine()
		}
		if source != "" {
			ui.Row(c).Gap(5).Padding(5).AlignItems(ui.Center).Children(func() {
				in := ui.TextInputBase(c.Key("tv-dm-title"), &d.query).Bind(&d.input).Grow(1).MinWidth(0).
					Height(32).PaddingX(8).Radius(6).Background(vid.press).TextColor(white).FontSize(13).
					Label(tl("弹幕片名")).Placeholder(tl("请输入片名"))
				if in.Changed() {
					d.stop()
					d.matches = nil
					d.msg = ""
				}
				if chip(c.Key("search"), "搜索弹幕", true).Clicked() || in.Submitted() {
					a.tvRequestDanmaku(tp, source, nil)
				}
			})
			if choice(c, "加载弹幕直链", false).Clicked() {
				a.tvRequestDanmaku(tp, source, &tvbox.DanmakuEpisode{Title: tl("弹幕直链")})
			}
		} else {
			ui.Text(c, tl("请在设置 → MyTV 中填写自定义弹幕源")).Padding(10).FontSize(12).TextColor(vid.muted)
		}
		if tp.res != nil && tvbox.ValidDanmakuSource(tp.res.DanmakuURL) && choice(c, "加载片源弹幕", false).Clicked() {
			a.tvRequestDanmaku(tp, tp.res.DanmakuURL, &tvbox.DanmakuEpisode{Title: tl("片源弹幕")})
		}
		if d.msg != "" {
			ui.Text(c, tl(d.msg)).Padding(8).FontSize(12).TextColor(vid.muted).MaxLines(2)
		}
		if len(d.matches) > 0 {
			_, h := c.Size()
			ui.List(c.Key("tv-dm-matches"), &d.list, len(d.matches), func(i int) {
				ep := d.matches[i]
				if choice(c.Key(i), tvJoin(ep.Work, ep.Title), d.selected.ID == ep.ID).Clicked() {
					a.tvRequestDanmaku(tp, source, &ep)
				}
			}).Height(min(290, max(80, h-275), float32(len(d.matches))*30))
		}
	})
}

func (a *app) tvDanmakuLayer(c *ui.Context, tp *tvPlayer, bounds ui.Rect, overBar bool) {
	if tp.live || tp.pl.vp == nil || len(tp.dm.bullets) == 0 || a.clear || a.dmHidden(modeTVBox) {
		return
	}
	top, h := a.danmakuBand(tp.pl.vp, bounds)
	ui.Box(c.Key("tv-dm-band")).Absolute().Top(top).Left(0).Right(0).Height(h).PassThrough().Children(func() {
		a.danmakuLayer(c, "tv-dm-layer", !tp.paused, func(w, h float32, late time.Duration, pt dmPointer) ([]dmFlying, time.Duration) {
			if overBar || tp.hud.overlayHovered || tp.menuOpen() {
				pt = dmPointer{}
			}
			rate := a.rateOf(modeTVBox)
			at := tp.currentPos()
			if !tp.seeking {
				at -= time.Duration(float64(late) * rate)
			}
			flying, next := flyDanmakuBullets(a, &tp.dm.field, tp.dm.bullets, at, w, h, pt)
			if tp.seeking {
				return flying, seekPollEvery
			}
			if next > 0 {
				next = time.Duration(float64(next) / rate)
			}
			return flying, next
		})
	})
}
