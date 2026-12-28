package tvbox

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

const (
	doubanReferer  = "https://movie.douban.com/"
	doubanPageSize = 24
)

// shelf is one Discover category with its Douban query.
type shelf struct {
	DiscoverCategory
	tv         bool
	doubanTag  string
	doubanSort string // "recommend" or "rank"
}

var shelves = []shelf{
	{DiscoverCategory{"movie_hot", "热门电影"}, false, "热门", "recommend"},
	{DiscoverCategory{"tv_hot", "热门剧集"}, true, "热门", "recommend"},
	{DiscoverCategory{"movie_top", "高分电影"}, false, "豆瓣高分", "rank"},
	{DiscoverCategory{"tv_cn", "华语剧"}, true, "国产剧", "recommend"},
	{DiscoverCategory{"tv_us", "美剧"}, true, "美剧", "recommend"},
	{DiscoverCategory{"tv_jp", "日剧"}, true, "日剧", "recommend"},
	{DiscoverCategory{"tv_kr", "韩剧"}, true, "韩剧", "recommend"},
	{DiscoverCategory{"anime", "动漫"}, true, "日本动画", "recommend"},
	{DiscoverCategory{"doc", "纪录片"}, true, "纪录片", "recommend"},
	{DiscoverCategory{"variety", "综艺"}, true, "综艺", "recommend"},
}

// mood is a MoodPreset plus the Douban shelf tag it browses.
type mood struct {
	MoodPreset
	tag string
	tv  bool
}

var moods = []mood{
	{MoodPreset{"下饭", []string{"情景喜剧", "综艺", "美食", "家庭"}}, "综艺", true},
	{MoodPreset{"悬疑烧脑", []string{"悬疑", "烧脑", "推理", "犯罪"}}, "悬疑", false},
	{MoodPreset{"科幻", []string{"科幻", "太空", "赛博朋克", "时间旅行"}}, "科幻", false},
	{MoodPreset{"治愈", []string{"治愈", "温情", "成长", "动画"}}, "治愈", false},
	{MoodPreset{"喜剧解压", []string{"喜剧", "搞笑", "爆笑", "无厘头"}}, "喜剧", false},
	{MoodPreset{"催泪", []string{"催泪", "亲情", "爱情", "感人"}}, "爱情", false},
	{MoodPreset{"夜宵", []string{"深夜食堂", "美食", "日剧", "治愈"}}, "日剧", true},
	{MoodPreset{"聚会", []string{"喜剧", "动作", "恐怖", "综艺"}}, "动作", false},
	{MoodPreset{"回南天", []string{"港剧", "文艺", "治愈", "悬疑"}}, "港剧", true},
	{MoodPreset{"背景音", []string{"综艺", "脱口秀", "情景喜剧", "纪录片"}}, "综艺", true},
}

// DiscoverCategories returns the Discover shelves in display order.
func DiscoverCategories() []DiscoverCategory {
	out := make([]DiscoverCategory, len(shelves))
	for i, s := range shelves {
		out[i] = s.DiscoverCategory
	}
	return out
}

// MoodPresets returns the curated mood / scene presets.
func MoodPresets() []MoodPreset {
	out := make([]MoodPreset, len(moods))
	for i, m := range moods {
		out[i] = MoodPreset{Label: m.Label, Keywords: append([]string(nil), m.Keywords...)}
	}
	return out
}

// ExpandMoodQuery returns q followed by the keywords of every mood preset it
// names, without duplicates. A query that names no mood returns just q.
func ExpandMoodQuery(q string) []string {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil
	}
	out := []string{q}
	for _, m := range matchMoods(q) {
		for _, kw := range m.Keywords {
			if !containsString(out, kw) {
				out = append(out, kw)
			}
		}
	}
	return out
}

func matchMoods(q string) []mood {
	q = strings.TrimSpace(q)
	var out []mood
	for _, m := range moods {
		if strings.Contains(q, m.Label) || utf8.RuneCountInString(q) >= 2 && strings.Contains(m.Label, q) {
			out = append(out, m)
		}
	}
	return out
}

// Discover returns one page (from 1) of a Douban shelf and whether more pages exist.
func (c *Client) Discover(ctx context.Context, catID string, page int) ([]DiscoverItem, bool, error) {
	var sh *shelf
	for i := range shelves {
		if shelves[i].ID == catID {
			sh = &shelves[i]
		}
	}
	if sh == nil {
		return nil, false, fmt.Errorf("tvbox: unknown discover category %q", catID)
	}
	page = max(page, 1)
	items, err := c.doubanShelf(ctx, sh.tv, sh.doubanTag, sh.doubanSort, page)
	if err != nil {
		return nil, false, err
	}
	return items, len(items) >= doubanPageSize, nil
}

// SearchDiscover searches titles via Douban suggestions plus the Douban shelf
// of each mood named in query.
func (c *Client) SearchDiscover(ctx context.Context, query string) ([]DiscoverItem, error) {
	queries := ExpandMoodQuery(query)
	if len(queries) == 0 {
		return nil, nil
	}
	var jobs []discoverJob
	for _, m := range matchMoods(query) {
		jobs = append(jobs, func(ctx context.Context) ([]DiscoverItem, error) {
			return c.doubanShelf(ctx, m.tv, m.tag, "recommend", 1)
		})
	}
	for _, q := range queries {
		jobs = append(jobs, func(ctx context.Context) ([]DiscoverItem, error) { return c.doubanSuggest(ctx, q) })
	}
	return runDiscoverJobs(ctx, jobs)
}

type discoverJob func(context.Context) ([]DiscoverItem, error)

// runDiscoverJobs runs jobs concurrently and concatenates their items in job
// order without duplicates. It fails only when every job fails.
func runDiscoverJobs(ctx context.Context, jobs []discoverJob) ([]DiscoverItem, error) {
	results := make([][]DiscoverItem, len(jobs))
	errs := make([]error, len(jobs))
	var wg sync.WaitGroup
	for i, job := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = job(ctx)
		}()
	}
	wg.Wait()
	var out []DiscoverItem
	seen := map[string]bool{}
	var firstErr error
	failed := 0
	for i, items := range results {
		if errs[i] != nil {
			failed++
			if firstErr == nil {
				firstErr = errs[i]
			}
			continue
		}
		for _, it := range items {
			key := it.Source + ":" + strconv.FormatBool(it.IsTV) + ":" + it.ID
			if !seen[key] {
				seen[key] = true
				out = append(out, it)
			}
		}
	}
	if failed > 0 && failed == len(jobs) {
		return nil, firstErr
	}
	return out, nil
}

// ---------------------------------------------------------------- Douban

func (c *Client) doubanGet(ctx context.Context, p string, q url.Values, out any) error {
	data, _, err := c.do(ctx, http.MethodGet, c.doubanBase+p, q, map[string]string{"Referer": doubanReferer}, DefaultUserAgent, maxAPIBytes)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("tvbox: Douban %s returned invalid JSON: %w", p, err)
	}
	return nil
}

func (c *Client) doubanShelf(ctx context.Context, tv bool, tag, sort string, page int) ([]DiscoverItem, error) {
	kind := "movie"
	if tv {
		kind = "tv"
	}
	q := url.Values{
		"type": {kind}, "tag": {tag}, "sort": {sort},
		"page_limit": {strconv.Itoa(doubanPageSize)}, "page_start": {strconv.Itoa((page - 1) * doubanPageSize)},
	}
	var r struct {
		Subjects []struct {
			ID    flexString `json:"id"`
			Title flexString `json:"title"`
			Cover flexString `json:"cover"`
			Rate  flexString `json:"rate"`
		} `json:"subjects"`
	}
	if err := c.doubanGet(ctx, "/j/search_subjects", q, &r); err != nil {
		return nil, err
	}
	items := make([]DiscoverItem, 0, len(r.Subjects))
	for _, s := range r.Subjects {
		items = append(items, DiscoverItem{
			Source: "douban", ID: string(s.ID), Title: strings.TrimSpace(string(s.Title)),
			CoverURL: string(s.Cover), Score: string(s.Rate), IsTV: tv,
		})
	}
	return items, nil
}

func (c *Client) doubanSuggest(ctx context.Context, q string) ([]DiscoverItem, error) {
	var r []struct {
		ID      flexString `json:"id"`
		Title   flexString `json:"title"`
		Img     flexString `json:"img"`
		Year    flexString `json:"year"`
		Type    flexString `json:"type"`
		Episode flexString `json:"episode"`
	}
	if err := c.doubanGet(ctx, "/j/subject_suggest", url.Values{"q": {q}}, &r); err != nil {
		return nil, err
	}
	var items []DiscoverItem
	for _, s := range r {
		if s.Type != "movie" { // Douban labels TV shows "movie" too; skip celebrities
			continue
		}
		items = append(items, DiscoverItem{
			Source: "douban", ID: string(s.ID), Title: strings.TrimSpace(string(s.Title)),
			CoverURL: string(s.Img), Year: string(s.Year), IsTV: s.Episode != "",
		})
	}
	return items, nil
}

// RankDiscoverItems returns a copy of items softly re-ranked using local
// watch history, favorites, and search history while preserving discovery
// freshness.
//
// A title the user already watched moves back. Every other item gets a small
// score: a favorite, a sequel or relative of a watched or favorited title, a title naming a
// recent search, and a genre the user leans toward move forward. Genres the
// user leans toward come from the items in the list that match their history
// or favorites, plus the keywords of their searches (moods expanded). An item
// moves at most rankStep positions per point of score, so the list keeps its
// order of freshness, and with no signals it keeps its order exactly.
func RankDiscoverItems(items []DiscoverItem, history []HistoryEntry, favorites []FavoriteEntry, searches []string) []DiscoverItem {
	const rankStep = 4
	out := append([]DiscoverItem(nil), items...)
	watched := map[string]bool{}
	var liked []string // titles whose relatives move forward
	for _, h := range history {
		if t := rankKey(h.Title); t != "" {
			watched[t] = true
			liked = append(liked, t)
		}
	}
	favorite := map[string]bool{}
	for _, f := range favorites {
		if t := rankKey(f.Title); t != "" {
			favorite[t] = true
			liked = append(liked, t)
		}
	}
	var terms []string // search words matched against titles and genres
	for _, s := range searches {
		for _, kw := range ExpandMoodQuery(s) {
			if t := rankKey(kw); utf8.RuneCountInString(t) >= 2 && !containsString(terms, t) {
				terms = append(terms, t)
			}
		}
	}
	if len(liked) == 0 && len(terms) == 0 {
		return out
	}
	genres := map[string]bool{}
	for _, it := range out {
		if t := rankKey(it.Title); watched[t] || favorite[t] {
			for _, g := range it.Genres {
				genres[g] = true
			}
		}
	}

	keys := make([]float64, len(out))
	for i, it := range out {
		t := rankKey(it.Title)
		if watched[t] {
			keys[i] = float64(i) + rankStep*1.5
			continue
		}
		score := 0.0
		switch {
		case favorite[t]:
			score += 0.5
		case relatedTitle(t, liked):
			score++
		}
		if relatedTitle(t, terms) {
			score++
		}
		genreHits := 0.0
		for _, g := range it.Genres {
			if genres[g] || relatedTitle(rankKey(g), terms) {
				genreHits += 0.5
			}
		}
		score += min(genreHits, 1)
		keys[i] = float64(i) - rankStep*min(score, 2)
	}
	order := make([]int, len(out))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return keys[order[a]] < keys[order[b]] })
	ranked := make([]DiscoverItem, len(out))
	for i, j := range order {
		ranked[i] = out[j]
	}
	return ranked
}

// rankKey lowercases a title and keeps only its letters and digits, so
// "庆余年 第二季" and "庆余年·第二季" compare equal.
func rankKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// relatedTitle reports whether t contains, or is contained in, one of refs
// of at least two characters.
func relatedTitle(t string, refs []string) bool {
	if t == "" {
		return false
	}
	for _, r := range refs {
		if utf8.RuneCountInString(r) >= 2 && (strings.Contains(t, r) || utf8.RuneCountInString(t) >= 2 && strings.Contains(r, t)) {
			return true
		}
	}
	return false
}
