package plugin

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
)

// Provider IDs are specific to Dongpian. Keep the policy in the host so
// installed plugins cannot accidentally undo it when replacing the builtin.
type dongpianTier int

const (
	unavailable dongpianTier = iota
	official
	cleanDirect
	unknownDirect
	splicedDirect
	watermarkDirect
)

// See scripts/dongpian_source_audit.py for the source audit.
func dongpianLineTier(l LineOption) dongpianTier {
	provider := strings.ToLower(strings.TrimSpace(l.ProviderID))
	switch provider {
	case "jinying", "jszy", "uku", "liangzi", "dbzy", "wujin":
		return unavailable
	case "hhzy", "hongniu", "subo", "xinlang", "ikun", "mdzy", "suoni", "maotai":
		return watermarkDirect
	}
	if l.ResolveRequired || strings.HasPrefix(l.URL, "resolve://") || l.URLKind == "resolve_ticket" {
		return official
	}
	switch provider {
	case "mgzy":
		return cleanDirect
	case "bfzy", "iqiyi", "zy360", "yyzy1080", "zuida", "niuniu", "ffzy", "xigua", "maoyan", "ruyi", "dytt", "wsyzy":
		return splicedDirect
	}
	return unknownDirect
}

// IsDongpianWatermarkLine identifies last-resort lines excluded from speed races.
func IsDongpianWatermarkLine(l LineOption) bool {
	return dongpianLineTier(l) == watermarkDirect
}

func (t dongpianTier) blocked(allowAds bool) bool {
	return t == unavailable || (t == watermarkDirect && !allowAds)
}

// FilterDongpianLines filters and sorts an owned slice in place. Drop aliases
// of a blocked address too, even when the plugin omits their provider IDs.
func FilterDongpianLines(lines []LineOption, allowAds bool) []LineOption {
	blocked := make(map[string]bool)
	for _, l := range lines {
		if u := strings.TrimSpace(l.URL); u != "" && dongpianLineTier(l).blocked(allowAds) {
			blocked[u] = true
		}
	}
	lines = slices.DeleteFunc(lines, func(l LineOption) bool {
		return dongpianLineTier(l).blocked(allowAds) || blocked[strings.TrimSpace(l.URL)]
	})
	slices.SortStableFunc(lines, func(a, b LineOption) int {
		if c := cmp.Compare(dongpianLineTier(a), dongpianLineTier(b)); c != 0 {
			return c
		}
		return cmp.Compare(b.PreferenceWeight, a.PreferenceWeight)
	})
	return lines
}

var errDongpianFiltered = errors.New("懂片帝：已过滤不可用或含水印广告的线路，暂无可用线路")

func (s *scriptInstance) filterDongpianStream(ctx context.Context, token, pref string, out ResolvedStream) (ResolvedStream, error) {
	allowAds := s.allowAdSources.Load()
	selected := LineOption{ProviderID: strings.TrimSpace(out.ProviderID), URL: strings.TrimSpace(out.StreamURL)}
	tier := dongpianLineTier(selected)
	blocked := tier.blocked(allowAds)
	if blocked && len(out.Lines) == 0 && s.compiled.hooks.resolveEpisode.ok {
		ep, err := s.ResolveEpisode(ctx, token)
		if err != nil {
			return ResolvedStream{}, err
		}
		out.Lines = ep.Lines
	}
	// A plugin can omit the selected provider but include it in the menu.
	pref = strings.TrimSpace(pref)
	manual := pref != "" && !strings.EqualFold(pref, "direct")
	preferred := manual && (strings.EqualFold(pref, selected.ProviderID) || strings.EqualFold(pref, strings.TrimSpace(out.Label)))
	direct := false
	for _, l := range out.Lines {
		if selected.URL != "" && strings.TrimSpace(l.URL) == selected.URL {
			blocked = blocked || dongpianLineTier(l).blocked(allowAds)
			direct = direct || !l.ResolveRequired
			if manual && (strings.EqualFold(pref, l.ID) || strings.EqualFold(pref, l.ProviderID) || strings.EqualFold(pref, l.Label)) {
				preferred = true
			}
			if selected.ProviderID == "" {
				tier = dongpianLineTier(l)
			}
		}
	}
	if blocked && selected.URL != "" {
		out.Lines = slices.DeleteFunc(out.Lines, func(l LineOption) bool {
			return strings.TrimSpace(l.URL) == selected.URL
		})
	}
	out.Lines = FilterDongpianLines(out.Lines, allowAds)
	// Never spend another official playback ticket to replace a blocked
	// stream. Only substitute an already usable direct link.
	if !blocked && (preferred || (!direct && tier != watermarkDirect)) {
		return out, nil
	}
	for _, l := range out.Lines {
		if l.ResolveRequired || l.URLKind == "resolve_ticket" {
			continue
		}
		if !blocked && dongpianLineTier(l) >= tier {
			break
		}
		u, err := url.Parse(strings.TrimSpace(l.URL))
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			continue
		}
		out.StreamURL, out.URLKind = u.String(), l.URLKind
		out.ProviderID, out.Label = l.ProviderID, l.Label
		return out, nil
	}
	if blocked {
		return ResolvedStream{}, errDongpianFiltered
	}
	return out, nil
}
