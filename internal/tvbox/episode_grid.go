package tvbox

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
)

var (
	airDateRE = regexp.MustCompile(`^(?:第)?((?:19|20)\d{2})[-./年]?(0[1-9]|1[012])[-./月]?(0[1-9]|[12]\d|3[01])(?:日|期)?`)
	issueRE   = regexp.MustCompile(`第([0-9零〇一二三四五六七八九十百两]+)期`)
)

type episodeKey struct {
	date, kind, part, segment string
	season, number            int
}

func compactName(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsPunct(r) || r == '·' {
			return -1
		}
		return unicode.ToLower(r)
	}, s)
}

// A date can have a main feature, multiple cuts and extras. Never use
// the date alone as an episode number, or a provider's ordinal as an issue.
func identifyEpisode(ep Episode) episodeKey {
	s := strings.TrimSpace(ep.Name)
	var k episodeKey
	if m := airDateRE.FindStringSubmatch(s); m != nil {
		k.date = m[1] + m[2] + m[3]
		s = s[len(m[0]):]
	}
	s = compactName(s)
	if m := issueRE.FindStringSubmatch(s); m != nil {
		k.number = episodeInt(m[1])
		s = strings.Replace(s, m[0], "", 1)
	} else if k.date == "" {
		k.season, k.number = episodeNumbers(ep)
		if k.number > 0 {
			k.kind = "series"
		} else {
			k.kind = "label"
			k.segment = s
		}
		return k
	}
	for _, tag := range []string{"纯享", "回顾特辑", "花絮特辑", "超前彩蛋", "还有加更", "加更", "先导片", "先导", "预告", "正片"} {
		if strings.Contains(s, tag) {
			k.kind = tag
			s = strings.Replace(s, tag, "", 1)
			break
		}
	}
	if k.kind == "先导片" {
		k.kind = "先导"
	}
	if k.kind == "还有加更" && k.date != "" {
		k.kind = "加更"
	}
	if k.kind == "" {
		k.kind = "正片"
	}
	for _, part := range []string{"上", "中", "下"} {
		if strings.HasPrefix(s, part) {
			k.part = part
			s = strings.TrimPrefix(s, part)
			break
		}
	}
	k.segment = s
	return k
}

type episodeSlot struct {
	key  episodeKey
	name string
}

// alignEpisodes constructs a single chronological grid. Route-local URLs
// stay in their own columns. Uncertain matches get independent rows.
func alignEpisodes(routes []PlayRoute) {
	if len(routes) < 2 {
		return
	}
	keys := make([][]episodeKey, len(routes))
	seasons := map[int]bool{}
	dated := false
	for i, r := range routes {
		for _, ep := range r.Episodes {
			k := identifyEpisode(ep)
			keys[i] = append(keys[i], k)
			if k.season > 0 {
				seasons[k.season] = true
			}
			dated = dated || k.date != ""
		}
	}
	var slots []episodeSlot
	positions := make([][]int, len(routes))
	ids := map[episodeKey]int{}
	// Use explicit parts/issues to disambiguate date-only records. Missing
	// fields are filled only if every source supplying that field agrees.
	type hints struct {
		part  string
		issue int
	}
	evidence := map[episodeKey]hints{}
	base := func(k episodeKey) episodeKey { k.number = 0; k.part = ""; return k }
	for _, row := range keys {
		for _, k := range row {
			if k.date == "" {
				continue
			}
			b := base(k)
			h := evidence[b]
			if k.part != "" {
				if h.part != "" && h.part != k.part {
					h.part = "?"
				} else {
					h.part = k.part
				}
			}
			if k.number != 0 {
				if h.issue != 0 && h.issue != k.number {
					h.issue = -1
				} else {
					h.issue = k.number
				}
			}
			evidence[b] = h
		}
	}
	for i, row := range keys {
		counts := map[episodeKey]int{}
		for j, k := range row {
			if k.date != "" {
				h := evidence[base(k)]
				if k.part == "" && h.part != "?" {
					k.part = h.part
				}
				if k.number == 0 && h.issue > 0 {
					k.number = h.issue
				}
			} else if k.kind == "series" && len(seasons) == 1 {
				for season := range seasons {
					k.season = season
				}
			} else if k.kind == "label" && len(row) == 1 && !dated && !specialEpisode.MatchString(k.segment) {
				k.segment = "movie"
			}
			row[j] = k
			counts[k]++
		}
		used := map[int]bool{}
		for j, k := range row {
			ep := routes[i].Episodes[j]
			// Distinct segments may be released on the same day. If a source
			// has multiple candidates require an exact title instead of guessing.
			if counts[k] > 1 && !(k.kind == "label" && k.segment == "") {
				k.segment += "|" + compactName(ep.Name)
			}
			if k.kind == "label" && k.segment == "" {
				k.number = j + 1
				k.season = len(row)
			}
			id, ok := ids[k]
			if !ok || used[id] {
				id = len(slots)
				if !ok {
					ids[k] = id
				}
				slots = append(slots, episodeSlot{k, ep.Name})
			} else if k.date != "" {
				// CMS may arrive first with a bare date. Retain the name
				// carrying an explicit issue and half for the issue picker.
				prev, cur := identifyEpisode(Episode{Name: slots[id].name}), identifyEpisode(ep)
				if cur.number > prev.number || cur.number == prev.number && prev.part == "" && cur.part != "" {
					slots[id].name = ep.Name
				}
			}
			used[id] = true
			positions[i] = append(positions[i], id)
		}
	}
	order := make([]int, len(slots))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		x, y := slots[order[a]].key, slots[order[b]].key
		if dated {
			if x.date != y.date {
				return x.date != "" && (y.date == "" || x.date < y.date)
			}
			return x.kind == "正片" && y.kind != "正片"
		}
		if x.kind != y.kind {
			if x.kind == "series" || y.kind == "series" {
				return x.kind == "series"
			}
			return x.kind < y.kind
		}
		if x.season != y.season {
			return x.season < y.season
		}
		return x.number < y.number
	})
	dest := make([]int, len(slots))
	template := make([]Episode, len(slots))
	for j, id := range order {
		dest[id] = j
		template[j] = Episode{Name: slots[id].name, Index: j}
	}
	for i, r := range routes {
		eps := append([]Episode(nil), template...)
		for j, id := range positions[i] {
			ep := r.Episodes[j]
			idx := dest[id]
			ep.Name, ep.Index = template[idx].Name, idx
			eps[idx] = ep
		}
		routes[i].Unified = true
		routes[i].Episodes = eps
	}
}

func (r PlayRoute) HasEpisode(i int) bool {
	return i >= 0 && i < len(r.Episodes) && (!r.Unified || r.Episodes[i].URL != "")
}

// The grid may grow when a previously offline site responds. Restore by
// name first so an inserted row cannot move a saved position to another show.
func HistoryIndex(route PlayRoute, h HistoryEntry) int {
	if (!route.Unified && !route.Filtered) || h.EpisodeName == "" {
		return h.EpisodeIdx
	}
	if h.EpisodeIdx >= 0 && h.EpisodeIdx < len(route.Episodes) && route.Episodes[h.EpisodeIdx].Name == h.EpisodeName {
		return h.EpisodeIdx
	}
	want := identifyEpisode(Episode{Name: h.EpisodeName})
	match := -1
	for i, ep := range route.Episodes {
		if ep.Name == h.EpisodeName {
			return i
		}
		if identifyEpisode(ep) == want {
			if match != -1 {
				match = -2
			} else {
				match = i
			}
		}
	}
	return match
}

func RouteForEpisode(routes []PlayRoute, preferred, index int) int {
	if preferred >= 0 && preferred < len(routes) && routes[preferred].HasEpisode(index) {
		return preferred
	}
	for i, r := range routes {
		if r.HasEpisode(index) {
			return i
		}
	}
	return -1
}
