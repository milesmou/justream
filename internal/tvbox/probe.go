package tvbox

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
)

const (
	probeWorkers = 6
	probeTimeout = 5 * time.Second
)

// ProbeSites loads each supported site's home page concurrently (at most 6 at
// a time, 5s each), calling onDone as each finishes. Type-3 sites first wait
// for their JAR, which they share, to load. The returned probes
// follow the order of sites; unsupported sites (type 3 while the T3 engine is
// not ready) are left out.
func (c *Client) ProbeSites(ctx context.Context, sites []Site, onDone func(SiteProbe)) []SiteProbe {
	var targets []Site
	spiders := c.companionReady()
	for _, s := range sites {
		if (s.Type.Supported() || s.Type == SiteSpider && spiders) && s.API != "" {
			targets = append(targets, s)
		}
	}
	out := make([]SiteProbe, len(targets))
	sem := make(chan struct{}, probeWorkers)
	var wg sync.WaitGroup
	var cbMu sync.Mutex
	loaded := map[string]chan struct{}{} // by JAR, closed once it is
	for _, s := range targets {
		if s.Type != SiteSpider || s.Jar == "" || loaded[s.Jar] != nil {
			continue
		}
		ready := make(chan struct{})
		loaded[s.Jar] = ready
		go func() {
			defer close(ready)
			c.loadSpider(ctx, s)
		}()
	}
	for i, s := range targets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p := SiteProbe{SiteKey: s.Key, SiteName: s.Name}
			if s.Type == SiteSpider {
				// Neither JVM startup nor loading the JAR is the site's latency.
				_, _ = c.StartCompanion(ctx)
				if ready := loaded[s.Jar]; ready != nil {
					<-ready
				}
			}
			select {
			case sem <- struct{}{}:
				sctx, cancel := context.WithTimeout(ctx, probeTimeout)
				start := time.Now()
				res, err := c.Home(sctx, s)
				p.LatencyMs = int(time.Since(start).Milliseconds())
				cancel()
				<-sem
				if err != nil {
					p.Err = strings.TrimPrefix(err.Error(), spiderFailed(s, "homeContent", ""))
					if errors.Is(err, context.DeadlineExceeded) {
						p.Failure = ProbeTimeout
					}
				} else {
					p.OK, p.CategoryCount = true, len(res.Categories)
					p.AdHint = probeAdHint(res)
					p.AdSuspected = p.AdHint != ""
				}
			case <-ctx.Done():
				p.Failure, p.Err = ProbeNotRun, ctx.Err().Error()
			}
			out[i] = p
			if onDone != nil {
				cbMu.Lock()
				onDone(p)
				cbMu.Unlock()
			}
		}()
	}
	wg.Wait()
	return out
}

var probeAdMarkers = []string{
	"威尼斯人",
	"太阳城集团",
	"新葡京",
	"线上娱乐城",
	"博彩网站",
	"真人荷官",
	"送彩金",
	"首存优惠",
	"开元棋牌",
	"澳门赌场",
}

// probeAdHint looks for explicit gambling promotions in the public metadata a
// site returns with its home page. It is a hint, not an automatic block: movie
// titles and descriptions can mention gambling without the site being an ad
// feed, so probes only surface the finding for the user.
func probeAdHint(res *HomeResult) string {
	if res == nil {
		return ""
	}
	for _, cat := range res.Categories {
		if hint := adMarkerIn(cat.Name); hint != "" {
			return hint
		}
	}
	for _, item := range res.Items {
		for _, text := range []string{item.TypeName, item.Remarks, item.Content, item.Actor, item.Director} {
			if hint := adMarkerIn(text); hint != "" {
				return hint
			}
		}
	}
	return ""
}

// ProbeAdHint reports an explicit gambling promotion found in public metadata.
// It is only a hint; callers should keep the human decision when admitting a
// source to a curated list.
func ProbeAdHint(res *HomeResult) string {
	return probeAdHint(res)
}

func adMarkerIn(text string) string {
	text = strings.ToLower(strings.TrimSpace(text))
	if text == "" {
		return ""
	}
	for _, marker := range probeAdMarkers {
		if strings.Contains(text, marker) {
			return marker
		}
	}
	return ""
}
