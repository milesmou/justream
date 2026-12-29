package tvbox

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// RouteOrigin keeps the protocol flag separate from the visible menu name.
type RouteOrigin struct {
	Site                Site
	Flag, Provider      string
	Official, Watermark bool
}

func (r PlayRoute) PlaybackSource(site Site) (Site, string) {
	if r.Origin != nil {
		return r.Origin.Site, r.Origin.Flag
	}
	return site, r.Flag
}

// Check only the selected episode, even when a season has hundreds of entries.
// Dongpian playback normally returns the menu itself. When playing a CMS link,
// fetch the corresponding Dongpian menu once, without resolving any tickets.
func CheckEpisodeMenu(ctx context.Context, svc Service, routes []PlayRoute, index int, res *PlayResult) {
	if res == nil || res.RouteFlags != nil {
		return
	}
	reader, ok := svc.(episodeFlagReader)
	if !ok {
		return
	}
	for _, r := range routes {
		if r.Origin == nil || !r.HasEpisode(index) {
			continue
		}
		site, _ := r.EpisodeSource(r.Origin.Site, index)
		if IsBuiltinDongpianSite(site) {
			child, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
			defer cancel()
			res.RouteFlags = reader.EpisodeFlags(child, r.Episodes[index].URL)
			return
		}
	}
}

func (r PlayRoute) ListedFor(index int, res *PlayResult) bool {
	if r.Origin == nil {
		return true
	}
	if !r.HasEpisode(index) {
		return false
	}
	site, flag := r.EpisodeSource(r.Origin.Site, index)
	return !IsBuiltinDongpianSite(site) || res == nil || res.RouteFlags == nil || res.RouteFlags[flag]
}

func providerKey(name string) string {
	k := strings.ToLower(strings.TrimSpace(name))
	for _, suffix := range []string{"m3u8", "资源网", "资源"} {
		k = strings.TrimSuffix(k, suffix)
	}
	switch k {
	case "非凡", "ff", "ffzy":
		return "ffzy"
	case "最大", "zuid", "zuidazy", "zuida":
		return "zuida"
	case "电影天堂", "dyttzy", "dytt":
		return "dytt"
	case "猫眼", "myzy", "maoyan":
		return "maoyan"
	case "暴风", "bf", "bfzy":
		return "bfzy"
	case "爱奇艺", "aqy", "aqyzy", "iqiyizy", "iqiyi":
		return "iqiyi"
	case "360", "360zy", "zy360":
		return "zy360"
	case "1080", "1080zy", "1080zyk":
		return "1080zyk"
	case "量子", "liangzi", "lzzy", "lz":
		return "liangzi"
	case "如意", "ryzy", "ry", "ruyi":
		return "ruyi"
	case "优质", "yzzy", "yz":
		return "yzzy"
	case "mg", "mgzy":
		return "mgzy"
	}
	return ""
}

var providerOrder = map[string]int{"mgzy": 1, "ffzy": 3, "zuida": 4, "dytt": 5, "maoyan": 6, "bfzy": 7, "iqiyi": 8, "zy360": 9, "1080zyk": 10, "ruyi": 11, "yzzy": 12}

// RankRoutes deduplicates collection providers, never distinct official lines.
// Prefer a complete episode list, then native CMS playback on equal coverage.
func RankRoutes(routes []PlayRoute) []PlayRoute {
	type candidate struct {
		route PlayRoute
		rank  int
	}
	var list []candidate
	seen := map[string]int{}
	for _, r := range routes {
		if len(r.Episodes) == 0 {
			continue
		}
		o := r.Origin
		rank, key := 2, ""
		if o != nil {
			key = firstNonEmpty(providerKey(o.Provider), providerKey(r.Flag))
			if key == "" {
				key = strings.ToLower(strings.TrimSpace(o.Provider))
			}
			if n, ok := providerOrder[key]; ok {
				rank = n
			}
			if o.Official {
				rank, key = 0, ""
			}
			if o.Watermark {
				rank = 100
			}
		}
		if key != "" {
			if i, ok := seen[key]; ok {
				old := list[i].route
				if r.Unified && old.Unified && len(r.Episodes) == len(old.Episodes) {
					if old.Origin.Site.Type == SiteBuiltin && o.Site.Type != SiteBuiltin {
						old, r = r, old
					}
					for j, ep := range r.Episodes {
						if ep.URL != "" && (old.Episodes[j].URL == "" || IsDirectMediaURL(ep.URL) && !IsDirectMediaURL(old.Episodes[j].URL)) {
							if ep.Origin == nil {
								ep.Origin = r.Origin
							}
							old.Episodes[j] = ep
						}
					}
					list[i].route = old
					continue
				}
				native := old.Origin.Site.Type == SiteBuiltin && o.Site.Type != SiteBuiltin
				if len(r.Episodes) > len(old.Episodes) || (len(r.Episodes) == len(old.Episodes) && native) {
					list[i] = candidate{supplementEpisodes(r, old), rank}
				} else {
					list[i].route = supplementEpisodes(old, r)
				}
				continue
			}
			seen[key] = len(list)
		}
		list = append(list, candidate{r, rank})
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].rank < list[j].rank })
	out := make([]PlayRoute, 0, len(list))
	names := map[string]int{}
	for _, c := range list {
		r := c.route
		names[r.Flag]++
		if n := names[r.Flag]; n > 1 {
			r.Flag += " #" + strconv.Itoa(n)
		}
		out = append(out, r)
	}
	return out
}

type DetailSource struct {
	Site Site
	ID   string
}

// CollectionSources leaves interactive spiders and drives in the site picker.
func CollectionSources(hits []Vod, sites []Site, lead Vod) []DetailSource {
	var out []DetailSource
	for _, v := range hits {
		if v.ID == "" || v.Folder || v.Action != "" || lead.Year != "" && v.Year != "" && v.Year != lead.Year {
			continue
		}
		for _, s := range sites {
			if s.Key != v.SiteKey || !(s.Type == SiteBuiltin || s.Type == SiteCMSJSON || s.Type == SiteCMSXML) {
				continue
			}
			if v.SiteKey == lead.SiteKey && v.ID == lead.ID {
				out = append([]DetailSource{{s, v.ID}}, out...)
			} else {
				out = append(out, DetailSource{s, v.ID})
			}
			break
		}
	}
	if len(out) < 2 || out[0].Site.Key != lead.SiteKey || out[0].ID != lead.ID {
		return nil
	}
	return out
}

// CompleteDongpianDetail also handles openings from the catalog or history,
// where no aggregated search result is available. Reuse the loaded detail.
func CompleteDongpianDetail(ctx context.Context, svc Service, site Site, id string, d *VodDetail, sites []Site) *VodDetail {
	if d == nil || !IsBuiltinDongpianSite(site) || d.Vod.Title == "" {
		return d
	}
	var cms []Site
	for _, s := range sites {
		if (s.Type == SiteCMSJSON || s.Type == SiteCMSXML) && s.CanSearch() {
			cms = append(cms, s)
		}
	}
	if len(cms) == 0 {
		return d
	}
	lookup, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	hits := svc.SearchSites(lookup, cms, d.Vod.Title, nil)
	lead := d.Vod
	lead.SiteKey, lead.ID = site.Key, id
	for _, group := range MergeSearchHits(lead.Title, hits) {
		if group.Key != NormalizeTitle(lead.Title) {
			continue
		}
		sources := CollectionSources(append([]Vod{lead}, group.Hits...), append([]Site{site}, cms...), lead)
		if len(sources) == 0 {
			break
		}
		combined, err := MergedDetail(ctx, func(ctx context.Context, s Site, v string) (*VodDetail, error) {
			if s.Key == site.Key {
				return d, nil
			}
			return svc.Detail(ctx, s, v)
		}, sources)
		if err == nil {
			return combined
		}
	}
	return d
}

type detailLoader func(context.Context, Site, string) (*VodDetail, error)

// MergedDetail loads in parallel while preserving input order for ties.
func MergedDetail(ctx context.Context, load detailLoader, sources []DetailSource) (*VodDetail, error) {
	if len(sources) == 0 {
		return nil, ErrNoPlayableURL
	}
	details := make([]*VodDetail, len(sources))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 6)
	var primaryErr error
	for i, src := range sources {
		wg.Go(func() {
			child, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-child.Done():
				return
			}
			d, err := load(child, src.Site, src.ID)
			if err == nil {
				details[i] = d
			} else if i == 0 {
				primaryErr = err
			}
		})
	}
	wg.Wait()
	var out VodDetail
	for i, d := range details {
		if d == nil {
			continue
		}
		site := sources[i].Site
		if out.Vod.Title == "" {
			out.Vod = d.Vod
		}
		for _, r := range d.Routes {
			if r.Origin == nil {
				key := firstNonEmpty(providerKey(r.Flag), providerKey(site.Key), providerKey(site.Name))
				if key == "" && len(d.Routes) == 1 {
					key = site.Key
				}
				r.Origin = &RouteOrigin{Site: site, Flag: r.Flag, Provider: key}
				if site.Type != SiteBuiltin {
					if len(d.Routes) > 1 && key == "" {
						r.Flag = site.Name + " · " + r.Flag
					} else {
						r.Flag = firstNonEmpty(site.Name, r.Flag, site.Key)
					}
				}
			}
			out.Routes = append(out.Routes, r)
		}
	}
	FilterVariety(&out)
	alignEpisodes(out.Routes)
	out.Routes = RankRoutes(out.Routes)
	if len(out.Routes) == 0 {
		if primaryErr != nil {
			return nil, primaryErr
		}
		return nil, ErrNoPlayableURL
	}
	out.Vod.SiteKey, out.Vod.SiteName, out.Vod.ID = sources[0].Site.Key, sources[0].Site.Name, sources[0].ID
	return &out, nil
}
