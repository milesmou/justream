package tvbox

import "strings"

const (
	// BuiltinCineFlowURL is the virtual subscription URL for the built-in
	// MacCMS JSON source pack ported from CineFlow.
	BuiltinCineFlowURL = "builtin://cineflow"
	// BuiltinCineFlowName is the default display name when adding the pack.
	BuiltinCineFlowName = "CineFlow 内置源"
)

type builtinSiteSpec struct {
	key  string
	name string
	api  string
}

// cineFlowSpecs keeps working CineFlow MacCMS JSON sources whose intro/main frames
// have no hardcoded gambling watermarks (spliced ads are stripped by HLS FilterAds).
// Dead/403/500/bad-SSL entries (wujin, lzi, myzy) and watermarked sources (gszy, jszy,
// jyzy, etc.) stay excluded; ryzy and yzzy were added after live API and frame checks.
var cineFlowSpecs = []builtinSiteSpec{
	{key: "ffzy", name: "非凡资源", api: "http://ffzy5.tv/api.php/provide/vod"},
	{key: "lzzy", name: "量子资源", api: "https://cj.lziapi.com/api.php/provide/vod/"},
	{key: "bfzy", name: "暴风资源", api: "https://bfzyapi.com/api.php/provide/vod"},
	{key: "aqyzy", name: "爱奇艺资源", api: "https://iqiyizyapi.com/api.php/provide/vod/"},
	{key: "zy360", name: "360资源", api: "https://360zy.com/api.php/provide/vod"},
	{key: "1080zyk", name: "1080资源", api: "https://api.1080zyku.com/inc/apijson.php/"},
	{key: "dyttzy", name: "电影天堂", api: "http://caiji.dyttzyapi.com/api.php/provide/vod"},
	{key: "zuid", name: "最大资源", api: "https://api.zuidapi.com/api.php/provide/vod"},
	{key: "ryzy", name: "如意资源", api: "https://cj.rycjapi.com/api.php/provide/vod/"},
	{key: "yzzy", name: "优质资源", api: "https://api.yzzy-api.com/inc/apijson.php"},
}

func builtinSitesFromSpecs(specs []builtinSiteSpec) []Site {
	sites := make([]Site, len(specs))
	for i, spec := range specs {
		sites[i] = Site{
			Key:         spec.key,
			Name:        spec.name,
			Type:        SiteCMSJSON,
			API:         spec.api,
			Searchable:  1,
			QuickSearch: 1,
			Filterable:  1,
			Changeable:  1,
		}
	}
	return sites
}

func builtinCineFlowConfigFromSpecs(specs []builtinSiteSpec) *LoadedConfig {
	sites := builtinSitesFromSpecs(specs)
	return &LoadedConfig{
		SourceURL: BuiltinCineFlowURL,
		Sites:     sites,
		Diag: LoadDiagnostics{
			TotalSites:     len(sites),
			SupportedSites: len(sites),
		},
	}
}

// BuiltinCineFlowSites returns a fresh slice of CineFlow's working built-in
// MacCMS JSON VOD sources.
func BuiltinCineFlowSites() []Site {
	return builtinSitesFromSpecs(cineFlowSpecs)
}

// BuiltinCineFlowConfig builds the LoadedConfig for BuiltinCineFlowURL.
func BuiltinCineFlowConfig() *LoadedConfig {
	return builtinCineFlowConfigFromSpecs(cineFlowSpecs)
}

// IsBuiltinCineFlowURL reports whether raw refers to the built-in CineFlow pack.
func IsBuiltinCineFlowURL(raw string) bool {
	return strings.EqualFold(strings.TrimSpace(raw), BuiltinCineFlowURL)
}
