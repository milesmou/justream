package netproxy

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

// NewDirectTransport wraps normal with a fallback that keeps direct traffic
// off a TUN proxy in fake-IP mode. The normal transport is used first. When a
// host resolves only to 198.18.0.0/15 fake IPs, or that request fails, the
// fallback resolves the host over DoH and dials through a physical interface.
func NewDirectTransport(normal http.RoundTripper) http.RoundTripper {
	return NewDirectTransportWithBypassConfig(normal, nil)
}

// NewDirectTransportWithBypassConfig is like NewDirectTransport and lets callers
// customize the bypass *http.Transport (for example, attaching a custom TLS
// dialer that wraps bypass.DialContext) before requests are sent through it.
func NewDirectTransportWithBypassConfig(normal http.RoundTripper, configureBypass func(*http.Transport)) http.RoundTripper {
	if normal == nil {
		normal = SharedTransport()
	}
	doh := &dohResolver{
		client: SharedClient(5 * time.Second),
		cache:  map[string]dohCacheEntry{},
	}
	bypass := NewTransport()
	bypass.DialContext = (&physicalDialer{resolve: doh.lookup, localIPs: physicalIPv4s}).DialContext
	if configureBypass != nil {
		configureBypass(bypass)
	}
	return &directTransport{
		normal: normal,
		bypass: bypass,
		fakeIP: defaultFakeIPCache.lookup,
	}
}

type directTransport struct {
	normal http.RoundTripper
	bypass http.RoundTripper
	fakeIP func(context.Context, string) bool
}

func (t *directTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		defer req.Body.Close()
	}
	// Non-replayable streaming bodies cannot be cloned across normal/bypass
	// attempts; send them directly on the normal transport once.
	if req.Body != nil && req.Body != http.NoBody && req.GetBody == nil {
		return t.normal.RoundTrip(req)
	}
	host := req.URL.Hostname()
	if skipDirectBypassHost(host) {
		return t.normal.RoundTrip(req)
	}
	triedBypass := false
	if t.fakeIP != nil && t.fakeIP(req.Context(), host) {
		triedBypass = true
		if resp, err := roundTripWithFreshBody(t.bypass, req); err == nil {
			return resp, nil
		}
		// Keep the normal direct path as a fallback if no physical interface
		// or DoH resolver is available.
	}
	resp, err := roundTripWithFreshBody(t.normal, req)
	if err == nil || req.Context().Err() != nil || triedBypass {
		return resp, err
	}
	defaultFakeIPCache.invalidate(host)
	if bypassResp, bypassErr := roundTripWithFreshBody(t.bypass, req); bypassErr == nil {
		return bypassResp, nil
	}
	return nil, err
}

func skipDirectBypassHost(host string) bool {
	if host == "" || strings.EqualFold(host, "localhost") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.To4() == nil
	}
	return false
}

func roundTripWithFreshBody(rt http.RoundTripper, req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	if req.Body != nil && req.Body != http.NoBody {
		if req.GetBody == nil {
			return nil, errors.New("netproxy: request body cannot be replayed")
		}
		body, err := req.GetBody()
		if err != nil {
			return nil, err
		}
		r.Body = body
	}
	return rt.RoundTrip(r)
}

type physicalDialer struct {
	resolve  func(context.Context, string) ([]net.IP, error)
	localIPs func() []net.IP
}

func (d *physicalDialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ips, err := d.resolve(ctx, host)
	if err != nil {
		return nil, err
	}
	locals := d.localIPs()
	if len(locals) == 0 {
		return nil, errors.New("netproxy: no physical network interface")
	}
	var lastErr error
	for _, local := range locals {
		for _, ip := range ips {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			dialer := &net.Dialer{Timeout: 4 * time.Second, LocalAddr: &net.TCPAddr{IP: local}}
			conn, dialErr := dialer.DialContext(ctx, "tcp4", net.JoinHostPort(ip.String(), port))
			if dialErr == nil {
				return conn, nil
			}
			lastErr = dialErr
		}
	}
	if lastErr == nil {
		lastErr = errors.New("netproxy: direct connection failed")
	}
	return nil, lastErr
}

const (
	fakeIPCacheTTL        = 30 * time.Second
	fakeIPCacheMaxEntries = 256
	dohCacheMaxEntries    = 256
)

type fakeIPCacheEntry struct {
	fake  bool
	until time.Time
}

type fakeIPCache struct {
	mu      sync.Mutex
	entries map[string]fakeIPCacheEntry
	probe   func(context.Context, string) bool
	now     func() time.Time
}

var defaultFakeIPCache = &fakeIPCache{
	entries: map[string]fakeIPCacheEntry{},
	probe:   hostUsesFakeIP,
	now:     time.Now,
}

func (c *fakeIPCache) lookup(ctx context.Context, host string) bool {
	if ip := net.ParseIP(host); ip != nil {
		return isFakeIP4(ip.To4())
	}
	key := strings.ToLower(strings.TrimSpace(host))
	if key == "" {
		return false
	}
	now := c.now()
	c.mu.Lock()
	if e, ok := c.entries[key]; ok && now.Before(e.until) {
		c.mu.Unlock()
		return e.fake
	}
	c.mu.Unlock()

	fake := c.probe(ctx, key)
	if ctx.Err() != nil {
		return fake
	}
	c.mu.Lock()
	if len(c.entries) >= fakeIPCacheMaxEntries {
		for k, e := range c.entries {
			if !now.Before(e.until) {
				delete(c.entries, k)
			}
		}
		if len(c.entries) >= fakeIPCacheMaxEntries {
			clear(c.entries)
		}
	}
	c.entries[key] = fakeIPCacheEntry{fake: fake, until: now.Add(fakeIPCacheTTL)}
	c.mu.Unlock()
	return fake
}

func (c *fakeIPCache) invalidate(host string) {
	key := strings.ToLower(strings.TrimSpace(host))
	if key == "" {
		return
	}
	c.mu.Lock()
	delete(c.entries, key)
	c.mu.Unlock()
}

func hostUsesFakeIP(ctx context.Context, host string) bool {
	if ip := net.ParseIP(host); ip != nil {
		return isFakeIP4(ip.To4())
	}
	lctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	ips, err := net.DefaultResolver.LookupIP(lctx, "ip4", host)
	if err != nil || len(ips) == 0 {
		return false
	}
	for _, ip := range ips {
		if !isFakeIP4(ip.To4()) {
			return false
		}
	}
	return true
}

func isFakeIP4(ip net.IP) bool {
	ip = ip.To4()
	return ip != nil && ip[0] == 198 && (ip[1] == 18 || ip[1] == 19)
}

type dohCacheEntry struct {
	ips   []net.IP
	until time.Time
}

type dohResolver struct {
	client *http.Client
	mu     sync.Mutex
	cache  map[string]dohCacheEntry
}

type dohEndpoint struct {
	base  string
	query string
}

var dohEndpoints = []dohEndpoint{
	{"https://223.5.5.5/resolve", "type=1&name="},
	{"https://1.1.1.1/dns-query", "type=A&name="},
	{"https://8.8.8.8/resolve", "type=A&name="},
}

func (r *dohResolver) lookup(ctx context.Context, host string) ([]net.IP, error) {
	if ip := net.ParseIP(host); ip != nil {
		return []net.IP{ip}, nil
	}
	now := time.Now()
	r.mu.Lock()
	if entry, ok := r.cache[host]; ok && now.Before(entry.until) {
		ips := append([]net.IP(nil), entry.ips...)
		r.mu.Unlock()
		return ips, nil
	}
	r.mu.Unlock()
	ips, err := r.query(ctx, host)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	if len(r.cache) >= dohCacheMaxEntries {
		for k, e := range r.cache {
			if !now.Before(e.until) {
				delete(r.cache, k)
			}
		}
		if len(r.cache) >= dohCacheMaxEntries {
			clear(r.cache)
		}
	}
	r.cache[host] = dohCacheEntry{ips: append([]net.IP(nil), ips...), until: now.Add(5 * time.Minute)}
	r.mu.Unlock()
	return ips, nil
}

func (r *dohResolver) query(ctx context.Context, host string) ([]net.IP, error) {
	var firstErr error
	for _, ep := range dohEndpoints {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		qctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		req, err := http.NewRequestWithContext(qctx, http.MethodGet, ep.base+"?"+ep.query+url.QueryEscape(host), nil)
		if err != nil {
			cancel()
			continue
		}
		req.Header.Set("accept", "application/dns-json")
		resp, err := r.client.Do(req)
		if err != nil {
			cancel()
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		cancel()
		if readErr != nil || resp.StatusCode != http.StatusOK {
			if firstErr == nil {
				if readErr != nil {
					firstErr = readErr
				} else {
					firstErr = errors.New("netproxy: DoH lookup failed: " + resp.Status)
				}
			}
			continue
		}
		var doc struct {
			Answer []struct {
				Type int    `json:"type"`
				Data string `json:"data"`
			} `json:"answer"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		var ips []net.IP
		seen := map[string]bool{}
		for _, answer := range doc.Answer {
			if answer.Type != 1 {
				continue
			}
			ip := net.ParseIP(answer.Data).To4()
			if ip == nil || isFakeIP4(ip) || seen[ip.String()] {
				continue
			}
			seen[ip.String()] = true
			ips = append(ips, ip)
		}
		if len(ips) > 0 {
			return ips, nil
		}
	}
	if firstErr != nil {
		return nil, firstErr
	}
	return nil, errors.New("netproxy: direct DNS lookup returned no address")
}

func physicalIPv4s() []net.IP {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var ips []net.IP
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 {
			continue
		}
		if isVirtualInterfaceName(iface.Name) {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, addr := range addrs {
			network, ok := addr.(*net.IPNet)
			if !ok {
				continue
			}
			ip := network.IP.To4()
			if ip == nil || !ip.IsGlobalUnicast() || ip.IsLinkLocalUnicast() || isFakeIP4(ip) {
				continue
			}
			ips = append(ips, ip)
		}
	}
	sort.SliceStable(ips, func(i, j int) bool {
		return ips[i].IsPrivate() && !ips[j].IsPrivate()
	})
	return ips
}

var virtualInterfacePrefixes = []string{
	"docker", "br-", "veth", "vethernet", "cni", "flannel", "virbr", "vboxnet", "virtualbox", "vmnet", "vmware",
	"podman", "lxc", "lxd", "incus", "vxlan", "dummy", "kube", "cali", "hyper-v", "wsl",
	"zt", "zerotier", "tailscale", "wg", "tun", "tap", "utun", "awdl", "llw", "anpi",
	"mihomo", "clash", "meta", "sing-box", "wintun", "wireguard", "openvpn",
	"nordlynx",
}

func isVirtualInterfaceName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" || lower == "lo" {
		return true
	}
	for _, prefix := range virtualInterfacePrefixes {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}
