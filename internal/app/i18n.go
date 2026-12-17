package app

import (
	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	"github.com/egoist/mygo/ui"
)

const langChinese = "zh-Hans"

func init() { syncMygoLocale() }

// syncMygoLocale keeps MyGo's built-in controls, context menus, menu roles,
// and native dialog buttons in Simplified Chinese regardless of the OS locale.
func syncMygoLocale() {
	if langs := mygo.App.Languages(); len(langs) == 1 && langs[0] == langChinese {
		return
	}
	mygo.App.SetLanguages(langChinese)
}

// The desktop UI is Simplified Chinese only. tl remains as the display text
// boundary so existing call sites stay stable.
func tl(s string) string { return s }

func trSelect(c *ui.Context, selected *string, options []string) ui.Element {
	return styledSelect(c, selected, options)
}

// styledSelect matches ui.Select's look and returned trigger Element while
// guaranteeing an opaque popup panel background (#537). The root window theme
// leaves Background transparent so the native video layer shows through, which
// otherwise makes ui.Select popups outside themed dialogs translucent.
func styledSelect(c *ui.Context, selected *string, options []string) ui.Element {
	t := c.Theme()
	sel := ui.SelectBase(c, selected)
	b := sel.Trigger
	face := t.Surface
	if b.Pressed() {
		face = t.SurfacePressed
	} else if b.Hovered() {
		face = t.SurfaceHover
	}
	b.Padding(t.Space(1.5), t.Space(3.5)).Gap(t.Space(1.5)).Radius(t.Radius).
		Background(face).TextColor(t.Text).Justify(ui.SpaceBetween).MinWidth(t.Space(35))
	if t.Border.A > 0 {
		b.Border(1, t.Border)
	}
	b.Children(func() {
		ui.Text(c, *selected).SingleLine()
		ui.Box(c).Size(t.Space(2.5), t.Space(2.5)).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
			var path ui.Path
			path.MoveTo(r.X+r.W*0.1, r.Y+r.H*0.3).LineTo(r.X+r.W*0.5, r.Y+r.H*0.7).LineTo(r.X+r.W*0.9, r.Y+r.H*0.3)
			p.StrokePath(&path, 1.5, t.TextMuted)
		})
	})
	popupBg := t.Background
	if popupBg.A < 255 {
		popupBg = pal.popover
		if popupBg.A < 255 {
			popupBg = onOff(t.Dark, baseDark.Background, baseLight.Background)
		}
	}
	sel.Popup(func(panel ui.Element) {
		panel.Margin(t.Space(1), 0, 0, 0).Padding(t.Space(1)).Radius(t.Radius+2).
			Background(popupBg).Border(1, t.Border).
			Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.18))
		ui.Scroll(c).Shrink(1).Children(func() {
			for _, opt := range options {
				item := sel.Item(opt).Padding(t.Space(1.5), t.Space(2.5)).Radius(t.Radius)
				switch {
				case item.Highlighted():
					item.Background(t.Accent).TextColor(t.AccentText)
				case opt == *selected:
					item.Background(t.Surface)
				}
				item.Children(func() { ui.Text(c, opt).SingleLine() })
			}
		})
	})
	return b
}
