package tvbox

import (
	"context"
	"strings"
)

const (
	// BuiltinDongpianKey is the stable TVBox site key for the built-in Dongpian source.
	BuiltinDongpianKey = "dongpian"
	// BuiltinDongpianName is the display name shown in MyTV site pickers and search hits.
	BuiltinDongpianName = "懂片帝"
	// BuiltinDongpianAPI is the virtual protocol URL for the built-in Dongpian source.
	BuiltinDongpianAPI       = "builtin://dongpian"
	legacyBuiltinDongpianAPI = "plugin://dongpian"

	// BuiltinAcFunKey is the stable TVBox site key for the built-in AcFun official free source.
	BuiltinAcFunKey = "acfun"
	// BuiltinAcFunName is the display name shown in MyTV site pickers and search hits.
	BuiltinAcFunName = "AcFun"
	// BuiltinAcFunAPI is the virtual protocol URL for the built-in AcFun source.
	BuiltinAcFunAPI = "builtin://acfun"
)

// BuiltinSiteBackend serves compiled-in virtual sites such as Dongpian or AcFun.
type BuiltinSiteBackend interface {
	Home(ctx context.Context, site Site) (*HomeResult, error)
	Category(ctx context.Context, site Site, tid string, page int, filters map[string]string) (*PageResult, error)
	Search(ctx context.Context, site Site, keyword string, page int) (*PageResult, error)
	Detail(ctx context.Context, site Site, vodID string) (*VodDetail, error)
	Play(ctx context.Context, site Site, flag, epURL string) (*PlayResult, error)
}

// BuiltinDongpianSite returns the virtual Site descriptor for the built-in Dongpian source.
func BuiltinDongpianSite() Site {
	return Site{
		Key:         BuiltinDongpianKey,
		Name:        BuiltinDongpianName,
		Type:        SiteBuiltin,
		API:         BuiltinDongpianAPI,
		Searchable:  1,
		QuickSearch: 1,
		Filterable:  1,
		Changeable:  1,
	}
}

// BuiltinAcFunSite returns the virtual Site descriptor for the built-in AcFun free source.
func BuiltinAcFunSite() Site {
	return Site{
		Key:         BuiltinAcFunKey,
		Name:        BuiltinAcFunName,
		Type:        SiteBuiltin,
		API:         BuiltinAcFunAPI,
		Searchable:  1,
		QuickSearch: 1,
		Filterable:  1,
		Changeable:  1,
	}
}

// IsBuiltinSite reports whether s is a compiled-in virtual site.
func IsBuiltinSite(s Site) bool {
	return s.Type == SiteBuiltin
}

// IsBuiltinDongpianSite reports whether s refers to the built-in Dongpian source.
func IsBuiltinDongpianSite(s Site) bool {
	return s.Type == SiteBuiltin && (strings.EqualFold(strings.TrimSpace(s.Key), BuiltinDongpianKey) ||
		strings.EqualFold(strings.TrimSpace(s.API), BuiltinDongpianAPI) ||
		strings.EqualFold(strings.TrimSpace(s.API), legacyBuiltinDongpianAPI))
}

// IsBuiltinAcFunSite reports whether s refers to the built-in AcFun source.
func IsBuiltinAcFunSite(s Site) bool {
	return s.Type == SiteBuiltin && (strings.EqualFold(strings.TrimSpace(s.Key), BuiltinAcFunKey) ||
		strings.EqualFold(strings.TrimSpace(s.API), BuiltinAcFunAPI))
}

func sameBuiltinSite(a, b Site) bool {
	ak, bk := strings.TrimSpace(a.Key), strings.TrimSpace(b.Key)
	if ak != "" && bk != "" && strings.EqualFold(ak, bk) {
		return true
	}
	if IsBuiltinDongpianSite(a) && IsBuiltinDongpianSite(b) {
		return true
	}
	aa, ba := strings.TrimSpace(a.API), strings.TrimSpace(b.API)
	return a.Type == SiteBuiltin && b.Type == SiteBuiltin && aa != "" && ba != "" && strings.EqualFold(aa, ba)
}

// EnsureBuiltinSites prepends sites not already present in cfg.Sites while
// keeping their registration order.
func EnsureBuiltinSites(cfg *LoadedConfig, sites []Site) {
	if cfg == nil || len(sites) == 0 {
		return
	}
	var add []Site
	for _, want := range sites {
		if strings.TrimSpace(want.Key) == "" {
			continue
		}
		want.Type = SiteBuiltin
		exists := false
		for _, cur := range cfg.Sites {
			if sameBuiltinSite(cur, want) {
				exists = true
				break
			}
		}
		if !exists {
			add = append(add, want)
		}
	}
	if len(add) == 0 {
		return
	}
	cfg.Sites = append(add, cfg.Sites...)
	cfg.Diag.TotalSites += len(add)
	cfg.Diag.SupportedSites += len(add)
}

// EnsureBuiltinDongpianSite prepends BuiltinDongpianSite to cfg.Sites when not
// already present so Dongpian is available in every MyTV subscription.
func EnsureBuiltinDongpianSite(cfg *LoadedConfig) {
	EnsureBuiltinSites(cfg, []Site{BuiltinDongpianSite()})
}

// BuiltinDongpianOnlyConfig returns a LoadedConfig containing only the built-in
// Dongpian site, used when no TVBox subscription is configured.
func BuiltinDongpianOnlyConfig() *LoadedConfig {
	dp := BuiltinDongpianSite()
	return &LoadedConfig{
		SourceURL: BuiltinDongpianAPI,
		Sites:     []Site{dp},
		Diag: LoadDiagnostics{
			TotalSites:     1,
			SupportedSites: 1,
		},
	}
}

// RegisterBuiltinBackend registers or unregisters a compiled-in virtual site
// backend by site key. Passing b == nil removes the site.
func (c *Client) RegisterBuiltinBackend(site Site, b BuiltinSiteBackend) {
	key := strings.ToLower(strings.TrimSpace(site.Key))
	if key == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if b == nil {
		if c.builtinBackends != nil {
			delete(c.builtinBackends, key)
		}
		out := c.builtinSites[:0]
		for _, existing := range c.builtinSites {
			if !strings.EqualFold(strings.TrimSpace(existing.Key), key) {
				out = append(out, existing)
			}
		}
		c.builtinSites = out
		return
	}
	site.Type = SiteBuiltin
	if c.builtinBackends == nil {
		c.builtinBackends = map[string]BuiltinSiteBackend{}
	}
	c.builtinBackends[key] = b
	for i, existing := range c.builtinSites {
		if strings.EqualFold(strings.TrimSpace(existing.Key), key) {
			c.builtinSites[i] = site
			return
		}
	}
	c.builtinSites = append(c.builtinSites, site)
}

// SetBuiltinBackend registers the default Dongpian compiled-in site backend.
// Kept for backwards compatibility; use RegisterBuiltinBackend for multiple sites.
func (c *Client) SetBuiltinBackend(b BuiltinSiteBackend) {
	c.RegisterBuiltinBackend(BuiltinDongpianSite(), b)
}

// BuiltinSites returns a copy of all registered compiled-in virtual sites.
func (c *Client) BuiltinSites() []Site {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if len(c.builtinSites) == 0 {
		return nil
	}
	out := make([]Site, len(c.builtinSites))
	copy(out, c.builtinSites)
	return out
}

// BuiltinOnlyConfig returns a LoadedConfig containing all registered compiled-in
// sites, used when no external TVBox subscription is active.
func (c *Client) BuiltinOnlyConfig() *LoadedConfig {
	sites := c.BuiltinSites()
	if len(sites) == 0 {
		return nil
	}
	return &LoadedConfig{
		SourceURL: sites[0].API,
		Sites:     sites,
		Diag: LoadDiagnostics{
			TotalSites:     len(sites),
			SupportedSites: len(sites),
		},
	}
}

func (c *Client) builtinBackendFor(site Site) BuiltinSiteBackend {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if len(c.builtinBackends) == 0 {
		return nil
	}
	if key := strings.ToLower(strings.TrimSpace(site.Key)); key != "" {
		if b, ok := c.builtinBackends[key]; ok {
			return b
		}
	}
	if IsBuiltinDongpianSite(site) {
		if b, ok := c.builtinBackends[BuiltinDongpianKey]; ok {
			return b
		}
	}
	if api := strings.TrimSpace(site.API); api != "" {
		for _, registered := range c.builtinSites {
			if strings.EqualFold(strings.TrimSpace(registered.API), api) {
				if b, ok := c.builtinBackends[strings.ToLower(strings.TrimSpace(registered.Key))]; ok {
					return b
				}
			}
		}
	}
	return nil
}

type episodeFlagReader interface {
	EpisodeFlags(context.Context, string) map[string]bool
}

func (c *Client) EpisodeFlags(ctx context.Context, token string) map[string]bool {
	c.mu.RLock()
	var readers []episodeFlagReader
	if dp, ok := c.builtinBackends[BuiltinDongpianKey].(episodeFlagReader); ok {
		readers = append(readers, dp)
	}
	for _, s := range c.builtinSites {
		key := strings.ToLower(strings.TrimSpace(s.Key))
		if key == BuiltinDongpianKey {
			continue
		}
		if r, ok := c.builtinBackends[key].(episodeFlagReader); ok {
			readers = append(readers, r)
		}
	}
	c.mu.RUnlock()
	for _, r := range readers {
		if flags := r.EpisodeFlags(ctx, token); flags != nil {
			return flags
		}
	}
	return nil
}

// HasBuiltinBackend reports whether at least one BuiltinSiteBackend is registered.
func (c *Client) HasBuiltinBackend() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.builtinBackends) > 0
}
