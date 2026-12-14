package app

import (
	"fmt"

	"douyin/internal/tvbox"
	"github.com/egoist/mygo/ui"
)

// The first row selects an issue. Only the current issue exposes its parts.
func (a *app) tvIssuePicker(c *ui.Context, tp *tvPlayer, starts []int) {
	eps := tp.episodes()
	if tp.epIdx < 0 || tp.epIdx >= len(eps) {
		return
	}
	current := eps[tp.epIdx]
	pick := func(i int) {
		if i != tp.epIdx {
			a.tvPlayEpisode(tp.routeIdx, i, 0)
		}
	}
	ui.Column(c.Key("tv-issues")).Padding(14).Gap(10).Children(func() {
		const cols = 5
		for start := 0; start < len(starts); start += cols {
			ui.Row(c.Key(fmt.Sprintf("tv-issues:%d", start))).Gap(6).Children(func() {
				for col := range cols {
					if start+col >= len(starts) {
						ui.Box(c).Grow(1).Basis(0)
						continue
					}
					i := starts[start+col]
					n := eps[i].Issue
					active := n == current.Issue
					btn := ui.ButtonBase(c.Key(fmt.Sprintf("tv-issue:%d", n))).Height(32).Grow(1).Basis(0).MinWidth(0).Radius(8).Center().FocusRing(false).Label(tl(fmt.Sprintf("第%d期", n)))
					if active {
						btn.Background(pal.accent.Alpha(.14)).Border(1, pal.accent.Alpha(.45))
					} else {
						btn.Background(onOff(btn.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.cardBorder)
					}
					btn.Children(func() {
						ui.Text(c, tl(fmt.Sprintf("第%d期", n))).SingleLine().FontSize(12.5).FontWeight(onOff(active, 700, 500)).TextColor(onOff(active, pal.accent, pal.text))
					})
					if btn.Clicked() {
						tp.showCuts = false
						pick(i)
					}
				}
			})
		}
		ui.Box(c).FillWidth().Height(1).Background(pal.hairline)
		var cuts, other []int
		for i := tvbox.MainCount(eps); i < len(eps); i++ {
			if eps[i].Issue == 0 {
				other = append(other, i)
			} else if eps[i].Issue == current.Issue {
				cuts = append(cuts, i)
			}
		}
		ui.Row(c.Key("tv-issue-parts")).Wrap().Gap(6).Children(func() {
			for i, ep := range eps[:tvbox.MainCount(eps)] {
				if ep.Issue != current.Issue {
					continue
				}
				if a.rrPill(c, fmt.Sprintf("tv-part:%d", i), ep.Edition, i == tp.epIdx) {
					tp.showCuts = false
					pick(i)
				}
			}
			if len(cuts)+len(other) > 0 && a.rrPill(c, "tv-cut-list", "纯享", tp.showCuts || current.Cut) {
				tp.showCuts = !tp.showCuts
			}
		})
		if !tp.showCuts {
			return
		}
		for group, indices := range [][]int{cuts, other} {
			if len(indices) == 0 {
				continue
			}
			if group == 1 {
				ui.Text(c, tl("其他纯享")).FontSize(11.5).TextColor(pal.faint)
			}
			ui.Row(c.Key(fmt.Sprintf("tv-cuts:%d", group))).Wrap().Gap(6).Children(func() {
				for _, i := range indices {
					if a.rrPill(c, fmt.Sprintf("tv-cut:%d", i), eps[i].Edition, i == tp.epIdx) {
						pick(i)
					}
				}
			})
		}
	})
}
