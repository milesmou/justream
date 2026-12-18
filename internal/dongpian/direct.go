package dongpian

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

	"douyin/internal/netproxy"
)

// directTransport keeps Dongpian traffic on the direct path. A local TUN proxy
// in fake-IP mode answers the system DNS with 198.18.x.x addresses and may
// route www.dongpian.ai through a proxy node that cannot reach it. The normal
// direct transport is used first; when the host resolves only to fake IPs, or
// that direct request fails, the request is resolved over DoH and dialed
// through a physical network interface instead.
type directTransport struct {
	normal http.RoundTripper
	bypass http.RoundTripper
	fakeIP func(context.Context, string) bool
}

func newDirectTransport() *directTransport {
	doh := &dohResolver{
		client: &http.Client{Transport: netproxy.NewTransport(), Timeout: 5 * time.Second},
		cache:  map[string]dohCacheEntry{},
	}
	bypass := netproxy.NewTransport()
	bypass.DialContext = (&physicalDialer{resolve: doh.lookup, localIPs: physicalIPv4s}).DialContext
	return &directTransport{
		normal: netproxy.NewTransport(),
		bypass: bypass,
		fakeIP: hostUsesFakeIP,
	}
}

func (t *directTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		defer req.Body.Close()
	}
	host := req.URL.Hostname()
	if t.fakeIP != nil && t.fakeIP(req.Context(), host) {
		if resp, err := roundTripWithFreshBody(t.bypass, req); err == nil {
			return resp, nil
		}
		// Keep the normal direct path as a fallback if no physical interface
		// or DoH resolver is available.
	}
	resp, err := roundTripWithFreshBody(t.normal, req)
	if err == nil || req.Context().Err() != nil {
		return resp, err
	}
	if bypassResp, bypassErr := roundTripWithFreshBody(t.bypass, req); bypassErr == nil {
		return bypassResp, nil
	}
	return nil, err
}

func roundTripWithFreshBody(rt http.RoundTripper, req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	if req.Body != nil {
		if req.GetBody == nil {
			return nil, errors.New("dongpian: request body cannot be replayed")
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
		return nil, errors.New("dongpian: no physical network interface")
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
		lastErr = errors.New("dongpian: direct connection failed")
	}
	return nil, lastErr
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
					firstErr = errors.New("dongpian: DoH lookup failed: " + resp.Status)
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
	return nil, errors.New("dongpian: direct DNS lookup returned no address")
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
	"docker", "br-", "veth", "cni", "flannel", "virbr", "vboxnet", "vmnet",
	"podman", "lxc", "lxd", "incus", "vxlan", "dummy", "kube", "cali",
	"zt", "tailscale", "wg", "tun", "tap", "utun", "awdl", "llw", "anpi",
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
