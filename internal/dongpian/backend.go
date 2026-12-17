package dongpian

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"douyin/internal/tvbox"
)

type TVBoxBackend struct {
	client *Client
}

func NewTVBoxBackend(client *Client) *TVBoxBackend {
	return &TVBoxBackend{client: client}
}

func dongpianCategories() []tvbox.Category {
	filters := []tvbox.Filter{
		{Key: "area", Name: "地区", Options: []tvbox.FilterOption{
			{Name: "全部地区", Value: ""}, {Name: "中国大陆", Value: "中国大陆"}, {Name: "中国香港", Value: "中国香港"},
			{Name: "中国台湾", Value: "中国台湾"}, {Name: "美国", Value: "美国"}, {Name: "韩国", Value: "韩国"},
			{Name: "日本", Value: "日本"}, {Name: "英国", Value: "英国"}, {Name: "泰国", Value: "泰国"},
		}},
		{Key: "year", Name: "年份", Options: []tvbox.FilterOption{
			{Name: "全部年份", Value: ""}, {Name: "2026", Value: "2026"}, {Name: "2025", Value: "2025"},
			{Name: "2024", Value: "2024"}, {Name: "2023", Value: "2023"}, {Name: "2022", Value: "2022"},
			{Name: "2021", Value: "2021"}, {Name: "2020", Value: "2020"},
		}},
		{Key: "sort", Name: "排序", Options: []tvbox.FilterOption{
			{Name: "热播", Value: "trending"}, {Name: "最热", Value: "heat_desc"},
			{Name: "最新更新", Value: "updated_desc"}, {Name: "年份", Value: "year_desc"},
		}},
	}
	return []tvbox.Category{
		{ID: "movie", Name: "电影", Filters: filters},
		{ID: "series", Name: "剧集", Filters: filters},
		{ID: "anime", Name: "动漫", Filters: filters},
		{ID: "variety", Name: "综艺", Filters: filters},
		{ID: "short_drama", Name: "短剧", Filters: filters},
	}
}

func (b *TVBoxBackend) Home(ctx context.Context, site tvbox.Site) (*tvbox.HomeResult, error) {
	if b == nil || b.client == nil {
		return nil, errors.New("dongpian: client not initialized")
	}
	categories := dongpianCategories()
	feed, err := b.client.HomeFeed(ctx, "")
	if err != nil {
		return &tvbox.HomeResult{Categories: categories}, nil
	}
	seen := map[string]bool{}
	var items []tvbox.Vod
	for _, section := range feed.Sections {
		for _, card := range section.Cards {
			if card.ID == "" || seen[card.ID] {
				continue
			}
			seen[card.ID] = true
			items = append(items, catalogCardToVod(site, card))
		}
	}
	return &tvbox.HomeResult{Categories: categories, Items: items}, nil
}

func (b *TVBoxBackend) Category(ctx context.Context, site tvbox.Site, tid string, page int, filters map[string]string) (*tvbox.PageResult, error) {
	if page < 1 {
		page = 1
	}
	result, err := b.client.BrowseCatalog(ctx, BrowseQuery{
		Kind: strings.TrimSpace(tid), Area: strings.TrimSpace(filters["area"]),
		Year: strings.TrimSpace(filters["year"]), Sort: strings.TrimSpace(filters["sort"]),
		Genre: strings.TrimSpace(filters["genre"]), Page: page, Filters: filters,
	})
	if err != nil {
		return nil, err
	}
	return browsePageToTVBox(site, result, page), nil
}

func (b *TVBoxBackend) Search(ctx context.Context, site tvbox.Site, keyword string, page int) (*tvbox.PageResult, error) {
	if page < 1 {
		page = 1
	}
	result, err := b.client.BrowseCatalog(ctx, BrowseQuery{Query: strings.TrimSpace(keyword), Page: page})
	if err != nil {
		return nil, err
	}
	return browsePageToTVBox(site, result, page), nil
}

func (b *TVBoxBackend) Detail(ctx context.Context, site tvbox.Site, vodID string) (*tvbox.VodDetail, error) {
	detail, err := b.client.Detail(ctx, vodID)
	if err != nil {
		return nil, err
	}
	episodes, err := b.client.AllEpisodes(ctx, vodID)
	if err != nil && len(episodes) == 0 {
		if page, pageErr := b.client.Episodes(ctx, vodID, 0, 200); pageErr == nil {
			episodes = page.Episodes
		} else {
			return nil, err
		}
	}
	vod := catalogCardToVod(site, detail.Card)
	if vod.ID == "" {
		vod.ID = vodID
	}
	if detail.Description != "" {
		vod.Content = detail.Description
	}
	if detail.EpisodeProgressText != "" && vod.Remarks == "" {
		vod.Remarks = detail.EpisodeProgressText
	}
	route := tvbox.PlayRoute{Flag: firstNonEmpty(site.Name, tvbox.BuiltinDongpianName)}
	for index, episode := range episodes {
		token := firstNonEmpty(episode.Token, episode.ID)
		if token == "" {
			continue
		}
		name := strings.TrimSpace(episode.Title)
		if name == "" {
			number := episode.Number
			if number <= 0 {
				number = index + 1
			}
			name = fmt.Sprintf("第%d集", number)
		}
		route.Episodes = append(route.Episodes, tvbox.Episode{Name: name, URL: token, Index: index, Number: episode.Number})
	}
	catalog := &tvbox.VodDetail{Vod: vod, Routes: []tvbox.PlayRoute{route}}
	tvbox.FilterVariety(catalog)
	if len(catalog.Routes) == 0 {
		return catalog, nil
	}
	route = catalog.Routes[0]
	var routes []tvbox.PlayRoute
	if len(route.Episodes) > 0 {
		menu, menuErr := b.client.ResolveEpisode(ctx, route.Episodes[0].URL)
		if menuErr == nil {
			for _, line := range menu.Lines {
				tier := lineTierOf(line)
				if tier == tierUnavailable || line.URL == "" {
					continue
				}
				pref := firstNonEmpty(line.ProviderID, line.Label, line.ID)
				label := firstNonEmpty(line.Label, pref)
				if tier == tierOfficial {
					pref = firstNonEmpty(line.Label, line.ProviderID, line.ID)
					if line.Quality != "" && !strings.Contains(label, line.Quality) {
						label += " " + line.Quality
					}
				}
				if pref == "" {
					continue
				}
				next := route
				next.Flag = label
				next.Origin = &tvbox.RouteOrigin{Site: site, Flag: pref, Provider: line.ProviderID, Official: tier == tierOfficial, Watermark: tier == tierWatermarkDirect}
				routes = append(routes, next)
			}
		}
		if len(routes) == 0 {
			routes = append(routes, route)
		} else {
			routes = tvbox.RankRoutes(routes)
		}
	}
	return &tvbox.VodDetail{Vod: vod, Routes: routes}, nil
}

func (b *TVBoxBackend) Play(ctx context.Context, site tvbox.Site, flag, episodeToken string) (*tvbox.PlayResult, error) {
	if flag == site.Name || flag == tvbox.BuiltinDongpianName {
		flag = ""
	}
	stream, err := b.client.ResolvePlayable(ctx, episodeToken, flag)
	if err != nil {
		return nil, err
	}
	if flag != "" && stream.ProviderID != "" && !strings.EqualFold(flag, stream.ProviderID) &&
		!strings.EqualFold(flag, stream.Label) && !strings.EqualFold(flag, stream.LineID) {
		return nil, tvbox.ErrNoPlayableURL
	}
	if strings.TrimSpace(stream.StreamURL) == "" {
		return nil, tvbox.ErrNoPlayableURL
	}
	return &tvbox.PlayResult{URL: stream.StreamURL, Headers: stream.Headers, Format: stream.URLKind, RouteFlags: dongpianFlags(stream.Lines)}, nil
}

func (b *TVBoxBackend) EpisodeFlags(ctx context.Context, token string) map[string]bool {
	menu, err := b.client.ResolveEpisode(ctx, token)
	if err != nil {
		return nil
	}
	return dongpianFlags(menu.Lines)
}

func dongpianFlags(lines []LineOption) map[string]bool {
	if len(lines) == 0 {
		return nil
	}
	flags := map[string]bool{}
	for _, line := range lines {
		if line.URL == "" || lineTierOf(line) == tierUnavailable {
			continue
		}
		key := firstNonEmpty(line.ProviderID, line.Label, line.ID)
		if lineTierOf(line) == tierOfficial {
			key = firstNonEmpty(line.Label, line.ProviderID, line.ID)
		}
		flags[key] = true
	}
	return flags
}

func browsePageToTVBox(site tvbox.Site, result BrowsePage, page int) *tvbox.PageResult {
	items := make([]tvbox.Vod, 0, len(result.Cards))
	for _, card := range result.Cards {
		items = append(items, catalogCardToVod(site, card))
	}
	pageCount := page
	if result.HasMore {
		pageCount = page + 1
	}
	return &tvbox.PageResult{Items: items, Page: page, PageCount: pageCount, Total: len(items), HasMore: result.HasMore}
}

func catalogCardToVod(site tvbox.Site, card CatalogCard) tvbox.Vod {
	year := ""
	if card.Year > 0 {
		year = strconv.Itoa(card.Year)
	}
	return tvbox.Vod{
		SiteKey: site.Key, SiteName: firstNonEmpty(site.Name, tvbox.BuiltinDongpianName),
		ID: card.ID, Title: card.Title, CoverURL: firstNonEmpty(card.PosterURL, card.BackdropURL),
		Remarks: card.Remarks, TypeName: strings.Join(card.Genres, " / "), Year: year,
		Area: card.Area, Lang: card.Language, Score: card.Score,
		Actor: strings.Join(card.Actors, " / "), Director: strings.Join(card.Directors, " / "),
		Content: card.Description,
	}
}
