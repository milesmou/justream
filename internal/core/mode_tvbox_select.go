package core

import (
	"context"
	"fmt"
	"time"

	"douyin/internal/tvbox"
)

func isCMS(s tvbox.Site) bool {
	return s.Type == tvbox.SiteCMSJSON || s.Type == tvbox.SiteCMSXML
}

// selectHome shares the winning home response between 发现 and 片库. Never
// race a spider or an interactive engine against ordinary HTTP endpoints.
func (t *tvboxMode) selectHome(ctx context.Context, cfg *tvbox.LoadedConfig, want string, pinned bool) (tvbox.Site, *tvbox.HomeResult, error) {
	select {
	case t.selecting <- struct{}{}:
		defer func() { <-t.selecting }()
	case <-ctx.Done():
		return tvbox.Site{}, nil, ctx.Err()
	}
	site, _ := t.activeSite(cfg)
	sites := tvboxSites(cfg)
	if want != "" {
		for _, s := range sites {
			if s.Key == want {
				if _, failed := t.androidSite(s); failed {
					return s, nil, t.engineError([]tvbox.Site{s}, 0, false)
				}
				site = s
				break
			}
		}
		if site.Key != want {
			return site, nil, errNotFound("站点已变更，请重新进入片库")
		}
	}
	if pinned {
		h, err := t.home(ctx, cfg, site)
		return site, h, err
	}
	t.mu.Lock()
	h, cached := t.homes[site.Key]
	cached = cached && t.cfg == cfg && time.Since(h.at) < tvboxCacheTTL
	t.mu.Unlock()
	var alternatives []tvbox.Site
	if isCMS(site) && !cached {
		for _, s := range sites {
			if s.Key != site.Key && s.Hide == 0 && isCMS(s) {
				alternatives = append(alternatives, s)
			}
		}
	}
	var home *tvbox.HomeResult
	var err error
	switch {
	case cached:
		home = h.res
	case len(alternatives) == 0:
		home, err = t.home(ctx, cfg, site)
	default:
		// Give a manually selected site the first attempt. Automatic choices
		// expire with the home cache, so a recovered preferred site is retried.
		if want != "" || site.Key == t.store.LoadState().ActiveSiteKey {
			attempt, cancel := context.WithTimeout(ctx, 3*time.Second)
			home, err = t.home(attempt, cfg, site)
			cancel()
		} else {
			alternatives = append([]tvbox.Site{site}, alternatives...)
		}
		if home == nil && ctx.Err() == nil {
			site, home, err = t.raceHomes(ctx, cfg, alternatives)
		}
	}
	// A local T3 site can be discovered but still fail to initialise. Match the
	// upstream fallback by trying the remaining visible sites before giving up.
	if err != nil && !pinned && want == "" && site.Type == tvbox.SiteSpider {
		ctx, cancel := context.WithTimeout(ctx, tvboxRequestTimeout)
		defer cancel()
		for _, next := range t.availableSites(cfg) {
			if next.Key == site.Key {
				continue
			}
			if h, nextErr := t.home(ctx, cfg, next); nextErr == nil {
				site, home, err = next, h, nil
				break
			}
			if ctx.Err() != nil {
				break
			}
		}
	}
	if ctx.Err() != nil {
		return site, nil, ctx.Err()
	}
	if err != nil {
		return site, nil, err
	}
	t.mu.Lock()
	current := t.cfg == cfg
	if current {
		t.chosen = site.Key
	}
	t.mu.Unlock()
	if current && want == site.Key {
		st := t.store.LoadState()
		if st.ActiveSiteKey != want {
			st.ActiveSiteKey = want
			_ = t.store.SaveState(st)
		}
	}
	return site, home, nil
}

// Race real home requests, not TCP handshakes. Stop outstanding work as soon
// as a usable response arrives, even if another host never responds.
func (t *tvboxMode) raceHomes(parent context.Context, cfg *tvbox.LoadedConfig, sites []tvbox.Site) (tvbox.Site, *tvbox.HomeResult, error) {
	ctx, cancel := context.WithTimeout(parent, 8*time.Second)
	defer cancel()
	type result struct {
		site tvbox.Site
		home *tvbox.HomeResult
	}
	jobs := make(chan tvbox.Site, len(sites))
	for _, s := range sites {
		jobs <- s
	}
	close(jobs)
	results := make(chan result, len(sites))
	for range min(6, len(sites)) {
		go func() {
			for s := range jobs {
				if ctx.Err() != nil {
					return
				}
				attempt, stop := context.WithTimeout(ctx, 3500*time.Millisecond)
				h, _ := t.home(attempt, cfg, s)
				stop()
				results <- result{s, h}
			}
		}()
	}
	for range sites {
		select {
		case r := <-results:
			if r.home != nil {
				return r.site, r.home, nil
			}
		case <-ctx.Done():
			return tvbox.Site{}, nil, ctx.Err()
		}
	}
	return tvbox.Site{}, nil, ErrUpstream(fmt.Errorf("当前订阅的影视站点均未返回可用内容，请重试或更换片源"))
}
