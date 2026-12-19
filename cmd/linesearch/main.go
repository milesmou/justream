package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"douyin/internal/dongpian"
	"douyin/internal/tvbox"
)

const (
	defaultMaxSites   = 24
	defaultTimeout    = 150 * time.Second
	defaultRouteLimit = 8 * time.Second
)

type options struct {
	query          string
	episode        string
	profile        string
	subscription   string
	includeHidden  bool
	allowAds       bool
	resolve        bool
	showURL        bool
	json           bool
	maxSites       int
	timeout        time.Duration
	discover       bool
	discoverQuery  string
	providers      string
	discoverSites  int
	discoverLimit  int
	discoverSubs   int
	discoverTime   time.Duration
	saveDiscovered bool
	discoverAudit  bool
	reportDir      string
	cineflowAdd    string
	applyReport    string
}

type report struct {
	Query          string           `json:"query"`
	SelectedTitle  string           `json:"selectedTitle,omitempty"`
	Subscription   string           `json:"subscription"`
	SearchedSites  int              `json:"searchedSites"`
	SearchFailures []siteFailure    `json:"searchFailures,omitempty"`
	Candidates     []string         `json:"candidates,omitempty"`
	Discovery      *discoveryReport `json:"discovery,omitempty"`
	Sources        []sourceResult   `json:"sources,omitempty"`
}

type siteFailure struct {
	SiteKey  string `json:"siteKey"`
	SiteName string `json:"siteName"`
	Error    string `json:"error"`
}

type sourceResult struct {
	SiteKey  string        `json:"siteKey"`
	SiteName string        `json:"siteName"`
	Hits     int           `json:"hits"`
	Routes   []routeResult `json:"routes,omitempty"`
}

type routeResult struct {
	Name         string `json:"name"`
	Episode      string `json:"episode,omitempty"`
	EpisodeCount int    `json:"episodeCount"`
	Resolved     bool   `json:"resolved"`
	Status       string `json:"status"`
	Format       string `json:"format,omitempty"`
	TargetHost   string `json:"targetHost,omitempty"`
	StreamCount  int    `json:"streamCount,omitempty"`
	LatencyMs    int64  `json:"latencyMs,omitempty"`
	URL          string `json:"url,omitempty"`
	Error        string `json:"error,omitempty"`
}

type sourceService interface {
	SearchSites(context.Context, []tvbox.Site, string, func(tvbox.SearchHit)) []tvbox.SearchHit
	Detail(context.Context, tvbox.Site, string) (*tvbox.VodDetail, error)
	Play(context.Context, tvbox.Site, string, string) (*tvbox.PlayResult, error)
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("linesearch", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: go run ./cmd/linesearch -q 片名 [-episode 集数]")
		fmt.Fprintln(stderr, "       go run ./cmd/linesearch -discover-audit [-cineflow-add all|站点key,...]")
		fmt.Fprintln(stderr, "       go run ./cmd/linesearch -apply-report source-discovery.json -cineflow-add 站点key,...")
		fs.PrintDefaults()
	}

	var opt options
	fs.StringVar(&opt.query, "q", "", "要搜索的影片名称")
	fs.StringVar(&opt.episode, "episode", "", "要解析的集数或选集名称，默认第一条可用剧集")
	fs.StringVar(&opt.profile, "profile", "", "JuStream 数据目录；默认使用系统配置目录下的 Douyin")
	fs.StringVar(&opt.subscription, "subscription", "", "临时使用的订阅地址或文件，优先于本机当前订阅")
	fs.BoolVar(&opt.includeHidden, "include-hidden", false, "同时搜索上次片源体检隐藏的站点")
	fs.BoolVar(&opt.allowAds, "allow-ads", false, "包含懂片帝已知的水印广告线路")
	fs.BoolVar(&opt.resolve, "resolve", true, "尝试解析每条线路的播放地址")
	fs.BoolVar(&opt.showURL, "show-url", false, "在结果中包含解析后的完整播放地址")
	fs.BoolVar(&opt.json, "json", false, "输出 JSON")
	fs.IntVar(&opt.maxSites, "max-sites", defaultMaxSites, "最多搜索的站点数")
	fs.DurationVar(&opt.timeout, "timeout", defaultTimeout, "整体超时时间")
	fs.BoolVar(&opt.discover, "discover", false, "自动发现互联网上的 TVBox 订阅，并加入本次搜索")
	fs.StringVar(&opt.discoverQuery, "discover-query", "", "追加自动发现搜索词，多个搜索词用逗号分隔")
	fs.StringVar(&opt.providers, "discover-providers", defaultDiscoveryProviders, "自动发现入口，逗号分隔：github,bing")
	fs.IntVar(&opt.discoverSites, "discover-sites", defaultDiscoverySites, "自动发现最多处理的站点数（搜索或体检）")
	fs.BoolVar(&opt.saveDiscovered, "save-discovered", false, "把本轮有线路解析成功的发现订阅写入 MyTV，不切换当前订阅")
	fs.IntVar(&opt.discoverLimit, "discover-fetches", defaultDiscoveryFetches, "公开源发现最多抓取的文档数")
	fs.IntVar(&opt.discoverSubs, "discover-subscriptions", defaultDiscoverySubscriptions, "公开源发现最多验证的订阅数")
	fs.DurationVar(&opt.discoverTime, "discover-timeout", defaultDiscoveryTimeout, "公开源发现阶段的超时时间")
	fs.BoolVar(&opt.discoverAudit, "discover-audit", false, "搜索公开 TVBox 源、逐站体检并生成报告；不要求 -q")
	fs.StringVar(&opt.reportDir, "report-dir", defaultDiscoveryReportDirectory, "公开源发现报告的输出目录")
	fs.StringVar(&opt.cineflowAdd, "cineflow-add", "", "把报告中的可用站点写入 CineFlow 内置源：all 或逗号分隔的站点 key")
	fs.StringVar(&opt.applyReport, "apply-report", "", "从已有 source-discovery.json 按 -cineflow-add 选择写入，不重新抓取")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if opt.timeout <= 0 {
		fmt.Fprintln(stderr, "linesearch: -timeout 必须大于 0")
		return 2
	}
	if opt.discoverSites <= 0 {
		fmt.Fprintln(stderr, "linesearch: -discover-sites 必须大于 0")
		return 2
	}
	if opt.discoverLimit <= 0 {
		fmt.Fprintln(stderr, "linesearch: -discover-fetches 必须大于 0")
		return 2
	}
	if opt.discoverSubs <= 0 {
		fmt.Fprintln(stderr, "linesearch: -discover-subscriptions 必须大于 0")
		return 2
	}
	if opt.discoverTime <= 0 {
		fmt.Fprintln(stderr, "linesearch: -discover-timeout 必须大于 0")
		return 2
	}
	if strings.TrimSpace(opt.reportDir) == "" {
		fmt.Fprintln(stderr, "linesearch: -report-dir 不能为空")
		return 2
	}
	if strings.TrimSpace(opt.cineflowAdd) != "" {
		opt.discoverAudit = true
	}
	if strings.TrimSpace(opt.applyReport) != "" && strings.TrimSpace(opt.cineflowAdd) == "" {
		fmt.Fprintln(stderr, "linesearch: -apply-report 需要配合 -cineflow-add 使用")
		return 2
	}
	if opt.discoverAudit && opt.saveDiscovered {
		fmt.Fprintln(stderr, "linesearch: -discover-audit 不能与 -save-discovered 同时使用")
		return 2
	}
	if !opt.discoverAudit {
		if strings.TrimSpace(opt.query) == "" {
			fmt.Fprintln(stderr, "linesearch: -q 不能为空")
			return 2
		}
		if opt.maxSites <= 0 {
			fmt.Fprintln(stderr, "linesearch: -max-sites 必须大于 0")
			return 2
		}
	}
	if opt.saveDiscovered && !opt.resolve {
		fmt.Fprintln(stderr, "linesearch: -save-discovered 需要开启线路解析")
		return 2
	}
	if opt.saveDiscovered {
		opt.discover = true
	}

	ctx, cancel := context.WithTimeout(context.Background(), opt.timeout)
	defer cancel()

	profileRoot, tvDir := profilePaths(opt.profile)
	if strings.TrimSpace(opt.applyReport) != "" {
		return runApplyDiscoveryReport(ctx, opt, tvDir, stdout, stderr)
	}
	if opt.discoverAudit {
		return runDiscoveryAudit(ctx, opt, tvDir, stdout, stderr)
	}
	store := tvbox.NewStore(tvDir)
	state := store.LoadState()
	subscription := chooseSubscription(state, opt.subscription)

	client := tvbox.New(tvbox.Config{ProfileDir: tvDir})
	client.SetBuiltinBackend(dongpian.NewTVBoxBackend(dongpian.New(dongpian.Config{
		ProfileDir:     profileRoot,
		AllowAdSources: func() bool { return opt.allowAds },
	})))

	depot := ""
	if strings.TrimSpace(opt.subscription) == "" {
		depot = state.ActiveDepotURL
	}
	cfg, localErr := loadConfig(ctx, client, subscription, depot)
	var localSites []tvbox.Site
	localLimit := opt.maxSites
	if opt.discover {
		localLimit = max(0, localLimit-opt.discoverSites)
	}
	if localErr == nil {
		localSites = selectSites(cfg.Sites, state, localLimit, opt.includeHidden)
	} else if !opt.discover {
		fmt.Fprintln(stderr, "linesearch:", localErr)
		return 1
	}

	sites := localSites
	var discovery *discoveryResult
	if opt.discover {
		found := discoverTVBoxSites(ctx, opt)
		discovery = &found
		repDiscovery := found.report
		if localErr != nil {
			repDiscovery.Errors = append(repDiscovery.Errors, "本机订阅读取失败，本次仅搜索网络发现结果")
		}
		discovery.report = repDiscovery
		for _, site := range found.sites {
			if len(sites) >= opt.maxSites {
				break
			}
			duplicate := false
			for _, existing := range sites {
				if existing.Key == site.Key || existing.API == site.API {
					duplicate = true
					break
				}
			}
			if !duplicate {
				sites = append(sites, site)
			}
		}
	}
	rep, err := searchLines(ctx, client, sites, opt)
	rep.Subscription = subscription.Name
	if localErr != nil && opt.discover {
		rep.Subscription = subscription.Name + "（读取失败）"
	}
	if discovery != nil {
		if opt.saveDiscovered {
			validate := func(verifyCtx context.Context, rawURL string) error {
				loaded, loadErr := loadConfig(verifyCtx, client, tvbox.Subscription{URL: rawURL}, "")
				if loadErr != nil {
					return loadErr
				}
				if loaded == nil || len(loaded.Sites) == 0 {
					return errors.New("订阅没有可用站点")
				}
				return nil
			}
			written := saveUsableSubscriptions(ctx, store, discovery.report.Subscriptions, rep, validate)
			discovery.report.Writeback = &written
		}
		rep.Discovery = &discovery.report
	}
	if err != nil {
		fmt.Fprintln(stderr, "linesearch:", err)
		return 1
	}
	if err := writeReport(stdout, rep, opt); err != nil {
		fmt.Fprintln(stderr, "linesearch:", err)
		return 1
	}
	return 0
}

func profilePaths(raw string) (string, string) {
	root := strings.TrimSpace(raw)
	if root == "" {
		if base, err := os.UserConfigDir(); err == nil {
			root = filepath.Join(base, "Douyin")
		}
	}
	root = filepath.Clean(root)
	if strings.EqualFold(filepath.Base(root), "tvbox") {
		return filepath.Dir(root), root
	}
	return root, filepath.Join(root, "tvbox")
}

func chooseSubscription(state tvbox.State, override string) tvbox.Subscription {
	if raw := strings.TrimSpace(override); raw != "" {
		return tvbox.Subscription{Name: "命令行指定订阅", URL: raw}
	}
	for _, sub := range state.Subscriptions {
		if sub.ID == state.ActiveSubID && strings.TrimSpace(sub.URL) != "" {
			return sub
		}
	}
	for _, sub := range state.Subscriptions {
		if strings.TrimSpace(sub.URL) != "" {
			return sub
		}
	}
	return tvbox.Subscription{Name: tvbox.BuiltinCineFlowName, URL: tvbox.BuiltinCineFlowURL}
}

func loadConfig(ctx context.Context, client *tvbox.Client, sub tvbox.Subscription, depot string) (*tvbox.LoadedConfig, error) {
	if loader, ok := any(client).(tvbox.SubscriptionLoader); ok {
		return loader.LoadSubscription(ctx, sub, depot)
	}
	return client.LoadConfig(ctx, sub.URL, depot)
}

func selectSites(sites []tvbox.Site, state tvbox.State, limit int, includeHidden bool) []tvbox.Site {
	hidden := state.HiddenSiteSet()
	chosen := make([]tvbox.Site, 0, min(limit, len(sites)))
	used := map[string]bool{}
	add := func(site tvbox.Site) {
		if len(chosen) >= limit || used[site.Key] || !site.CanSearch() {
			return
		}
		if !includeHidden && hidden[site.Key] {
			return
		}
		used[site.Key] = true
		chosen = append(chosen, site)
	}
	for _, site := range sites {
		if site.Key == state.ActiveSiteKey {
			add(site)
			break
		}
	}
	for _, site := range sites {
		add(site)
	}
	return chosen
}

func searchLines(ctx context.Context, svc sourceService, sites []tvbox.Site, opt options) (report, error) {
	rep := report{Query: opt.query, SearchedSites: len(sites)}
	hits := svc.SearchSites(ctx, sites, opt.query, nil)
	for _, hit := range hits {
		if strings.TrimSpace(hit.Err) != "" {
			rep.SearchFailures = append(rep.SearchFailures, siteFailure{
				SiteKey:  hit.SiteKey,
				SiteName: hit.SiteName,
				Error:    safeDiscoveryError(hit.Err),
			})
		}
	}
	groups := tvbox.MergeSearchHits(opt.query, hits)
	for i, group := range groups {
		if i == 5 {
			break
		}
		rep.Candidates = append(rep.Candidates, group.Title)
	}
	if len(groups) == 0 {
		return rep, nil
	}

	group := groups[0]
	rep.SelectedTitle = group.Title
	sources, order := detailSources(group.Hits, sites)
	rep.Sources = sourceOrder(order, group.Hits)
	if len(sources) == 0 {
		return rep, nil
	}

	detail, err := tvbox.MergedDetail(ctx, svc.Detail, sources)
	if err != nil {
		return rep, err
	}
	routes := make([]routeResult, len(detail.Routes))
	var wait sync.WaitGroup
	slots := make(chan struct{}, 6)
	for i := range detail.Routes {
		if !opt.resolve {
			routes[i] = summarizeRoute(detail.Routes[i], opt.episode)
			continue
		}
		wait.Add(1)
		index := i
		go func() {
			defer wait.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			routes[index] = resolveRoute(ctx, svc, detail.Routes[index], opt.episode, opt.showURL)
		}()
	}
	wait.Wait()
	addRoutes(rep.Sources, detail.Routes, routes)
	return rep, nil
}

func detailSources(hits []tvbox.Vod, sites []tvbox.Site) ([]tvbox.DetailSource, []string) {
	byKey := make(map[string]tvbox.Site, len(sites))
	for _, site := range sites {
		byKey[site.Key] = site
	}
	seen := map[string]bool{}
	var out []tvbox.DetailSource
	var order []string
	for _, hit := range hits {
		site, ok := byKey[hit.SiteKey]
		if !ok || strings.TrimSpace(hit.ID) == "" {
			continue
		}
		key := hit.SiteKey + "\x00" + hit.ID
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, tvbox.DetailSource{Site: site, ID: hit.ID})
		if !contains(order, hit.SiteKey) {
			order = append(order, hit.SiteKey)
		}
	}
	return out, order
}

func sourceOrder(order []string, hits []tvbox.Vod) []sourceResult {
	counts := map[string]int{}
	names := map[string]string{}
	for _, hit := range hits {
		counts[hit.SiteKey]++
		if names[hit.SiteKey] == "" {
			names[hit.SiteKey] = hit.SiteName
		}
	}
	out := make([]sourceResult, 0, len(order))
	for _, key := range order {
		out = append(out, sourceResult{SiteKey: key, SiteName: names[key], Hits: counts[key]})
	}
	return out
}

func addRoutes(sources []sourceResult, routes []tvbox.PlayRoute, results []routeResult) {
	byKey := make(map[string]int, len(sources))
	for i := range sources {
		byKey[sources[i].SiteKey] = i
	}
	for i, route := range routes {
		key := ""
		if route.Origin != nil {
			key = route.Origin.Site.Key
		}
		at, ok := byKey[key]
		if !ok {
			continue
		}
		sources[at].Routes = append(sources[at].Routes, results[i])
	}
}

func summarizeRoute(route tvbox.PlayRoute, selector string) routeResult {
	result := routeResult{
		Name:         routeLabel(route),
		EpisodeCount: len(route.Episodes),
		Status:       "unchecked",
	}
	index, ok := chooseEpisode(route, selector)
	if !ok {
		result.Status = "no_episode"
		result.Error = "没有匹配的剧集"
		return result
	}
	result.Episode = route.Episodes[index].Name
	return result
}

func resolveRoute(parent context.Context, svc sourceService, route tvbox.PlayRoute, selector string, showURL bool) routeResult {
	result := summarizeRoute(route, selector)
	if result.Status == "no_episode" {
		return result
	}
	index, _ := chooseEpisode(route, selector)
	if route.Origin == nil {
		result.Status = "failed"
		result.Error = "线路缺少片源信息"
		return result
	}
	site, flag := route.EpisodeSource(route.Origin.Site, index)
	ctx, cancel := context.WithTimeout(parent, defaultRouteLimit)
	defer cancel()
	start := time.Now()
	res, err := svc.Play(ctx, site, flag, route.Episodes[index].URL)
	result.LatencyMs = time.Since(start).Milliseconds()
	if err != nil {
		result.Status = "failed"
		result.Error = safeDiscoveryError(err.Error())
		return result
	}
	if res == nil || strings.TrimSpace(res.URL) == "" {
		result.Status = "failed"
		result.Error = tvbox.ErrNoPlayableURL.Error()
		return result
	}
	result.StreamCount = len(res.Streams)
	if result.StreamCount == 0 {
		result.StreamCount = 1
	}
	result.Format = res.Format
	target, err := urlHost(res.URL)
	if err == nil {
		result.TargetHost = target
	}
	if res.Parse && !tvbox.IsDirectMediaURL(res.URL) {
		result.Status = "needs_web_sniff"
		result.Error = tvbox.ErrNeedWebSniff.Error()
		return result
	}
	result.Status = "resolved"
	result.Resolved = true
	if result.TargetHost == "" {
		result.TargetHost = target
	}
	if showURL {
		result.URL = res.URL
	}
	return result
}

func routeLabel(route tvbox.PlayRoute) string {
	if name := strings.TrimSpace(route.Flag); name != "" {
		return name
	}
	return "未命名线路"
}

var episodeNumberRe = regexp.MustCompile(`(?i)(?:第\s*0*(\d+)\s*(?:集|话|期|回)|ep?\s*0*(\d+)|更新至?\s*0*(\d+))`)

func chooseEpisode(route tvbox.PlayRoute, selector string) (int, bool) {
	selector = strings.TrimSpace(selector)
	if selector == "" {
		for i, episode := range route.Episodes {
			if strings.TrimSpace(episode.URL) != "" {
				return i, true
			}
		}
		return -1, false
	}
	if number, err := strconv.Atoi(selector); err == nil && number > 0 {
		for i, episode := range route.Episodes {
			if episode.Number == number || episodeMatchesNumber(episode, number) {
				if strings.TrimSpace(episode.URL) != "" {
					return i, true
				}
			}
		}
		if number <= len(route.Episodes) && strings.TrimSpace(route.Episodes[number-1].URL) != "" {
			return number - 1, true
		}
		return -1, false
	}
	needle := strings.ToLower(selector)
	for i, episode := range route.Episodes {
		if strings.Contains(strings.ToLower(episode.Name), needle) && strings.TrimSpace(episode.URL) != "" {
			return i, true
		}
	}
	return -1, false
}

func episodeMatchesNumber(episode tvbox.Episode, number int) bool {
	matches := episodeNumberRe.FindStringSubmatch(episode.Name)
	if matches == nil {
		return false
	}
	for _, raw := range matches[1:] {
		if raw == "" {
			continue
		}
		n, _ := strconv.Atoi(raw)
		if n == number {
			return true
		}
	}
	return false
}

func urlHost(raw string) (string, error) {
	req, err := http.NewRequest(http.MethodGet, raw, nil)
	if err != nil {
		return "", err
	}
	host := req.URL.Hostname()
	if host == "" {
		return "", errors.New("播放地址没有主机名")
	}
	if port := req.URL.Port(); port != "" {
		return net.JoinHostPort(host, port), nil
	}
	return host, nil
}

func writeReport(out io.Writer, rep report, opt options) error {
	if !opt.showURL {
		sources := make([]sourceResult, len(rep.Sources))
		for sourceIndex := range rep.Sources {
			sources[sourceIndex] = rep.Sources[sourceIndex]
			sources[sourceIndex].Routes = append([]routeResult(nil), rep.Sources[sourceIndex].Routes...)
			for routeIndex := range sources[sourceIndex].Routes {
				sources[sourceIndex].Routes[routeIndex].URL = ""
			}
		}
		rep.Sources = sources
	}
	if opt.json {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(rep)
	}
	fmt.Fprintf(out, "搜索：%s\n订阅：%s\n站点：%d 个，搜索失败 %d 个\n",
		rep.Query, rep.Subscription, rep.SearchedSites, len(rep.SearchFailures))
	if rep.Discovery != nil {
		fmt.Fprintf(out, "自动发现：抓取 %d 个地址，验证 %d 个订阅，加入 %d 个站点\n",
			rep.Discovery.Fetched, len(rep.Discovery.Subscriptions), rep.Discovery.Sites)
		for _, subscription := range rep.Discovery.Subscriptions {
			line := fmt.Sprintf("  - %s：%d 个站点", subscription.Host, subscription.Sites)
			if subscription.URL != "" {
				line += " · " + subscription.URL
			}
			fmt.Fprintln(out, line)
		}
		if rep.Discovery.Writeback != nil {
			writeback := rep.Discovery.Writeback
			fmt.Fprintf(out, "写回 MyTV：新增 %d 个，已存在 %d 个，跳过 %d 个\n",
				writeback.Saved, writeback.Existing, writeback.Skipped)
			for _, name := range writeback.Names {
				fmt.Fprintln(out, "  - 已保存："+name)
			}
			for _, problem := range writeback.Errors {
				fmt.Fprintln(out, "  写回提示："+problem)
			}
		}
		for _, problem := range rep.Discovery.Errors {
			fmt.Fprintln(out, "  发现提示："+problem)
		}
	}
	if len(rep.Candidates) > 1 {
		fmt.Fprintf(out, "候选标题：%s\n", strings.Join(rep.Candidates, "、"))
	}
	if rep.SelectedTitle == "" {
		fmt.Fprintln(out, "没有找到匹配的片源。")
		return nil
	}
	fmt.Fprintf(out, "结果：%s\n", rep.SelectedTitle)
	for _, source := range rep.Sources {
		fmt.Fprintf(out, "\n[%s] %s · %d 个片源结果 · %d 条线路\n",
			source.SiteKey, source.SiteName, source.Hits, len(source.Routes))
		for _, route := range source.Routes {
			detail := route.StatusLabel()
			if route.Episode != "" {
				detail += " · " + route.Episode
			}
			if route.LatencyMs > 0 {
				detail += fmt.Sprintf(" · %dms", route.LatencyMs)
			}
			if route.TargetHost != "" {
				detail += " · " + route.TargetHost
			}
			if opt.showURL && route.URL != "" {
				detail += " · " + route.URL
			}
			if route.Error != "" {
				detail += " · " + route.Error
			}
			fmt.Fprintf(out, "  - %s：%s\n", route.Name, detail)
		}
	}
	for _, failure := range rep.SearchFailures {
		fmt.Fprintf(out, "\n搜索失败：%s (%s)：%s\n", failure.SiteName, failure.SiteKey, failure.Error)
	}
	return nil
}

func (r routeResult) StatusLabel() string {
	switch r.Status {
	case "resolved":
		return "解析成功"
	case "needs_web_sniff":
		return "需要网页嗅探"
	case "no_episode":
		return "没有对应集"
	case "unchecked":
		return "未解析"
	default:
		return "解析失败"
	}
}

func contains(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}
