package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// searchEntered reports Enter in in, a search box holding q, and takes the
// focus from the box as it searches: its dropdown shows while it is focused
// and would cover the results (#1485).
func searchEntered(c *ui.Context, in ui.Element, q string) bool {
	if !in.Submitted() || in.Composing() {
		return false
	}
	if strings.TrimSpace(q) != "" {
		// The focus goes with a box gone in the next build.
		ui.Box(c.Key("search-entered")).Absolute().Size(0, 0).Focus(ui.FocusOptions{PreventScroll: true})
		c.Invalidate()
	}
	return true
}
