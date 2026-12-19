package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"douyin/internal/tvbox"
)

const (
	defaultDiscoveryProviders     = "github,bing"
	defaultDiscoveryFetches       = 42
	defaultDiscoverySubscriptions = 6
	defaultDiscoverySites         = 12
	defaultDiscoveryTimeout       = 55 * time.Second
	maxDiscoveryDocument          = 2 << 20
	maxDiscoveryTree              = 4 << 20
	discoveryUserAgent            = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/131.0.0.0 Safari/537.36 JuStream-LineSearch/1.0"
)

var (
	discoveryQueries = []string{
		"TVBox 配置地址 JSON 接口",
		"TVBox 多仓 配置 地址",
		"TVBox 单仓 接口 订阅",
		"TVBox config json github",
	}
	discoveryURLRe        = regexp.MustCompile(`https?://[^\s"'<>\\]+`)
	base64MarkRe          = regexp.MustCompile(`[A-Za-z0-9]{8}\*\*`)
	blockedDiscoveryNames = []string{
		"久久热", "我要啪啪", "AV集中淫", "夜夜撸", "成人", "色情", "情色", "午夜福利",
		"约炮", "裸聊", "三级片", "18禁", "十八禁", "无码", "有码", "av资源", "jav",
		"porn", "hentai", "nsfw", "erotic",
		"威尼斯人", "太阳城集团", "新葡京", "在线赌场", "博彩", "开元棋牌", "澳门赌场",
		"真人荷官", "线上娱乐城", "送彩金",
	}
	blockedPublicPrefixes = mustPrefixes(
		"0.0.0.0/8",
		"100.64.0.0/10",
		"192.0.0.0/24",
		"192.0.2.0/24",
		"198.18.0.0/15",
		"198.51.100.0/24",
		"203.0.113.0/24",
		"240.0.0.0/4",
		"2001:db8::/32",
	)
	discoveryResolver = newDiscoveryDNSResolver()
)

type discoveryResult struct {
	sites  []tvbox.Site
	report discoveryReport
	queue  *candidateQueue
}

type discoveryReport struct {
	Providers     []string                 `json:"providers"`
	Queries       int                      `json:"queries"`
	Fetched       int                      `json:"fetched"`
	Candidates    int                      `json:"candidates"`
	Subscriptions []discoveredSubscription `json:"subscriptions,omitempty"`
	Sites         int                      `json:"sites"`
	Errors        []string                 `json:"errors,omitempty"`
	Writeback     *writebackReport         `json:"writeback,omitempty"`
}

type discoveredSubscription struct {
	Host      string `json:"host"`
	Sites     int    `json:"sites"`
	URL       string `json:"url,omitempty"`
	configURL string
	siteKeys  []string
}

type writebackReport struct {
	Saved    int      `json:"saved"`
	Existing int      `json:"existing"`
	Skipped  int      `json:"skipped"`
	Names    []string `json:"names,omitempty"`
	Errors   []string `json:"errors,omitempty"`
}

type parsedSubscription struct {
	sites      []tvbox.Site
	references []string
	recognized bool
}

type discoveryCandidate struct {
	url   string
	depth int
}

type candidateQueue struct {
	items []discoveryCandidate
	seen  map[string]bool
}

type fetchedDocument struct {
	body        []byte
	finalURL    string
	contentType string
}

type documentFetcher interface {
	Get(context.Context, string, http.Header, int64) (fetchedDocument, error)
}

type publicFetcher struct {
	client   *http.Client
	validate func(context.Context, *url.URL) error
}

type discoverer struct {
	fetcher       documentFetcher
	parser        *tvbox.Client
	bingURL       string
	githubAPIURL  string
	githubRawURL  string
	githubToken   string
	siteValidator func(context.Context, string) bool
	fetches       int
	maxFetches    int
}

var errDiscoveryBudget = errors.New("discovery fetch budget reached")

type discoveryDoHEndpoint struct {
	base  string
	query string
}

type discoveryDNSCacheEntry struct {
	ips   []net.IP
	until time.Time
}

type discoveryDNSResolver struct {
	client *http.Client
	mu     sync.Mutex
	cache  map[string]discoveryDNSCacheEntry
}

var discoveryDoHEndpoints = []discoveryDoHEndpoint{
	{"https://223.5.5.5/resolve", "type=1&name="},
	{"https://1.1.1.1/dns-query", "type=A&name="},
	{"https://8.8.8.8/resolve", "type=A&name="},
}

func mustPrefixes(values ...string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(values))
	for _, value := range values {
		out = append(out, netip.MustParsePrefix(value))
	}
	return out
}

func discoverTVBoxSites(parent context.Context, opt options) discoveryResult {
	ctx, cancel := context.WithTimeout(parent, opt.discoverTime)
	defer cancel()
	d := newDiscoverer(opt)
	return d.discover(ctx, opt)
}

func newDiscoverer(opt options) *discoverer {
	return &discoverer{
		fetcher:       newPublicFetcher(),
		parser:        tvbox.New(tvbox.Config{}),
		bingURL:       "https://www.bing.com/search",
		githubAPIURL:  "https://api.github.com",
		githubRawURL:  "https://raw.githubusercontent.com",
		githubToken:   strings.TrimSpace(os.Getenv("GITHUB_TOKEN")),
		siteValidator: isPublicSiteURL,
		maxFetches:    opt.discoverLimit,
	}
}

func newDiscoveryDNSResolver() *discoveryDNSResolver {
	return &discoveryDNSResolver{
		client: &http.Client{
			Transport: &http.Transport{
				Proxy:                 nil,
				ForceAttemptHTTP2:     true,
				TLSHandshakeTimeout:   5 * time.Second,
				ResponseHeaderTimeout: 5 * time.Second,
			},
			Timeout: 6 * time.Second,
		},
		cache: map[string]discoveryDNSCacheEntry{},
	}
}

func (r *discoveryDNSResolver) lookup(ctx context.Context, host string) ([]net.IP, error) {
	now := time.Now()
	r.mu.Lock()
	if entry, ok := r.cache[host]; ok && now.Before(entry.until) {
		ips := append([]net.IP(nil), entry.ips...)
		r.mu.Unlock()
		return ips, nil
	}
	r.mu.Unlock()

	var firstErr error
	for _, endpoint := range discoveryDoHEndpoints {
		queryURL := endpoint.base + "?" + endpoint.query + url.QueryEscape(host)
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, queryURL, nil)
		if err != nil {
			continue
		}
		request.Header.Set("Accept", "application/dns-json")
		response, err := r.client.Do(request)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(response.Body, 64<<10))
		response.Body.Close()
		if readErr != nil || response.StatusCode != http.StatusOK {
			if firstErr == nil {
				if readErr != nil {
					firstErr = readErr
				} else {
					firstErr = fmt.Errorf("DoH HTTP %d", response.StatusCode)
				}
			}
			continue
		}
		var document struct {
			Answer []struct {
				Type int    `json:"type"`
				Data string `json:"data"`
			} `json:"answer"`
		}
		if json.Unmarshal(body, &document) != nil {
			continue
		}
		var ips []net.IP
		seen := map[string]bool{}
		for _, answer := range document.Answer {
			if answer.Type != 1 {
				continue
			}
			ip := net.ParseIP(answer.Data)
			if ip == nil || !isPublicInternetIP(ip) || seen[ip.String()] {
				continue
			}
			seen[ip.String()] = true
			ips = append(ips, ip)
		}
		if len(ips) > 0 {
			r.mu.Lock()
			r.cache[host] = discoveryDNSCacheEntry{ips: append([]net.IP(nil), ips...), until: now.Add(5 * time.Minute)}
			r.mu.Unlock()
			return ips, nil
		}
	}
	if firstErr != nil {
		return nil, firstErr
	}
	return nil, errors.New("DoH 没有返回公网 IPv4 地址")
}

func (d *discoverer) discover(ctx context.Context, opt options) discoveryResult {
	result := discoveryResult{
		report: discoveryReport{
			Providers: splitDiscoveryList(opt.providers),
			Queries:   len(discoveryQueryList(opt.discoverQuery)),
		},
		queue: &candidateQueue{seen: map[string]bool{}},
	}
	for _, provider := range result.report.Providers {
		if ctx.Err() != nil || d.budgetReached() {
			break
		}
		switch strings.ToLower(strings.TrimSpace(provider)) {
		case "github":
			if err := d.seedGitHub(ctx, result.queue, opt); err != nil {
				d.addDiscoveryError(&result.report, "GitHub", err)
			}
		case "bing":
			for _, query := range discoveryQueryList(opt.discoverQuery) {
				if ctx.Err() != nil || d.budgetReached() {
					break
				}
				if err := d.seedBing(ctx, query, result.queue, opt); err != nil {
					d.addDiscoveryError(&result.report, "Bing", err)
				}
			}
		default:
			result.report.Errors = append(result.report.Errors, "忽略未知发现入口："+provider)
		}
	}

	seenAPIs := map[string]bool{}
	for len(result.queue.items) > 0 && ctx.Err() == nil && !d.budgetReached() {
		if len(result.sites) >= opt.discoverSites || len(result.report.Subscriptions) >= opt.discoverSubs {
			break
		}
		candidate := result.queue.pop()
		doc, err := d.get(ctx, candidate.url, nil, maxDiscoveryDocument)
		if err != nil {
			if !errors.Is(err, errDiscoveryBudget) {
				d.addDiscoveryError(&result.report, "抓取候选地址", err)
			}
			continue
		}
		parseLimit := min(opt.discoverSites-len(result.sites), perSubscriptionDiscoverySites(opt.discoverSites))
		parsed := d.parseDocument(ctx, doc, parseLimit)
		if parsed.recognized {
			for _, reference := range parsed.references {
				if candidate.depth < 2 {
					result.queue.add(reference, doc.finalURL, candidate.depth+1)
				}
			}
			remaining := opt.discoverSites - len(result.sites)
			if len(parsed.sites) == 0 || remaining <= 0 {
				continue
			}
			if len(result.report.Subscriptions) >= opt.discoverSubs {
				break
			}
			subscription := discoveredSubscription{
				Host:      urlHostname(candidate.url),
				URL:       "",
				Sites:     0,
				configURL: candidate.url,
			}
			if opt.showURL {
				subscription.URL = candidate.url
			}
			perSubscription := perSubscriptionDiscoverySites(opt.discoverSites)
			for _, site := range parsed.sites {
				key := strings.ToLower(strings.TrimSpace(site.API))
				if seenAPIs[key] {
					continue
				}
				seenAPIs[key] = true
				site.Key = discoveredSiteKey(site)
				site.Name = "网络发现 · " + cleanDiscoveryText(site.Name, site.Key)
				result.sites = append(result.sites, site)
				subscription.siteKeys = append(subscription.siteKeys, site.Key)
				subscription.Sites++
				if subscription.Sites >= perSubscription || len(result.sites) >= opt.discoverSites {
					break
				}
			}
			if subscription.Sites > 0 {
				result.report.Subscriptions = append(result.report.Subscriptions, subscription)
			}
			continue
		}
		if candidate.depth == 0 {
			for _, link := range extractCandidateURLs(doc.body) {
				result.queue.add(link, doc.finalURL, candidate.depth+1)
			}
		}
	}
	result.report.Sites = len(result.sites)
	result.report.Fetched = d.fetches
	result.report.Candidates = len(result.queue.seen)
	if ctx.Err() != nil {
		result.report.Errors = append(result.report.Errors, "自动发现超时，已保留已发现结果")
	}
	if d.budgetReached() {
		result.report.Errors = append(result.report.Errors, "已达到自动发现抓取上限")
	}
	return result
}

func (d *discoverer) get(ctx context.Context, rawURL string, headers http.Header, limit int64) (fetchedDocument, error) {
	if d.budgetReached() {
		return fetchedDocument{}, errDiscoveryBudget
	}
	d.fetches++
	return d.fetcher.Get(ctx, rawURL, headers, limit)
}

func (d *discoverer) budgetReached() bool {
	return d.maxFetches > 0 && d.fetches >= d.maxFetches
}

func (d *discoverer) seedBing(ctx context.Context, query string, queue *candidateQueue, opt options) error {
	rawURL := d.bingURL + "?format=rss&q=" + url.QueryEscape(query)
	doc, err := d.get(ctx, rawURL, nil, maxDiscoveryDocument)
	if err != nil {
		return err
	}
	var feed struct {
		Channel struct {
			Items []struct {
				Link        string `xml:"link"`
				Description string `xml:"description"`
			} `xml:"item"`
		} `xml:"channel"`
	}
	if err := xml.Unmarshal(doc.body, &feed); err != nil {
		return errors.New("搜索结果不是有效 RSS")
	}
	for index, item := range feed.Channel.Items {
		if index >= 5 {
			break
		}
		queue.add(item.Link, doc.finalURL, 0)
		for _, link := range extractCandidateURLs([]byte(item.Description)) {
			queue.add(link, doc.finalURL, 1)
		}
	}
	return nil
}

func (d *discoverer) seedGitHub(ctx context.Context, queue *candidateQueue, opt options) error {
	headers := http.Header{}
	headers.Set("Accept", "application/vnd.github+json")
	headers.Set("X-GitHub-Api-Version", "2022-11-28")
	if d.githubToken != "" {
		headers.Set("Authorization", "Bearer "+d.githubToken)
	}
	var repositories []githubRepository
	seenRepositories := map[string]bool{}
	var firstErr error
	for _, query := range []string{"tvbox config in:name,description", "tvbox in:name"} {
		if ctx.Err() != nil || d.budgetReached() {
			break
		}
		rawURL := d.githubAPIURL + "/search/repositories?q=" + url.QueryEscape(query) + "&sort=stars&order=desc&per_page=4"
		doc, err := d.get(ctx, rawURL, headers, 768<<10)
		if err != nil {
			if firstErr == nil && !errors.Is(err, errDiscoveryBudget) {
				firstErr = fmt.Errorf("搜索失败：%w", err)
			}
			continue
		}
		var page struct {
			Items []githubRepository `json:"items"`
		}
		if json.Unmarshal(doc.body, &page) != nil {
			continue
		}
		for _, repository := range page.Items {
			if repository.FullName != "" && repository.DefaultBranch != "" && !seenRepositories[repository.FullName] {
				seenRepositories[repository.FullName] = true
				repositories = append(repositories, repository)
			}
		}
	}
	for index, repository := range repositories {
		if index >= 6 || ctx.Err() != nil || d.budgetReached() {
			break
		}
		rawURL := d.githubAPIURL + "/repos/" + escapeURLPath(repository.FullName) +
			"/git/trees/" + escapeURLPath(repository.DefaultBranch) + "?recursive=1"
		doc, err := d.get(ctx, rawURL, headers, maxDiscoveryTree)
		if err != nil {
			if firstErr == nil && !errors.Is(err, errDiscoveryBudget) {
				firstErr = fmt.Errorf("文件树读取失败：%w", err)
			}
			continue
		}
		var tree struct {
			Truncated bool `json:"truncated"`
			Tree      []struct {
				Path string `json:"path"`
				Type string `json:"type"`
			} `json:"tree"`
		}
		if json.Unmarshal(doc.body, &tree) != nil || tree.Truncated {
			continue
		}
		type scoredPath struct {
			path  string
			score int
		}
		var candidates []scoredPath
		for _, entry := range tree.Tree {
			if entry.Type != "blob" {
				continue
			}
			if score := discoveryConfigFileScore(entry.Path); score > 0 {
				candidates = append(candidates, scoredPath{path: entry.Path, score: score})
			}
		}
		sort.SliceStable(candidates, func(i, j int) bool {
			if candidates[i].score != candidates[j].score {
				return candidates[i].score > candidates[j].score
			}
			return len(candidates[i].path) < len(candidates[j].path)
		})
		added := 0
		for _, candidate := range candidates {
			if added >= 8 {
				break
			}
			if len(queue.items) > 80 {
				break
			}
			rawURL := d.githubRawURL + "/" + escapeURLPath(repository.FullName) + "/" +
				escapeURLPath(repository.DefaultBranch) + "/" + escapeURLPath(candidate.path)
			queue.add(rawURL, "", 1)
			added++
		}
	}
	return firstErr
}

type githubRepository struct {
	FullName      string `json:"full_name"`
	DefaultBranch string `json:"default_branch"`
}

func escapeURLPath(raw string) string {
	parts := strings.Split(strings.Trim(raw, "/"), "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return strings.Join(parts, "/")
}

func discoveryConfigFileScore(raw string) int {
	lower := strings.ToLower(strings.ReplaceAll(raw, "\\", "/"))
	if strings.Contains(lower, "/.git/") || strings.Contains(lower, "node_modules/") ||
		strings.Contains(lower, "/live/") || strings.HasSuffix(lower, ".m3u") ||
		strings.HasSuffix(lower, ".m3u8") {
		return 0
	}
	extension := strings.ToLower(path.Ext(lower))
	if extension != ".json" && extension != ".txt" && extension != ".conf" {
		return 0
	}
	score := 1
	for keyword, weight := range map[string]int{
		"tvbox": 6, "config": 5, "setup": 3, "repo": 3, "source": 2,
		"单仓": 6, "聚合": 6, "多仓": 4, "接口": 3, "配置": 3, "订阅": 3,
	} {
		if strings.Contains(lower, strings.ToLower(keyword)) {
			score += weight
		}
	}
	if path.Base(lower) == "config.json" {
		score += 6
	}
	return score
}

func (d *discoverer) parseDocument(ctx context.Context, doc fetchedDocument, limit int) parsedSubscription {
	text := strings.TrimSpace(decodeDiscoveryText(string(doc.body)))
	if text == "" {
		return parsedSubscription{}
	}
	if target := singleDiscoveryURL(text); target != "" {
		if resolved := resolveDiscoveryURL(doc.finalURL, target); resolved != "" {
			return parsedSubscription{recognized: true, references: []string{resolved}}
		}
	}
	if references, ok := discoveryManifestURLs(text, doc.finalURL); ok {
		return parsedSubscription{recognized: true, references: references}
	}
	if strings.HasPrefix(text, "{") && strings.Contains(strings.ToLower(text), `"urls"`) &&
		!strings.Contains(strings.ToLower(text), `"sites"`) {
		return parsedSubscription{}
	}
	cfg, err := d.parser.ParseTextConfig(ctx, text)
	if err != nil {
		return parsedSubscription{}
	}
	if cfg == nil || (len(cfg.Sites) == 0 && cfg.Diag.TotalSites == 0) {
		return parsedSubscription{}
	}
	parsed := parsedSubscription{recognized: true}
	for _, site := range cfg.Sites {
		if site.Type != tvbox.SiteCMSJSON && site.Type != tvbox.SiteCMSXML && site.Type != tvbox.SiteT4 {
			continue
		}
		site = resolveDiscoveredSite(site, doc.finalURL)
		if strings.TrimSpace(site.API) == "" || !d.siteValidator(ctx, site.API) {
			continue
		}
		if !allowedDiscoveredSite(site) {
			continue
		}
		if site.Key == "" {
			site.Key = strings.ToLower(site.Name)
		}
		if site.Name == "" {
			site.Name = site.Key
		}
		parsed.sites = append(parsed.sites, site)
		if limit > 0 && len(parsed.sites) >= limit {
			break
		}
	}
	return parsed
}

func resolveDiscoveredSite(site tvbox.Site, base string) tvbox.Site {
	site.API = resolveReferenceValue(base, site.API)
	site.PlayURL = resolveReferenceValue(base, site.PlayURL)
	if hasRelativePrefix(site.Ext) {
		site.Ext = resolveReferenceValue(base, site.Ext)
	}
	return site
}

func allowedDiscoveredSite(site tvbox.Site) bool {
	text := strings.ToLower(strings.Join([]string{site.Key, site.Name, site.API}, " "))
	for _, marker := range blockedDiscoveryNames {
		if strings.Contains(text, strings.ToLower(marker)) {
			return false
		}
	}
	return true
}

func perSubscriptionDiscoverySites(total int) int {
	return max(2, total/2)
}

func saveUsableSubscriptions(ctx context.Context, store *tvbox.Store, subscriptions []discoveredSubscription, rep report, validate func(context.Context, string) error) writebackReport {
	var out writebackReport
	usableSites := map[string]bool{}
	for _, source := range rep.Sources {
		for _, route := range source.Routes {
			if route.Resolved {
				usableSites[source.SiteKey] = true
				break
			}
		}
	}
	existingURLs := map[string]bool{}
	for _, subscription := range store.LoadState().Subscriptions {
		existingURLs[strings.TrimSpace(subscription.URL)] = true
	}
	for _, subscription := range subscriptions {
		usable := false
		for _, key := range subscription.siteKeys {
			if usableSites[key] {
				usable = true
				break
			}
		}
		if !usable {
			out.Skipped++
			continue
		}
		configURL := strings.TrimSpace(subscription.configURL)
		if configURL == "" {
			out.Skipped++
			continue
		}
		if existingURLs[configURL] {
			out.Existing++
			continue
		}
		name := discoveredSubscriptionName(subscription)
		if validate != nil {
			verifyCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := validate(verifyCtx, configURL)
			cancel()
			if err != nil {
				out.Skipped++
				if len(out.Errors) < 8 {
					out.Errors = append(out.Errors, name+"：MyTV 无法重新读取该订阅")
				}
				continue
			}
		}
		if _, _, err := store.AddSubscription(name, configURL); err != nil {
			out.Skipped++
			if len(out.Errors) < 8 {
				out.Errors = append(out.Errors, name+"：写入 MyTV 失败")
			}
			continue
		}
		existingURLs[configURL] = true
		out.Saved++
		out.Names = append(out.Names, name)
	}
	return out
}

func discoveredSubscriptionName(subscription discoveredSubscription) string {
	parsed, err := url.Parse(subscription.configURL)
	base := ""
	if err == nil {
		base = path.Base(parsed.Path)
		if base == "." || base == "/" {
			base = ""
		}
	}
	name := "网络发现 · " + subscription.Host
	if base != "" {
		name += " · " + base
	}
	return cleanDiscoveryText(name, "网络发现")
}

func resolveReferenceValue(base, value string) string {
	value = strings.TrimSpace(value)
	if !hasRelativePrefix(value) {
		return value
	}
	return resolveDiscoveryURL(base, value)
}

func hasRelativePrefix(value string) bool {
	return strings.HasPrefix(value, "./") || strings.HasPrefix(value, "../") ||
		strings.HasPrefix(value, "/") || strings.HasPrefix(value, "//")
}

func decodeDiscoveryText(data string) string {
	trimmed := strings.TrimSpace(strings.TrimPrefix(data, "\ufeff"))
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		return trimmed
	}
	if strings.Contains(data, "**") {
		payload := data[strings.Index(data, "**")+2:]
		if match := base64MarkRe.FindStringIndex(data); match != nil {
			payload = data[match[1]:]
		}
		if decoded := decodeDiscoveryBase64(payload); decoded != "" {
			trimmed = decoded
		}
	}
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		return trimmed
	}
	if len(trimmed) >= 16 {
		if decoded := decodeDiscoveryBase64(trimmed); strings.HasPrefix(decoded, "{") ||
			strings.HasPrefix(decoded, "[") || strings.HasPrefix(decoded, "http") {
			return decoded
		}
	}
	return trimmed
}

func decodeDiscoveryBase64(raw string) string {
	raw = strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\n', '\r', '\t':
			return -1
		default:
			return r
		}
	}, raw)
	raw = strings.TrimRight(raw, "=")
	if raw == "" {
		return ""
	}
	for _, encoding := range []*base64.Encoding{base64.RawStdEncoding, base64.RawURLEncoding} {
		if decoded, err := encoding.DecodeString(raw); err == nil {
			return strings.TrimSpace(string(decoded))
		}
	}
	return ""
}

func discoveryManifestURLs(text, base string) ([]string, bool) {
	if !strings.HasPrefix(text, "{") {
		return nil, false
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal([]byte(text), &raw) != nil {
		return nil, false
	}
	urlsRaw, ok := raw["urls"]
	if !ok || len(urlsRaw) == 0 || string(urlsRaw) == "null" {
		return nil, false
	}
	if sitesRaw, ok := raw["sites"]; ok && len(sitesRaw) > 0 && string(sitesRaw) != "null" && string(sitesRaw) != "[]" {
		return nil, false
	}
	var entries []json.RawMessage
	if json.Unmarshal(urlsRaw, &entries) != nil {
		return nil, false
	}
	var refs []string
	for _, entry := range entries {
		var plain string
		if json.Unmarshal(entry, &plain) != nil {
			var object struct {
				URL string `json:"url"`
			}
			if json.Unmarshal(entry, &object) != nil {
				continue
			}
			plain = object.URL
		}
		if resolved := resolveDiscoveryURL(base, plain); resolved != "" {
			refs = append(refs, resolved)
		}
	}
	return refs, len(refs) > 0
}

func singleDiscoveryURL(text string) string {
	if strings.ContainsAny(text, " \r\n\t") {
		return ""
	}
	parsed, err := url.Parse(text)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return ""
	}
	return parsed.String()
}

func resolveDiscoveryURL(base, raw string) string {
	raw = strings.TrimSpace(html.UnescapeString(raw))
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	if base != "" {
		if baseURL, baseErr := url.Parse(base); baseErr == nil {
			parsed = baseURL.ResolveReference(parsed)
		}
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return ""
	}
	if parsed.Host == "" || parsed.User != nil {
		return ""
	}
	parsed.Fragment = ""
	parsed.Host = strings.ToLower(parsed.Host)
	return parsed.String()
}

func extractCandidateURLs(body []byte) []string {
	text := html.UnescapeString(strings.ReplaceAll(string(body), `\/`, `/`))
	matches := discoveryURLRe.FindAllString(text, 32)
	out := make([]string, 0, len(matches))
	seen := map[string]bool{}
	for _, match := range matches {
		cleaned := strings.TrimRight(match, `.,;:!?)]}'"`)
		resolved := resolveDiscoveryURL("", cleaned)
		if resolved == "" {
			continue
		}
		parsed, err := url.Parse(resolved)
		if err != nil {
			continue
		}
		blocked := discoveryConfigFileScore(parsed.Path) == 0 && !looksLikeConfigURL(resolved)
		if blocked || seen[resolved] {
			continue
		}
		seen[resolved] = true
		out = append(out, resolved)
	}
	return out
}

func looksLikeConfigURL(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil {
		return false
	}
	extension := strings.ToLower(path.Ext(parsed.Path))
	if extension == ".json" || extension == ".txt" || extension == ".conf" {
		return true
	}
	lower := strings.ToLower(parsed.Host + parsed.Path + "?" + parsed.RawQuery)
	for _, marker := range []string{"tvbox", "config", "setup", "subscribe", "接口", "配置", "订阅"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func (q *candidateQueue) add(raw, base string, depth int) {
	resolved := resolveDiscoveryURL(base, raw)
	if resolved == "" || q.seen[resolved] || len(q.seen) >= 160 {
		return
	}
	q.seen[resolved] = true
	q.items = append(q.items, discoveryCandidate{url: resolved, depth: depth})
}

func (q *candidateQueue) pop() discoveryCandidate {
	if len(q.items) == 0 {
		return discoveryCandidate{}
	}
	candidate := q.items[0]
	q.items = q.items[1:]
	return candidate
}

func newPublicFetcher() *publicFetcher {
	fetcher := &publicFetcher{validate: validateDiscoveryURL}
	dialer := &net.Dialer{Timeout: 6 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           publicDialContext(dialer),
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   6 * time.Second,
		ResponseHeaderTimeout: 8 * time.Second,
		IdleConnTimeout:       30 * time.Second,
		MaxIdleConns:          16,
	}
	fetcher.client = &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("重定向次数过多")
			}
			return fetcher.validate(req.Context(), req.URL)
		},
	}
	return fetcher
}

func (f *publicFetcher) Get(ctx context.Context, rawURL string, headers http.Header, limit int64) (fetchedDocument, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil || f.validate(ctx, parsed) != nil {
		return fetchedDocument{}, errors.New("地址不是可公开访问的 HTTP(S) URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return fetchedDocument{}, errors.New("无法创建请求")
	}
	req.Header.Set("User-Agent", discoveryUserAgent)
	req.Header.Set("Accept", "*/*")
	for name, values := range headers {
		for _, value := range values {
			req.Header.Add(name, value)
		}
	}
	resp, err := f.client.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return fetchedDocument{}, err
		}
		return fetchedDocument{}, errors.New("连接失败")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fetchedDocument{}, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return fetchedDocument{}, errors.New("读取响应失败")
	}
	if int64(len(body)) > limit {
		return fetchedDocument{}, errors.New("响应超过大小上限")
	}
	finalURL := rawURL
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}
	return fetchedDocument{
		body:        body,
		finalURL:    finalURL,
		contentType: resp.Header.Get("Content-Type"),
	}, nil
}

func validateDiscoveryURL(ctx context.Context, parsed *url.URL) error {
	if parsed == nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return errors.New("仅允许 HTTP(S)")
	}
	if parsed.User != nil {
		return errors.New("URL 不允许包含认证信息")
	}
	host := parsed.Hostname()
	if host == "" {
		return errors.New("URL 缺少主机名")
	}
	port := parsed.Port()
	if port == "" {
		if parsed.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	if !discoveryPortAllowed(port) {
		return errors.New("发现入口端口不在允许范围")
	}
	ips, err := resolvePublicHost(ctx, host)
	if err != nil || len(ips) == 0 {
		return errors.New("主机没有公网地址")
	}
	return nil
}

func discoveryPortAllowed(raw string) bool {
	switch raw {
	case "80", "443", "8080", "8443":
		return true
	default:
		return false
	}
}

func isPublicSiteURL(ctx context.Context, raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
		parsed.Hostname() == "" || parsed.User != nil {
		return false
	}
	if port := parsed.Port(); port != "" {
		number, err := strconv.Atoi(port)
		if err != nil || number < 1 || number > 65535 {
			return false
		}
	}
	ips, err := resolvePublicHost(ctx, parsed.Hostname())
	return err == nil && len(ips) > 0
}

func resolvePublicHost(ctx context.Context, host string) ([]net.IP, error) {
	if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil {
		if !isPublicInternetIP(ip) {
			return nil, errors.New("非公网 IP")
		}
		return []net.IP{ip}, nil
	}
	lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	addresses, err := net.DefaultResolver.LookupIPAddr(lookupCtx, host)
	if err == nil && len(addresses) > 0 {
		out := make([]net.IP, 0, len(addresses))
		fakeIP := false
		nonPublic := false
		for _, address := range addresses {
			if isDiscoveryFakeIP(address.IP) {
				fakeIP = true
				nonPublic = true
				continue
			}
			if !isPublicInternetIP(address.IP) {
				nonPublic = true
				continue
			}
			out = append(out, address.IP)
		}
		if !nonPublic && len(out) > 0 {
			return out, nil
		}
		if !fakeIP {
			return nil, errors.New("DNS 包含非公网地址")
		}
	}
	return discoveryResolver.lookup(ctx, host)
}

func isDiscoveryFakeIP(ip net.IP) bool {
	address, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	address = address.Unmap()
	return address.Is4() && address.As4()[0] == 198 &&
		(address.As4()[1] == 18 || address.As4()[1] == 19)
}

func publicDialContext(dialer *net.Dialer) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		ips, err := resolvePublicHost(ctx, host)
		if err != nil {
			return nil, err
		}
		var lastErr error
		for _, ip := range ips {
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return conn, nil
			}
			lastErr = err
		}
		if lastErr == nil {
			lastErr = errors.New("没有可用公网地址")
		}
		return nil, lastErr
	}
}

func isPublicInternetIP(ip net.IP) bool {
	address, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	address = address.Unmap()
	if !address.IsGlobalUnicast() || address.IsPrivate() || address.IsLoopback() ||
		address.IsLinkLocalUnicast() || address.IsLinkLocalMulticast() ||
		address.IsInterfaceLocalMulticast() || address.IsMulticast() || address.IsUnspecified() {
		return false
	}
	for _, prefix := range blockedPublicPrefixes {
		if prefix.Contains(address) {
			return false
		}
	}
	return true
}

func discoveryQueryList(extra string) []string {
	out := append([]string(nil), discoveryQueries...)
	seen := map[string]bool{}
	for _, query := range out {
		seen[query] = true
	}
	for _, query := range splitDiscoveryList(extra) {
		if !seen[query] {
			seen[query] = true
			out = append(out, query)
		}
	}
	return out
}

func splitDiscoveryList(raw string) []string {
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n'
	})
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		if value := strings.TrimSpace(field); value != "" {
			out = append(out, value)
		}
	}
	return out
}

func discoveredSiteKey(site tvbox.Site) string {
	identity := canonicalSiteAPI(site.API)
	alias := sourceAlias(site.Name)
	hash := sha256.Sum256([]byte(identity + "\x00" + alias))
	return "net-" + hex.EncodeToString(hash[:5])
}

func cleanDiscoveryText(value, fallback string) string {
	value = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, value))
	if value == "" {
		value = fallback
	}
	runes := []rune(value)
	if len(runes) > 48 {
		value = string(runes[:48])
	}
	return value
}

func urlHostname(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return parsed.Hostname()
}

func (d *discoverer) addDiscoveryError(report *discoveryReport, scope string, err error) {
	if err == nil || errors.Is(err, errDiscoveryBudget) {
		return
	}
	message := fmt.Sprintf("%s：%s", scope, safeDiscoveryError(err.Error()))
	if len(report.Errors) < 12 {
		report.Errors = append(report.Errors, message)
	}
}

func safeDiscoveryError(message string) string {
	message = discoveryURLRe.ReplaceAllString(message, "<url>")
	message = strings.Join(strings.Fields(message), " ")
	runes := []rune(message)
	if len(runes) > 160 {
		message = string(runes[:160])
	}
	return message
}
