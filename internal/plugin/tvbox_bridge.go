package plugin

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"douyin/internal/tvbox"
)

// dongpianTVBoxBridge adapts the built-in Dongpian plugin instance to
// tvbox.PluginSiteBackend so Dongpian works as a first-class built-in site
// inside MyTV on both desktop and Android TV.
type dongpianTVBoxBridge struct {
	open func() (Instance, error)
}

// NewDongpianTVBoxBridge returns a tvbox.PluginSiteBackend backed by the
// built-in Dongpian plugin in reg.
func NewDongpianTVBoxBridge(reg *Registry) tvbox.PluginSiteBackend {
	return &dongpianTVBoxBridge{
		open: func() (Instance, error) {
			if reg == nil {
				return nil, errors.New("tvbox: 懂片帝插件注册表未初始化")
			}
			return reg.Open(tvbox.BuiltinDongpianKey)
		},
	}
}

func (b *dongpianTVBoxBridge) Home(ctx context.Context, site tvbox.Site) (*tvbox.HomeResult, error) {
	inst, err := b.open()
	if err != nil {
		return nil, err
	}
	m := inst.Manifest()
	cats := dongpianCategories(m)
	feed, err := inst.HomeFeed(ctx, "")
	if err != nil {
		// Return categories even if the home feed temporarily fails so the user
		// can still switch categories or search.
		if len(cats) > 0 {
			return &tvbox.HomeResult{Categories: cats}, nil
		}
		return nil, err
	}
	seen := make(map[string]struct{})
	var items []tvbox.Vod
	for _, sec := range feed.Sections {
		for _, c := range sec.Cards {
			if c.ID == "" {
				continue
			}
			if _, dup := seen[c.ID]; dup {
				continue
			}
			seen[c.ID] = struct{}{}
			items = append(items, catalogCardToVod(site, c))
		}
	}
	return &tvbox.HomeResult{Categories: cats, Items: items}, nil
}

func (b *dongpianTVBoxBridge) Category(ctx context.Context, site tvbox.Site, tid string, page int, filters map[string]string) (*tvbox.PageResult, error) {
	inst, err := b.open()
	if err != nil {
		return nil, err
	}
	if page < 1 {
		page = 1
	}
	q := BrowseQuery{
		Kind:    strings.TrimSpace(tid),
		Area:    strings.TrimSpace(filters["area"]),
		Year:    strings.TrimSpace(filters["year"]),
		Sort:    strings.TrimSpace(filters["sort"]),
		Genre:   strings.TrimSpace(filters["genre"]),
		Page:    page,
		Filters: filters,
	}
	res, err := inst.BrowseCatalog(ctx, q)
	if err != nil {
		return nil, err
	}
	return browsePageToTVBox(site, res, page), nil
}

func (b *dongpianTVBoxBridge) Search(ctx context.Context, site tvbox.Site, keyword string, page int) (*tvbox.PageResult, error) {
	inst, err := b.open()
	if err != nil {
		return nil, err
	}
	if page < 1 {
		page = 1
	}
	res, err := inst.BrowseCatalog(ctx, BrowseQuery{
		Query: strings.TrimSpace(keyword),
		Page:  page,
	})
	if err != nil {
		return nil, err
	}
	return browsePageToTVBox(site, res, page), nil
}

func (b *dongpianTVBoxBridge) Detail(ctx context.Context, site tvbox.Site, vodID string) (*tvbox.VodDetail, error) {
	inst, err := b.open()
	if err != nil {
		return nil, err
	}
	detail, err := inst.Detail(ctx, vodID)
	if err != nil {
		return nil, err
	}
	eps, err := inst.AllEpisodes(ctx, vodID)
	if err != nil && len(eps) == 0 {
		if page, pageErr := inst.Episodes(ctx, vodID, 0, 200); pageErr == nil {
			eps = page.Episodes
		} else {
			return nil, err
		}
	}
	v := catalogCardToVod(site, detail.Card)
	if v.ID == "" {
		v.ID = vodID
	}
	if desc := strings.TrimSpace(detail.Description); desc != "" {
		v.Content = desc
	}
	if rem := strings.TrimSpace(detail.EpisodeProgressText); rem != "" && v.Remarks == "" {
		v.Remarks = rem
	}
	route := tvbox.PlayRoute{Flag: firstNonEmpty(site.Name, tvbox.BuiltinDongpianName)}
	for i, ep := range eps {
		token := strings.TrimSpace(ep.Token)
		if token == "" {
			token = strings.TrimSpace(ep.ID)
		}
		if token == "" {
			continue
		}
		name := strings.TrimSpace(ep.Title)
		if name == "" {
			if ep.Number > 0 {
				name = fmt.Sprintf("第%d集", ep.Number)
			} else {
				name = fmt.Sprintf("第%d集", i+1)
			}
		}
		route.Episodes = append(route.Episodes, tvbox.Episode{
			Name:   name,
			URL:    token,
			Index:  i,
			Number: ep.Number,
		})
	}
	catalog := &tvbox.VodDetail{Vod: v, Routes: []tvbox.PlayRoute{route}}
	tvbox.FilterVariety(catalog)
	if len(catalog.Routes) == 0 {
		return catalog, nil
	}
	route = catalog.Routes[0]
	var routes []tvbox.PlayRoute
	if len(route.Episodes) > 0 {
		// Discover providers once. Tickets and episode-specific line IDs must
		// never be reused across episodes.
		menu, menuErr := inst.ResolveEpisode(ctx, route.Episodes[0].URL)
		if menuErr == nil {
			for _, l := range menu.Lines {
				tier := dongpianLineTier(l)
				if tier == unavailable || l.URL == "" {
					continue
				}
				pref := firstNonEmpty(l.ProviderID, l.Label, l.ID)
				label := firstNonEmpty(l.Label, pref)
				if tier == official {
					pref = firstNonEmpty(l.Label, l.ProviderID, l.ID)
					if l.Quality != "" && !strings.Contains(label, l.Quality) {
						label += " " + l.Quality
					}
				}
				if pref == "" {
					continue
				}
				r := route
				r.Flag = label
				r.Origin = &tvbox.RouteOrigin{Site: site, Flag: pref, Provider: l.ProviderID, Official: tier == official, Watermark: tier == watermarkDirect}
				routes = append(routes, r)
			}
		}
		if len(routes) == 0 {
			routes = append(routes, route)
		} else {
			routes = tvbox.RankRoutes(routes)
		}
	}
	return &tvbox.VodDetail{Vod: v, Routes: routes}, nil
}

func (b *dongpianTVBoxBridge) Play(ctx context.Context, site tvbox.Site, flag string, epURL string) (*tvbox.PlayResult, error) {
	inst, err := b.open()
	if err != nil {
		return nil, err
	}
	if flag == site.Name || flag == tvbox.BuiltinDongpianName {
		flag = ""
	}
	stream, err := inst.ResolvePlayable(ctx, epURL, flag)
	if err != nil {
		return nil, err
	}
	// A plugin can silently fall back to another provider. Let the shared
	// route order choose the next source instead.
	if flag != "" && stream.ProviderID != "" && !strings.EqualFold(flag, stream.ProviderID) && !strings.EqualFold(flag, stream.Label) {
		return nil, tvbox.ErrNoPlayableURL
	}
	if strings.TrimSpace(stream.StreamURL) == "" {
		return nil, tvbox.ErrNoPlayableURL
	}
	return &tvbox.PlayResult{
		URL:         stream.StreamURL,
		Headers:     stream.Headers,
		Format:      stream.URLKind,
		PluginFlags: dongpianFlags(stream.Lines),
	}, nil
}

func dongpianFlags(lines []LineOption) map[string]bool {
	if len(lines) == 0 {
		return nil
	}
	flags := map[string]bool{}
	for _, l := range lines {
		if l.URL == "" || dongpianLineTier(l) == unavailable {
			continue
		}
		key := firstNonEmpty(l.ProviderID, l.Label, l.ID)
		if dongpianLineTier(l) == official {
			key = firstNonEmpty(l.Label, l.ProviderID, l.ID)
		}
		flags[key] = true
	}
	return flags
}

func (b *dongpianTVBoxBridge) EpisodeFlags(ctx context.Context, token string) map[string]bool {
	inst, err := b.open()
	if err != nil {
		return nil
	}
	menu, err := inst.ResolveEpisode(ctx, token)
	if err != nil {
		return nil
	}
	return dongpianFlags(menu.Lines)
}

func dongpianCategories(m Manifest) []tvbox.Category {
	var filters []tvbox.Filter
	for _, fg := range m.CatalogFilters {
		if fg.Key == "kind" {
			continue
		}
		tf := tvbox.Filter{Key: fg.Key, Name: fg.Label}
		for _, opt := range fg.Options {
			tf.Options = append(tf.Options, tvbox.FilterOption{Name: opt.Label, Value: opt.Value})
		}
		filters = append(filters, tf)
	}
	var cats []tvbox.Category
	for _, fg := range m.CatalogFilters {
		if fg.Key != "kind" {
			continue
		}
		for _, opt := range fg.Options {
			if strings.TrimSpace(opt.Value) == "" {
				continue
			}
			cats = append(cats, tvbox.Category{
				ID:      opt.Value,
				Name:    opt.Label,
				Filters: filters,
			})
		}
	}
	if len(cats) == 0 {
		cats = []tvbox.Category{
			{ID: "movie", Name: "电影", Filters: filters},
			{ID: "series", Name: "剧集", Filters: filters},
			{ID: "anime", Name: "动漫", Filters: filters},
			{ID: "variety", Name: "综艺", Filters: filters},
			{ID: "short_drama", Name: "短剧", Filters: filters},
		}
	}
	return cats
}

func browsePageToTVBox(site tvbox.Site, res BrowsePage, page int) *tvbox.PageResult {
	items := make([]tvbox.Vod, 0, len(res.Cards))
	for _, c := range res.Cards {
		items = append(items, catalogCardToVod(site, c))
	}
	pageCount := page
	if res.HasMore {
		pageCount = page + 1
	}
	return &tvbox.PageResult{
		Items:     items,
		Page:      page,
		PageCount: pageCount,
		Total:     len(items),
		HasMore:   res.HasMore,
	}
}

func catalogCardToVod(site tvbox.Site, c CatalogCard) tvbox.Vod {
	year := ""
	if c.Year > 0 {
		year = strconv.Itoa(c.Year)
	}
	return tvbox.Vod{
		SiteKey:  site.Key,
		SiteName: firstNonEmpty(site.Name, tvbox.BuiltinDongpianName),
		ID:       c.ID,
		Title:    c.Title,
		CoverURL: firstNonEmpty(c.PosterURL, c.BackdropURL),
		Remarks:  c.Remarks,
		TypeName: strings.Join(c.Genres, " / "),
		Year:     year,
		Area:     c.Area,
		Lang:     c.Language,
		Score:    c.Score,
		Actor:    strings.Join(c.Actors, " / "),
		Director: strings.Join(c.Directors, " / "),
		Content:  c.Description,
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
