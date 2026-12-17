package dongpian

import (
	"cmp"
	"slices"
	"strings"
)

type lineTier int

const (
	tierUnavailable lineTier = iota
	tierOfficial
	tierCleanDirect
	tierUnknownDirect
	tierSplicedDirect
	tierWatermarkDirect
)

func lineTierOf(line LineOption) lineTier {
	provider := strings.ToLower(strings.TrimSpace(line.ProviderID))
	switch provider {
	case "jinying", "jszy", "uku", "liangzi", "dbzy", "wujin":
		return tierUnavailable
	case "hhzy", "hongniu", "subo", "xinlang", "ikun", "mdzy", "suoni", "maotai":
		return tierWatermarkDirect
	}
	if line.ResolveRequired || strings.HasPrefix(line.URL, "resolve://") || line.URLKind == "resolve_ticket" {
		return tierOfficial
	}
	switch provider {
	case "mgzy":
		return tierCleanDirect
	case "bfzy", "iqiyi", "zy360", "yyzy1080", "zuida", "niuniu", "ffzy", "xigua", "maoyan", "ruyi", "dytt", "wsyzy":
		return tierSplicedDirect
	}
	return tierUnknownDirect
}

func (t lineTier) blocked(allowAds bool) bool {
	return t == tierUnavailable || t == tierWatermarkDirect && !allowAds
}

func IsWatermarkLine(line LineOption) bool {
	return lineTierOf(line) == tierWatermarkDirect
}

func FilterLines(lines []LineOption, allowAds bool) []LineOption {
	blockedURLs := map[string]bool{}
	for _, line := range lines {
		if u := strings.TrimSpace(line.URL); u != "" && lineTierOf(line).blocked(allowAds) {
			blockedURLs[u] = true
		}
	}
	lines = slices.DeleteFunc(lines, func(line LineOption) bool {
		return lineTierOf(line).blocked(allowAds) || blockedURLs[strings.TrimSpace(line.URL)]
	})
	slices.SortStableFunc(lines, func(a, b LineOption) int {
		if result := cmp.Compare(lineTierOf(a), lineTierOf(b)); result != 0 {
			return result
		}
		return cmp.Compare(b.PreferenceWeight, a.PreferenceWeight)
	})
	return lines
}
