package app

import (
	"douyin/internal/bili"
	"github.com/egoist/mygo/ui"
)

func watchFootMaxHeight(winH float32, descOpen bool) float32 {
	if winH <= 0 {
		if descOpen {
			return 320
		}
		return 220
	}
	avail := max(float32(360), winH-76)
	if descOpen {
		return min(float32(400), max(float32(220), avail*0.45))
	}
	return min(float32(260), max(float32(170), avail*0.34))
}

func watchDesc(c *ui.Context, key string, open *bool, scroll *ui.ScrollState, text func(lines int) ui.Element, more func()) {
	ui.Column(c.Key(key)).FillWidth().AlignItems(ui.Stretch).Gap(2).Label(tl("简介")).Children(func() {
		cut := false
		if text != nil {
			cut = text(onOff(*open, 0, 2)).Truncated()
		}
		if *open && more != nil {
			more()
		}
		if (*open || cut || more != nil) && biliTextButton(c, key+":toggle", onOff(*open, "收起", "展开")) {
			*open = !*open
			scroll.Y = 0
		}
	})
}

func (a *app) descRuns(c *ui.Context, desc string, lines int) ui.Element {
	if biliLinkPattern.MatchString(desc) {
		return a.biliCommentRuns(c, nil, bili.Comment{Content: desc}, 13, lines)
	}
	return ui.Text(c, tl(desc)).FontSize(13).TextColor(pal.muted).MaxLines(lines).Selectable()
}
