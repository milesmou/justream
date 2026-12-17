package dongpian

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

var ErrFilteredLines = errors.New("dongpian: no usable playback line after source filtering")

func lineFromWire(raw map[string]any) LineOption {
	if raw == nil {
		return LineOption{}
	}
	streamURL := strings.TrimSpace(asString(raw["url"]))
	kind := strings.TrimSpace(asString(raw["url_kind"]))
	resolveRequired := raw["resolve_required"] == true || strings.HasPrefix(streamURL, "resolve://") || kind == "resolve_ticket"
	if kind == "" {
		if strings.HasPrefix(streamURL, "resolve://") {
			kind = "resolve_ticket"
		} else if strings.Contains(strings.ToLower(streamURL), ".m3u8") {
			kind = "m3u8"
		} else {
			kind = "mp4"
		}
	}
	label := strings.TrimSpace(asString(raw["label"]))
	quality := strings.TrimSpace(asString(raw["quality"]))
	if quality == "" {
		upper := strings.ToUpper(label)
		switch {
		case strings.Contains(upper, "4K"):
			quality = "4K"
		case strings.Contains(upper, "1080"):
			quality = "1080P"
		case strings.Contains(upper, "720"):
			quality = "720P"
		case strings.Contains(label, "高清"):
			quality = "HD"
		}
	}
	return LineOption{
		ID:               strings.TrimSpace(asString(raw["id"])),
		ProviderID:       strings.TrimSpace(asString(raw["provider_id"])),
		Label:            label,
		URL:              streamURL,
		URLKind:          kind,
		ResolveRequired:  resolveRequired,
		PreferenceWeight: flexibleInt(raw["preference_weight"]),
		Quality:          quality,
	}
}

func (c *Client) ResolveEpisode(ctx context.Context, episodeToken string) (EpisodeResolve, error) {
	token := strings.TrimSpace(episodeToken)
	if token == "" {
		return EpisodeResolve{}, errors.New("dongpian: empty episode token")
	}
	raw, err := c.getObject(ctx, http.MethodGet, "/v1/playback/resolve/"+url.PathEscape(token)+"?view=compact", nil)
	if err != nil {
		return EpisodeResolve{}, err
	}
	rawLines := asArray(raw["line_options"])
	if len(rawLines) == 0 {
		rawLines = asArray(raw["lines"])
	}
	lines := make([]LineOption, 0, len(rawLines))
	for _, item := range rawLines {
		lineMap, _ := item.(map[string]any)
		line := lineFromWire(lineMap)
		if line.URL != "" {
			lines = append(lines, line)
		}
	}
	lines = FilterLines(lines, c.AllowAdSources())
	current, _ := raw["current_episode"].(map[string]any)
	return EpisodeResolve{
		EpisodeID:        firstNonEmpty(asString(current["id"]), asString(current["episode_id"])),
		EpisodeToken:     firstNonEmpty(asString(current["token"]), asString(raw["token"]), token),
		DisplayName:      firstNonEmpty(asString(current["display_name"]), asString(current["title"])),
		EpisodeNumber:    flexibleInt(current["episode_number"]),
		PrevEpisodeToken: firstNonEmpty(asString(current["previous_episode_token"]), asString(current["source_previous_episode_token"])),
		NextEpisodeToken: firstNonEmpty(asString(current["next_episode_token"]), asString(current["source_next_episode_token"])),
		Lines:            lines,
	}, nil
}

func sessionRequired(status int, raw []byte) bool {
	if status != http.StatusUnauthorized {
		return false
	}
	text := string(raw)
	return strings.Contains(text, "playback_user_session_required") ||
		strings.Contains(text, "login_required") ||
		strings.Contains(text, "User session is required") ||
		strings.Contains(text, "登录后播放")
}

func globalOfficialBlocker(status int, raw []byte) bool {
	if status == http.StatusUnauthorized || status == http.StatusPaymentRequired || status == http.StatusTooManyRequests {
		return true
	}
	text := string(raw)
	return strings.Contains(text, "token_quota_exceeded") ||
		strings.Contains(text, "playback_token_insufficient") ||
		strings.Contains(text, "insufficient_quota") ||
		strings.Contains(text, "playback_user_session_required") ||
		strings.Contains(text, "今日可用额度已用完") ||
		strings.Contains(text, "词元不足") ||
		strings.Contains(text, "登录后播放")
}

func isHTTPURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func (c *Client) resolveLineRaw(ctx context.Context, ticket string) (LineOption, int, []byte, error) {
	clean := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(ticket), "resolve://"))
	if clean == "" {
		return LineOption{}, 0, nil, errors.New("dongpian: empty resolve ticket")
	}
	payload := map[string]string{"ticket": clean}
	status, raw, err := c.signedRequest(ctx, http.MethodPost, "/v1/playback/resolve-line?view=compact", payload, true)
	if err != nil {
		return LineOption{}, 0, nil, err
	}
	if sessionRequired(status, raw) && c.currentSession() == "" {
		if c.ensureSession(ctx) == nil {
			status, raw, err = c.signedRequest(ctx, http.MethodPost, "/v1/playback/resolve-line?view=compact", payload, true)
			if err != nil {
				return LineOption{}, 0, nil, err
			}
		}
	}
	if status < 200 || status >= 300 {
		return LineOption{}, status, raw, apiError(status, raw)
	}
	obj, err := decodeObject(raw)
	if err != nil {
		return LineOption{}, status, raw, fmt.Errorf("dongpian: decode resolved line: %w", err)
	}
	lineMap, _ := obj["line"].(map[string]any)
	if lineMap == nil {
		lineMap = obj
	}
	line := lineFromWire(lineMap)
	if !isHTTPURL(line.URL) {
		return LineOption{}, status, raw, errors.New("dongpian: resolved line missing stream URL")
	}
	if line.URLKind != "mp4" && line.URLKind != "m3u8" {
		if strings.Contains(strings.ToLower(line.URL), ".m3u8") {
			line.URLKind = "m3u8"
		} else {
			line.URLKind = "mp4"
		}
	}
	line.ResolveRequired = false
	return line, status, raw, nil
}

func (c *Client) ResolvePlayable(ctx context.Context, episodeToken, preferredProvider string) (ResolvedStream, error) {
	episode, err := c.ResolveEpisode(ctx, episodeToken)
	if err != nil {
		return ResolvedStream{}, err
	}
	if len(episode.Lines) == 0 {
		if strings.TrimSpace(preferredProvider) != "" {
			return ResolvedStream{}, ErrFilteredLines
		}
		return ResolvedStream{}, errors.New("dongpian: no playback lines available")
	}
	pref := strings.TrimSpace(preferredProvider)
	prefLower := strings.ToLower(pref)
	var exact, byProvider, healthyOfficial, demotedOfficial, direct []LineOption
	for _, line := range episode.Lines {
		if prefLower != "" && (strings.EqualFold(line.ID, pref) || strings.EqualFold(line.Label, pref)) {
			exact = append(exact, line)
		} else if prefLower != "" && strings.EqualFold(line.ProviderID, pref) {
			byProvider = append(byProvider, line)
		} else if line.ResolveRequired || strings.HasPrefix(line.URL, "resolve://") {
			if c.providerDead(line.ProviderID, c.now()) {
				demotedOfficial = append(demotedOfficial, line)
			} else {
				healthyOfficial = append(healthyOfficial, line)
			}
		} else {
			direct = append(direct, line)
		}
	}
	preferred := append(exact, byProvider...)
	if prefLower != "" && prefLower != "direct" && len(preferred) == 0 {
		return ResolvedStream{}, ErrFilteredLines
	}
	candidates := append([]LineOption{}, preferred...)
	if prefLower == "direct" {
		candidates = append(candidates, direct...)
		candidates = append(candidates, healthyOfficial...)
	} else {
		candidates = append(candidates, healthyOfficial...)
		candidates = append(candidates, demotedOfficial...)
		candidates = append(candidates, direct...)
	}
	preferredSet := map[string]bool{}
	for _, line := range preferred {
		preferredSet[line.ID+"\x00"+line.URL] = true
	}
	var lastErr error
	skipOfficial := false
	officialFailures := 0
	for _, candidate := range candidates {
		needsResolve := candidate.ResolveRequired || strings.HasPrefix(candidate.URL, "resolve://")
		if needsResolve && skipOfficial {
			continue
		}
		resolved := candidate
		if needsResolve {
			line, status, raw, resolveErr := c.resolveLineRaw(ctx, candidate.URL)
			if resolveErr != nil {
				lastErr = resolveErr
				officialFailures++
				var responseErr *ResponseError
				if errors.As(resolveErr, &responseErr) && (responseErr.Status == http.StatusNotFound || strings.Contains(responseErr.Message, "播放资源暂时不可用")) {
					c.markProviderDead(candidate.ProviderID)
				}
				if globalOfficialBlocker(status, raw) || (!preferredSet[candidate.ID+"\x00"+candidate.URL] && officialFailures >= 3) {
					skipOfficial = true
				}
				continue
			}
			c.clearProviderDead(candidate.ProviderID)
			resolved = line
			resolved.ProviderID = firstNonEmpty(resolved.ProviderID, candidate.ProviderID)
			resolved.Label = firstNonEmpty(resolved.Label, candidate.Label)
			resolved.Quality = firstNonEmpty(resolved.Quality, candidate.Quality)
			resolved.ID = firstNonEmpty(resolved.ID, candidate.ID)
		}
		if !isHTTPURL(resolved.URL) {
			lastErr = errors.New("dongpian: invalid stream URL")
			continue
		}
		kind := resolved.URLKind
		if kind != "mp4" && kind != "m3u8" {
			kind = "mp4"
			if strings.Contains(strings.ToLower(resolved.URL), ".m3u8") {
				kind = "m3u8"
			}
		}
		return ResolvedStream{
			StreamURL:    resolved.URL,
			URLKind:      kind,
			ProviderID:   resolved.ProviderID,
			LineID:       resolved.ID,
			Label:        resolved.Label,
			EpisodeID:    episode.EpisodeID,
			EpisodeToken: episode.EpisodeToken,
			DisplayName:  episode.DisplayName,
			Lines:        episode.Lines,
		}, nil
	}
	if lastErr != nil {
		return ResolvedStream{}, lastErr
	}
	return ResolvedStream{}, errors.New("dongpian: failed to resolve playable stream")
}
