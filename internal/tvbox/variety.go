package tvbox

import (
	"regexp"
	"strings"
)

var varietyExtra = regexp.MustCompile(`加更|花絮|彩蛋|先导|预告|回顾|特辑|直播回放|番外|衍生|幕后|抢先看|预热|超前营业|会员版|精编|精华版`)

// FilterVariety keeps main shows and performance cuts. Some CMS sites use
// date-only titles even for extras, so require a main-show listing on the
// same date before accepting an otherwise unmarked date.
func FilterVariety(d *VodDetail) {
	if d == nil || len(d.Routes) == 0 || d.Routes[0].Unified {
		return
	}
	variety := strings.Contains(d.Vod.TypeName, "综艺")
	type dayEntry struct {
		date            string
		main, cut, bare bool
	}
	entries := make([][]dayEntry, len(d.Routes))
	mainDays := map[string]bool{}
	for i, r := range d.Routes {
		for _, ep := range r.Episodes {
			name := compactName(ep.Name)
			extra := varietyExtra.MatchString(name)
			cut := strings.Contains(name, "纯享")
			k := identifyEpisode(ep)
			if issueRE.MatchString(name) || cut || k.date != "" && extra {
				variety = true
			}
			entry := dayEntry{date: k.date}
			if !extra {
				entry.cut = cut
				entry.main = !cut && (strings.Contains(name, "正片") || k.kind == "正片" && k.segment == "" && (k.number > 0 || k.part != ""))
				entry.bare = k.date != "" && k.kind == "正片" && k.segment == "" && !entry.main
				if entry.main && k.date != "" {
					mainDays[k.date] = true
				}
			}
			entries[i] = append(entries[i], entry)
		}
	}
	if !variety {
		return
	}
	var out []PlayRoute
	for i, r := range d.Routes {
		ownMain := map[string]bool{}
		for _, item := range entries[i] {
			if item.main {
				ownMain[item.date] = true
			}
		}
		var kept []Episode
		for j, ep := range r.Episodes {
			item := entries[i][j]
			if !item.cut && !item.main && !(item.bare && mainDays[item.date] && !ownMain[item.date]) {
				continue
			}
			ep.Index = len(kept)
			kept = append(kept, ep)
		}
		if len(kept) > 0 {
			r.Filtered = true
			r.Episodes = kept
			out = append(out, r)
		}
	}
	d.Routes = out
}
