package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"douyin/internal/tvbox"
)

type fakeAuditService struct {
	homes     map[string]*tvbox.HomeResult
	homeErrs  map[string]error
	details   map[string]*tvbox.VodDetail
	detailErr map[string]error
	playErrs  map[string]error
}

func (service *fakeAuditService) Home(_ context.Context, site tvbox.Site) (*tvbox.HomeResult, error) {
	if err := service.homeErrs[site.Key]; err != nil {
		return nil, err
	}
	if result := service.homes[site.Key]; result != nil {
		return result, nil
	}
	return nil, errors.New("missing home")
}

func (service *fakeAuditService) Detail(_ context.Context, site tvbox.Site, vodID string) (*tvbox.VodDetail, error) {
	key := site.Key + "\x00" + vodID
	if err := service.detailErr[key]; err != nil {
		return nil, err
	}
	if result := service.details[key]; result != nil {
		return result, nil
	}
	return nil, errors.New("missing detail")
}

func (service *fakeAuditService) Play(_ context.Context, site tvbox.Site, flag, episode string) (*tvbox.PlayResult, error) {
	key := site.Key + "\x00" + flag + "\x00" + episode
	if err := service.playErrs[key]; err != nil {
		return nil, err
	}
	return &tvbox.PlayResult{
		URL:    "https://cdn." + site.Key + ".example/index.m3u8",
		Format: "hls",
	}, nil
}

func TestAuditDiscoveredSitesClassifiesAdmission(t *testing.T) {
	sites := []tvbox.Site{
		{Key: "net-good", Name: "网络发现 · 好资源", Type: tvbox.SiteCMSJSON, API: "https://good.example/api", Searchable: 1},
		{Key: "net-ad", Name: "网络发现 · 广告源", Type: tvbox.SiteCMSJSON, API: "https://ad.example/api", Searchable: 1},
		{Key: "net-blocked", Name: "网络发现 · 红牛资源", Type: tvbox.SiteCMSJSON, API: "https://blocked.example/api", Searchable: 1},
		{Key: "net-huya", Name: "网络发现 · 虎牙采集", Type: tvbox.SiteCMSJSON, API: "https://huyaapi.example/api", Searchable: 1},
		{Key: "net-xml", Name: "网络发现 · XML源", Type: tvbox.SiteCMSXML, API: "https://xml.example/api", Searchable: 1},
		{Key: "net-header", Name: "网络发现 · 请求头源", Type: tvbox.SiteCMSJSON, API: "https://header.example/api", Searchable: 1, Headers: map[string]string{"Referer": "https://ref.example/"}},
		{Key: "net-existing", Name: "网络发现 · 已有资源", Type: tvbox.SiteCMSJSON, API: "https://existing.example/api/", Searchable: 1},
		{Key: "net-no-home", Name: "网络发现 · 掉线资源", Type: tvbox.SiteCMSJSON, API: "https://offline.example/api", Searchable: 1},
	}
	home := func(key string, remarks string) *tvbox.HomeResult {
		return &tvbox.HomeResult{
			Categories: []tvbox.Category{{ID: "1", Name: "电影"}},
			Items:      []tvbox.Vod{{ID: key + "-video", Title: "示例影片", Remarks: remarks}},
		}
	}
	service := &fakeAuditService{
		homes: map[string]*tvbox.HomeResult{
			"net-good":     home("net-good", "高清"),
			"net-ad":       home("net-ad", "澳门赌场 首存优惠"),
			"net-xml":      home("net-xml", "高清"),
			"net-header":   home("net-header", "高清"),
			"net-existing": home("net-existing", "高清"),
		},
		homeErrs: map[string]error{"net-no-home": errors.New("connection refused")},
		details: map[string]*tvbox.VodDetail{
			"net-good\x00net-good-video": {
				Vod:    tvbox.Vod{Title: "示例影片"},
				Routes: []tvbox.PlayRoute{{Flag: "主线", Episodes: []tvbox.Episode{{Name: "第1集", URL: "https://good.example/1.m3u8"}}}},
			},
		},
		detailErr: map[string]error{},
		playErrs:  map[string]error{},
	}
	existing := []tvbox.Site{
		{Key: "existing", Name: "已有资源", Type: tvbox.SiteCMSJSON, API: "https://existing.example/api"},
	}

	results := auditDiscoveredSites(
		context.Background(),
		service,
		sites,
		existing,
		func(context.Context, string) bool { return true },
		func(context.Context, *tvbox.PlayResult) error { return nil },
		false,
	)
	byKey := make(map[string]discoveredSiteAudit, len(results))
	for _, result := range results {
		byKey[result.Key] = result
	}
	if good := byKey["net-good"]; good.Status != auditStatusUsable || !good.Eligible || !good.MediaChecked || good.SampleRoute != "主线" {
		t.Fatalf("good audit = %+v", good)
	}
	if ad := byKey["net-ad"]; ad.Status != auditStatusAdSuspected || ad.Eligible || !ad.AdSuspected {
		t.Fatalf("ad audit = %+v", ad)
	}
	if blocked := byKey["net-blocked"]; blocked.Status != auditStatusBlocked || blocked.HomeOK || blocked.Eligible {
		t.Fatalf("blocked audit = %+v", blocked)
	}
	if huya := byKey["net-huya"]; huya.Status != auditStatusBlocked || huya.HomeOK || huya.Eligible {
		t.Fatalf("Huya audit = %+v", huya)
	}
	if xml := byKey["net-xml"]; xml.Status != auditStatusUnsupported || !xml.HomeOK || xml.Eligible {
		t.Fatalf("xml audit = %+v", xml)
	}
	if header := byKey["net-header"]; header.Status != auditStatusUnsupported || !header.HomeOK || header.Eligible {
		t.Fatalf("header audit = %+v", header)
	}
	if duplicate := byKey["net-existing"]; duplicate.Status != auditStatusExisting || !duplicate.Existing || duplicate.Eligible {
		t.Fatalf("duplicate audit = %+v", duplicate)
	}
	if offline := byKey["net-no-home"]; offline.Status != auditStatusUnavailable || offline.HomeOK || offline.Eligible {
		t.Fatalf("offline audit = %+v", offline)
	}
}

func TestMergeCineFlowSitesKeepsExistingAndSkipsRejected(t *testing.T) {
	existing := []tvbox.Site{
		{Key: "ffzy", Name: "非凡资源", Type: tvbox.SiteCMSJSON, API: "http://ffzy5.tv/api.php/provide/vod"},
	}
	goodSite := tvbox.Site{Key: "net-good", Name: "网络发现 · 新资源", Type: tvbox.SiteCMSJSON, API: "https://new.example/api"}
	adSite := tvbox.Site{Key: "net-ad", Name: "网络发现 · 广告资源", Type: tvbox.SiteCMSJSON, API: "https://ad.example/api"}
	duplicateSite := tvbox.Site{Key: "net-duplicate", Name: "网络发现 · 非凡资源", Type: tvbox.SiteCMSJSON, API: "https://mirror.example/api"}
	audits := []discoveredSiteAudit{
		{Key: goodSite.Key, Name: "新资源", API: goodSite.API, Status: auditStatusUsable, Eligible: true, site: goodSite},
		{Key: adSite.Key, Name: "广告资源", API: adSite.API, Status: auditStatusAdSuspected, Reason: "首页元数据含疑似广告", site: adSite},
		{Key: duplicateSite.Key, Name: "非凡资源", API: duplicateSite.API, Status: auditStatusUsable, Eligible: true, site: duplicateSite},
	}

	document, added, skipped, err := mergeCineFlowSites(existing, audits, "all")
	if err != nil {
		t.Fatal(err)
	}
	if len(document.Sites) != 2 || document.Sites[0].Key != "ffzy" || document.Sites[1].Key != "net-good" {
		t.Fatalf("merged sites = %+v", document.Sites)
	}
	if len(added) != 1 || !strings.Contains(added[0], "新资源") {
		t.Fatalf("added = %+v", added)
	}
	if len(skipped) != 2 {
		t.Fatalf("skipped = %+v", skipped)
	}
	if _, _, _, err := mergeCineFlowSites(existing, audits, "net-missing"); err == nil {
		t.Fatal("unknown selection was accepted")
	}
	document, added, skipped, err = mergeCineFlowSites(existing, audits, goodSite.Key)
	if err != nil || len(added) != 1 || len(skipped) != 0 || len(document.Sites) != 2 {
		t.Fatalf("selected merge: document=%+v added=%+v skipped=%+v err=%v", document, added, skipped, err)
	}
}

func TestApplyCineFlowAddWritesLocalListAndHonorsManagedOverride(t *testing.T) {
	existing := []tvbox.Site{
		{Key: "ffzy", Name: "非凡资源", Type: tvbox.SiteCMSJSON, API: "http://ffzy5.tv/api.php/provide/vod"},
	}
	goodSite := tvbox.Site{Key: "net-good", Name: "网络发现 · 新资源", Type: tvbox.SiteCMSJSON, API: "https://new.example/api"}
	audits := []discoveredSiteAudit{{
		Key: goodSite.Key, Name: "新资源", API: goodSite.API,
		Status: auditStatusUsable, Eligible: true, site: goodSite,
	}}

	t.Run("local override", func(t *testing.T) {
		t.Setenv(tvbox.BuiltinCineFlowSourcesEnv, "")
		profileDirectory := t.TempDir()
		reportDirectory := t.TempDir()
		report := applyCineFlowAdd(profileDirectory, reportDirectory, goodSite.Key, existing, audits)
		if !report.Applied || report.Revision != 1 || report.Error != "" || len(report.Added) != 1 {
			t.Fatalf("local apply report = %+v", report)
		}
		cfg, err := tvbox.New(tvbox.Config{ProfileDir: profileDirectory}).LoadConfig(
			context.Background(), tvbox.BuiltinCineFlowURL, "",
		)
		if err != nil {
			t.Fatal(err)
		}
		if len(cfg.Sites) != 2 || cfg.Sites[1].Name != "新资源" || cfg.Sites[1].API != goodSite.API {
			t.Fatalf("persisted CineFlow sites = %+v", cfg.Sites)
		}
		if _, err := os.Stat(report.ListFile); err != nil {
			t.Fatalf("generated CineFlow list: %v", err)
		}
	})

	t.Run("managed override", func(t *testing.T) {
		t.Setenv(tvbox.BuiltinCineFlowSourcesEnv, "https://managed.example/sites.json")
		profileDirectory := t.TempDir()
		reportDirectory := t.TempDir()
		report := applyCineFlowAdd(profileDirectory, reportDirectory, goodSite.Key, existing, audits)
		if report.Applied || !strings.Contains(report.Error, tvbox.BuiltinCineFlowSourcesEnv) || len(report.Added) != 1 {
			t.Fatalf("managed apply report = %+v", report)
		}
		if _, err := os.Stat(report.ListFile); err != nil {
			t.Fatalf("managed generated list: %v", err)
		}
		if _, err := os.Stat(filepath.Join(profileDirectory, "builtin-cineflow.json")); !os.IsNotExist(err) {
			t.Fatalf("managed mode wrote a local override: %v", err)
		}
	})
}

func TestRunApplyDiscoveryReportUsesExistingReportWithoutDiscovery(t *testing.T) {
	t.Setenv(tvbox.BuiltinCineFlowSourcesEnv, "")
	profileDirectory := t.TempDir()
	reportDirectory := t.TempDir()
	generated := discoveryAuditReport{
		GeneratedAt: "2026-12-19T00:00:00Z",
		Discovery: discoveryReport{
			Providers: []string{"github"},
			Fetched:   5,
		},
		Summary: discoveryAuditSummary{Discovered: 1, HomeOK: 1, SamplePlayed: 1, Usable: 1},
		Sites: []discoveredSiteAudit{{
			Key:          "net-good",
			Name:         "新资源",
			API:          "https://new.example/api",
			Type:         "CMS JSON",
			Status:       auditStatusUsable,
			Eligible:     true,
			HomeOK:       true,
			Searchable:   true,
			Categories:   3,
			PlayResolved: true,
			MediaChecked: true,
		}},
	}
	if err := writeDiscoveryAuditReport(reportDirectory, generated); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr strings.Builder
	code := runApplyDiscoveryReport(context.Background(), options{
		applyReport: filepath.Join(reportDirectory, "source-discovery.json"),
		reportDir:   reportDirectory,
		cineflowAdd: "net-good",
	}, profileDirectory, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("run code = %d, stderr = %s", code, stderr.String())
	}
	cfg, err := tvbox.New(tvbox.Config{ProfileDir: profileDirectory}).LoadConfig(
		context.Background(), tvbox.BuiltinCineFlowURL, "",
	)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, site := range cfg.Sites {
		if site.Key == "net-good" && site.Name == "新资源" && site.API == "https://new.example/api" {
			found = true
		}
	}
	if !found {
		t.Fatalf("report-selected site was not persisted: %+v", cfg.Sites)
	}
	updated, err := os.ReadFile(filepath.Join(reportDirectory, "source-discovery.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(updated), `"applied": true`) || !strings.Contains(stdout.String(), "CineFlow：选择 net-good") {
		t.Fatalf("updated report = %s\nstdout = %s", updated, stdout.String())
	}
}

func TestApplyReportRequiresCineFlowSelection(t *testing.T) {
	var stdout, stderr strings.Builder
	if code := run([]string{"-apply-report", "report.json"}, &stdout, &stderr); code != 2 {
		t.Fatalf("run code = %d, stderr = %s", code, stderr.String())
	}
}

func TestDiscoveryAuditReportWritesJSONAndMarkdown(t *testing.T) {
	directory := t.TempDir()
	report := discoveryAuditReport{
		GeneratedAt: "2026-12-19T00:00:00Z",
		Discovery: discoveryReport{
			Providers: []string{"github", "bing"},
			Fetched:   12,
			Sites:     1,
		},
		Summary: discoveryAuditSummary{Discovered: 1, HomeOK: 1, SamplePlayed: 1, Usable: 1},
		Sites: []discoveredSiteAudit{{
			Key:          "net-good",
			Name:         "好资源",
			API:          "https://good.example/api",
			Status:       auditStatusUsable,
			Eligible:     true,
			HomeOK:       true,
			Searchable:   true,
			Categories:   2,
			PlayResolved: true,
			MediaChecked: true,
			SampleRoute:  "主线",
		}},
	}
	if err := writeDiscoveryAuditReport(directory, report); err != nil {
		t.Fatal(err)
	}
	jsonPath := filepath.Join(directory, "source-discovery.json")
	markdownPath := filepath.Join(directory, "source-discovery.md")
	jsonBytes, err := os.ReadFile(jsonPath)
	if err != nil {
		t.Fatal(err)
	}
	markdownBytes, err := os.ReadFile(markdownPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(jsonBytes), `"status": "usable"`) || !strings.Contains(string(jsonBytes), `"eligible": true`) {
		t.Fatalf("JSON report = %s", jsonBytes)
	}
	markdown := string(markdownBytes)
	for _, want := range []string{"公开 TVBox 源发现与站点体检报告", "`net-good`", "好资源", "技术可用"} {
		if !strings.Contains(markdown, want) {
			t.Fatalf("Markdown report does not contain %q:\n%s", want, markdown)
		}
	}
}

func TestCheckAuditedMediaRejectsHTMLAndAcceptsHLS(t *testing.T) {
	hls := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, _ *http.Request) {
		response.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		fmt.Fprint(response, "#EXTM3U\n#EXTINF:4,\nsegment.ts\n")
	}))
	defer hls.Close()
	htmlServer := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, _ *http.Request) {
		response.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(response, "<html>blocked</html>")
	}))
	defer htmlServer.Close()

	client := tvbox.New(tvbox.Config{})
	if err := checkAuditedMedia(context.Background(), client, &tvbox.PlayResult{
		URL: hls.URL + "/index.m3u8", Format: "hls",
	}); err != nil {
		t.Fatalf("valid HLS rejected: %v", err)
	}
	if err := checkAuditedMedia(context.Background(), client, &tvbox.PlayResult{
		URL: htmlServer.URL + "/index.m3u8", Format: "hls",
	}); err == nil {
		t.Fatal("HTML landing page was accepted as media")
	}
}

func TestCanonicalSiteIdentityAndStableDiscoveredKey(t *testing.T) {
	if got := canonicalSiteAPI("https://Example.com:443/api/?ac=list&token=old"); got != "example.com/api" {
		t.Fatalf("canonical API = %q", got)
	}
	if got := sourceAlias("网络发现 · 非凡资源"); got != "非凡" {
		t.Fatalf("source alias = %q", got)
	}
	if got := sourceAlias("🥑┃量子┃资源"); got != "量子" {
		t.Fatalf("decorated source alias = %q", got)
	}
	if got := discoveredDisplayName("🐯虎牙采集"); got != "虎牙采集" {
		t.Fatalf("clean display name = %q", got)
	}
	first := tvbox.Site{Name: "网络发现 · 新资源", API: "https://new.example/api/"}
	second := tvbox.Site{Name: "网络发现 · 新资源", API: "https://NEW.example:443/api"}
	if discoveredSiteKey(first) != discoveredSiteKey(second) {
		t.Fatal("equivalent API identities produced different discovered keys")
	}
}
