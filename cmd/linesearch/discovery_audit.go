package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"douyin/internal/tvbox"
)

const (
	defaultDiscoveryReportDirectory = "build.noindex/source-discovery"
	discoveryAuditWorkers           = 4
	discoveryAuditSiteTimeout       = 28 * time.Second
	discoveryAuditHomeTimeout       = 8 * time.Second
	discoveryAuditDetailTimeout     = 8 * time.Second
	discoveryAuditPlayTimeout       = 8 * time.Second
	discoveryAuditMediaTimeout      = 8 * time.Second
	discoveryAuditMediaBytes        = 2 << 10
)

const (
	auditStatusUnavailable = "unavailable"
	auditStatusBlocked     = "blocked"
	auditStatusAdSuspected = "ad_suspected"
	auditStatusUnsupported = "unsupported"
	auditStatusExisting    = "existing"
	auditStatusUnverified  = "unverified"
	auditStatusUsable      = "usable"
)

var excludedCineFlowMarkers = []string{
	"hhzy", "豪华",
	"hongniu", "红牛",
	"subo", "速播",
	"xinlang", "新浪",
	"ikun", "爱坤",
	"mdzy", "麻豆",
	"suoni", "索尼",
	"maotai", "茅台",
	"taopian", "淘片",
	"huyaapi", "虎牙采集",
}

type discoveryAuditReport struct {
	GeneratedAt string                `json:"generatedAt"`
	ShowURL     bool                  `json:"showUrl"`
	Discovery   discoveryReport       `json:"discovery"`
	Summary     discoveryAuditSummary `json:"summary"`
	Sites       []discoveredSiteAudit `json:"sites"`
	CineFlow    *cineFlowAddReport    `json:"cineFlow,omitempty"`
}

type discoveryAuditSummary struct {
	Discovered   int `json:"discovered"`
	HomeOK       int `json:"homeOk"`
	SamplePlayed int `json:"samplePlayed"`
	Usable       int `json:"usable"`
	Existing     int `json:"existing"`
	AdSuspected  int `json:"adSuspected"`
	Unavailable  int `json:"unavailable"`
	Unverified   int `json:"unverified"`
	Unsupported  int `json:"unsupported"`
	Blocked      int `json:"blocked"`
}

type discoveredSiteAudit struct {
	Key          string   `json:"key"`
	Name         string   `json:"name"`
	API          string   `json:"api"`
	Type         string   `json:"type"`
	Status       string   `json:"status"`
	Eligible     bool     `json:"eligible"`
	Existing     bool     `json:"existing,omitempty"`
	HomeOK       bool     `json:"homeOk"`
	Searchable   bool     `json:"searchable"`
	Categories   int      `json:"categories,omitempty"`
	LatencyMs    int64    `json:"latencyMs,omitempty"`
	AdSuspected  bool     `json:"adSuspected,omitempty"`
	AdHint       string   `json:"adHint,omitempty"`
	SampleTitle  string   `json:"sampleTitle,omitempty"`
	SampleRoute  string   `json:"sampleRoute,omitempty"`
	PlayResolved bool     `json:"playResolved,omitempty"`
	MediaChecked bool     `json:"mediaChecked,omitempty"`
	TargetHost   string   `json:"targetHost,omitempty"`
	SampleURL    string   `json:"sampleUrl,omitempty"`
	Reason       string   `json:"reason,omitempty"`
	Sources      []string `json:"sources,omitempty"`

	site tvbox.Site
}

type cineFlowAddReport struct {
	Requested string   `json:"requested"`
	Added     []string `json:"added,omitempty"`
	Skipped   []string `json:"skipped,omitempty"`
	Applied   bool     `json:"applied"`
	Revision  int      `json:"revision,omitempty"`
	ListFile  string   `json:"listFile,omitempty"`
	Error     string   `json:"error,omitempty"`
}

type auditSourceService interface {
	Home(context.Context, tvbox.Site) (*tvbox.HomeResult, error)
	Detail(context.Context, tvbox.Site, string) (*tvbox.VodDetail, error)
	Play(context.Context, tvbox.Site, string, string) (*tvbox.PlayResult, error)
}

type auditStreamChecker func(context.Context, *tvbox.PlayResult) error

func runDiscoveryAudit(
	ctx context.Context,
	opt options,
	tvDirectory string,
	stdout io.Writer,
	stderr io.Writer,
) int {
	client := tvbox.New(tvbox.Config{ProfileDir: tvDirectory})
	found := discoverTVBoxSites(ctx, opt)
	report := discoveryAuditReport{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		ShowURL:     opt.showURL,
		Discovery:   found.report,
	}

	currentConfig, currentErr := client.LoadConfig(ctx, tvbox.BuiltinCineFlowURL, "")
	var existingSites []tvbox.Site
	if currentErr == nil && currentConfig != nil {
		existingSites = append(existingSites, currentConfig.Sites...)
	} else {
		report.Discovery.Errors = append(report.Discovery.Errors, "读取当前 CineFlow 内置源失败")
	}

	streamChecker := func(checkCtx context.Context, play *tvbox.PlayResult) error {
		return checkAuditedMedia(checkCtx, client, play)
	}
	report.Sites = auditDiscoveredSites(ctx, client, found.sites, existingSites, isPublicSiteURL, streamChecker, opt.showURL)
	sourceHosts := discoverySourceHosts(found.report.Subscriptions)
	for index := range report.Sites {
		report.Sites[index].Sources = sourceHosts[report.Sites[index].Key]
	}
	report.Summary = summarizeDiscoveryAudit(report.Sites)

	if opt.cineflowAdd != "" {
		if currentErr != nil {
			report.CineFlow = &cineFlowAddReport{
				Requested: opt.cineflowAdd,
				Error:     "无法读取当前 CineFlow 列表，未写入",
			}
		} else {
			applied := applyCineFlowAdd(tvDirectory, opt.reportDir, opt.cineflowAdd, existingSites, report.Sites)
			report.CineFlow = &applied
		}
	}

	if err := writeDiscoveryAuditReport(opt.reportDir, report); err != nil {
		fmt.Fprintln(stderr, "linesearch:", err)
		return 1
	}
	writeDiscoveryAuditSummary(stdout, report, opt.reportDir)
	if report.CineFlow != nil && report.CineFlow.Error != "" {
		return 1
	}
	return 0
}

func runApplyDiscoveryReport(
	ctx context.Context,
	opt options,
	tvDirectory string,
	stdout io.Writer,
	stderr io.Writer,
) int {
	raw, err := os.ReadFile(strings.TrimSpace(opt.applyReport))
	if err != nil {
		fmt.Fprintln(stderr, "linesearch: 读取报告失败：", safeDiscoveryError(err.Error()))
		return 1
	}
	var report discoveryAuditReport
	if err := json.Unmarshal(raw, &report); err != nil {
		fmt.Fprintln(stderr, "linesearch: 报告格式无效：", safeDiscoveryError(err.Error()))
		return 1
	}
	hydrateReportAuditSites(&report)

	client := tvbox.New(tvbox.Config{ProfileDir: tvDirectory})
	currentConfig, currentErr := client.LoadConfig(ctx, tvbox.BuiltinCineFlowURL, "")
	if currentErr != nil {
		report.CineFlow = &cineFlowAddReport{
			Requested: opt.cineflowAdd,
			Error:     "无法读取当前 CineFlow 列表，未写入",
		}
	} else {
		var existing []tvbox.Site
		if currentConfig != nil {
			existing = append(existing, currentConfig.Sites...)
		}
		applied := applyCineFlowAdd(tvDirectory, opt.reportDir, opt.cineflowAdd, existing, report.Sites)
		report.CineFlow = &applied
	}
	if err := writeDiscoveryAuditReport(opt.reportDir, report); err != nil {
		fmt.Fprintln(stderr, "linesearch:", err)
		return 1
	}
	writeDiscoveryAuditSummary(stdout, report, opt.reportDir)
	if report.CineFlow != nil && report.CineFlow.Error != "" {
		return 1
	}
	return 0
}

func hydrateReportAuditSites(report *discoveryAuditReport) {
	if report == nil {
		return
	}
	for index := range report.Sites {
		audit := &report.Sites[index]
		if !audit.Eligible || audit.Status != auditStatusUsable {
			continue
		}
		audit.site = tvbox.Site{
			Key:        audit.Key,
			Name:       discoveredDisplayName(audit.Name),
			Type:       tvbox.SiteCMSJSON,
			API:        audit.API,
			Searchable: 1,
		}
	}
}

func applyCineFlowAdd(
	profileDirectory string,
	reportDirectory string,
	selection string,
	existing []tvbox.Site,
	audits []discoveredSiteAudit,
) cineFlowAddReport {
	report := cineFlowAddReport{Requested: selection}
	merged, added, skipped, mergeErr := mergeCineFlowSites(existing, audits, selection)
	report.Added = added
	report.Skipped = skipped
	if mergeErr != nil {
		report.Error = mergeErr.Error()
		return report
	}
	managedURL := strings.TrimSpace(os.Getenv(tvbox.BuiltinCineFlowSourcesEnv))
	if len(added) > 0 {
		if managedURL != "" {
			report.Error = "已配置 " + tvbox.BuiltinCineFlowSourcesEnv + "，生成的列表尚未生效；请托管该文件并更新环境变量，或取消环境变量后重新执行"
		} else {
			saved, saveErr := tvbox.SaveBuiltinCineFlowOverride(profileDirectory, merged)
			if saveErr != nil {
				report.Error = "写入 CineFlow 内置源失败：" + safeDiscoveryError(saveErr.Error())
			} else {
				report.Applied = true
				report.Revision = saved.Revision
				merged = saved
			}
		}
	}
	listPath := filepath.Join(reportDirectory, "cineflow-sites.json")
	if writeErr := writeBuiltinCineFlowFile(listPath, merged); writeErr != nil {
		listError := "生成 CineFlow 列表失败：" + safeDiscoveryError(writeErr.Error())
		if report.Error == "" {
			report.Error = listError
		} else {
			report.Error += "；" + listError
		}
	} else {
		report.ListFile = listPath
	}
	return report
}

func summarizeDiscoveryAudit(sites []discoveredSiteAudit) discoveryAuditSummary {
	summary := discoveryAuditSummary{Discovered: len(sites)}
	for _, site := range sites {
		if site.HomeOK {
			summary.HomeOK++
		}
		if site.PlayResolved {
			summary.SamplePlayed++
		}
		switch site.Status {
		case auditStatusUsable:
			summary.Usable++
		case auditStatusExisting:
			summary.Existing++
		case auditStatusAdSuspected:
			summary.AdSuspected++
		case auditStatusUnavailable:
			summary.Unavailable++
		case auditStatusUnverified:
			summary.Unverified++
		case auditStatusUnsupported:
			summary.Unsupported++
		case auditStatusBlocked:
			summary.Blocked++
		}
	}
	return summary
}

func discoverySourceHosts(subscriptions []discoveredSubscription) map[string][]string {
	hosts := make(map[string][]string)
	for _, subscription := range subscriptions {
		for _, key := range subscription.siteKeys {
			alreadyPresent := false
			for _, host := range hosts[key] {
				if host == subscription.Host {
					alreadyPresent = true
					break
				}
			}
			if !alreadyPresent {
				hosts[key] = append(hosts[key], subscription.Host)
			}
		}
	}
	return hosts
}

func auditDiscoveredSites(
	parent context.Context,
	service auditSourceService,
	sites []tvbox.Site,
	existing []tvbox.Site,
	validateURL func(context.Context, string) bool,
	streamChecker auditStreamChecker,
	includeURLs bool,
) []discoveredSiteAudit {
	results := make([]discoveredSiteAudit, len(sites))
	identities := newSourceIdentitySet(existing)
	slots := make(chan struct{}, discoveryAuditWorkers)
	var wait sync.WaitGroup
	for index, site := range sites {
		index, site := index, site
		wait.Add(1)
		go func() {
			defer wait.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			siteCtx, cancel := context.WithTimeout(parent, discoveryAuditSiteTimeout)
			results[index] = auditDiscoveredSite(siteCtx, service, site, identities, validateURL, streamChecker, includeURLs)
			cancel()
		}()
	}
	wait.Wait()
	return results
}

func auditDiscoveredSite(
	ctx context.Context,
	service auditSourceService,
	site tvbox.Site,
	identities sourceIdentitySet,
	validateURL func(context.Context, string) bool,
	streamChecker auditStreamChecker,
	includeURLs bool,
) discoveredSiteAudit {
	displayName := discoveredDisplayName(site.Name)
	result := discoveredSiteAudit{
		Key:        site.Key,
		Name:       displayName,
		API:        site.API,
		Type:       site.Type.Label(),
		Searchable: site.CanSearch(),
		site:       site,
	}
	if marker := excludedCineFlowSource(site); marker != "" {
		result.Status = auditStatusBlocked
		result.Reason = "命中已知广告或水印源名单：" + marker
		return result
	}
	if !site.Type.Supported() || site.API == "" {
		result.Status = auditStatusUnsupported
		result.Reason = "协议不在可检测范围"
		return result
	}

	homeCtx, cancelHome := context.WithTimeout(ctx, discoveryAuditHomeTimeout)
	started := time.Now()
	home, homeErr := service.Home(homeCtx, site)
	result.LatencyMs = time.Since(started).Milliseconds()
	cancelHome()
	if homeErr != nil {
		result.Status = auditStatusUnavailable
		result.Reason = safeDiscoveryError(homeErr.Error())
		return result
	}
	result.HomeOK = true
	if home != nil {
		result.Categories = len(home.Categories)
		if hint := tvbox.ProbeAdHint(home); hint != "" {
			result.AdSuspected = true
			result.AdHint = hint
		}
	}
	if result.AdSuspected {
		result.Status = auditStatusAdSuspected
		result.Reason = "首页元数据含疑似广告：" + result.AdHint
		return result
	}
	if identities.contains(site) {
		result.Status = auditStatusExisting
		result.Existing = true
		result.Reason = "CineFlow 已有同一站点或同源地址"
		return result
	}
	if reason := cineFlowCompatibilityReason(site); reason != "" {
		result.Status = auditStatusUnsupported
		result.Reason = reason
		return result
	}
	if home == nil || result.Categories == 0 {
		result.Status = auditStatusUnverified
		result.Reason = "首页可访问但没有分类，未验证点播"
		return result
	}

	sample, sampleErr := selectAuditSample(home)
	if sampleErr != nil {
		result.Status = auditStatusUnverified
		result.Reason = sampleErr.Error()
		return result
	}
	result.SampleTitle = strings.TrimSpace(sample.Title)
	detailCtx, cancelDetail := context.WithTimeout(ctx, discoveryAuditDetailTimeout)
	detail, detailErr := service.Detail(detailCtx, site, sample.ID)
	cancelDetail()
	if detailErr != nil || detail == nil {
		result.Status = auditStatusUnverified
		result.Reason = "示例影片详情不可用"
		if detailErr != nil {
			result.Reason += "：" + safeDiscoveryError(detailErr.Error())
		}
		return result
	}
	routeIndex, episodeIndex, ok := selectAuditEpisode(detail.Routes)
	if !ok {
		result.Status = auditStatusUnverified
		result.Reason = "示例影片没有可播放剧集"
		return result
	}
	route := detail.Routes[routeIndex]
	playSite, flag := site, routeLabel(route)
	if route.Origin != nil {
		playSite, flag = route.EpisodeSource(site, episodeIndex)
	}
	episode := route.Episodes[episodeIndex]
	result.SampleRoute = flag
	playCtx, cancelPlay := context.WithTimeout(ctx, discoveryAuditPlayTimeout)
	play, playErr := service.Play(playCtx, playSite, flag, episode.URL)
	cancelPlay()
	if playErr != nil || play == nil || strings.TrimSpace(play.URL) == "" {
		result.Status = auditStatusUnverified
		result.Reason = "示例线路解析失败"
		if playErr != nil {
			result.Reason += "：" + safeDiscoveryError(playErr.Error())
		}
		return result
	}
	if play.Parse && !tvbox.IsDirectMediaURL(play.URL) {
		result.Status = auditStatusUnverified
		result.Reason = "示例线路需要网页嗅探，不是可直用的媒体地址"
		return result
	}
	result.PlayResolved = true
	if host, hostErr := urlHost(play.URL); hostErr == nil {
		result.TargetHost = host
	}
	if includeURLs {
		result.SampleURL = play.URL
	}
	if validateURL != nil && !validateURL(ctx, play.URL) {
		result.Status = auditStatusUnverified
		result.Reason = "示例媒体地址不是公开 HTTP(S) 地址"
		return result
	}
	if streamChecker != nil {
		if mediaErr := streamChecker(ctx, play); mediaErr != nil {
			result.Status = auditStatusUnverified
			result.Reason = "示例媒体请求失败：" + safeDiscoveryError(mediaErr.Error())
			return result
		}
	}
	result.MediaChecked = true
	result.Status = auditStatusUsable
	result.Eligible = true
	return result
}

func cineFlowCompatibilityReason(site tvbox.Site) string {
	if site.Type != tvbox.SiteCMSJSON || !site.CanSearch() {
		return "CineFlow 内置源仅接受可关键词搜索的 MacCMS JSON 站点"
	}
	var missing []string
	if len(site.Headers) > 0 {
		missing = append(missing, "站点请求头")
	}
	if strings.Contains(site.API, "|") {
		missing = append(missing, "API 内联请求头")
	}
	if strings.TrimSpace(site.PlayURL) != "" {
		missing = append(missing, "播放解析地址")
	}
	if len(missing) > 0 {
		return "站点依赖" + strings.Join(missing, "、") + "，CineFlow 内置列表无法保留"
	}
	return ""
}

func selectAuditSample(home *tvbox.HomeResult) (tvbox.Vod, error) {
	if home == nil {
		return tvbox.Vod{}, errors.New("首页没有返回内容")
	}
	for _, item := range home.Items {
		if strings.TrimSpace(item.ID) != "" && !item.Folder && strings.TrimSpace(item.Action) == "" {
			return item, nil
		}
	}
	return tvbox.Vod{}, errors.New("首页没有可用于验证点播的影片")
}

func selectAuditEpisode(routes []tvbox.PlayRoute) (int, int, bool) {
	for routeIndex, route := range routes {
		for episodeIndex, episode := range route.Episodes {
			if strings.TrimSpace(episode.URL) != "" {
				return routeIndex, episodeIndex, true
			}
		}
	}
	return -1, -1, false
}

func checkAuditedMedia(parent context.Context, client *tvbox.Client, play *tvbox.PlayResult) error {
	if play == nil || strings.TrimSpace(play.URL) == "" {
		return tvbox.ErrNoPlayableURL
	}
	request, err := http.NewRequestWithContext(parent, http.MethodGet, play.URL, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Range", fmt.Sprintf("bytes=0-%d", discoveryAuditMediaBytes-1))
	for name, value := range play.Headers {
		request.Header.Set(name, value)
	}
	checkCtx, cancel := context.WithTimeout(parent, discoveryAuditMediaTimeout)
	defer cancel()
	request = request.WithContext(checkCtx)
	response, err := client.MediaClient().Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, discoveryAuditMediaBytes))
	if err != nil {
		return err
	}
	contentType := strings.ToLower(response.Header.Get("Content-Type"))
	trimmed := strings.TrimSpace(strings.TrimPrefix(string(body), "\ufeff"))
	if strings.Contains(contentType, "text/html") || strings.HasPrefix(strings.ToLower(trimmed), "<!doctype html") ||
		strings.HasPrefix(strings.ToLower(trimmed), "<html") {
		return errors.New("媒体地址返回了网页")
	}
	isHLS := strings.Contains(strings.ToLower(play.Format), "hls") ||
		strings.Contains(strings.ToLower(request.URL.Path), ".m3u8")
	if isHLS && !strings.HasPrefix(strings.ToUpper(trimmed), "#EXTM3U") {
		return errors.New("HLS 地址没有返回 #EXTM3U")
	}
	return nil
}

type sourceIdentitySet struct {
	keys    map[string]bool
	apis    map[string]bool
	aliases map[string]bool
}

func newSourceIdentitySet(sites []tvbox.Site) sourceIdentitySet {
	set := sourceIdentitySet{
		keys:    map[string]bool{},
		apis:    map[string]bool{},
		aliases: map[string]bool{},
	}
	for _, site := range sites {
		set.add(site)
	}
	return set
}

func (set sourceIdentitySet) add(site tvbox.Site) {
	if key := strings.ToLower(strings.TrimSpace(site.Key)); key != "" {
		set.keys[key] = true
	}
	if api := canonicalSiteAPI(site.API); api != "" {
		set.apis[api] = true
	}
	if alias := sourceAlias(discoveredDisplayName(site.Name)); alias != "" {
		set.aliases[alias] = true
	}
}

func (set sourceIdentitySet) contains(site tvbox.Site) bool {
	if key := strings.ToLower(strings.TrimSpace(site.Key)); key != "" && set.keys[key] {
		return true
	}
	if api := canonicalSiteAPI(site.API); api != "" && set.apis[api] {
		return true
	}
	alias := sourceAlias(discoveredDisplayName(site.Name))
	return alias != "" && set.aliases[alias]
}

func canonicalSiteAPI(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" {
		return strings.ToLower(strings.TrimSpace(raw))
	}
	host := strings.ToLower(parsed.Host)
	if strings.HasSuffix(host, ":80") && parsed.Scheme == "http" {
		host = strings.TrimSuffix(host, ":80")
	}
	if strings.HasSuffix(host, ":443") && parsed.Scheme == "https" {
		host = strings.TrimSuffix(host, ":443")
	}
	pathValue := strings.TrimRight(parsed.EscapedPath(), "/")
	if pathValue == "" {
		pathValue = "/"
	}
	return host + pathValue
}

func sourceAlias(raw string) string {
	value := strings.ToLower(discoveredDisplayName(raw))
	value = strings.Map(func(character rune) rune {
		switch character {
		case ' ', '\t', '\r', '\n', '-', '_', '·', '.', '|', '/':
			return -1
		default:
			return character
		}
	}, value)
	for {
		trimmed := value
		for _, suffix := range []string{"m3u8", "资源网", "资源", "影视", "线路", "采集", "官源", "高清", "网"} {
			if strings.HasSuffix(trimmed, suffix) {
				trimmed = strings.TrimSuffix(trimmed, suffix)
				break
			}
		}
		if trimmed == value || trimmed == "" {
			return trimmed
		}
		value = trimmed
	}
}

func discoveredDisplayName(raw string) string {
	value := strings.TrimSpace(raw)
	value = strings.TrimPrefix(value, "网络发现 · ")
	value = strings.Map(func(character rune) rune {
		if unicode.IsLetter(character) || unicode.IsNumber(character) {
			return character
		}
		if unicode.IsSpace(character) {
			return ' '
		}
		return -1
	}, value)
	value = strings.Join(strings.Fields(value), " ")
	return strings.TrimSpace(value)
}

func excludedCineFlowSource(site tvbox.Site) string {
	host := ""
	if parsed, err := url.Parse(site.API); err == nil {
		host = strings.ToLower(parsed.Hostname())
	}
	text := strings.ToLower(strings.Join([]string{site.Key, discoveredDisplayName(site.Name), host}, " "))
	for _, marker := range excludedCineFlowMarkers {
		if strings.Contains(text, strings.ToLower(marker)) {
			return marker
		}
	}
	return ""
}

func mergeCineFlowSites(
	existing []tvbox.Site,
	audits []discoveredSiteAudit,
	selection string,
) (tvbox.BuiltinCineFlowList, []string, []string, error) {
	allSelected, selectedKeys, selectionErr := parseCineFlowSelection(selection)
	if selectionErr != nil {
		return tvbox.BuiltinCineFlowList{}, nil, nil, selectionErr
	}
	document := tvbox.BuiltinCineFlowList{SchemaVersion: 1}
	identities := sourceIdentitySet{
		keys:    map[string]bool{},
		apis:    map[string]bool{},
		aliases: map[string]bool{},
	}
	for _, site := range existing {
		if site.Type != tvbox.SiteCMSJSON || strings.TrimSpace(site.API) == "" {
			continue
		}
		site.Name = discoveredDisplayName(site.Name)
		document.Sites = append(document.Sites, tvbox.BuiltinCineFlowSite{
			Key: site.Key, Name: site.Name, API: site.API,
		})
		identities.add(site)
	}

	selected := make([]discoveredSiteAudit, 0, len(audits))
	if allSelected {
		selected = append(selected, audits...)
	} else {
		byKey := make(map[string]discoveredSiteAudit, len(audits))
		for _, audit := range audits {
			byKey[strings.ToLower(audit.Key)] = audit
		}
		var unknown []string
		for _, key := range selectedKeys {
			audit, ok := byKey[strings.ToLower(key)]
			if !ok {
				unknown = append(unknown, key)
				continue
			}
			selected = append(selected, audit)
		}
		if len(unknown) > 0 {
			sort.Strings(unknown)
			return tvbox.BuiltinCineFlowList{}, nil, nil, fmt.Errorf("报告中没有这些站点：%s", strings.Join(unknown, ", "))
		}
	}

	var added []string
	var skipped []string
	for _, audit := range selected {
		if !audit.Eligible || audit.Status != auditStatusUsable {
			reason := audit.Reason
			if reason == "" {
				reason = auditStatusLabel(audit.Status)
			}
			skipped = append(skipped, audit.Key+"："+reason)
			continue
		}
		if identities.contains(audit.site) {
			skipped = append(skipped, audit.Key+"：与现有 CineFlow 源重复")
			continue
		}
		name := discoveredDisplayName(audit.Name)
		document.Sites = append(document.Sites, tvbox.BuiltinCineFlowSite{
			Key: audit.Key, Name: name, API: audit.site.API,
		})
		identities.add(tvbox.Site{Key: audit.Key, Name: name, API: audit.site.API, Type: tvbox.SiteCMSJSON})
		added = append(added, audit.Key+" · "+name)
	}
	return document, added, skipped, nil
}

func parseCineFlowSelection(raw string) (bool, []string, error) {
	parts := make([]string, 0, strings.Count(raw, ",")+1)
	for _, part := range strings.Split(raw, ",") {
		if value := strings.TrimSpace(part); value != "" {
			parts = append(parts, value)
		}
	}
	if len(parts) == 1 && strings.EqualFold(parts[0], "all") {
		return true, nil, nil
	}
	keys := make([]string, 0, len(parts))
	seen := map[string]bool{}
	for _, part := range parts {
		if strings.EqualFold(part, "all") {
			return false, nil, errors.New("all 不能与其他站点 key 混用")
		}
		lower := strings.ToLower(part)
		if !seen[lower] {
			seen[lower] = true
			keys = append(keys, part)
		}
	}
	if len(keys) == 0 {
		return false, nil, errors.New("未指定站点 key")
	}
	return false, keys, nil
}

func writeDiscoveryAuditReport(directory string, report discoveryAuditReport) error {
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	if err := os.WriteFile(filepath.Join(directory, "source-discovery.json"), raw, 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(directory, "source-discovery.md"), []byte(discoveryAuditMarkdown(report)), 0o644)
}

func writeBuiltinCineFlowFile(path string, document tvbox.BuiltinCineFlowList) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	return os.WriteFile(path, raw, 0o644)
}

func discoveryAuditMarkdown(report discoveryAuditReport) string {
	var output strings.Builder
	fmt.Fprintln(&output, "# 公开 TVBox 源发现与站点体检报告")
	fmt.Fprintln(&output)
	fmt.Fprintf(&output, "- 生成时间：`%s`\n", report.GeneratedAt)
	fmt.Fprintf(&output, "- 发现入口：`%s`\n", strings.Join(report.Discovery.Providers, "、"))
	fmt.Fprintf(&output, "- 抓取地址：`%d`，候选地址：`%d`\n", report.Discovery.Fetched, report.Discovery.Candidates)
	fmt.Fprintf(&output, "- 验证订阅：`%d`，发现站点：`%d`\n", len(report.Discovery.Subscriptions), report.Summary.Discovered)
	fmt.Fprintf(&output, "- 首页可访问：`%d`，示例线路解析：`%d`，技术可用：`%d`\n",
		report.Summary.HomeOK, report.Summary.SamplePlayed, report.Summary.Usable)
	fmt.Fprintf(&output, "- 已有同源：`%d`，疑似广告：`%d`，已知屏蔽：`%d`，不可用：`%d`，待验证：`%d`，格式不支持：`%d`\n\n",
		report.Summary.Existing, report.Summary.AdSuspected, report.Summary.Blocked,
		report.Summary.Unavailable, report.Summary.Unverified, report.Summary.Unsupported)
	fmt.Fprintln(&output, "> 本报告验证 API、首页、示例线路和媒体响应；视频画面中的新硬编码水印仍需抽帧复核后再选择 `-cineflow-add all`。")
	fmt.Fprintln(&output)
	if report.CineFlow != nil {
		fmt.Fprintln(&output, "## CineFlow 写入")
		fmt.Fprintln(&output)
		fmt.Fprintf(&output, "- 选择：`%s`\n", auditMDCell(report.CineFlow.Requested))
		fmt.Fprintf(&output, "- 已写入本地内置源：`%t`\n", report.CineFlow.Applied)
		if report.CineFlow.Revision > 0 {
			fmt.Fprintf(&output, "- 列表版本：`%d`\n", report.CineFlow.Revision)
		}
		if report.CineFlow.ListFile != "" {
			fmt.Fprintf(&output, "- 完整列表：`%s`\n", auditMDCell(report.CineFlow.ListFile))
		}
		for _, added := range report.CineFlow.Added {
			fmt.Fprintf(&output, "- 新增：%s\n", auditMDCell(added))
		}
		for _, skipped := range report.CineFlow.Skipped {
			fmt.Fprintf(&output, "- 跳过：%s\n", auditMDCell(skipped))
		}
		if report.CineFlow.Error != "" {
			fmt.Fprintf(&output, "- 写入提示：%s\n", auditMDCell(report.CineFlow.Error))
		}
		fmt.Fprintln(&output)
	}
	fmt.Fprintln(&output, "## 站点")
	fmt.Fprintln(&output)
	fmt.Fprintln(&output, "| key | 站点 | 来源 | 状态 | 首页 | 分类 | 关键词搜索 | 示例线路 | 示例地址 | 广告提示 | 原因 | API |")
	fmt.Fprintln(&output, "| --- | --- | --- | --- | --- | ---: | --- | --- | --- | --- | --- | --- |")
	for _, site := range report.Sites {
		sample := "-"
		if site.SampleRoute != "" {
			sample = site.SampleRoute
		}
		adHint := "-"
		if site.AdSuspected {
			adHint = site.AdHint
		}
		home := "失败"
		if site.HomeOK {
			home = fmt.Sprintf("可用（%d ms）", site.LatencyMs)
		}
		fmt.Fprintf(&output,
			"| `%s` | %s | %s | %s | %s | %d | %s | %s | %s | %s | %s | `%s` |\n",
			auditMDCell(site.Key),
			auditMDCell(site.Name),
			auditMDCell(strings.Join(site.Sources, "、")),
			auditStatusLabel(site.Status),
			home,
			site.Categories,
			yesNo(site.Searchable),
			auditMDCell(sample),
			auditMDCell(site.SampleURL),
			auditMDCell(adHint),
			auditMDCell(site.Reason),
			auditMDCell(site.API),
		)
	}
	if len(report.Discovery.Subscriptions) > 0 {
		fmt.Fprintln(&output)
		fmt.Fprintln(&output, "## 发现的订阅")
		fmt.Fprintln(&output)
		for _, subscription := range report.Discovery.Subscriptions {
			host := subscription.Host
			if subscription.URL != "" {
				host += " · " + subscription.URL
			}
			fmt.Fprintf(&output, "- %s：%d 个纳入检测的站点\n", auditMDCell(host), subscription.Sites)
		}
	}
	if len(report.Discovery.Errors) > 0 {
		fmt.Fprintln(&output)
		fmt.Fprintln(&output, "## 发现提示")
		fmt.Fprintln(&output)
		for _, problem := range report.Discovery.Errors {
			fmt.Fprintf(&output, "- %s\n", auditMDCell(problem))
		}
	}
	return output.String()
}

func writeDiscoveryAuditSummary(output io.Writer, report discoveryAuditReport, directory string) {
	fmt.Fprintf(output,
		"公开源发现：抓取 %d 个地址，验证 %d 个订阅，发现 %d 个站点\n",
		report.Discovery.Fetched, len(report.Discovery.Subscriptions), report.Summary.Discovered,
	)
	fmt.Fprintf(output,
		"站点体检：首页可用 %d 个，示例线路通过 %d 个，技术可用 %d 个；已有 %d 个，需人工判断 %d 个\n",
		report.Summary.HomeOK, report.Summary.SamplePlayed, report.Summary.Usable,
		report.Summary.Existing, report.Summary.AdSuspected+report.Summary.Unverified,
	)
	for _, site := range report.Sites {
		fmt.Fprintf(output, "  - [%s] %s：%s\n", site.Key, site.Name, auditStatusLabel(site.Status))
	}
	fmt.Fprintf(output, "报告：%s（JSON：%s）\n",
		filepath.Join(directory, "source-discovery.md"),
		filepath.Join(directory, "source-discovery.json"),
	)
	if report.CineFlow != nil {
		fmt.Fprintf(output, "CineFlow：选择 %s，新增 %d 个，跳过 %d 个，已写入 %t\n",
			report.CineFlow.Requested, len(report.CineFlow.Added), len(report.CineFlow.Skipped), report.CineFlow.Applied,
		)
		if report.CineFlow.ListFile != "" {
			fmt.Fprintf(output, "CineFlow 完整列表：%s\n", report.CineFlow.ListFile)
		}
		if report.CineFlow.Error != "" {
			fmt.Fprintln(output, "CineFlow 提示："+report.CineFlow.Error)
		}
	}
}

func auditStatusLabel(status string) string {
	switch status {
	case auditStatusUsable:
		return "技术可用"
	case auditStatusExisting:
		return "已有同源"
	case auditStatusAdSuspected:
		return "疑似广告"
	case auditStatusUnavailable:
		return "首页不可用"
	case auditStatusUnverified:
		return "待验证"
	case auditStatusUnsupported:
		return "格式不支持"
	case auditStatusBlocked:
		return "已知屏蔽"
	default:
		return "未知"
	}
}

func yesNo(value bool) string {
	if value {
		return "是"
	}
	return "否"
}

func auditMDCell(value string) string {
	value = strings.ReplaceAll(value, "|", `\|`)
	value = strings.ReplaceAll(value, "\r", " ")
	value = strings.ReplaceAll(value, "\n", " ")
	return value
}
