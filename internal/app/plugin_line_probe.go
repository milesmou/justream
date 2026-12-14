package app

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"douyin/internal/media"
	"douyin/internal/plugin"
)

const (
	dongpianProbeLimit   = 3
	dongpianProbeTimeout = 2 * time.Second
)

func dongpianDirectURL(line plugin.LineOption) string {
	if line.ResolveRequired {
		return ""
	}
	rawURL := strings.TrimSpace(line.URL)
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	return rawURL
}

// Probe only resolved media addresses. Resolving several official tickets can
// consume playback quota even though only one line will be used.
func fastestDongpianLine(ctx context.Context, lines []plugin.LineOption, skipURL string, opts media.StreamOptions) (plugin.LineOption, bool) {
	candidates := make([]plugin.LineOption, 0, dongpianProbeLimit)
	seen := map[string]bool{strings.TrimSpace(skipURL): true}
	for _, line := range lines {
		// Watermark lines are fallback-only even when explicitly enabled.
		if plugin.IsDongpianWatermarkLine(line) {
			continue
		}
		rawURL := dongpianDirectURL(line)
		if seen[rawURL] {
			continue
		}
		seen[rawURL] = true
		line.URL = rawURL
		candidates = append(candidates, line)
		if len(candidates) == dongpianProbeLimit {
			break
		}
	}
	if len(candidates) < 2 || ctx.Err() != nil {
		return plugin.LineOption{}, false
	}

	probeCtx, cancel := context.WithTimeout(ctx, dongpianProbeTimeout)
	defer cancel()
	client := opts.Client
	if client == nil {
		client = http.DefaultClient
	}
	results := make(chan plugin.LineOption, len(candidates))
	for _, line := range candidates {
		go func() {
			if !probeDongpianURL(probeCtx, client, line.URL, opts.Headers) {
				line = plugin.LineOption{}
			}
			results <- line
		}()
	}
	for range candidates {
		select {
		case line := <-results:
			if ctx.Err() == nil && line.URL != "" {
				return line, true
			}
		case <-probeCtx.Done():
			return plugin.LineOption{}, false
		}
	}
	return plugin.LineOption{}, false
}

func probeDongpianURL(ctx context.Context, client *http.Client, rawURL string, headers map[string]string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return false
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	req.Header.Set("Range", "bytes=0-1023")
	res, err := client.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusPartialContent {
		return false
	}
	contentType := strings.ToLower(res.Header.Get("Content-Type"))
	if strings.HasPrefix(contentType, "text/html") || strings.HasPrefix(contentType, "application/json") {
		return false
	}
	var firstByte [1]byte
	_, err = io.ReadFull(res.Body, firstByte[:])
	return err == nil
}

func applyPluginStreamLine(stream *plugin.ResolvedStream, line plugin.LineOption) {
	stream.IsLive = stream.IsLiveStream() || line.IsLiveStream()
	stream.StreamURL = line.URL
	stream.URLKind = pluginFirstNonEmpty(line.URLKind, stream.URLKind)
	stream.ProviderID = pluginFirstNonEmpty(line.ProviderID, stream.ProviderID)
	stream.Label = pluginLineOptionLabel(line)
}

func (a *app) probeDongpianFallback(p *pluginApp, pl *pluginPlayer) bool {
	if p.inst == nil {
		return false
	}
	var candidates []plugin.LineOption
	for _, line := range pl.lines {
		if !pluginIsLineActive(pl, line) && !pl.failedLines[pluginLineKey(line)] {
			candidates = append(candidates, line)
		}
	}
	if len(candidates) == 0 {
		return false
	}

	if pl.cancel != nil {
		pl.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	pl.cancel = cancel
	pl.loading = true
	pl.loadGen++
	gen := pl.loadGen
	pl.status = pluginSelectingLineStatus
	opts := media.StreamOptions{Client: p.inst.MediaClient(), Headers: pl.stream.Headers}
	skipURL := pl.stream.StreamURL
	go func() {
		line, ok := fastestDongpianLine(ctx, candidates, skipURL, opts)
		if !ok {
			line = candidates[0]
		}
		a.post(func() {
			defer cancel()
			if !a.pluginAlive(p) || p.player != pl || pl.loadGen != gen || ctx.Err() != nil {
				return
			}
			pl.cancel = nil
			pl.loading = false
			pl.status = ""
			a.pluginSwitchLine(p, pl, line, true)
		})
	}()
	return true
}
