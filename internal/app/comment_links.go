package app

import "github.com/egoist/mygo/ui"

var (
	commentLinkColor      = ui.Hex("#f9cc66")
	commentLinkLightColor = ui.Hex("#a65a00")
)

func commentLinkInk() ui.Color {
	if pal.dark {
		return commentLinkColor
	}
	return commentLinkLightColor
}

func hoverLinkInk(ink ui.Color, hovered bool) ui.Color {
	if hovered {
		return ink.Mix(pal.strong, 0.5)
	}
	return ink
}
