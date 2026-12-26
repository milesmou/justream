package dongpian

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
)

const (
	defaultPageLimit  = 24
	episodeBatchLimit = 48
	maxAllEpisodes    = 2000
)

func decodeObject(raw []byte) (map[string]any, error) {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	var out map[string]any
	if err := dec.Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) getObject(ctx context.Context, method, pathAndQuery string, payload any) (map[string]any, error) {
	status, raw, err := c.signedRequest(ctx, method, pathAndQuery, payload, true)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, apiError(status, raw)
	}
	raw = []byte(strings.TrimSpace(string(raw)))
	if len(raw) == 0 {
		return map[string]any{}, nil
	}
	out, err := decodeObject(raw)
	if err != nil {
		return nil, fmt.Errorf("dongpian: decode response: %w", err)
	}
	return out, nil
}

func catalogCardFromWire(raw map[string]any) CatalogCard {
	if raw == nil {
		return CatalogCard{}
	}
	id := firstNonEmpty(asString(raw["variant_id"]), asString(raw["selected_variant_id"]), asString(raw["default_variant_id"]), asString(raw["id"]))
	heat := flexibleFloat(raw["heat_value"])
	if heat == 0 {
		heat = flexibleFloat(raw["heat_score"])
	}
	playable := true
	if v, ok := raw["playable"].(bool); ok {
		playable = v
	} else if availability, ok := raw["availability"].(map[string]any); ok {
		if v, ok := availability["playable"].(bool); ok {
			playable = v && availability["disabled"] != true
		} else if availability["disabled"] == true {
			playable = false
		}
	} else if v, ok := raw["has_playback"].(bool); ok {
		playable = v
	}
	return CatalogCard{
		ID:          id,
		WorkID:      asString(raw["work_id"]),
		Title:       strings.TrimSpace(asString(raw["title"])),
		ContentKind: strings.TrimSpace(asString(raw["content_kind"])),
		Year:        flexibleInt(raw["year"]),
		Area:        strings.TrimSpace(asString(raw["area"])),
		Language:    strings.TrimSpace(asString(raw["language"])),
		Genres:      compactStrings(raw["genres"]),
		Actors:      compactStrings(raw["actors"]),
		Directors:   compactStrings(raw["directors"]),
		PosterURL:   strings.TrimSpace(asString(raw["poster_url"])),
		BackdropURL: firstNonEmpty(asString(raw["backdrop_url"]), asString(raw["carousel_url"])),
		Remarks:     firstNonEmpty(asString(raw["remarks"]), asString(raw["episode_progress_text"])),
		Description: firstNonEmpty(asString(raw["description"]), asString(raw["summary"])),
		HeatValue:   heat,
		Score:       firstNonEmpty(flexibleScore(raw["score"]), flexibleScore(raw["douban_score"]), flexibleScore(raw["rating"])),
		Playable:    playable,
	}
}

func (c *Client) HomeFeed(ctx context.Context, cursor string) (HomeFeed, error) {
	cursor = strings.TrimSpace(cursor)
	mode := "preview"
	if cursor != "" {
		mode = "page"
	}
	params := url.Values{
		"scope":    {"public"},
		"mode":     {mode},
		"sections": {"6"},
		"cards":    {"12"},
	}
	if cursor != "" {
		params.Set("cursor", cursor)
	}
	raw, err := c.getObject(ctx, http.MethodGet, "/v1/feed/home?"+params.Encode(), nil)
	if err != nil {
		return HomeFeed{}, err
	}
	var out HomeFeed
	for _, rawSection := range asArray(raw["sections"]) {
		sectionMap, _ := rawSection.(map[string]any)
		section := FeedSection{
			ID:       strings.TrimSpace(asString(sectionMap["id"])),
			Title:    strings.TrimSpace(asString(sectionMap["title"])),
			Subtitle: strings.TrimSpace(asString(sectionMap["subtitle"])),
		}
		for _, rawCard := range asArray(sectionMap["cards"]) {
			cardMap, _ := rawCard.(map[string]any)
			card := catalogCardFromWire(cardMap)
			if card.ID != "" || card.Title != "" {
				section.Cards = append(section.Cards, card)
			}
		}
		out.Sections = append(out.Sections, section)
	}
	return out, nil
}

func normalizeFilter(v string) string {
	v = strings.TrimSpace(v)
	if v == "all" {
		return ""
	}
	return v
}

func (c *Client) BrowseCatalog(ctx context.Context, q BrowseQuery) (BrowsePage, error) {
	page := q.Page
	if page < 1 {
		page = 1
	}
	limit := q.Limit
	if limit < 1 {
		limit = defaultPageLimit
	}
	params := url.Values{"page": {strconv.Itoa(page)}, "limit": {strconv.Itoa(limit)}}
	if query := strings.TrimSpace(q.Query); query != "" {
		params.Set("q", query)
		params.Set("query_mode", "fast_v3")
		params.Set("search_fields", "all")
	}
	value := func(key string, direct string) string {
		if s := normalizeFilter(direct); s != "" {
			return s
		}
		return normalizeFilter(q.Filters[key])
	}
	if kind := value("kind", q.Kind); kind != "" {
		params.Set("kind", kind)
	}
	if genre := value("genre", q.Genre); genre != "" {
		params.Set("genre", genre)
	}
	if area := value("area", q.Area); area != "" {
		params.Set("area", area)
	}
	if year := value("year", q.Year); year != "" {
		params.Set("year", year)
	}
	if sortBy := value("sort", q.Sort); sortBy != "" {
		params.Set("sort", sortBy)
		if sortBy == "trending" {
			params.Set("window", "week")
		}
	}
	raw, err := c.getObject(ctx, http.MethodGet, "/v1/browse/catalog?"+params.Encode(), nil)
	if err != nil {
		return BrowsePage{}, err
	}
	out := BrowsePage{Page: page}
	for _, rawCard := range asArray(raw["cards"]) {
		cardMap, _ := rawCard.(map[string]any)
		card := catalogCardFromWire(cardMap)
		if card.ID != "" || card.Title != "" {
			out.Cards = append(out.Cards, card)
		}
	}
	if pagination, ok := raw["pagination"].(map[string]any); ok {
		if n := flexibleInt(pagination["page"]); n > 0 {
			out.Page = n
		}
		if v, ok := pagination["has_more"].(bool); ok {
			out.HasMore = v
		}
	} else {
		if n := flexibleInt(raw["page"]); n > 0 {
			out.Page = n
		}
		if v, ok := raw["has_more"].(bool); ok {
			out.HasMore = v
		}
	}
	return out, nil
}

func asArray(v any) []any {
	if raw, ok := v.([]any); ok {
		return raw
	}
	return nil
}

func (c *Client) Detail(ctx context.Context, variantID string) (WorkDetail, error) {
	variantID = strings.TrimSpace(variantID)
	if variantID == "" {
		return WorkDetail{}, errors.New("dongpian: empty variant id")
	}
	raw, err := c.getObject(ctx, http.MethodGet, "/v1/catalog/"+url.PathEscape(variantID)+"/detail", nil)
	if err != nil {
		return WorkDetail{}, err
	}
	if raw == nil {
		raw = map[string]any{}
	}
	cardMap, _ := raw["card"].(map[string]any)
	if cardMap == nil {
		cardMap = raw
	}
	card := catalogCardFromWire(cardMap)
	if card.ID == "" {
		card.ID = variantID
	}
	description := firstNonEmpty(asString(raw["description"]), card.Description)
	card.Description = description
	return WorkDetail{
		Card:                card,
		Description:         description,
		EpisodeProgressText: firstNonEmpty(asString(raw["episode_progress_text"]), asString(raw["remarks"]), card.Remarks),
	}, nil
}

func episodeFromWire(raw map[string]any) EpisodeItem {
	return EpisodeItem{
		ID:            strings.TrimSpace(asString(raw["id"])),
		Number:        flexibleInt(raw["number"]),
		Track:         firstNonEmpty(asString(raw["track"]), asString(raw["episode_track"])),
		Key:           strings.TrimSpace(asString(raw["key"])),
		Title:         strings.TrimSpace(asString(raw["title"])),
		Token:         strings.TrimSpace(asString(raw["token"])),
		PlaybackCount: flexibleInt(raw["playback_count"]),
	}
}

func (c *Client) Episodes(ctx context.Context, variantID string, offset, limit int) (EpisodePage, error) {
	variantID = strings.TrimSpace(variantID)
	if variantID == "" {
		return EpisodePage{}, errors.New("dongpian: empty variant id")
	}
	if offset < 0 {
		offset = 0
	}
	if limit < 1 {
		limit = episodeBatchLimit
	}
	params := url.Values{
		"limit":    {strconv.Itoa(limit)},
		"offset":   {strconv.Itoa(offset)},
		"fallback": {"default"},
	}
	raw, err := c.getObject(ctx, http.MethodGet, "/v1/catalog/"+url.PathEscape(variantID)+"/episodes?"+params.Encode(), nil)
	if err != nil {
		return EpisodePage{}, err
	}
	out := EpisodePage{Offset: offset, Limit: limit}
	for _, rawEpisode := range asArray(raw["episodes"]) {
		episodeMap, _ := rawEpisode.(map[string]any)
		out.Episodes = append(out.Episodes, episodeFromWire(episodeMap))
	}
	pg, _ := raw["episode_pagination"].(map[string]any)
	if n := flexibleInt(pg["offset"]); n > 0 {
		out.Offset = n
	}
	if n := flexibleInt(pg["limit"]); n > 0 {
		out.Limit = n
	}
	out.TotalCount = flexibleInt(pg["total_count"])
	if out.TotalCount == 0 {
		out.TotalCount = max(flexibleInt(raw["available_episode_count"]), len(out.Episodes))
	}
	if v, ok := pg["has_more"].(bool); ok {
		out.HasMore = v
	}
	return out, nil
}

func (c *Client) AllEpisodes(ctx context.Context, variantID string) ([]EpisodeItem, error) {
	first, err := c.Episodes(ctx, variantID, 0, episodeBatchLimit)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	appendUnique := func(dst *[]EpisodeItem, src []EpisodeItem) int {
		added := 0
		for _, ep := range src {
			key := firstNonEmpty(ep.ID, ep.Token, ep.Key)
			if key != "" && seen[key] {
				continue
			}
			if key != "" {
				seen[key] = true
			}
			*dst = append(*dst, ep)
			added++
			if len(*dst) >= maxAllEpisodes {
				break
			}
		}
		return added
	}
	all := make([]EpisodeItem, 0, min(first.TotalCount, maxAllEpisodes))
	if len(first.Episodes) == 0 {
		return all, nil
	}
	added := appendUnique(&all, first.Episodes)
	offset := len(first.Episodes)
	if !first.HasMore || added == 0 || len(all) >= maxAllEpisodes {
		return all, nil
	}
	target := min(first.TotalCount, maxAllEpisodes)
	if target > offset {
		var offsets []int
		for off := offset; off < target; off += episodeBatchLimit {
			offsets = append(offsets, off)
		}
		pages := make([]EpisodePage, len(offsets))
		errs := make([]error, len(offsets))
		var wg sync.WaitGroup
		slots := make(chan struct{}, 4)
		for i, off := range offsets {
			wg.Add(1)
			go func() {
				defer wg.Done()
				select {
				case slots <- struct{}{}:
				case <-ctx.Done():
					errs[i] = ctx.Err()
					return
				}
				defer func() { <-slots }()
				pages[i], errs[i] = c.Episodes(ctx, variantID, off, episodeBatchLimit)
			}()
		}
		wg.Wait()
		for i := range pages {
			if errs[i] != nil {
				return nil, errs[i]
			}
			appendUnique(&all, pages[i].Episodes)
			if len(all) >= maxAllEpisodes {
				break
			}
		}
		return all, nil
	}
	for len(all) < maxAllEpisodes {
		page, err := c.Episodes(ctx, variantID, offset, episodeBatchLimit)
		if err != nil {
			return nil, err
		}
		if len(page.Episodes) == 0 {
			break
		}
		added = appendUnique(&all, page.Episodes)
		offset += len(page.Episodes)
		if !page.HasMore || added == 0 || page.TotalCount > 0 && offset >= page.TotalCount {
			break
		}
	}
	return all, nil
}
