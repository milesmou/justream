package tvbox

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	seasonEpisode   = regexp.MustCompile(`(?i)s0*([1-9][0-9]?)\s*[-._ ]*e(?:p)?0*([1-9][0-9]{0,3})(?:[^0-9]|$)`)
	chineseSeason   = regexp.MustCompile(`第\s*([零〇一二三四五六七八九十百两0-9]+)\s*季`)
	numberedEpisode = regexp.MustCompile(`(?i)(?:第\s*([零〇一二三四五六七八九十百两0-9]+)\s*[集话期回]|(?:^|[^a-z])(?:episode|ep?|第)\s*0*([1-9][0-9]{0,3})(?:[^0-9]|$)|^0*([1-9][0-9]{0,2})(?:[集话期回\s._:-]|$))`)
	specialEpisode  = regexp.MustCompile(`(?i)预告|花絮|番外|彩蛋|解说|片段|特辑|先导|加更|trailer|special|[集期话][（( ]*[上下中]`)
)

func episodeInt(s string) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	total, digit := 0, 0
	for _, r := range strings.ReplaceAll(strings.ReplaceAll(s, "两", "二"), "〇", "零") {
		switch r {
		case '十':
			total += max(1, digit) * 10
			digit = 0
		case '百':
			total += max(1, digit) * 100
			digit = 0
		default:
			value, ok := map[rune]int{'零': 0, '一': 1, '二': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9}[r]
			if !ok {
				return 0
			}
			digit = digit*10 + value
		}
	}
	return total + digit
}

func episodeNumbers(ep Episode) (season, number int) {
	name := strings.Map(func(r rune) rune {
		if r >= '０' && r <= '９' {
			return '0' + r - '０'
		}
		return r
	}, strings.TrimSpace(ep.Name))
	if specialEpisode.MatchString(name) {
		return 0, 0
	}
	if m := seasonEpisode.FindStringSubmatch(name); m != nil {
		return episodeInt(m[1]), episodeInt(m[2])
	}
	if m := chineseSeason.FindStringSubmatch(name); m != nil {
		season = episodeInt(m[1])
		name = strings.TrimSpace(strings.Replace(name, m[0], "", 1))
	}
	if m := numberedEpisode.FindStringSubmatch(name); m != nil {
		return season, episodeInt(m[1] + m[2] + m[3])
	}
	return season, ep.Number
}

// MatchEpisode maps the playing episode into another route's own ordering.
// An ambiguous, missing or explicitly different season must not shift playback.
func MatchEpisode(from []Episode, index int, to []Episode) int {
	if index < 0 || index >= len(from) || len(to) == 0 {
		return -1
	}
	current := from[index]
	season, num := episodeNumbers(current)
	match := -1
	for i, ep := range to {
		s, n := episodeNumbers(ep)
		if season != 0 && s != 0 && season != s {
			continue
		}
		if num > 0 && n > 0 {
			if num != n {
				continue
			}
		} else if strings.TrimSpace(current.Name) == "" || !strings.EqualFold(strings.TrimSpace(current.Name), strings.TrimSpace(ep.Name)) {
			continue
		}
		if match >= 0 {
			return -1
		}
		match = i
	}
	if match >= 0 {
		return match
	}
	// Single movies often have unrelated quality labels. Anonymous lists have
	// no stronger signal than position, and are safe only at equal lengths.
	if num == 0 && season == 0 && len(from) == len(to) && !specialEpisode.MatchString(current.Name) {
		other := to[index]
		if s, n := episodeNumbers(other); s == 0 && n == 0 && !specialEpisode.MatchString(other.Name) && (len(to) == 1 || current.Name == "" && other.Name == "") {
			return index
		}
	}
	return -1
}

// supplementEpisodes fills gaps only for unambiguous, single-season lists.
// Keep each added episode's own playback backend and original protocol flag.
func supplementEpisodes(primary, other PlayRoute) PlayRoute {
	season := 0
	byNumber := make(map[int]Episode)
	var numbers []int
	for _, route := range []PlayRoute{primary, other} {
		seen := map[int]bool{}
		for _, ep := range route.Episodes {
			s, n := episodeNumbers(ep)
			if n == 0 || seen[n] || s != 0 && season != 0 && s != season {
				return primary
			}
			season = max(season, s)
			seen[n] = true
			if _, exists := byNumber[n]; exists {
				continue
			}
			if ep.Origin == nil {
				ep.Origin = route.Origin
			}
			byNumber[n] = ep
			numbers = append(numbers, n)
		}
	}
	if len(numbers) == len(primary.Episodes) {
		return primary
	}
	sort.Ints(numbers)
	primary.Episodes = make([]Episode, len(numbers))
	for i, n := range numbers {
		ep := byNumber[n]
		ep.Index = i
		primary.Episodes[i] = ep
	}
	return primary
}

func (r PlayRoute) EpisodeSource(site Site, index int) (Site, string) {
	if o := r.Episodes[index].Origin; o != nil {
		return o.Site, o.Flag
	}
	return r.PlaybackSource(site)
}
