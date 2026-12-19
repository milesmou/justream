package app

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
)

type dockSpec struct {
	id     string
	label  string
	note   string
	icon   *ui.SVG
	isPage bool
	root   biliRootKind
}

type dockCatalog struct {
	order []string
	byID  map[string]dockSpec
}

func newDockCatalog(specs []dockSpec) *dockCatalog {
	c := &dockCatalog{byID: make(map[string]dockSpec, len(specs))}
	for _, sp := range specs {
		c.order = append(c.order, sp.id)
		c.byID[sp.id] = sp
	}
	return c
}

type dockLayout struct {
	catalog *dockCatalog
	order   []string
	hidden  map[string]bool
}

func (l dockLayout) defaults() *dockCatalog {
	if l.catalog == nil {
		return biliDockCatalog
	}
	return l.catalog
}

func (l dockLayout) ordered() []string {
	if len(l.order) == 0 {
		return slices.Clone(l.defaults().order)
	}
	return slices.Clone(l.order)
}

func (l dockLayout) effectivePages(availPages []string) []string {
	ord := l.ordered()
	var allow map[string]bool
	if availPages != nil {
		allow = make(map[string]bool, len(availPages))
		for _, id := range availPages {
			allow[id] = true
		}
	}
	out := make([]string, 0, len(ord))
	for _, id := range ord {
		sp, ok := l.defaults().byID[id]
		if !ok || !sp.isPage {
			continue
		}
		if allow != nil && !allow[id] {
			continue
		}
		out = append(out, id)
	}
	return out
}

func (l dockLayout) isHidden(id string, availPages []string) bool {
	if len(l.hidden) == 0 || !l.hidden[id] {
		return false
	}
	sp, ok := l.defaults().byID[id]
	if !ok || !sp.isPage {
		return true
	}
	pages := l.effectivePages(availPages)
	if len(pages) == 0 || !slices.Contains(pages, id) {
		return true
	}
	for _, p := range pages {
		if !l.hidden[p] {
			return true
		}
	}
	// When every available root page was marked hidden, keep the first ordered one visible.
	return id != pages[0]
}

func (l dockLayout) visiblePageCount(availPages []string) int {
	n := 0
	for _, id := range l.effectivePages(availPages) {
		if !l.isHidden(id, availPages) {
			n++
		}
	}
	return n
}

func (l *dockLayout) move(id string, delta int) {
	ord := l.ordered()
	i := slices.Index(ord, id)
	if j := i + delta; i >= 0 && j >= 0 && j < len(ord) {
		ord[i], ord[j] = ord[j], ord[i]
	}
	if slices.Equal(ord, l.defaults().order) {
		l.order = nil
		return
	}
	l.order = ord
}

func (l *dockLayout) hide(id string, hidden bool, availPages []string) {
	sp, ok := l.defaults().byID[id]
	if !ok {
		return
	}
	if !hidden {
		if l.hidden != nil {
			delete(l.hidden, id)
			if len(l.hidden) == 0 {
				l.hidden = nil
			}
		}
		return
	}
	if l.hidden == nil {
		l.hidden = map[string]bool{}
	}
	if sp.isPage {
		pages := l.effectivePages(availPages)
		allRawHidden := len(pages) > 0
		for _, p := range pages {
			if !l.hidden[p] {
				allRawHidden = false
				break
			}
		}
		if allRawHidden {
			delete(l.hidden, pages[0])
		}
		if !l.isHidden(id, availPages) && l.visiblePageCount(availPages) <= 1 {
			return
		}
	}
	l.hidden[id] = true
}

func (l *dockLayout) reset() {
	l.order = nil
	l.hidden = nil
}

func (l dockLayout) names() (order, hidden []string) {
	ord := l.ordered()
	if !slices.Equal(ord, l.defaults().order) {
		order = ord
	}
	for _, id := range ord {
		if l.hidden[id] {
			hidden = append(hidden, id)
		}
	}
	return order, hidden
}

func (l dockLayout) equal(other dockLayout) bool {
	o1, h1 := l.names()
	o2, h2 := other.names()
	return slices.Equal(o1, o2) && slices.Equal(h1, h2)
}

func (c *dockCatalog) parse(order, hidden []string) dockLayout {
	l := dockLayout{catalog: c}
	seen := make(map[string]bool, len(c.order))
	for _, raw := range order {
		id := strings.TrimSpace(raw)
		if _, ok := c.byID[id]; ok && !seen[id] {
			seen[id] = true
			l.order = append(l.order, id)
		}
	}
	for _, id := range c.order {
		if !seen[id] {
			l.order = append(l.order, id)
		}
	}
	if slices.Equal(l.order, c.order) {
		l.order = nil
	}
	for _, raw := range hidden {
		id := strings.TrimSpace(raw)
		if _, ok := c.byID[id]; ok {
			if l.hidden == nil {
				l.hidden = map[string]bool{}
			}
			l.hidden[id] = true
		}
	}
	if len(l.hidden) > 0 {
		pages := l.effectivePages(nil)
		allHidden := len(pages) > 0
		for _, p := range pages {
			if !l.hidden[p] {
				allHidden = false
				break
			}
		}
		if allHidden {
			delete(l.hidden, pages[0])
		}
		if len(l.hidden) == 0 {
			l.hidden = nil
		}
	}
	return l
}

func dockMoveButton(c *ui.Context, key string, icon *ui.SVG, label string, disabled bool) bool {
	b := ui.ButtonBase(c.Key(key)).Size(26, 26).Radius(6).Center().FocusRing(false).
		Disabled(disabled).Label(tl(label)).Border(1, pal.hairline)
	if disabled {
		b.Opacity(0.32)
	} else if b.Hovered() || b.FocusVisible() {
		b.Background(pal.press)
	} else {
		b.Background(pal.pillBg)
	}
	b.Children(func() {
		ui.Icon(c, icon).Size(13, 13).TextColor(onOff(b.Hovered() && !disabled, pal.strong, pal.muted))
	})
	return !disabled && b.Clicked()
}

func (l *dockLayout) settings(c *ui.Context, s *settingsUI, key, title, note string, availPages []string, leaveHidden func(string)) {
	s.group(title, func() {
		ord := l.ordered()
		lastPageShown := l.visiblePageCount(availPages) <= 1
		for i, id := range ord {
			sp := l.defaults().byID[id]
			s.row(sp.label, sp.note, func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					if dockMoveButton(c, key+"-up:"+id, iconChevronUp, sp.label+" 上移", i == 0) {
						l.move(id, -1)
					}
					if dockMoveButton(c, key+"-down:"+id, iconChevronDown, sp.label+" 下移", i == len(ord)-1) {
						l.move(id, 1)
					}
					shown := !l.isHidden(id, availPages)
					disabled := shown && sp.isPage && lastPageShown && (availPages == nil || slices.Contains(availPages, id))
					sw := ui.Switch(c.Key(key+"-shown:"+id), &shown).Label(tl("显示 " + sp.label)).Disabled(disabled)
					if sw.Changed() {
						l.hide(id, !shown, availPages)
						if !shown {
							leaveHidden(id)
						}
					}
				})
			})
		}
		if order, hidden := l.names(); order != nil || hidden != nil {
			s.row("重置侧栏", note, func() {
				if ui.Button(c.Key(key+"-reset"), tl("恢复默认")).Clicked() {
					l.reset()
				}
			})
		}
	})
}
