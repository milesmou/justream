// Package tvbox implements a pure-Go TVBox HTTP client for T4 remote spiders,
// CMS JSON/XML sites (type 0/1), alist-tvbox T4 servers, external subtitle
// parsing, and local subscription/history/favorite persistence.
package tvbox

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
)

const (
	DefaultUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	TVBoxUserAgent   = "okhttp/5.0.0-alpha.14"
)

var (
	ErrEmptySubscription = errors.New("tvbox: no subscription configured")
	ErrUnsupportedType3  = errors.New("tvbox: type 3 Android JAR/script spiders are not supported locally")
	ErrNoPlayableURL     = errors.New("tvbox: no playable stream url returned")
	ErrNeedWebSniff      = errors.New("tvbox: stream requires web sniffing or external parse")
	// ErrNotSubscription is a document that is none of the formats a
	// subscription comes in, as a web page pasted for its address.
	ErrNotSubscription = errors.New("tvbox: no sites found; expected TVBox JSON, a JSON site array, or 名称|接口地址 lines")
	// ErrNeedInteraction is a type-3 spider waiting in vain for the user to
	// scan a netdisk QR code or verify a page in the engine's dialog.
	ErrNeedInteraction = errors.New("tvbox: spider needs the user to scan or verify first")
	// ErrFirewallBlocked is a site's firewall (Cloudflare) refusing the
	// address the requests leave from: every request from there fails
	// alike, whatever it asks.
	ErrFirewallBlocked = errors.New("tvbox: 对方网站的防火墙拦截了当前网络出口")
)

// SiteType identifies the TVBox site protocol type.
type SiteType int

const (
	SiteCMSXML  SiteType = 0
	SiteCMSJSON SiteType = 1
	SiteSpider  SiteType = 3
	SiteT4      SiteType = 4
	SiteBuiltin SiteType = 100
)

// Supported reports whether MyDouyin's pure-Go HTTP client can query this site.
func (t SiteType) Supported() bool {
	return t == SiteCMSXML || t == SiteCMSJSON || t == SiteT4 || t == SiteBuiltin
}

// Label returns a short human-readable protocol badge label.
func (t SiteType) Label() string {
	switch t {
	case SiteCMSXML:
		return "CMS XML"
	case SiteCMSJSON:
		return "CMS JSON"
	case SiteT4:
		return "T4"
	case SiteSpider:
		return "T3 JAR"
	case SiteBuiltin:
		return "内置"
	default:
		return "其他"
	}
}

// Config configures the pure-Go TVBox client.
type Config struct {
	ProfileDir string
	UserAgent  string
}

// Subscription is one user-added TVBox config URL or local file path.
type Subscription struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	URL       string    `json:"url"`
	UserAgent string    `json:"userAgent,omitempty"`
	AddedAt   time.Time `json:"addedAt"`
	UpdatedAt time.Time `json:"updatedAt,omitempty"`
}

// Depot is one child repository entry inside a multi-repo ("urls") config.
type Depot struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// Site is one parsed VOD source from a TVBox subscription config.
type Site struct {
	Key         string            `json:"key"`
	Name        string            `json:"name"`
	Type        SiteType          `json:"type"`
	API         string            `json:"api"`
	Ext         string            `json:"ext,omitempty"`
	Jar         string            `json:"jar,omitempty"`
	PlayURL     string            `json:"playUrl,omitempty"`
	Searchable  int               `json:"searchable"`
	QuickSearch int               `json:"quickSearch"`
	Filterable  int               `json:"filterable"`
	Changeable  int               `json:"changeable"`
	Hide        int               `json:"hide"`
	Categories  []string          `json:"categories,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	Timeout     int               `json:"timeout,omitempty"`
}

// CanSearch reports whether the site allows keyword search.
func (s Site) CanSearch() bool {
	return s.Type.Supported() && s.API != "" && s.Searchable != 0
}

// ParseRule is one entry from a TVBox config's "parses" array.
type ParseRule struct {
	Name    string            `json:"name"`
	Type    int               `json:"type"` // 0=web/iframe, 1=JSON API
	URL     string            `json:"url"`
	Flags   []string          `json:"flags,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

// LoadDiagnostics summarizes compatibility findings from loading a config.
type LoadDiagnostics struct {
	TotalSites     int
	SupportedSites int
	SkippedType3   int
	SkippedNames   []string
	Hint           string
}

// LoadedConfig is the parsed result of fetching one TVBox subscription (and
// resolving its active depot when it is a multi-repo manifest).
type LoadedConfig struct {
	SourceURL   string
	Depots      []Depot
	ActiveDepot string
	Sites       []Site
	Parses      []ParseRule
	Flags       []string
	Logo        string
	Notice      string
	Wallpaper   string
	Diag        LoadDiagnostics
}

// FilterOption is one selectable filter value inside a Filter dimension.
type FilterOption struct {
	Name  string `json:"n"`
	Value string `json:"v"`
}

// Filter is one filter dimension (e.g. area, year, sort, class) for a Category.
type Filter struct {
	Key     string         `json:"key"`
	Name    string         `json:"name"`
	Options []FilterOption `json:"value"`
}

// Category is one browsing category returned by Home.
type Category struct {
	ID      string   `json:"type_id"`
	Name    string   `json:"type_name"`
	Filters []Filter `json:"filters,omitempty"`
}

// Vod represents one movie, series, anime, variety show, or netdisk item.
type Vod struct {
	SiteKey  string
	SiteName string
	ID       string
	Title    string
	CoverURL string
	Remarks  string
	TypeName string
	Year     string
	Area     string
	Lang     string
	Score    string
	Actor    string
	Director string
	Content  string
	Action   string // non-empty for TVBox config/login action cards (e.g. "LoginShow")
	Folder   bool   // vod_tag "folder": a directory, listed by Category with ID as tid
}

// SearchOnly reports a recommendation wall's item: its title is to be searched
// on the other sites, as its own has no detail for it. Walls leave the id
// empty or write msearch:###title###cover (#1411).
func (v Vod) SearchOnly() bool {
	return v.ID == "" || v.ID == "msearchdetail" || v.ID == "no_data" || strings.HasPrefix(v.ID, "msearch:")
}

// HomeResult holds categories, filter definitions, and optional recommended items.
type HomeResult struct {
	Categories []Category
	Items      []Vod
}

// PageResult holds one page of category or search VOD items.
type PageResult struct {
	Items     []Vod
	Page      int
	PageCount int
	Total     int
	HasMore   bool
}

// Episode is one playable item inside a PlayRoute.
type Episode struct {
	Issue   int          `json:"-"`
	Edition string       `json:"-"`
	Cut     bool         `json:"-"`
	Number  int          `json:"-"` // structured episode number when the title omits it
	Origin  *RouteOrigin `json:"-"` // supplemental episode from another backend
	Name    string
	URL     string
	Index   int
}

// PlayRoute groups episodes under one line/flag (e.g. "夸克原画", "115直连", "线路1").
type PlayRoute struct {
	Filtered bool         `json:"-"` // variety extras removed, restore history by name
	Unified  bool         `json:"-"` // shared episode positions, empty URL means unavailable
	Origin   *RouteOrigin `json:"-"`
	Flag     string
	Episodes []Episode
}

// VodDetail holds full metadata plus parsed playback routes and episodes.
type VodDetail struct {
	Vod    Vod
	Routes []PlayRoute
}

// SearchHit holds one site's results from a concurrent aggregated search.
type SearchHit struct {
	SiteKey  string
	SiteName string
	Items    []Vod
	Err      string
}

// PlayStream is one candidate URL when a T4/spider returns multi-quality pairs.
type PlayStream struct {
	Label string
	URL   string
}

// SubtitleTrack describes an external subtitle returned by Play.
type SubtitleTrack struct {
	URL    string
	Name   string
	Lang   string
	Format string
}

// PlayResult holds the resolved playback payload for one episode.
type PlayResult struct {
	RouteFlags map[string]bool `json:"-"`
	URL        string
	Streams    []PlayStream
	Headers    map[string]string
	Parse      bool
	JX         bool
	PlayURL    string
	Format     string
	Subs       []SubtitleTrack
	DanmakuURL string
	Message    string
}

// SubtitleCue is one parsed timed subtitle line (SRT, WebVTT, or ASS/SSA).
type SubtitleCue struct {
	Start time.Duration
	End   time.Duration
	Text  string
}

// SkipRule stores per-title intro/outro skip durations in seconds.
type SkipRule struct {
	IntroSec int `json:"introSec,omitempty"`
	OutroSec int `json:"outroSec,omitempty"`
}

// State is the persisted TVBox user configuration in ProfileDir.
type State struct {
	Subscriptions  []Subscription      `json:"subscriptions"`
	ActiveSubID    string              `json:"activeSubId,omitempty"`
	ActiveDepotURL string              `json:"activeDepotUrl,omitempty"`
	ActiveSiteKey  string              `json:"activeSiteKey,omitempty"`
	DanmakuSource  string              `json:"danmakuSource,omitempty"`
	FilterAds      *bool               `json:"filterAds,omitempty"`
	SearchHistory  []string            `json:"searchHistory,omitempty"`
	SkipRules      map[string]SkipRule `json:"skipRules,omitempty"`

	// BuiltinInitialized marks that the default built-in CineFlow subscription
	// has been seeded once, so manually removing all subscriptions stays empty.
	BuiltinInitialized bool `json:"builtinInitialized,omitempty"`
	// BuiltinRemoved distinguishes explicit removal from an empty legacy state.
	BuiltinRemoved bool `json:"builtinRemoved,omitempty"`
	// SiteDefaultVersion records the default-site migration already applied.
	SiteDefaultVersion int `json:"siteDefaultVersion,omitempty"`

	// SiteProbes and HiddenSiteKeys keep the latest 片源体检 results so failed
	// sites stay hidden from search across restarts until they recover or the
	// user restores them.
	SiteProbes      map[string]SiteProbe `json:"siteProbes,omitempty"`
	ProbeAt         time.Time            `json:"probeAt,omitempty"`
	HiddenSiteKeys  []string             `json:"hiddenSiteKeys,omitempty"`
	ProbeOnStart    *bool                `json:"probeOnStart,omitempty"`
	ProbeHideFailed *bool                `json:"probeHideFailed,omitempty"`
}

// AdsFiltered reports whether VOD HLS ad-segment filtering is enabled (default true).
func (s State) AdsFiltered() bool {
	return s.FilterAds == nil || *s.FilterAds
}

// ProbeOnStartEnabled reports whether entering MyTV runs a stale site probe
// automatically (default false: network checks stay opt-in).
func (s State) ProbeOnStartEnabled() bool {
	return s.ProbeOnStart != nil && *s.ProbeOnStart
}

// ProbeHideFailedEnabled reports whether a probe hides failed sites from
// search when at least one site answered (default true).
func (s State) ProbeHideFailedEnabled() bool {
	return s.ProbeHideFailed == nil || *s.ProbeHideFailed
}

// HiddenSiteSet returns HiddenSiteKeys as a set for lookups.
func (s State) HiddenSiteSet() map[string]bool {
	set := make(map[string]bool, len(s.HiddenSiteKeys))
	for _, key := range s.HiddenSiteKeys {
		if key = strings.TrimSpace(key); key != "" {
			set[key] = true
		}
	}
	return set
}

// DiscoverCategory is one browsing shelf on the Discover page.
type DiscoverCategory struct {
	ID   string
	Name string
}

// DiscoverItem is one movie or TV show from Douban or TMDB discovery.
type DiscoverItem struct {
	ID       string
	Source   string // "douban" or "tmdb"
	Title    string
	CoverURL string
	Score    string
	Year     string
	Area     string
	Genres   []string
	Overview string
	IsTV     bool
}

// MoodPreset maps a Chinese mood/scene label to curated search keywords.
type MoodPreset struct {
	Label    string
	Keywords []string
}

// MergedVod combines matching hits for the same title across multiple sources.
type MergedVod struct {
	Key      string
	Title    string
	CoverURL string
	Year     string
	Area     string
	Remarks  string
	Score    string
	Hits     []Vod
}

// ProbeFailure is why a SiteProbe is not OK.
type ProbeFailure uint8

const (
	ProbeError   ProbeFailure = iota // the site or its spider answered with SiteProbe.Err
	ProbeTimeout                     // no answer in time
	ProbeNotRun                      // the whole test ended before this site's turn
)

// SiteProbe records reachability and latency for one TVBox site.
type SiteProbe struct {
	SiteKey       string       `json:"siteKey"`
	SiteName      string       `json:"siteName,omitempty"`
	OK            bool         `json:"ok"`
	LatencyMs     int          `json:"latencyMs,omitempty"`
	CategoryCount int          `json:"categoryCount,omitempty"`
	AdSuspected   bool         `json:"adSuspected,omitempty"`
	AdHint        string       `json:"adHint,omitempty"`
	Failure       ProbeFailure `json:"failure,omitempty"`
	Err           string       `json:"err,omitempty"`
}

// HistoryEntry records local watch progress for one VOD item.
type HistoryEntry struct {
	SiteKey     string        `json:"siteKey"`
	SiteName    string        `json:"siteName,omitempty"`
	VodID       string        `json:"vodId"`
	Title       string        `json:"title"`
	CoverURL    string        `json:"coverUrl,omitempty"`
	RouteFlag   string        `json:"routeFlag,omitempty"`
	EpisodeIdx  int           `json:"episodeIdx"`
	EpisodeName string        `json:"episodeName,omitempty"`
	Position    time.Duration `json:"position,omitempty"`
	Duration    time.Duration `json:"duration,omitempty"`
	UpdatedAt   time.Time     `json:"updatedAt"`
}

// FavoriteEntry records one locally favorited VOD item.
type FavoriteEntry struct {
	SiteKey  string    `json:"siteKey"`
	SiteName string    `json:"siteName,omitempty"`
	VodID    string    `json:"vodId"`
	Title    string    `json:"title"`
	CoverURL string    `json:"coverUrl,omitempty"`
	Remarks  string    `json:"remarks,omitempty"`
	AddedAt  time.Time `json:"addedAt"`
}

// Service defines the pure-Go TVBox protocol client consumed by internal/app.
type Service interface {
	LoadConfig(ctx context.Context, subURL string, depotURL string) (*LoadedConfig, error)
	Home(ctx context.Context, site Site) (*HomeResult, error)
	Category(ctx context.Context, site Site, tid string, page int, filters map[string]string) (*PageResult, error)
	Detail(ctx context.Context, site Site, vodID string) (*VodDetail, error)
	Search(ctx context.Context, site Site, keyword string, page int) (*PageResult, error)
	SearchSites(ctx context.Context, sites []Site, keyword string, onHit func(SearchHit)) []SearchHit
	Play(ctx context.Context, site Site, flag, epURL string) (*PlayResult, error)
	FetchImage(ctx context.Context, rawURL string, headers map[string]string) ([]byte, error)
	FetchSubtitle(ctx context.Context, track SubtitleTrack, headers map[string]string) ([]SubtitleCue, error)
	MediaClient() *http.Client
}

// SubscriptionLoader extends Service with per-subscription options (such as a
// custom User-Agent) when fetching and resolving a subscription.
type SubscriptionLoader interface {
	LoadSubscription(ctx context.Context, sub Subscription, depotURL string) (*LoadedConfig, error)
}

// CineService extends Service with Douban metadata discovery, inline
// text/CMS config import, and site speed probing.
type CineService interface {
	Service
	Discover(ctx context.Context, catID string, page int) ([]DiscoverItem, bool, error)
	SearchDiscover(ctx context.Context, query string) ([]DiscoverItem, error)
	ParseTextConfig(ctx context.Context, rawText string) (*LoadedConfig, error)
	ProbeSites(ctx context.Context, sites []Site, onDone func(SiteProbe)) []SiteProbe
}
