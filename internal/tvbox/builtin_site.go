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
)

// BuiltinSiteBackend serves compiled-in virtual sites such as Dongpian.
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

// IsBuiltinDongpianSite reports whether s refers to the built-in Dongpian source.
func IsBuiltinDongpianSite(s Site) bool {
	return s.Type == SiteBuiltin && (strings.EqualFold(strings.TrimSpace(s.Key), BuiltinDongpianKey) ||
		strings.EqualFold(strings.TrimSpace(s.API), BuiltinDongpianAPI) ||
		strings.EqualFold(strings.TrimSpace(s.API), legacyBuiltinDongpianAPI))
}

// EnsureBuiltinDongpianSite prepends BuiltinDongpianSite to cfg.Sites when not
// already present so Dongpian is available in every MyTV subscription.
func EnsureBuiltinDongpianSite(cfg *LoadedConfig) {
	if cfg == nil {
		return
	}
	for _, s := range cfg.Sites {
		if strings.EqualFold(strings.TrimSpace(s.Key), BuiltinDongpianKey) || IsBuiltinDongpianSite(s) {
			return
		}
	}
	dp := BuiltinDongpianSite()
	cfg.Sites = append([]Site{dp}, cfg.Sites...)
	cfg.Diag.TotalSites++
	cfg.Diag.SupportedSites++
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

// SetBuiltinBackend registers the backend that handles compiled-in sites.
func (c *Client) SetBuiltinBackend(b BuiltinSiteBackend) {
	c.mu.Lock()
	c.builtin = b
	c.mu.Unlock()
}

func (c *Client) builtinBackend() BuiltinSiteBackend {
	c.mu.RLock()
	b := c.builtin
	c.mu.RUnlock()
	return b
}

type episodeFlagReader interface {
	EpisodeFlags(context.Context, string) map[string]bool
}

func (c *Client) EpisodeFlags(ctx context.Context, token string) map[string]bool {
	if b, ok := c.builtinBackend().(episodeFlagReader); ok {
		return b.EpisodeFlags(ctx, token)
	}
	return nil
}

// HasBuiltinBackend reports whether a BuiltinSiteBackend has been registered.
func (c *Client) HasBuiltinBackend() bool {
	return c.builtinBackend() != nil
}
