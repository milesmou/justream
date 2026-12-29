package acfun

import (
	"context"
	"errors"
	"strings"

	"douyin/internal/tvbox"
)

// TVBoxBackend adapts AcFun's official free VOD catalog into MyTV's
// tvbox.BuiltinSiteBackend interface.
type TVBoxBackend struct {
	client *Client
}

// NewTVBoxBackend builds a MyTV built-in site backend backed by client.
func NewTVBoxBackend(client *Client) *TVBoxBackend {
	return &TVBoxBackend{client: client}
}

func acfunCategories() []tvbox.Category {
	filters := []tvbox.Filter{
		{Key: "sort", Name: "排序", Options: []tvbox.FilterOption{
			{Name: "最近更新", Value: "11"},
			{Name: "推荐", Value: "12"},
		}},
		{Key: "status", Name: "状态", Options: []tvbox.FilterOption{
			{Name: "全部", Value: "20"},
			{Name: "连载中", Value: "21"},
			{Name: "已完结", Value: "22"},
		}},
		{Key: "year", Name: "年份", Options: []tvbox.FilterOption{
			{Name: "全部", Value: "40"},
			{Name: "2026", Value: "55"},
			{Name: "2025", Value: "56"},
			{Name: "更早", Value: "57"},
		}},
	}
	return []tvbox.Category{
		{ID: "60", Name: "全部", Filters: filters},
		{ID: "61", Name: "番剧", Filters: filters},
		{ID: "62", Name: "电视剧", Filters: filters},
		{ID: "63", Name: "真人短剧", Filters: filters},
		{ID: "64", Name: "漫剧", Filters: filters},
	}
}

func (b *TVBoxBackend) Home(ctx context.Context, site tvbox.Site) (*tvbox.HomeResult, error) {
	if b == nil || b.client == nil {
		return nil, errors.New("acfun: client not initialized")
	}
	categories := acfunCategories()
	page, err := b.client.List(ctx, "60", 1, nil)
	if err != nil {
		return &tvbox.HomeResult{Categories: categories}, nil
	}
	return &tvbox.HomeResult{
		Categories: categories,
		Items:      catalogItemsToVods(site, page.Items),
	}, nil
}

func (b *TVBoxBackend) Category(ctx context.Context, site tvbox.Site, tid string, page int, filters map[string]string) (*tvbox.PageResult, error) {
	if b == nil || b.client == nil {
		return nil, errors.New("acfun: client not initialized")
	}
	if page < 1 {
		page = 1
	}
	res, err := b.client.List(ctx, strings.TrimSpace(tid), page, filters)
	if err != nil {
		return nil, err
	}
	return listPageToTVBox(site, res), nil
}

func (b *TVBoxBackend) Search(ctx context.Context, site tvbox.Site, keyword string, page int) (*tvbox.PageResult, error) {
	if b == nil || b.client == nil {
		return nil, errors.New("acfun: client not initialized")
	}
	if page < 1 {
		page = 1
	}
	res, err := b.client.Search(ctx, keyword, page)
	if err != nil {
		return nil, err
	}
	return listPageToTVBox(site, res), nil
}

func (b *TVBoxBackend) Detail(ctx context.Context, site tvbox.Site, vodID string) (*tvbox.VodDetail, error) {
	if b == nil || b.client == nil {
		return nil, errors.New("acfun: client not initialized")
	}
	detail, err := b.client.Detail(ctx, vodID)
	if err != nil {
		return nil, err
	}
	vod := catalogItemToVod(site, detail.Item)
	if vod.ID == "" {
		vod.ID = vodID
	}
	vod.Content = detail.Intro

	flagName := firstNonEmpty(site.Name, tvbox.BuiltinAcFunName) + " 官方"
	route := tvbox.PlayRoute{
		Flag: flagName,
		Origin: &tvbox.RouteOrigin{
			Site:     site,
			Flag:     flagName,
			Provider: tvbox.BuiltinAcFunKey,
			Official: true,
		},
	}
	for i, ep := range detail.Episodes {
		label := ep.Name
		if ep.Title != "" && ep.Title != ep.Name && !strings.Contains(ep.Name, ep.Title) && !isPlainNumber(ep.Title) {
			label = ep.Name + " " + ep.Title
		}
		route.Episodes = append(route.Episodes, tvbox.Episode{
			Name:  label,
			URL:   ep.Token,
			Index: i,
		})
	}
	return &tvbox.VodDetail{
		Vod:    vod,
		Routes: []tvbox.PlayRoute{route},
	}, nil
}

func (b *TVBoxBackend) Play(ctx context.Context, site tvbox.Site, flag, epURL string) (*tvbox.PlayResult, error) {
	if b == nil || b.client == nil {
		return nil, errors.New("acfun: client not initialized")
	}
	info, err := b.client.Play(ctx, epURL)
	if err != nil {
		return nil, err
	}
	if len(info.Streams) == 0 {
		return nil, tvbox.ErrNoPlayableURL
	}
	streams := make([]tvbox.PlayStream, 0, len(info.Streams))
	for _, v := range info.Streams {
		streams = append(streams, tvbox.PlayStream{
			Label: v.Label,
			URL:   v.URL,
		})
	}
	return &tvbox.PlayResult{
		URL:     info.Streams[0].URL,
		Streams: streams,
		Headers: info.Headers,
		Format:  "hls",
	}, nil
}

func listPageToTVBox(site tvbox.Site, res ListPage) *tvbox.PageResult {
	pageCount := res.Page
	if res.HasMore {
		pageCount = res.Page + 1
	} else if res.PageSize > 0 && res.Total > 0 {
		pageCount = (res.Total + res.PageSize - 1) / res.PageSize
	}
	return &tvbox.PageResult{
		Items:     catalogItemsToVods(site, res.Items),
		Page:      res.Page,
		PageCount: pageCount,
		Total:     res.Total,
		HasMore:   res.HasMore,
	}
}

func catalogItemsToVods(site tvbox.Site, items []CatalogItem) []tvbox.Vod {
	out := make([]tvbox.Vod, 0, len(items))
	for _, it := range items {
		out = append(out, catalogItemToVod(site, it))
	}
	return out
}

func catalogItemToVod(site tvbox.Site, item CatalogItem) tvbox.Vod {
	return tvbox.Vod{
		SiteKey:  site.Key,
		SiteName: firstNonEmpty(site.Name, tvbox.BuiltinAcFunName),
		ID:       item.ID,
		Title:    item.Title,
		CoverURL: item.Cover,
		Remarks:  item.Remarks,
		Area:     item.Area,
		Year:     item.Year,
	}
}

func isPlainNumber(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
