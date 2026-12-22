package hg

import (
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	apiHostCooldown       = 90 * time.Second
	apiHostAttemptTimeout = 5 * time.Second
	apiHostMaxAttempts    = 3
)

// defaultHGAPIHosts are the ByteDance fqnovel API edge hosts that serve the
// same signed /reading/ and /novel/ endpoints with independent IP pools.
var defaultHGAPIHosts = []string{
	"api5-normal-sinfonlinea.fqnovel.com",
	"api5-normal-sinfonlineb.fqnovel.com",
	"api5-normal-sinfonlinec.fqnovel.com",
	"api3-normal-sinfonlineb.fqnovel.com",
	"api3-normal-sinfonlinea.fqnovel.com",
	"api5-normal-lq.fqnovel.com",
}

// defaultHGRegisterHosts are the device registration edge hosts.
var defaultHGRegisterHosts = []string{
	"log5-applog-lq.fqnovel.com",
	"log3-applog-lf.fqnovel.com",
	"log5-applog-lf.fqnovel.com",
}

type apiHostState struct {
	lastSuccess   time.Time
	ewmaLatency   time.Duration
	cooldownUntil time.Time
}

// apiHostPool tracks per-host latency and transient failure cooldowns so
// Hongguo API calls prefer recently fast healthy nodes and fail over quickly
// when a node stalls or drops connections.
type apiHostPool struct {
	mu     sync.Mutex
	hosts  []string
	set    map[string]struct{}
	states map[string]apiHostState
}

func newAPIHostPool(hosts []string) *apiHostPool {
	clean := make([]string, 0, len(hosts))
	set := make(map[string]struct{}, len(hosts))
	for _, h := range hosts {
		h = strings.ToLower(strings.TrimSpace(h))
		if h == "" {
			continue
		}
		if _, dup := set[h]; dup {
			continue
		}
		set[h] = struct{}{}
		clean = append(clean, h)
	}
	return &apiHostPool{
		hosts:  clean,
		set:    set,
		states: make(map[string]apiHostState, len(clean)),
	}
}

func (p *apiHostPool) contains(host string) bool {
	if p == nil {
		return false
	}
	_, ok := p.set[strings.ToLower(strings.TrimSpace(host))]
	return ok
}

func (p *apiHostPool) recordSuccess(host string, latency time.Duration, now time.Time) {
	if p == nil || !p.contains(host) {
		return
	}
	host = strings.ToLower(strings.TrimSpace(host))
	if latency < 0 {
		latency = 0
	}
	p.mu.Lock()
	st := p.states[host]
	if st.ewmaLatency == 0 || st.lastSuccess.IsZero() {
		st.ewmaLatency = latency
	} else {
		st.ewmaLatency = (st.ewmaLatency*7 + latency*3) / 10
	}
	st.lastSuccess = now
	st.cooldownUntil = time.Time{}
	p.states[host] = st
	p.mu.Unlock()
}

func (p *apiHostPool) recordFailure(host string, now time.Time) {
	if p == nil || !p.contains(host) {
		return
	}
	host = strings.ToLower(strings.TrimSpace(host))
	p.mu.Lock()
	st := p.states[host]
	st.cooldownUntil = now.Add(apiHostCooldown)
	p.states[host] = st
	p.mu.Unlock()
}

// provenLatency reports host's EWMA latency when host has previously succeeded
// and is not currently in failure cooldown.
func (p *apiHostPool) provenLatency(host string, now time.Time) (time.Duration, bool) {
	if p == nil || !p.contains(host) {
		return 0, false
	}
	host = strings.ToLower(strings.TrimSpace(host))
	p.mu.Lock()
	st := p.states[host]
	p.mu.Unlock()
	if st.lastSuccess.IsZero() || st.cooldownUntil.After(now) {
		return 0, false
	}
	return st.ewmaLatency, true
}

// ordered returns candidate hosts ranked by health and latency:
// 1. Healthy hosts that have succeeded before, fastest EWMA latency first.
// 2. Untested healthy hosts in default order.
// 3. Cooled-down hosts, earliest cooldown expiry first.
func (p *apiHostPool) ordered(now time.Time) []string {
	if p == nil || len(p.hosts) == 0 {
		return nil
	}
	p.mu.Lock()
	type ranked struct {
		host string
		idx  int
		st   apiHostState
		cool bool
	}
	items := make([]ranked, len(p.hosts))
	for i, h := range p.hosts {
		st := p.states[h]
		items[i] = ranked{
			host: h,
			idx:  i,
			st:   st,
			cool: st.cooldownUntil.After(now),
		}
	}
	p.mu.Unlock()

	slices.SortStableFunc(items, func(a, b ranked) int {
		if a.cool != b.cool {
			if !a.cool {
				return -1
			}
			return 1
		}
		if !a.cool {
			aProven := !a.st.lastSuccess.IsZero()
			bProven := !b.st.lastSuccess.IsZero()
			if aProven != bProven {
				if aProven {
					return -1
				}
				return 1
			}
			if aProven && a.st.ewmaLatency != b.st.ewmaLatency {
				if a.st.ewmaLatency < b.st.ewmaLatency {
					return -1
				}
				return 1
			}
			return a.idx - b.idx
		}
		if !a.st.cooldownUntil.Equal(b.st.cooldownUntil) {
			if a.st.cooldownUntil.Before(b.st.cooldownUntil) {
				return -1
			}
			return 1
		}
		return a.idx - b.idx
	})

	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.host
	}
	return out
}

func rewriteRequestHost(rawURL, host string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	if strings.EqualFold(u.Host, host) {
		return rawURL, nil
	}
	u.Host = host
	return u.String(), nil
}

func shouldFailoverStatus(status int) bool {
	return status == 429 || (status >= 500 && status <= 599)
}
