package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"douyin/internal/tvbox"
)

type report struct {
	GeneratedAt  string       `json:"generatedAt"`
	Source       string       `json:"source"`
	RemoteList   bool         `json:"remoteList"`
	Total        int          `json:"total"`
	Available    int          `json:"available"`
	Failed       int          `json:"failed"`
	SuspectedAds int          `json:"suspectedAds"`
	Sites        []siteResult `json:"sites"`
}

type siteResult struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	API         string `json:"api"`
	OK          bool   `json:"ok"`
	LatencyMs   int    `json:"latencyMs,omitempty"`
	CategoryCnt int    `json:"categoryCount,omitempty"`
	AdSuspected bool   `json:"adSuspected,omitempty"`
	AdHint      string `json:"adHint,omitempty"`
	Error       string `json:"error,omitempty"`
}

func main() {
	outDir := flag.String("out", filepath.Join("build.noindex", "source-audit"), "report output directory")
	profileDir := flag.String("profile", "", "profile directory used to cache remote source lists")
	timeout := flag.Duration("timeout", 2*time.Minute, "overall probe timeout")
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	rep, err := audit(ctx, *profileDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "source audit:", err)
		os.Exit(1)
	}
	if err := writeReports(*outDir, rep); err != nil {
		fmt.Fprintln(os.Stderr, "source audit:", err)
		os.Exit(1)
	}
	fmt.Printf("Built-in source audit: %d/%d available, %d suspected ad sources; report: %s\n",
		rep.Available, rep.Total, rep.SuspectedAds, filepath.Join(*outDir, "builtin-sources.md"))
}

func audit(ctx context.Context, profileDir string) (report, error) {
	client := tvbox.New(tvbox.Config{ProfileDir: strings.TrimSpace(profileDir)})
	cfg, err := client.LoadConfig(ctx, tvbox.BuiltinCineFlowURL, "")
	if err != nil {
		return report{}, err
	}
	if cfg == nil || len(cfg.Sites) == 0 {
		return report{}, errors.New("built-in source list is empty")
	}
	probes := client.ProbeSites(ctx, cfg.Sites, nil)
	byKey := make(map[string]tvbox.SiteProbe, len(probes))
	for _, probe := range probes {
		byKey[probe.SiteKey] = probe
	}
	rep := report{
		GeneratedAt: time.Now().Format(time.RFC3339),
		Source:      tvbox.BuiltinCineFlowURL,
		RemoteList:  strings.TrimSpace(os.Getenv(tvbox.BuiltinCineFlowSourcesEnv)) != "",
		Total:       len(cfg.Sites),
		Sites:       make([]siteResult, 0, len(cfg.Sites)),
	}
	for _, site := range cfg.Sites {
		result := siteResult{Key: site.Key, Name: site.Name, API: site.API}
		if probe, ok := byKey[site.Key]; ok {
			result.OK = probe.OK
			result.LatencyMs = probe.LatencyMs
			result.CategoryCnt = probe.CategoryCount
			result.AdSuspected = probe.AdSuspected
			result.AdHint = probe.AdHint
			result.Error = probe.Err
		} else {
			result.Error = "not probed"
		}
		if result.OK {
			rep.Available++
		} else {
			rep.Failed++
		}
		if result.AdSuspected {
			rep.SuspectedAds++
		}
		rep.Sites = append(rep.Sites, result)
	}
	return rep, nil
}

func writeReports(dir string, rep report) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	if err := os.WriteFile(filepath.Join(dir, "builtin-sources.json"), raw, 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "builtin-sources.md"), []byte(markdown(rep)), 0o644)
}

func markdown(rep report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# 内置源体检报告\n\n")
	fmt.Fprintf(&b, "- 生成时间：`%s`\n", rep.GeneratedAt)
	fmt.Fprintf(&b, "- 源列表：`%s`%s\n", rep.Source, map[bool]string{true: "（远程覆盖）", false: "（随程序内置）"}[rep.RemoteList])
	fmt.Fprintf(&b, "- 可用：`%d/%d`\n", rep.Available, rep.Total)
	fmt.Fprintf(&b, "- 疑似广告源：`%d`\n\n", rep.SuspectedAds)
	b.WriteString("| 源 | 状态 | 延迟 | 分类数 | 广告提示 | API |\n")
	b.WriteString("| --- | --- | ---: | ---: | --- | --- |\n")
	for _, site := range rep.Sites {
		status, latency := "失效", "-"
		if site.OK {
			status = "可用"
			latency = fmt.Sprintf("%d ms", site.LatencyMs)
		}
		hint := "-"
		if site.AdSuspected {
			hint = "疑似广告"
			if site.AdHint != "" {
				hint += "：" + site.AdHint
			}
		}
		fmt.Fprintf(&b, "| %s (`%s`) | %s | %s | %d | %s | `%s` |\n",
			mdCell(site.Name), mdCell(site.Key), status, latency, site.CategoryCnt, mdCell(hint), mdCell(site.API))
	}
	return b.String()
}

func mdCell(s string) string {
	s = strings.ReplaceAll(s, "|", `\|`)
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}
