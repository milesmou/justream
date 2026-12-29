package app

import (
	"context"
	"crypto/sha1"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hub"
	"douyin/internal/tvbox"
)

const (
	tvRequestTimeout    = 20 * time.Second
	tvConfigTimeout     = 30 * time.Second
	tvSearchTimeout     = 25 * time.Second
	tvSearchMaxSites    = 24
	tvHubSearchSites    = 8
	tvProbeTimeout      = 12 * time.Second
	tvProbeAutoInterval = 6 * time.Hour
)

// tvRootKind selects which top-level MyTV tab is active in the dock.
type tvRootKind uint8

const (
	tvRootVod tvRootKind = iota
	tvRootDiscover
	tvRootMine
)

// needsConfig reports whether the root shows the subscription's content.
func (r tvRootKind) needsConfig() bool { return r == tvRootVod }

// tvPageKind discriminates pushed sub-pages over a MyTV root.
type tvPageKind uint8

const (
	tvPageSearch tvPageKind = iota
	tvPagePlayer
)

// tvPage is one pushed sub-page: aggregated search results or a player. The
// active player itself lives in tvApp.player.
type tvPage struct {
	kind   tvPageKind
	title  string
	search *tvSearchState
}

// tvVodKey identifies a VOD across sites, as search mixes several.
func tvVodKey(v tvbox.Vod) string { return v.SiteKey + "\x1f" + v.ID }

// tvVodList holds a paginated, deduplicated slice of one category's items.
type tvVodList struct {
	items   []tvbox.Vod
	seen    map[string]bool
	page    int
	hasMore bool
	loaded  bool
	loading bool
	err     string
	list    ui.ListState
	gen     int
}

func newTVVodList() *tvVodList {
	return &tvVodList{seen: map[string]bool{}, page: 1, hasMore: true}
}

func (l *tvVodList) reset() {
	l.gen++
	l.items = nil
	l.seen = map[string]bool{}
	l.page = 1
	l.hasMore = true
	l.loaded = false
	l.loading = false
	l.err = ""
	l.list = ui.ListState{}
}

func (l *tvVodList) appendUnique(items []tvbox.Vod) int {
	added := 0
	for _, v := range items {
		k := tvVodKey(v)
		if v.ID != "" {
			if l.seen[k] {
				continue
			}
			l.seen[k] = true
		}
		l.items = append(l.items, v)
		added++
	}
	return added
}

// tvSubBoxes are the focus handles of one 添加订阅 form (tvSubForm).
type tvSubBoxes struct{ name, url, ua ui.Handle }

// tvSearchState is one aggregated search, filled site by site as answers come.
type tvSearchState struct {
	query      string
	hits       []tvbox.SearchHit // sites with items, in arrival order
	total      int               // sites asked
	done       int               // sites answered
	site       string            // site filter in 按站查看; "" for all
	mergedMode bool              // 同片归并: one card per title across sources
	list       ui.ListState
	gen        int
	running    bool

	mergedFor   int // len(hits) when mergedCache was built
	mergedCache []tvbox.MergedVod
}

func (s *tvSearchState) allHits() []tvbox.SearchHit {
	return append([]tvbox.SearchHit(nil), s.hits...)
}

// items is what 按站查看 shows: every hit's items, or the filtered source's.
func (s *tvSearchState) items() []tvbox.Vod {
	var out []tvbox.Vod
	for _, h := range s.allHits() {
		if s.site != "" && h.SiteKey != s.site {
			continue
		}
		out = append(out, h.Items...)
	}
	return out
}

// merged is what 同片归并 shows: hits of the same title folded into one card.
// Hits only grow, so the merge is redone only when one arrives.
func (s *tvSearchState) merged() []tvbox.MergedVod {
	if n := len(s.hits); n != s.mergedFor || (n > 0 && s.mergedCache == nil) {
		s.mergedFor, s.mergedCache = n, tvbox.MergeSearchHits(s.query, s.allHits())
	}
	return s.mergedCache
}

// tvOpenReq is a VOD to open once the subscription has loaded, as a hub
// history entry clicked before MyTV has its sites.
type tvOpenReq struct {
	siteKey  string
	vod      tvbox.Vod
	epIdx    int
	route    string
	progress time.Duration
}

// tvApp holds lazily initialized MyTV state: subscription, sites, browsing,
// search, live channels, dialogs and the active player.
type tvApp struct {
	cfg   tvbox.Config
	svc   tvbox.Service
	store *tvbox.Store
	img   *images

	root  tvRootKind
	stack []*tvPage

	state         tvbox.State
	activeSub     tvbox.Subscription
	activeSubID   string
	activeSiteKey string
	loaded        *tvbox.LoadedConfig
	configLoading bool
	configErr     string
	configGen     int
	diagDismissed bool
	pendingOpen   *tvOpenReq

	// 片库: home categories + recommended items, active category & filters.
	homeLoading bool
	homeLoaded  bool
	homeErr     string
	homeGen     int
	categories  []tvbox.Category
	homeItems   []tvbox.Vod
	catID       string      // "" = 推荐
	folders     []tvbox.Vod // folders opened inside the category, innermost last
	filterSel   map[string]string
	filtersOpen bool
	vodList     *tvVodList

	searchBox     ui.Handle
	searchFieldEl ui.Element
	mineScroll    ui.ScrollState
	pendingSearch string // a 发现 title to search once a source is added

	// 发现: Douban shelves, or a mood's picks.
	discCatID    string
	discMood     string
	discItems    []tvbox.DiscoverItem
	discSeen     map[string]bool
	discPage     int
	discHasMore  bool
	discLoading  bool
	discLoaded   bool
	discErr      string
	discGen      int
	discList     ui.ListState
	discHintGone bool

	// 一键测速
	probes             map[string]tvbox.SiteProbe
	probing            bool
	probeGen           int
	probeSwitchPending bool

	dmSourceDraft  string
	dmSourceBox    ui.Handle
	dmSourceEdited bool

	// posterPress is the poster held down with the mouse: a hold of
	// tvLongPressDelay searches its title, as TVBox on Android does.
	posterPress tvLongPress

	// 片源管理 dialog & site popover
	subDialogOpen bool
	formatsOpen   bool // 支持哪些格式？ unfolded
	onboardBoxes  tvSubBoxes
	dialogBoxes   tvSubBoxes
	subName       string
	subURL        string
	subUA         string
	subSubmitting bool
	subErr        string
	editUASubID   string
	editUA        string
	editUABox     ui.Handle
	subScroll     ui.ScrollState
	siteMenuOpen  bool
	siteMenuX     float32
	siteScroll    ui.ScrollState

	player *tvPlayer
}

func newTVApp(cfg tvbox.Config, svc tvbox.Service, store *tvbox.Store) *tvApp {
	t := &tvApp{
		cfg:       cfg,
		svc:       svc,
		store:     store,
		filterSel: map[string]string{},
		vodList:   newTVVodList(),
	}
	if store != nil {
		t.state = store.LoadState()
		if len(t.state.SiteProbes) > 0 {
			t.probes = make(map[string]tvbox.SiteProbe, len(t.state.SiteProbes))
			for key, p := range t.state.SiteProbes {
				t.probes[key] = p
			}
		}
	}
	if !t.hasSources() {
		t.root = tvRootDiscover
	}
	if cats := tvbox.DiscoverCategories(); len(cats) > 0 {
		t.discCatID = cats[0].ID
	}
	return t
}

// cine is the client's discovery, inline-config and probe side; nil
// for a client without it.
func (t *tvApp) cine() tvbox.CineService {
	c, _ := t.svc.(tvbox.CineService)
	return c
}

// hasSources reports whether any subscription is saved.
func (t *tvApp) hasSources() bool {
	return len(t.state.Subscriptions) > 0
}

// hasBuiltinCineFlow reports whether the built-in CineFlow source pack is saved.
func (t *tvApp) hasBuiltinCineFlow() bool {
	for _, s := range t.state.Subscriptions {
		if tvbox.IsBuiltinCineFlowURL(s.URL) {
			return true
		}
	}
	return false
}

// tvUseBuiltinCineFlow adds (or re-activates) the built-in CineFlow pack.
func (a *app) tvUseBuiltinCineFlow() {
	a.tvAddSubscription(tvbox.BuiltinCineFlowName, tvbox.BuiltinCineFlowURL)
}

func (t *tvApp) initImages(a *app) {
	if t == nil || t.svc == nil {
		return
	}
	svc := t.svc
	im := newImages(func(u string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return svc.FetchImage(ctx, u, nil)
	}, a.post)
	if a.cacheDir != "" {
		im.cacheDir = filepath.Join(a.cacheDir, "tv-covers")
	}
	im.releasePixels = a.win != nil
	t.img = im
}

func (t *tvApp) top() *tvPage {
	if t == nil || len(t.stack) == 0 {
		return nil
	}
	return t.stack[len(t.stack)-1]
}

func (t *tvApp) inputFocused(c *ui.Context) bool {
	if c.Focused(t.dmSourceBox) || t.player != nil && c.Focused(t.player.dm.input) {
		return true
	}
	for _, h := range []ui.Handle{t.searchBox, t.onboardBoxes.name, t.onboardBoxes.url, t.dialogBoxes.name, t.dialogBoxes.url} {
		if c.Focused(h) {
			return true
		}
	}
	return false
}

// sites are the subscription's sites this client can query.
func (t *tvApp) sites() []tvbox.Site {
	if t == nil || t.loaded == nil {
		return nil
	}
	out := make([]tvbox.Site, 0, len(t.loaded.Sites))
	for _, s := range t.loaded.Sites {
		if s.Type.Supported() && s.API != "" {
			out = append(out, s)
		}
	}
	return out
}

func (t *tvApp) site(key string) (tvbox.Site, bool) {
	for _, s := range t.sites() {
		if s.Key == key {
			return s, true
		}
	}
	return tvbox.Site{}, false
}

// visibleSites are the sites not hidden by the latest source check.
func (t *tvApp) visibleSites() []tvbox.Site {
	all := t.sites()
	if len(t.state.HiddenSiteKeys) == 0 {
		return all
	}
	hidden := t.state.HiddenSiteSet()
	out := make([]tvbox.Site, 0, len(all))
	for _, s := range all {
		if !hidden[s.Key] {
			out = append(out, s)
		}
	}
	return out
}

func (t *tvApp) activeSite() (tvbox.Site, bool) {
	return t.site(t.activeSiteKey)
}

// searchSites are the searchable sites not hidden by 片源体检, the active one
// first, at most limit.
func (t *tvApp) searchSites(limit int) []tvbox.Site {
	var out []tvbox.Site
	hidden := t.state.HiddenSiteSet()
	if s, ok := t.activeSite(); ok && s.CanSearch() && !hidden[s.Key] {
		out = append(out, s)
	}
	for _, s := range t.visibleSites() {
		if len(out) >= limit {
			break
		}
		if s.CanSearch() && s.Key != t.activeSiteKey {
			out = append(out, s)
		}
	}
	return out
}

func (t *tvApp) activeCategory() (tvbox.Category, bool) {
	for _, c := range t.categories {
		if c.ID == t.catID {
			return c, true
		}
	}
	return tvbox.Category{}, false
}

func (t *tvApp) saveState() {
	if t.store != nil {
		_ = t.store.SaveState(t.state)
	}
}

func (a *app) tvModalOpen() bool {
	if a.mode != modeTVBox || a.tv == nil {
		return false
	}
	return a.tv.subDialogOpen || a.tv.siteMenuOpen
}

// tvEscape closes the topmost MyTV layer: a dialog, a menu, 网页全屏, then a page.
func (a *app) tvEscape() {
	t := a.tv
	if t == nil {
		return
	}
	switch {
	case t.subDialogOpen:
		t.subDialogOpen = false
	case t.siteMenuOpen:
		t.siteMenuOpen = false
	case a.enlarged():
		a.setFullScreen(false)
	case a.tvPlayerEscape():
	default:
		a.tvPop()
	}
}

// tvEnsureSubLoaded makes sure the active subscription's config is loading or
// loaded even when MyTV is shown in the secondary split pane rather than a.mode.
func (a *app) tvEnsureSubLoaded() bool {
	t := a.ensureTV()
	if t.svc == nil {
		return false
	}
	if t.loaded != nil {
		return true
	}
	if !t.configLoading && t.configErr == "" {
		if sub, ok := t.initialSub(); ok {
			a.tvActivateSub(sub)
		}
	}
	return false
}

// tvEnsureActiveLoaded loads whatever the visible MyTV surface still lacks:
// the subscription's config, the site's home, a category page or live groups.
func (a *app) tvEnsureActiveLoaded() {
	if a.mode != modeTVBox {
		return
	}
	t := a.ensureTV()
	if t.svc == nil {
		return
	}
	if t.loaded == nil && !t.configLoading && t.configErr == "" {
		if sub, ok := t.initialSub(); ok {
			a.tvActivateSub(sub)
		}
	}
	if top := t.top(); top != nil {
		if top.kind != tvPageSearch {
			a.tvEnsurePlayerResumed()
		}
		return
	}
	if t.root == tvRootDiscover {
		if !t.discLoaded && !t.discLoading && t.discErr == "" {
			a.tvLoadDiscover(true)
		}
		return
	}
	if t.loaded == nil {
		return
	}
	if t.root == tvRootVod {
		if !t.homeLoaded && !t.homeLoading && t.homeErr == "" {
			a.tvLoadHome()
		} else if t.listTID() != "" && !t.vodList.loaded && !t.vodList.loading && t.vodList.err == "" {
			a.tvLoadCategory(false)
		}
	}
}

// initialSub is the subscription to load on entry: the saved active one, else
// the first saved.
func (t *tvApp) initialSub() (tvbox.Subscription, bool) {
	for _, s := range t.state.Subscriptions {
		if s.ID == t.state.ActiveSubID {
			return s, true
		}
	}
	if len(t.state.Subscriptions) > 0 {
		return t.state.Subscriptions[0], true
	}
	return tvbox.Subscription{}, false
}

func (a *app) tvSelectRoot(root tvRootKind) {
	t := a.ensureTV()
	if len(t.stack) > 0 {
		a.tvStopPlayer()
		t.stack = nil
	}
	if t.root == root && root == tvRootDiscover {
		a.tvLoadDiscover(true)
		return
	}
	if t.root == root && t.loaded != nil && root == tvRootVod {
		if t.catID == "" {
			a.tvLoadHome()
		} else {
			a.tvLoadCategory(true)
		}
		return
	}
	t.root = root
	a.tvEnsureActiveLoaded()
}

func (a *app) tvPop() {
	t := a.tv
	if t == nil || len(t.stack) == 0 {
		return
	}
	if top := t.top(); top.kind != tvPageSearch {
		a.tvStopPlayer()
	}
	t.stack = t.stack[:len(t.stack)-1]
	a.tvEnsureActiveLoaded()
}

// --- Subscriptions & config ---

func (a *app) tvOpenSubDialog() {
	t := a.ensureTV()
	t.siteMenuOpen = false
	t.subDialogOpen = true
	t.subErr = ""
	t.editUASubID, t.editUA = "", ""
}

func tvLoadSubscription(ctx context.Context, svc tvbox.Service, sub tvbox.Subscription, depot string) (*tvbox.LoadedConfig, error) {
	if loader, ok := svc.(tvbox.SubscriptionLoader); ok {
		return loader.LoadSubscription(ctx, sub, depot)
	}
	return svc.LoadConfig(ctx, sub.URL, depot)
}

// tvAddSubscription loads rawURL and only once it loads saves it as the
// active subscription: an address that does not work leaves the list and the
// subscription in use as they were, its error under the field to fix.
func (a *app) tvAddSubscription(name, rawURL string) {
	a.tvAddSubscriptionWithUA(name, rawURL, "")
}

func (a *app) tvAddSubscriptionWithUA(name, rawURL, userAgent string) {
	t := a.ensureTV()
	rawURL = strings.TrimSpace(rawURL)
	userAgent = strings.TrimSpace(userAgent)
	if rawURL == "" {
		t.subErr = "请填写订阅地址"
		return
	}
	if t.store == nil || t.svc == nil {
		t.subErr = "本地存储不可用"
		return
	}
	t.subSubmitting, t.subErr = true, ""
	svc := t.svc
	reqSub := tvbox.Subscription{Name: strings.TrimSpace(name), URL: rawURL, UserAgent: userAgent}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), tvConfigTimeout)
		cfg, err := tvLoadSubscription(ctx, svc, reqSub, "")
		cancel()
		if err == nil && cfg == nil {
			err = tvbox.ErrEmptySubscription
		}
		a.post(func() {
			if a.tv != t {
				return
			}
			t.subSubmitting = false
			if err != nil {
				t.subErr = tvErrorText(err)
				if errors.Is(err, fs.ErrNotExist) && !strings.Contains(rawURL, "://") {
					t.subErr = "这不是订阅地址：订阅地址一般以 http:// 或 https:// 开头"
				}
				if !t.subDialogOpen { // added from 发现's banner, with no field to show it under
					a.toast = "添加片源失败：" + t.subErr
				}
				return
			}
			sub, st, err := t.store.AddSubscriptionWithUA(strings.TrimSpace(name), rawURL, userAgent)
			if err != nil {
				t.subErr = "保存订阅失败：" + err.Error()
				return
			}
			t.state = st
			t.subName, t.subURL, t.subUA = "", "", ""
			if t.root == tvRootDiscover {
				t.root = tvRootVod
			}
			a.tvSetActiveSub(sub)
			a.tvApplyConfig(cfg, true)
		})
	}()
}

// tvUpdateSubscriptionUA saves a custom User-Agent (or clears it when empty) on
// subscription id and reloads when it is active.
func (a *app) tvUpdateSubscriptionUA(id, userAgent string) {
	t := a.ensureTV()
	if t.store == nil {
		return
	}
	sub, st, err := t.store.SetSubscriptionUserAgent(id, userAgent)
	if err != nil {
		a.toast = "更新 User-Agent 失败：" + err.Error()
		return
	}
	t.state = st
	t.editUASubID, t.editUA = "", ""
	if sub.UserAgent != "" {
		a.toast = "User-Agent 已更新"
	} else {
		a.toast = "已清除自定义 User-Agent"
	}
	if id == t.activeSubID {
		t.activeSub = sub
		a.tvResetConfig()
		a.tvLoadConfig()
	}
}

// tvLooksInline reports whether the subscription field holds a pasted config
// (名称|接口地址 lines, M3U/TXT, or JSON) rather than one URL or path.
func tvLooksInline(raw string) bool {
	if strings.HasPrefix(raw, "{") || strings.HasPrefix(raw, "[") || strings.ContainsAny(raw, "\n|｜") {
		return true
	}
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		return strings.Contains(raw, ",http://") || strings.Contains(raw, ",https://")
	}
	return false
}

// tvAddSubscriptionOrText adds what the subscription field holds: a URL or
// path as is, or pasted text validated by the client and saved in MyTV's
// folder, so it reloads like any subscription.
func (a *app) tvAddSubscriptionOrText(name, rawInput string) {
	a.tvAddSubscriptionOrTextWithUA(name, rawInput, "")
}

func (a *app) tvAddSubscriptionOrTextWithUA(name, rawInput, userAgent string) {
	t := a.ensureTV()
	raw := strings.TrimSpace(rawInput)
	userAgent = strings.TrimSpace(userAgent)
	if !tvLooksInline(raw) {
		a.tvAddSubscriptionWithUA(name, raw, userAgent)
		return
	}
	cine, dir := t.cine(), a.tvDir()
	if cine == nil || dir == "" || t.store == nil {
		t.subErr = "本地存储不可用，无法保存粘贴的配置"
		return
	}
	t.subSubmitting, t.subErr = true, ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), tvConfigTimeout)
		cfg, err := cine.ParseTextConfig(ctx, raw)
		cancel()
		var file string
		if err == nil && (cfg == nil || len(cfg.Sites) == 0) {
			err = tvbox.ErrEmptySubscription
		}
		if err == nil {
			file, err = tvWriteInlineConfig(dir, raw, cfg)
		}
		a.post(func() {
			if a.tv != t {
				return
			}
			t.subSubmitting = false
			if err != nil {
				t.subErr = "无法识别粘贴的配置：" + tvErrorText(err)
				return
			}
			defName := fmt.Sprintf("粘贴的配置 · %d 个站点", len(cfg.Sites))
			a.tvAddSubscriptionWithUA(tvFirst(name, defName), file, userAgent)
		})
	}()
}

// tvWriteInlineConfig saves pasted config text under a content-addressed name
// so pasting the same text again finds the same subscription. Full TVBox JSON
// objects are stored verbatim; site lists become TVBox JSON.
func tvWriteInlineConfig(dir, raw string, cfg *tvbox.LoadedConfig) (string, error) {
	sum := sha1.Sum([]byte(raw))
	stem := "inline-" + hex.EncodeToString(sum[:6])
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if strings.HasPrefix(raw, "{") {
		file := filepath.Join(dir, stem+".json")
		return file, os.WriteFile(file, []byte(raw), 0o644)
	}
	doc := struct {
		Sites  []tvbox.Site      `json:"sites"`
		Parses []tvbox.ParseRule `json:"parses,omitempty"`
		Flags  []string          `json:"flags,omitempty"`
	}{cfg.Sites, cfg.Parses, cfg.Flags}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return "", err
	}
	file := filepath.Join(dir, stem+".json")
	return file, os.WriteFile(file, data, 0o644)
}

func (a *app) tvRemoveSubscription(id string) {
	t := a.ensureTV()
	if t.store == nil {
		return
	}
	st, err := t.store.RemoveSubscription(id)
	if err != nil {
		a.toast = "删除订阅失败：" + err.Error()
		return
	}
	t.state = st
	if id != t.activeSubID {
		return
	}
	a.tvResetConfig()
	t.activeSub, t.activeSubID = tvbox.Subscription{}, ""
	if sub, ok := t.initialSub(); ok {
		a.tvActivateSub(sub)
	}
}

// tvResetConfig drops everything loaded from the active subscription.
func (a *app) tvResetConfig() {
	t := a.tv
	a.tvStopPlayer()
	t.stack = nil
	t.configGen++
	t.loaded = nil
	t.configLoading, t.configErr = false, ""
	t.diagDismissed = false
	t.siteMenuOpen = false
	t.resetSite()
	t.probeGen++
	t.probes, t.probing = nil, false
	t.probeSwitchPending = false
}

func (t *tvApp) resetSite() {
	t.homeGen++
	t.homeLoading, t.homeLoaded, t.homeErr = false, false, ""
	t.categories, t.homeItems = nil, nil
	t.catID = ""
	t.folders = nil
	t.filterSel = map[string]string{}
	t.filtersOpen = false
	t.vodList.reset()
}

// tvActivateSub makes sub the active subscription and loads its config.
func (a *app) tvActivateSub(sub tvbox.Subscription) {
	a.tvSetActiveSub(sub)
	a.tvLoadConfig()
}

// tvSetActiveSub makes sub the active subscription, dropping what another
// one loaded.
func (a *app) tvSetActiveSub(sub tvbox.Subscription) {
	t := a.ensureTV()
	changing := sub.ID != t.activeSubID || sub.URL != t.activeSub.URL || sub.UserAgent != t.activeSub.UserAgent
	clearedSite := false
	if changing {
		a.tvResetConfig()
		if t.activeSubID != "" {
			// The previous subscription's site is not a choice for this one;
			// pick its own default once its config loads.
			t.state.ActiveSiteKey = ""
			clearedSite = true
		}
	}
	t.activeSub, t.activeSubID = sub, sub.ID
	if t.state.ActiveSubID != sub.ID || clearedSite {
		t.state.ActiveSubID = sub.ID
		t.state.ActiveDepotURL = ""
		t.saveState()
	}
}

func (a *app) tvSelectDepot(url string) {
	t := a.ensureTV()
	if url == t.state.ActiveDepotURL && t.loaded != nil {
		return
	}
	a.tvResetConfig()
	t.state.ActiveDepotURL = url
	t.saveState()
	a.tvLoadConfig()
}

// tvRefreshConfig reloads the active subscription from its URL.
func (a *app) tvRefreshConfig() {
	t := a.ensureTV()
	if t.activeSub.URL == "" {
		return
	}
	a.tvResetConfig()
	a.tvLoadConfig()
}

func (a *app) tvLoadConfig() {
	t := a.tv
	if t == nil || t.svc == nil {
		return
	}
	if t.activeSub.URL == "" {
		if cli, ok := t.svc.(*tvbox.Client); ok && cli.HasBuiltinBackend() {
			if cfg := cli.BuiltinOnlyConfig(); cfg != nil {
				a.tvApplyConfig(cfg, false)
			}
		}
		return
	}
	t.configGen++
	gen := t.configGen
	t.configLoading, t.configErr = true, ""
	svc, sub, depot := t.svc, t.activeSub, t.state.ActiveDepotURL
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), tvConfigTimeout)
		cfg, err := tvLoadSubscription(ctx, svc, sub, depot)
		cancel()
		a.post(func() {
			if a.tv != t || t.configGen != gen {
				return
			}
			t.configLoading = false
			if err == nil && cfg == nil {
				err = tvbox.ErrEmptySubscription
			}
			if err != nil {
				t.configErr = tvErrorText(err)
				t.subErr = t.configErr
				return
			}
			a.tvApplyConfig(cfg, false)
		})
	}()
}

// tvApplyConfig shows cfg, the active subscription's config, superseding a
// load under way: its depot and first visible site, then what waited for it
// (a search, a history entry). added is a subscription just added, which
// closes the dialog and opens 直播 when it has nothing else.
func (a *app) tvApplyConfig(cfg *tvbox.LoadedConfig, added bool) {
	t := a.tv
	t.configGen++
	t.configLoading, t.configErr = false, ""
	t.loaded = cfg
	defer a.tvMaybeAutoProbe(t)
	if len(t.state.SiteProbes) > 0 && !t.probing {
		t.probes = make(map[string]tvbox.SiteProbe, len(cfg.Sites))
		for _, s := range t.sites() {
			if p, ok := t.state.SiteProbes[s.Key]; ok {
				t.probes[s.Key] = p
			}
		}
	}
	if added && len(cfg.Depots) <= 1 {
		t.subDialogOpen = false
	}
	if cfg.ActiveDepot != "" && cfg.ActiveDepot != t.state.ActiveDepotURL {
		t.state.ActiveDepotURL = cfg.ActiveDepot
		t.saveState()
	}
	key := t.state.ActiveSiteKey
	if _, ok := t.site(key); !ok {
		key = t.defaultSiteKey()
	}
	t.activeSiteKey = key
	if t.state.ActiveSiteKey != key {
		t.state.ActiveSiteKey = key
		t.saveState()
	}
	if q := t.pendingSearch; q != "" {
		t.pendingSearch = ""
		a.tvSearch(q)
		return
	}
	if req := t.pendingOpen; req != nil {
		t.pendingOpen = nil
		if _, ok := t.site(req.siteKey); ok {
			a.tvOpenVodAt(req.siteKey, req.vod, req.epIdx, req.route, req.progress)
			return
		}
		a.toast = "订阅中找不到这部影片的站点"
	}
	a.tvEnsureActiveLoaded()
}

// defaultSiteKey picks the site 片库 opens first: the subscription's own
// first visible site, ahead of compiled-in builtin sites injected into every config.
func (t *tvApp) defaultSiteKey() string {
	for _, s := range t.visibleSites() {
		if s.Hide == 0 && !tvbox.IsBuiltinSite(s) {
			return s.Key
		}
	}
	for _, s := range t.visibleSites() {
		if s.Hide == 0 {
			return s.Key
		}
	}
	for _, s := range t.sites() {
		if s.Hide == 0 && !tvbox.IsBuiltinSite(s) {
			return s.Key
		}
	}
	for _, s := range t.sites() {
		if s.Hide == 0 {
			return s.Key
		}
	}
	if all := t.sites(); len(all) > 0 {
		return all[0].Key
	}
	return ""
}

// tvSelectSite switches 片库 to another site of the subscription.
func (a *app) tvSelectSite(key string) {
	t := a.ensureTV()
	t.siteMenuOpen = false
	if _, ok := t.site(key); !ok {
		return
	}
	t.probeSwitchPending = false
	if hidden := t.state.HiddenSiteSet(); hidden[key] {
		next := slices.DeleteFunc(slices.Clone(t.state.HiddenSiteKeys), func(k string) bool { return k == key })
		if t.store != nil {
			if st, err := t.store.SetHiddenSites(next); err == nil {
				t.state = st
			}
		} else {
			t.state.HiddenSiteKeys = next
		}
	}
	if len(t.stack) > 0 {
		a.tvStopPlayer()
		t.stack = nil
	}
	t.root = tvRootVod
	if key == t.activeSiteKey && t.homeLoaded {
		return
	}
	t.activeSiteKey = key
	t.state.ActiveSiteKey = key
	t.saveState()
	t.resetSite()
	a.tvEnsureActiveLoaded()
}

// --- 片库: home, categories & filters ---

func (a *app) tvLoadHome() {
	t := a.tv
	if t == nil || t.svc == nil {
		return
	}
	site, ok := t.activeSite()
	if !ok {
		return
	}
	t.homeGen++
	gen := t.homeGen
	t.homeLoading, t.homeErr = true, ""
	svc := t.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), tvRequestTimeout)
		res, err := svc.Home(ctx, site)
		cancel()
		a.post(func() {
			if a.tv != t || t.homeGen != gen {
				return
			}
			t.homeLoading = false
			if err != nil {
				t.homeErr = tvErrorText(err)
				return
			}
			if res == nil {
				res = &tvbox.HomeResult{}
			}
			t.homeLoaded = true
			t.categories = res.Categories
			t.homeItems = tvTagSite(res.Items, site)
			if _, ok := t.activeCategory(); !ok {
				t.catID = ""
			}
			if t.catID == "" && len(t.homeItems) == 0 && len(t.categories) > 0 {
				t.catID = t.categories[0].ID
			}
			if t.catID != "" {
				a.tvLoadCategory(true)
			}
		})
	}()
}

// tvSelectCategory shows one category ("" for 推荐), with its filters cleared.
func (a *app) tvSelectCategory(id string) {
	t := a.ensureTV()
	if t.catID == id && len(t.folders) == 0 {
		return
	}
	t.catID, t.folders = id, nil
	t.filterSel = map[string]string{}
	t.vodList.reset()
	if id != "" {
		a.tvLoadCategory(true)
	}
}

func (a *app) tvSelectFilter(key, value string) {
	t := a.ensureTV()
	if t.filterSel[key] == value {
		return
	}
	t.filterSel[key] = value
	a.tvLoadCategory(true)
}

// tvFilterQuery is the selection sent to the site: chosen, non-empty values.
func (t *tvApp) tvFilterQuery() map[string]string {
	out := map[string]string{}
	for k, v := range t.filterSel {
		if v != "" {
			out[k] = v
		}
	}
	return out
}

// listTID is the category the grid lists: the innermost open folder, else
// the chosen category.
func (t *tvApp) listTID() string {
	if n := len(t.folders); n > 0 {
		return t.folders[n-1].ID
	}
	return t.catID
}

// tvOpenFolder lists folder v of site siteKey in 片库, as TVBox does for an
// item tagged folder, such as a directory of an AList site.
func (a *app) tvOpenFolder(siteKey string, v tvbox.Vod) {
	t := a.ensureTV()
	if t.root != tvRootVod || len(t.stack) > 0 || siteKey != t.activeSiteKey {
		a.tvSelectSite(siteKey)
	}
	t.folders = append(t.folders, v)
	a.tvLoadCategory(true)
}

// tvFolderUp goes back to the first n open folders; 0 is the category itself.
func (a *app) tvFolderUp(n int) {
	t := a.ensureTV()
	if n < 0 || n >= len(t.folders) {
		return
	}
	t.folders = t.folders[:n]
	a.tvLoadCategory(true)
}

func (a *app) tvLoadCategory(reset bool) {
	t := a.tv
	if t == nil || t.svc == nil || t.listTID() == "" {
		return
	}
	site, ok := t.activeSite()
	if !ok {
		return
	}
	l := t.vodList
	if reset {
		l.reset()
	}
	if l.loading || (!reset && l.loaded && !l.hasMore) {
		return
	}
	l.loading, l.err = true, ""
	gen, page, tid, filters, svc := l.gen, l.page, t.listTID(), t.tvFilterQuery(), t.svc
	if len(t.folders) > 0 {
		filters = nil // a folder is not the category its filters belong to
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), tvRequestTimeout)
		res, err := svc.Category(ctx, site, tid, page, filters)
		cancel()
		a.post(func() {
			if a.tv != t || l.gen != gen {
				return
			}
			l.loading = false
			if err != nil {
				l.err = tvErrorText(err)
				return
			}
			if res == nil {
				res = &tvbox.PageResult{}
			}
			l.loaded = true
			added := l.appendUnique(tvTagSite(res.Items, site))
			l.page++
			l.hasMore = added > 0 && (res.HasMore || (res.PageCount > 0 && page < res.PageCount))
		})
	}()
}

// tvTagSite fills in each item's site, which a site's own answers leave out.
func tvTagSite(items []tvbox.Vod, site tvbox.Site) []tvbox.Vod {
	out := make([]tvbox.Vod, len(items))
	for i, v := range items {
		if v.SiteKey == "" {
			v.SiteKey = site.Key
		}
		if v.SiteName == "" {
			v.SiteName = site.Name
		}
		out[i] = v
	}
	return out
}

// --- 聚合搜索 ---

func (a *app) tvSearch(q string) {
	t := a.ensureTV()
	q = strings.TrimSpace(q)
	if q == "" {
		return
	}
	a.query = q
	if a.hub != nil {
		a.hub.RecordSearch(q, hub.TVBox)
	}
	if t.store != nil {
		if st, err := t.store.AddSearchHistory(q); err == nil {
			t.state = st
		}
	}
	if top := t.top(); top != nil && top.kind != tvPageSearch {
		a.tvStopPlayer()
		t.stack = t.stack[:len(t.stack)-1]
	}
	p := t.top()
	if p == nil {
		p = &tvPage{kind: tvPageSearch}
		t.stack = append(t.stack, p)
	}
	p.title = "搜索 · " + q
	// A new state rather than the old one cleared: a poster right-clicked in
	// the results searches while their list is still building from it.
	if old := p.search; old != nil {
		old.gen++ // its searches still running drop their results
	}
	s := &tvSearchState{query: q, mergedMode: true}
	p.search = s
	gen := s.gen
	sites := t.searchSites(tvSearchMaxSites)
	s.total = len(sites)
	if s.total == 0 || t.svc == nil {
		return
	}
	s.running = true
	svc := t.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), tvSearchTimeout)
		defer cancel()
		svc.SearchSites(ctx, sites, q, func(h tvbox.SearchHit) {
			a.post(func() {
				if a.tv != t || s.gen != gen {
					return
				}
				s.done++
				if len(h.Items) > 0 {
					site := tvbox.Site{Key: h.SiteKey, Name: h.SiteName}
					h.Items = tvTagSite(h.Items, site)
					s.hits = append(s.hits, h)
				}
			})
		})
		a.post(func() {
			if a.tv == t && s.gen == gen {
				s.running = false
				s.done = s.total
			}
		})
	}()
}

// tvForgetSearch removes q from the search history, or all of it when q is "".
func (a *app) tvForgetSearch(q string) {
	t := a.ensureTV()
	if t.store == nil {
		return
	}
	var st tvbox.State
	var err error
	if q == "" {
		st, err = t.store.ClearSearchHistory()
	} else {
		st, err = t.store.RemoveSearchHistory(q)
	}
	if err != nil {
		a.toast = "保存失败：" + err.Error()
		return
	}
	t.state = st
}

// --- 发现 ---

func tvDiscoverKey(it tvbox.DiscoverItem) string {
	return it.Source + "\x1f" + tvFirst(it.ID, it.Title)
}

// tvLoadDiscover loads the next page of the active shelf, or the picks for
// the active mood; reset starts over.
func (a *app) tvLoadDiscover(reset bool) {
	t := a.tv
	if t == nil {
		return
	}
	cine := t.cine()
	if cine == nil {
		t.discErr = "当前客户端不支持发现页"
		return
	}
	if reset {
		t.discGen++
		t.discItems, t.discSeen = nil, map[string]bool{}
		t.discPage, t.discHasMore = 1, true
		t.discLoaded, t.discLoading, t.discErr = false, false, ""
	}
	if t.discLoading || !t.discHasMore {
		return
	}
	t.discLoading = true
	gen, page, cat, mood := t.discGen, t.discPage, t.discCatID, t.discMood
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), tvRequestTimeout)
		defer cancel()
		var items []tvbox.DiscoverItem
		var more bool
		var err error
		if mood == "" {
			items, more, err = cine.Discover(ctx, cat, page)
		} else { // the client expands a mood into its shelf and keywords
			items, err = cine.SearchDiscover(ctx, mood)
		}
		a.post(func() {
			if a.tv != t || t.discGen != gen {
				return
			}
			t.discLoading = false
			if err != nil {
				t.discErr = tvErrorText(err)
				return
			}
			if page == 1 { // here, not on click: a retry runs inside the list
				t.discList = ui.ListState{}
				if t.store != nil {
					items = tvbox.RankDiscoverItems(items, t.store.History(), t.store.Favorites(), t.state.SearchHistory)
				}
			}
			t.discLoaded = true
			added := 0
			for _, it := range items {
				if k := tvDiscoverKey(it); !t.discSeen[k] {
					t.discSeen[k] = true
					t.discItems = append(t.discItems, it)
					added++
				}
			}
			t.discPage++
			t.discHasMore = more && added > 0
		})
	}()
}

func (a *app) tvSelectDiscoverCat(id string) {
	t := a.ensureTV()
	if t.discCatID == id && t.discMood == "" && t.discErr == "" {
		return
	}
	t.discCatID, t.discMood = id, ""
	a.tvLoadDiscover(true)
}

// tvPickMood shows a mood's picks; picking the active mood again goes back to
// the shelf.
func (a *app) tvPickMood(m tvbox.MoodPreset) {
	t := a.ensureTV()
	t.discMood = onOff(t.discMood == m.Label, "", m.Label)
	a.tvLoadDiscover(true)
}

// tvOpenDiscoverItem searches every source for a 发现 title; with no source
// yet it opens 订阅管理 and searches once one is added.
func (a *app) tvOpenDiscoverItem(item tvbox.DiscoverItem) {
	t := a.ensureTV()
	title := strings.TrimSpace(item.Title)
	if title == "" {
		return
	}
	if !t.hasSources() {
		t.pendingSearch = title
		a.tvOpenSubDialog()
		a.toast = "先添加一个片源，就能直接搜索播放「" + title + "」"
		return
	}
	if t.loaded == nil && t.configLoading {
		t.pendingSearch = title
		a.toast = "订阅载入中，稍后自动搜索「" + title + "」"
		return
	}
	a.query = title
	a.tvSearch(title)
	a.toast = "正在全部片源中搜索「" + title + "」"
}

// --- 一键测速 ---

// tvProbeSites measures every site of the subscription, filling probes as
// each one answers. When it completes, failed sites can be hidden from search
// and the active site falls back to the fastest reachable one.
func (a *app) tvProbeSites() {
	t := a.ensureTV()
	cine := t.cine()
	sites := t.sites()
	if cine == nil || len(sites) == 0 || t.probing {
		return
	}
	t.probeGen++
	gen := t.probeGen
	t.probes, t.probing = map[string]tvbox.SiteProbe{}, true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), tvProbeTimeout)
		results := cine.ProbeSites(ctx, sites, func(p tvbox.SiteProbe) {
			a.post(func() {
				if a.tv == t && t.probeGen == gen {
					t.probes[p.SiteKey] = p
				}
			})
		})
		cancel()
		a.post(func() {
			a.tvFinishProbe(t, gen, sites, results)
		})
	}()
}

// tvMaybeAutoProbe runs a stale source check when the opt-in startup setting
// is enabled. Manual checks remain available at any time.
func (a *app) tvMaybeAutoProbe(t *tvApp) {
	if t == nil || !t.state.ProbeOnStartEnabled() || t.probing || t.cine() == nil || len(t.sites()) == 0 {
		return
	}
	if !t.state.ProbeAt.IsZero() && time.Since(t.state.ProbeAt) < tvProbeAutoInterval {
		return
	}
	a.tvProbeSites()
}

func (a *app) tvFinishProbe(t *tvApp, gen int, sites []tvbox.Site, results []tvbox.SiteProbe) (okCount, hiddenCount int) {
	if a.tv != t || t.probeGen != gen {
		return 0, 0
	}
	t.probing = false
	probes := make(map[string]tvbox.SiteProbe, len(sites))
	for _, p := range results {
		if p.SiteKey != "" {
			probes[p.SiteKey] = p
		}
	}
	current := make(map[string]bool, len(sites))
	for _, s := range sites {
		current[s.Key] = true
		p, found := probes[s.Key]
		if !found {
			p = tvbox.SiteProbe{SiteKey: s.Key, Failure: tvbox.ProbeNotRun}
		}
		p.SiteName = s.Name
		probes[s.Key] = p
		if p.OK {
			okCount++
		}
	}

	hidden := slices.Clone(t.state.HiddenSiteKeys)
	if okCount > 0 {
		if t.state.ProbeHideFailedEnabled() {
			hidden = slices.DeleteFunc(hidden, func(key string) bool { return current[key] })
			for _, s := range sites {
				if !probes[s.Key].OK {
					hidden = append(hidden, s.Key)
				}
			}
		} else {
			hidden = slices.DeleteFunc(hidden, func(key string) bool { return current[key] })
		}
	}
	hidden = slices.Compact(slices.Sorted(slices.Values(hidden)))
	hiddenCount = len(hidden)

	t.probes = probes
	at := time.Now()
	var saveErr error
	if t.store != nil {
		var st tvbox.State
		st, saveErr = t.store.SetProbeResults(probes, at, hidden)
		if saveErr == nil {
			t.state = st
		}
	} else {
		t.state.SiteProbes = probes
		t.state.ProbeAt = at
		t.state.HiddenSiteKeys = hidden
	}
	if saveErr != nil {
		t.state.SiteProbes = probes
		t.state.ProbeAt = at
		t.state.HiddenSiteKeys = hidden
	}

	if slices.Contains(hidden, t.activeSiteKey) {
		t.probeSwitchPending = true
		if !a.tvModalOpen() && !a.settingsOpen && t.player == nil {
			a.tvApplyProbeFallback(t)
		}
	}

	failed := len(sites) - okCount
	switch {
	case saveErr != nil:
		a.toast = fmt.Sprintf("片源体检完成，但保存结果失败：%s", saveErr)
	case okCount == 0:
		a.toast = fmt.Sprintf("片源体检完成：%d 个源均未响应，已保留现有片源", len(sites))
	case failed == 0:
		a.toast = fmt.Sprintf("片源体检完成：%d 个源全部可用", len(sites))
	case t.state.ProbeHideFailedEnabled():
		a.toast = fmt.Sprintf("片源体检完成：%d/%d 可用，已隐藏 %d 个失效源", okCount, len(sites), failed)
	default:
		a.toast = fmt.Sprintf("片源体检完成：%d/%d 可用，已保留全部片源", okCount, len(sites))
	}
	return okCount, hiddenCount
}

// fastestProbeSite returns the fastest reachable visible site, or the first
// visible site when no latency result is available.
func (t *tvApp) fastestProbeSite() (tvbox.Site, bool) {
	sites := t.visibleSites()
	if len(sites) == 0 {
		return tvbox.Site{}, false
	}
	best := -1
	for i, s := range sites {
		p, ok := t.probes[s.Key]
		if !ok || !p.OK {
			continue
		}
		if best < 0 || p.LatencyMs < t.probes[sites[best].Key].LatencyMs {
			best = i
		}
	}
	if best >= 0 {
		return sites[best], true
	}
	return sites[0], true
}

// tvApplyProbeFallback leaves a hidden active site when the UI is idle. While
// a menu, dialog, settings page, or player is open it waits for the next frame.
func (a *app) tvApplyProbeFallback(t *tvApp) {
	if t == nil || !t.probeSwitchPending || a.settingsOpen || a.tvModalOpen() || t.player != nil {
		return
	}
	t.probeSwitchPending = false
	if !t.state.HiddenSiteSet()[t.activeSiteKey] {
		return
	}
	site, ok := t.fastestProbeSite()
	if !ok || site.Key == t.activeSiteKey {
		return
	}
	t.activeSiteKey = site.Key
	t.state.ActiveSiteKey = site.Key
	t.saveState()
	t.resetSite()
	if t.root == tvRootVod && len(t.stack) == 0 {
		a.tvEnsureActiveLoaded()
	}
}

func (a *app) tvToggleProbeOnStart() {
	t := a.ensureTV()
	on := !t.state.ProbeOnStartEnabled()
	a.tvSetProbePrefs(on, t.state.ProbeHideFailedEnabled())
	if t.state.ProbeOnStartEnabled() != on {
		return
	}
	a.toast = onOff(on, "已开启启动时自动体检", "已关闭启动时自动体检")
}

func (a *app) tvToggleProbeHideFailed() {
	t := a.ensureTV()
	on := !t.state.ProbeHideFailedEnabled()
	a.tvSetProbePrefs(t.state.ProbeOnStartEnabled(), on)
	if t.state.ProbeHideFailedEnabled() != on {
		return
	}
	a.toast = onOff(on, "体检后将隐藏失效源", "体检后将保留失效源")
}

func (a *app) tvSetProbePrefs(onStart, hideFailed bool) {
	t := a.ensureTV()
	if t.store != nil {
		st, err := t.store.SetProbePrefs(onStart, hideFailed)
		if err != nil {
			a.toast = "保存失败：" + err.Error()
			return
		}
		t.state = st
		return
	}
	t.state.ProbeOnStart = &onStart
	t.state.ProbeHideFailed = &hideFailed
}

func (a *app) tvRestoreHiddenSites() {
	t := a.ensureTV()
	if len(t.state.HiddenSiteKeys) == 0 {
		return
	}
	if t.store != nil {
		st, err := t.store.SetHiddenSites(nil)
		if err != nil {
			a.toast = "恢复隐藏片源失败：" + err.Error()
			return
		}
		t.state = st
	} else {
		t.state.HiddenSiteKeys = nil
	}
	t.probeSwitchPending = false
	a.toast = "已恢复全部隐藏片源"
}

// probeVerdict is the one reason more than half of the sites failed for in a
// finished 一键测速, and how many did; 0 without one.
func (t *tvApp) probeVerdict() (n int, why string) {
	if t.probing {
		return 0, ""
	}
	sites := t.sites()
	count := map[string]int{}
	for _, s := range sites {
		if p := t.probes[s.Key]; !p.OK && p.Failure == tvbox.ProbeError && p.Err != "" {
			if count[p.Err]++; count[p.Err] > len(sites)/2 {
				why = p.Err
			}
		}
	}
	return count[why], why
}

// fastestProbe is the index among hits of the fastest reachable probed site,
// or -1 when none was probed.
func (t *tvApp) fastestProbe(hits []tvbox.Vod) int {
	best, bestMs := -1, 0
	for i, v := range hits {
		if p, ok := t.probes[v.SiteKey]; ok && p.OK && (best < 0 || p.LatencyMs < bestMs) {
			best, bestMs = i, p.LatencyMs
		}
	}
	return best
}

// --- 高级设置 ---

func (a *app) tvToggleFilterAds() {
	t := a.ensureTV()
	if t.store == nil {
		return
	}
	on := !t.state.AdsFiltered()
	st, err := t.store.SetFilterAds(on)
	if err != nil {
		a.toast = "保存失败：" + err.Error()
		return
	}
	t.state = st
	a.toast = onOff(on, "已开启 HLS 去广告，下一集起生效", "已关闭 HLS 去广告")
}

// tvErrorText is a calm Chinese message for the client's known errors.
func tvErrorText(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, tvbox.ErrEmptySubscription):
		return "订阅为空或无法解析"
	case errors.Is(err, tvbox.ErrUnsupportedType3):
		return "当前版本仅支持 CMS / T4 与内置片源，不支持 type-3 安卓源（JAR / 脚本）"
	case errors.Is(err, tvbox.ErrNoPlayableURL):
		if detail, ok := strings.CutPrefix(err.Error(), tvbox.ErrNoPlayableURL.Error()+": "); ok && strings.TrimSpace(detail) != "" {
			return strings.TrimSpace(detail)
		}
		return "站点没有返回可播放的地址"
	case errors.Is(err, tvbox.ErrNeedWebSniff):
		return "该线路需要网页嗅探或解析，请换一条线路"
	case errors.Is(err, context.DeadlineExceeded):
		return "请求超时，请稍后重试"
	case errors.Is(err, tvbox.ErrNotSubscription):
		return "这个地址打开的不是 TVBox 订阅（可能是普通网页），请确认复制的是订阅链接"
	case errors.Is(err, tvbox.ErrFirewallBlocked):
		return "对方网站的防火墙拦截了当前网络出口（IP），请切换网络或联系片源站点"
	}
	var timeout interface{ Timeout() bool }
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	switch code := tvbox.HTTPStatus(err); {
	case (errors.As(err, &timeout) && timeout.Timeout()) || isWinsockErrno(err, 10060):
		return "请求超时，请稍后重试"
	case errors.As(err, &dns):
		return "找不到这个网址的服务器，检查一下地址有没有写错"
	case isConnRefused(err):
		return "服务器拒绝连接，检查地址和端口，确认服务已经启动"
	case isWinsockErrno(err, 10065) || isWinsockErrno(err, 10051):
		return "网络不可达，检查网络和地址"
	case errors.As(err, &cert):
		return "服务器的 HTTPS 证书无效，可以试试把 https:// 换成 http://"
	case errors.Is(err, fs.ErrNotExist):
		return "找不到这个文件或地址"
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return fmt.Sprintf("服务器拒绝访问（HTTP %d），可能需要登录或链接已失效", code)
	case code == http.StatusNotFound:
		return "地址不存在（HTTP 404），检查链接是否完整、是否已失效"
	case code >= 500:
		return fmt.Sprintf("服务器出错了（HTTP %d），稍后再试", code)
	case code >= 400:
		return fmt.Sprintf("服务器拒绝了请求（HTTP %d）", code)
	case errors.As(err, new(*net.OpError)):
		return "连不上服务器，检查网络和地址"
	}
	return strings.TrimPrefix(err.Error(), "tvbox: ")
}

func isConnRefused(err error) bool {
	return errors.Is(err, syscall.ECONNREFUSED) || isWinsockErrno(err, 10061) // WSAECONNREFUSED on Windows
}

func isWinsockErrno(err error, code uintptr) bool {
	var errno syscall.Errno
	return errors.As(err, &errno) && uintptr(errno) == code
}

// --- Hub ---

// tvHubEncodeID names a VOD on the cross-mode timeline: its site and id.
func tvHubEncodeID(siteKey, vodID string) string { return siteKey + "::" + vodID }

func tvHubDecodeID(id string) (siteKey, vodID string, ok bool) {
	siteKey, vodID, ok = strings.Cut(id, "::")
	return siteKey, vodID, ok && siteKey != "" && vodID != ""
}

// tvHubProvider serves MyTV: its local watch history and a search over the
// subscription's first searchable sites. The hub calls it off the main
// goroutine, so it holds snapshots taken when it was made.
type tvHubProvider struct {
	t      *tvApp
	store  *tvbox.Store
	svc    tvbox.Service
	sites  []tvbox.Site
	sub    tvbox.Subscription
	hasSub bool
	depot  string
}

func newTVHubProvider(a *app, t *tvApp) tvHubProvider {
	p := tvHubProvider{
		t:     t,
		store: t.store,
		svc:   t.svc,
		sites: t.searchSites(tvHubSearchSites),
		depot: t.state.ActiveDepotURL,
	}
	if t.loaded == nil {
		p.sub, p.hasSub = t.initialSub()
	}
	return p
}

func (p tvHubProvider) Source() hub.Source { return hub.TVBox }

func (p tvHubProvider) Recent(context.Context) ([]hub.Item, error) {
	if p.store == nil {
		return nil, nil
	}
	hist := p.store.History()
	out := make([]hub.Item, 0, len(hist))
	for _, h := range hist {
		if h.SiteKey == "" || h.VodID == "" {
			continue
		}
		out = append(out, hub.Item{
			Source:    hub.TVBox,
			ID:        tvHubEncodeID(h.SiteKey, h.VodID),
			Episode:   h.EpisodeIdx + 1,
			Title:     h.Title,
			Author:    tvJoin(h.SiteName, h.EpisodeName),
			Cover:     h.CoverURL,
			Duration:  h.Duration,
			Progress:  h.Position,
			WatchedAt: h.UpdatedAt,
		})
	}
	return out, nil
}

func (p tvHubProvider) Search(ctx context.Context, q string) ([]hub.Item, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil, nil
	}
	sites := p.sites
	if len(sites) == 0 && p.hasSub && p.svc != nil {
		if cfg, err := tvLoadSubscription(ctx, p.svc, p.sub, p.depot); err == nil && cfg != nil {
			for _, s := range cfg.Sites {
				if len(sites) >= tvHubSearchSites {
					break
				}
				if s.Type.Supported() && s.API != "" && s.CanSearch() {
					sites = append(sites, s)
				}
			}
		}
	}
	var out []hub.Item
	if len(sites) > 0 && p.svc != nil {
		for _, h := range p.svc.SearchSites(ctx, sites, q, nil) {
			for _, v := range h.Items {
				if v.SearchOnly() {
					continue
				}
				out = append(out, hub.Item{
					Source: hub.TVBox,
					ID:     tvHubEncodeID(tvFirst(v.SiteKey, h.SiteKey), v.ID),
					Title:  v.Title,
					Author: tvJoin(tvFirst(v.SiteName, h.SiteName), v.Year, v.Remarks),
					Cover:  v.CoverURL,
				})
			}
		}
	}
	return out, nil
}

// tvHubOpen resumes a timeline or search entry in MyTV.
func (a *app) tvHubOpen(it hub.Item) {
	t := a.ensureTV()
	siteKey, vodID, ok := tvHubDecodeID(it.ID)
	if !ok {
		return
	}
	epIdx, route, pos := max(0, it.Episode-1), "", it.Progress
	if t.store != nil {
		if h, ok := t.store.LookupHistory(siteKey, vodID); ok {
			epIdx, route = h.EpisodeIdx, h.RouteFlag
			if pos == 0 {
				pos = h.Position
			}
		}
	}
	a.tvOpenVodAt(siteKey, tvbox.Vod{SiteKey: siteKey, ID: vodID, Title: it.Title, CoverURL: it.Cover}, epIdx, route, pos)
}

func tvFirst(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func tvJoin(vals ...string) string {
	var parts []string
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, " · ")
}
