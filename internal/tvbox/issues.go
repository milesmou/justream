package tvbox

import (
	"fmt"
	"sort"
	"strings"
)

// OrganizeIssues keeps the main program in playback order, followed by
// opt-in cuts. All routes use the same indices, including routes with gaps.
func OrganizeIssues(d *VodDetail) {
	if d == nil || len(d.Routes) == 0 || !d.Routes[0].Filtered {
		return
	}
	routes := d.Routes
	if !routes[0].Unified && len(routes) > 1 {
		alignEpisodes(routes)
	}
	eps := routes[0].Episodes
	days := map[string]int{}
	keys := make([]episodeKey, len(eps))
	for i, ep := range eps {
		k := identifyEpisode(ep)
		keys[i] = k
		if k.date != "" && k.number > 0 {
			if old := days[k.date]; old != 0 && old != k.number {
				days[k.date] = -1
			} else {
				days[k.date] = k.number
			}
		}
	}
	type item struct {
		idx, issue, priority int
		part, label          string
		cut                  bool
		alternates           []int
	}
	var mains, cuts []item
	type edition struct {
		issue int
		part  string
	}
	seen := map[edition]int{}
	for i, k := range keys {
		n := k.number
		if n == 0 {
			n = max(0, days[k.date])
		}
		if strings.Contains(eps[i].Name, "纯享") {
			label := k.segment
			if k.kind != "纯享" {
				label = strings.ReplaceAll(label, "纯享", "")
			}
			if label == "" {
				label = "纯享"
			}
			if k.part != "" {
				label = k.part + " · " + label
			}
			cuts = append(cuts, item{idx: i, issue: n, label: label, cut: true})
			continue
		}
		if n == 0 {
			continue
		}
		x := item{idx: i, issue: n, part: k.part, label: "正片"}
		if k.part != "" {
			x.label += "·" + k.part
		}
		if k.number > 0 {
			x.priority += 2
		}
		if k.date != "" {
			x.priority++
		}
		id := edition{n, k.part}
		if j, ok := seen[id]; ok {
			old := &mains[j]
			if x.priority > old.priority {
				x, *old = *old, x
				old.alternates = x.alternates
			}
			// A conflicting date is not evidence for a fallback on this half.
			a, b := keys[old.idx].date, keys[x.idx].date
			if a == b || a == "" || b == "" {
				old.alternates = append(old.alternates, x.idx)
			}
			continue
		}
		seen[id] = len(mains)
		mains = append(mains, x)
	}
	if len(mains) == 0 {
		return
	}
	sort.SliceStable(mains, func(i, j int) bool {
		if mains[i].issue != mains[j].issue {
			return mains[i].issue < mains[j].issue
		}
		return strings.Index("上中下", mains[i].part) < strings.Index("上中下", mains[j].part)
	})
	// A cut with no matching issue stays accessible without inventing an issue.
	valid := map[int]bool{}
	for _, m := range mains {
		valid[m.issue] = true
	}
	labels := map[string]int{}
	for i, c := range cuts {
		if !valid[c.issue] {
			cuts[i].issue = 0
		}
		key := fmt.Sprintf("%d/%s", cuts[i].issue, c.label)
		labels[key]++
		if labels[key] > 1 {
			cuts[i].label = fmt.Sprintf("%s %d", c.label, labels[key])
		}
	}
	order := append(mains, cuts...)
	for i, r := range routes {
		out := make([]Episode, len(order))
		for j, x := range order {
			ep := r.Episodes[x.idx]
			for _, alt := range x.alternates {
				if ep.URL == "" {
					ep = r.Episodes[alt]
				}
			}
			ep.Index, ep.Issue, ep.Edition, ep.Cut = j, x.issue, x.label, x.cut
			ep.Name = eps[x.idx].Name
			out[j] = ep
		}
		routes[i].Episodes = out
	}
}

// MainCount is the end of the automatic playback queue.
func MainCount(eps []Episode) int {
	if len(eps) == 0 || eps[0].Issue == 0 {
		return len(eps)
	}
	return sort.Search(len(eps), func(i int) bool { return eps[i].Cut })
}

func IssueStarts(eps []Episode) []int {
	if len(eps) == 0 || eps[0].Issue == 0 {
		return nil
	}
	var starts []int
	for i, ep := range eps[:MainCount(eps)] {
		if i == 0 || ep.Issue != eps[i-1].Issue {
			starts = append(starts, i)
		}
	}
	return starts
}
