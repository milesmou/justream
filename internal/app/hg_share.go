package app

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
)

// Capture the recommendation at click time, even if playback advances while the dialog is open.
type hgShare struct {
	title, status, text string
}

func (a *app) hgOpenShare(s hg.Series, episode int) {
	h := a.hg
	p := &hgShare{title: hgFirstNonEmpty(s.Title, "红果短剧"), status: tl(s.DisplayStatus())}
	if episode > 0 {
		if p.status != "" {
			p.status += " · "
		}
		p.status += tl(fmt.Sprintf("第 %d 集", episode))
	}
	p.text = strings.TrimSpace("《"+p.title+"》 "+p.status) + "\nhttps://hongguoduanju.com/detail?series_id=" + url.QueryEscape(s.ID)
	h.share = p
}

func (a *app) hgShareButton(c *ui.Context, key string, s hg.Series, episode int) {
	compact := episode > 0
	btn := ui.ButtonBase(c.Key(key)).Height(onOff[float32](compact, 26, 38)).PaddingX(onOff[float32](compact, 9, 14)).Gap(4).Radius(12).
		AlignItems(ui.Center).FocusRing(false).Label(tl("分享"))
	btn.Background(onOff(btn.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder).Children(func() {
		ui.Icon(c, iconShare).Size(13, 13).TextColor(pal.text)
		ui.Text(c, tl("分享")).FontSize(onOff[float32](compact, 12, 13.5)).FontWeight(600).TextColor(pal.text).SingleLine()
	})
	if btn.Clicked() {
		a.hgOpenShare(s, episode)
	}
}

func (a *app) hgShareDialog(c *ui.Context, h *hgApp) {
	p := h.share
	if p == nil {
		return
	}
	w, _ := a.roomSize(c)
	open := true
	ui.DialogBase(c.Key("hg-share-panel"), &open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.45))
		panel.Width(min(400, w-32)).Padding(20).Gap(14).Radius(16).AlignItems(ui.Stretch).
			Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 18, 44, -10, pal.cardShadow).Label(tl("分享"))
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
				ui.Text(c, rawStr(p.title)).FontSize(17).FontWeight(700).TextColor(pal.strong).MaxLines(2)
				if p.status != "" {
					ui.Text(c, rawStr(p.status)).FontSize(13).TextColor(pal.muted)
				}
			})
			if iconButton(c.Key("hg-share-close"), iconClose, 16, pal.muted, "关闭").Clicked() {
				open = false
			}
		})
		copyBtn := ui.ButtonBase(c.Key("hg-share-copy")).Height(38).Radius(10).Center().Label(tl("复制分享文案"))
		copyBtn.Background(onOff(copyBtn.Hovered(), pal.accent.Alpha(0.9), pal.accent)).Children(func() {
			ui.Text(c, tl("复制分享文案")).FontSize(14).FontWeight(600).TextColor(white)
		})
		if copyBtn.Clicked() {
			if err := copyText(p.text); err != nil {
				a.toast = "复制失败：" + err.Error()
			} else {
				a.toast = "已复制分享内容"
			}
		}

	})
	if !open {
		h.share = nil
	}
}
