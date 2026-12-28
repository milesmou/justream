package tvbox

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"mime"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"

	"douyin/internal/netproxy"
)

const (
	apiTimeout         = 20 * time.Second
	defaultSiteTimeout = 8 * time.Second
	searchWorkers      = 6
	maxAPIBytes        = 16 << 20
	maxImageBytes      = 16 << 20
	maxSubtitleBytes   = 8 << 20
	maxPicIDs          = 40
	httpFallbackTTL    = 30 * time.Minute
)

// Client is the pure-Go TVBox protocol client.
type Client struct {
	cfg       Config
	ua        string
	tr        *http.Transport
	directTr  *http.Transport
	mediaRT   http.RoundTripper
	api       *http.Client
	media     *http.Client
	liveMedia *http.Client

	// Discovery endpoints; tests point them at httptest servers.
	doubanBase    string
	tmdbBase      string
	tmdbImageBase string
	panProxyBase  string // test override for the local netdisk bridge URL

	mu            sync.RWMutex
	parses        []ParseRule          // from the most recent LoadConfig, used by Play
	httpPreferred map[string]time.Time // https hosts that only answered over http, until expiry
	remoteTokens  map[string]remoteToken
	builtin       BuiltinSiteBackend // optional compiled-in virtual site backend (e.g. Dongpian)

	compOnce sync.Once
	comp     *companion // type-3 engine, created on first use
}

var _ CineService = (*Client)(nil)

// New builds a direct TVBox Client.
func New(cfg Config) *Client {
	ua := strings.TrimSpace(cfg.UserAgent)
	if ua == "" {
		ua = TVBoxUserAgent
	}
	c := &Client{
		cfg: cfg, ua: ua,
		doubanBase:    "https://movie.douban.com",
		tmdbBase:      "https://api.themoviedb.org/3",
		tmdbImageBase: "https://image.tmdb.org/t/p/w500",
	}
	c.tr = netproxy.NewTransport()
	c.directTr = netproxy.NewTransport()
	c.directTr.DialTLSContext = tolerantDialTLS(nil)
	c.directTr.ForceAttemptHTTP2 = true // a custom TLS dial turns HTTP/2 off otherwise
	c.mediaRT = netproxy.NewDirectTransportWithBypassConfig(c.directTr, func(bypass *http.Transport) {
		bypass.DialTLSContext = tolerantDialTLSWith(bypass.DialContext, nil)
		bypass.ForceAttemptHTTP2 = true
	})
	c.api = &http.Client{Transport: relayTransport{c, netproxy.WithReleaseMirror(c.tr)}, Timeout: apiTimeout}
	c.media = &http.Client{Transport: relayTransport{c, &mediaRoundTripper{c: c}}}
	c.liveMedia = c.media
	return c
}

// relayTransport sends a loopback request through the external engine's
// relay when the engine runs on another machine (companion.relayURL), and
// everything else to next. The response keeps the request as sent, so
// redirects and playlists resolve against the engine's loopback URL.
type relayTransport struct {
	c    *Client
	next http.RoundTripper
}

func (t relayTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	u := t.c.companion().relayURL(req.URL)
	if u == nil {
		return t.next.RoundTrip(req)
	}
	out := req.Clone(req.Context())
	out.URL, out.Host = u, ""
	resp, err := t.next.RoundTrip(out)
	if resp != nil {
		resp.Request = req
	}
	return resp, err
}

// MediaClient returns a client without a whole-request timeout for streams.
func (c *Client) MediaClient() *http.Client { return c.media }

// LiveMediaClient returns a direct client for live streams.
func (c *Client) LiveMediaClient() *http.Client { return c.liveMedia }

// mediaRoundTripper connects directly and ensures a default User-Agent while
// keeping loopback T3 engine streams alive.
type mediaRoundTripper struct {
	c *Client
}

func (m *mediaRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	rt := m.c.mediaRT
	if rt == nil {
		rt = m.c.directTr
	}
	if req == nil || req.URL == nil {
		return rt.RoundTrip(req)
	}
	if req.Header.Get("User-Agent") == "" {
		// CDNs such as vip.dytt-cinema.com answer 403 to Go's default UA.
		req = req.Clone(req.Context())
		req.Header.Set("User-Agent", m.c.ua)
	}
	if isLoopbackHost(req.URL.Hostname()) {
		// Streams proxied by the T3 engine keep it from idling out.
		if release := m.c.companion().holdForMedia(req.URL.Host); release != nil {
			resp, err := rt.RoundTrip(req)
			if err != nil {
				release()
				return nil, err
			}
			resp.Body = &releaseOnClose{ReadCloser: resp.Body, release: release}
			return resp, nil
		}
	}
	return rt.RoundTrip(req)
}

// ---------------------------------------------------------------- HTTP

// statusError is an HTTP response status >= 400.
type statusError struct {
	Code int
	Host string
	// Blocked tells that the firewall in front of Host refused the address
	// the request left from (firewallBlocked), not the request itself.
	Blocked bool
}

func (e *statusError) Error() string {
	if e.Blocked {
		return fmt.Sprintf("tvbox: HTTP %d from %s (firewall block page)", e.Code, e.Host)
	}
	return fmt.Sprintf("tvbox: HTTP %d from %s", e.Code, e.Host)
}

func (e *statusError) Unwrap() error {
	if e.Blocked {
		return ErrFirewallBlocked
	}
	return nil
}

// newStatusError is the error of resp, a status >= 400 answering req. It
// reads the body of a 403 from Cloudflare, which the caller drops anyway.
func newStatusError(resp *http.Response, req *http.Request) *statusError {
	return &statusError{Code: resp.StatusCode, Host: responseHost(resp, req), Blocked: firewallBlocked(resp)}
}

// firewallBlocked reports whether resp is Cloudflare refusing the client's
// address: its block page (cf-error-details, as "Sorry, you have been
// blocked" and "Access denied" carry), or a challenge only a browser passes
// (cf-mitigated). A 403 the site behind it gives has neither.
func firewallBlocked(resp *http.Response) bool {
	if resp.StatusCode != http.StatusForbidden || !strings.EqualFold(resp.Header.Get("Server"), "cloudflare") {
		return false
	}
	if resp.Header.Get("Cf-Mitigated") != "" {
		return true
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	return bytes.Contains(body, []byte("cf-error-details"))
}

func responseHost(resp *http.Response, req *http.Request) string {
	if resp != nil && resp.Request != nil && resp.Request.URL != nil && resp.Request.URL.Host != "" {
		return resp.Request.URL.Host
	}
	if req != nil && req.URL != nil {
		return req.URL.Host
	}
	return ""
}

// HTTPStatus is the status of the HTTP error response in err's chain, 0 when
// err came from none.
func HTTPStatus(err error) int {
	var s *statusError
	if errors.As(err, &s) {
		return s.Code
	}
	return 0
}

func (c *Client) do(ctx context.Context, method, rawURL string, params url.Values, headers map[string]string, defUA string, limit int64) ([]byte, string, error) {
	target := rawURL
	var body []byte
	ctype := ""
	if len(params) > 0 {
		if method == http.MethodPost {
			body, ctype = []byte(params.Encode()), "application/x-www-form-urlencoded"
		} else {
			u, err := url.Parse(rawURL)
			if err != nil {
				return nil, "", fmt.Errorf("tvbox: bad url: %w", err)
			}
			q := u.Query()
			for k, v := range params {
				q[k] = v
			}
			u.RawQuery = q.Encode()
			target = u.String()
		}
	}
	return c.send(ctx, method, target, body, ctype, headers, defUA, limit)
}

// send retries anonymous HTTPS source requests over HTTP on TLS or connection
// reset errors, remembering successful fallbacks for 30 minutes.
func (c *Client) send(ctx context.Context, method, target string, body []byte, ctype string, headers map[string]string, defUA string, limit int64) ([]byte, string, error) {
	u, err := url.Parse(target)
	if err != nil {
		return nil, "", fmt.Errorf("tvbox: bad url: %w", err)
	}
	if u.User != nil || hasHeader(headers, "Authorization") ||
		hasHeader(headers, "Cookie") || hasHeader(headers, "Proxy-Authorization") {
		return c.sendNoDowngrade(ctx, method, target, body, ctype, headers, defUA, limit)
	}
	if u.Scheme == "https" && c.prefersHTTP(u.Host) {
		downgrade(u)
	}
	data, final, err := roundTrip(ctx, c.api, method, u.String(), body, ctype, headers, defUA, limit)
	if err == nil || u.Scheme != "https" || isLoopbackHost(u.Hostname()) || ctx.Err() != nil || !tlsOrReset(err) {
		return data, final, err
	}
	host := u.Host
	downgrade(u)
	data2, final2, err2 := roundTrip(ctx, c.api, method, u.String(), body, ctype, headers, defUA, limit)
	if err2 != nil {
		return nil, "", err
	}
	c.mu.Lock()
	if c.httpPreferred == nil {
		c.httpPreferred = map[string]time.Time{}
	}
	now := time.Now()
	if len(c.httpPreferred) >= 256 {
		for k, exp := range c.httpPreferred {
			if !now.Before(exp) {
				delete(c.httpPreferred, k)
			}
		}
		if len(c.httpPreferred) >= 256 {
			clear(c.httpPreferred)
		}
	}
	c.httpPreferred[host] = now.Add(httpFallbackTTL)
	c.mu.Unlock()
	return data2, final2, nil
}

// sendNoDowngrade keeps remote library credentials (including OpenList's login
// body) on the configured scheme, even when a source on the host prefers HTTP.
func (c *Client) sendNoDowngrade(ctx context.Context, method, target string, body []byte, ctype string, headers map[string]string, defUA string, limit int64) ([]byte, string, error) {
	api := *c.api
	api.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if via[0].URL.Scheme == "https" && req.URL.Scheme != "https" {
			return errors.New("tvbox: refusing to redirect an HTTPS request to an insecure URL")
		}
		if c.api.CheckRedirect != nil {
			return c.api.CheckRedirect(req, via)
		}
		if len(via) >= 10 { // net/http's default redirect limit
			return errors.New("stopped after 10 redirects")
		}
		return nil
	}
	return roundTrip(ctx, &api, method, target, body, ctype, headers, defUA, limit)
}

func (c *Client) prefersHTTP(host string) bool {
	now := time.Now()
	c.mu.RLock()
	exp, ok := c.httpPreferred[host]
	c.mu.RUnlock()
	if !ok {
		return false
	}
	if now.Before(exp) {
		return true
	}
	c.mu.Lock()
	if cur, exists := c.httpPreferred[host]; exists && !now.Before(cur) {
		delete(c.httpPreferred, host)
	}
	c.mu.Unlock()
	return false
}

func downgrade(u *url.URL) {
	u.Scheme = "http"
	if u.Port() == "443" {
		u.Host = u.Hostname()
		if strings.Contains(u.Host, ":") {
			u.Host = "[" + u.Host + "]"
		}
	}
}

func isLoopbackHost(host string) bool {
	host = strings.ToLower(host)
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	addr, err := netip.ParseAddr(host)
	return err == nil && addr.Unmap().IsLoopback()
}

// tlsOrReset reports handshake, certificate, and connection-reset failures:
// the ways an http-only server answers an https request.
func tlsOrReset(err error) bool {
	var status *statusError
	if errors.As(err, &status) {
		return false
	}
	var rec tls.RecordHeaderError
	var verify *tls.CertificateVerificationError
	var alert tls.AlertError
	var errno syscall.Errno
	switch {
	case errors.As(err, &rec), errors.As(err, &verify), errors.As(err, &alert):
		return true
	case errors.As(err, &errno):
		return errno == syscall.ECONNRESET || errno == 10054 // 10054 = WSAECONNRESET on Windows
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return true
	}
	// net/http replaces the RecordHeaderError of a plain-http server with an
	// unexported error carrying only this text.
	msg := err.Error()
	return strings.Contains(msg, "server gave HTTP response to HTTPS client") ||
		strings.Contains(msg, "tls: ") || strings.Contains(msg, "x509: ")
}

func roundTrip(ctx context.Context, api *http.Client, method, target string, body []byte, ctype string, headers map[string]string, defUA string, limit int64) ([]byte, string, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, rd)
	if err != nil {
		return nil, "", fmt.Errorf("tvbox: bad url: %w", err)
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	req.Header.Set("User-Agent", defUA)
	for k, v := range headers {
		k = strings.TrimSpace(k)
		if k == "" || strings.EqualFold(k, "Accept-Encoding") {
			continue // keep Go's transparent gzip handling
		}
		if strings.EqualFold(k, "Host") {
			req.Host = v
			continue
		}
		req.Header.Set(k, v)
	}
	resp, err := api.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, "", newStatusError(resp, req)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, "", err
	}
	if int64(len(data)) > limit {
		return nil, "", fmt.Errorf("tvbox: response from %s exceeds %d bytes", responseHost(resp, req), limit)
	}
	return decodeCharset(data, resp.Header.Get("Content-Type")), resp.Request.URL.String(), nil
}

// decodeCharset converts GBK / GB2312 / GB18030 text to UTF-8. Text that is
// already valid UTF-8 is kept even when mislabeled; binary bodies (images)
// pass through untouched.
func decodeCharset(data []byte, contentType string) []byte {
	if utf8.Valid(data) || isImageMagic(data) {
		return data
	}
	mt, params, _ := mime.ParseMediaType(contentType)
	cs := strings.ToLower(params["charset"])
	gbk := cs == "gbk" || cs == "gb2312" || cs == "gb18030"
	textual := strings.HasPrefix(mt, "text/") || strings.Contains(mt, "json") || strings.Contains(mt, "xml") ||
		strings.Contains(mt, "javascript") || strings.Contains(mt, "mpegurl")
	if !gbk && !textual {
		if mt != "" && mt != "application/octet-stream" {
			return data
		}
		if !strings.HasPrefix(http.DetectContentType(data), "text/") {
			return data
		}
	}
	if out, err := simplifiedchinese.GB18030.NewDecoder().Bytes(data); err == nil {
		return out
	}
	return data
}

func isImageMagic(b []byte) bool {
	if len(b) < 4 {
		return false
	}
	switch {
	case b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF: // JPEG
		return true
	case b[0] == 0x89 && b[1] == 'P' && b[2] == 'N' && b[3] == 'G': // PNG
		return true
	case bytes.HasPrefix(b, []byte("GIF87a")) || bytes.HasPrefix(b, []byte("GIF89a")): // GIF
		return true
	case len(b) >= 12 && bytes.HasPrefix(b, []byte("RIFF")) && bytes.Equal(b[8:12], []byte("WEBP")): // WebP
		return true
	}
	return false
}

// fetchSource reads an http(s) URL (following redirects; the final URL is
// returned) or, when allowLocal is true, a local file path / file:// URL or
// a synced subscription under the profile dir. Windows UNC / network share
// paths are always rejected.
func (c *Client) fetchSource(ctx context.Context, src string, headers map[string]string, limit int64, allowLocal bool) ([]byte, string, error) {
	src = strings.TrimSpace(src)
	if isHTTP(src) {
		return c.do(ctx, http.MethodGet, src, nil, headers, c.ua, limit)
	}
	if !allowLocal {
		return nil, "", fmt.Errorf("tvbox: refusing to read non-http source %q", src)
	}
	p, err := localSourcePath(c.cfg.ProfileDir, src)
	if err != nil {
		return nil, "", err
	}
	data, err := readLocalSource(p, limit)
	if err != nil {
		return nil, "", err
	}
	return decodeCharset(data, ""), p, nil
}

func (c *Client) siteGet(ctx context.Context, site Site, params url.Values) ([]byte, error) {
	data, _, err := c.do(ctx, http.MethodGet, site.API, params, site.Headers, c.ua, maxAPIBytes)
	return data, err
}

// t4Call mirrors FongMi's SiteViewModel.call: "extend" carries site.Ext, and
// long extends switch the request to a POST form.
func (c *Client) t4Call(ctx context.Context, site Site, params url.Values) ([]byte, error) {
	method := http.MethodGet
	if site.Ext != "" {
		params.Set("extend", site.Ext)
		if len(site.Ext) > 1000 {
			method = http.MethodPost
		}
	}
	data, _, err := c.do(ctx, method, site.API, params, site.Headers, c.ua, maxAPIBytes)
	return data, err
}

// ---------------------------------------------------------------- Home

func (c *Client) Home(ctx context.Context, site Site) (*HomeResult, error) {
	var r *result
	var err error
	switch site.Type {
	case SiteBuiltin:
		b := c.builtinBackend()
		if b == nil {
			return nil, unsupported(site)
		}
		return b.Home(ctx, site)
	case SiteT4:
		r, err = c.t4Result(ctx, site, url.Values{"filter": {"true"}})
	case SiteSpider:
		r, err = c.spiderResult(ctx, site, "homeContent", map[string]string{"filter": "true"})
		if err == nil && len(r.items) == 0 {
			if rec, err2 := c.spiderResult(ctx, site, "homeVideoContent", nil); err2 == nil {
				r.items = rec.items
			}
		}
	case SiteCMSJSON, SiteCMSXML:
		var data []byte
		if data, err = c.siteGet(ctx, site, nil); err == nil {
			r, err = parseResult(site, data)
		}
		if err == nil {
			r.items = c.fetchPic(ctx, site, r.items)
		}
	default:
		return nil, unsupported(site)
	}
	if err != nil {
		return nil, err
	}
	cats := r.classes
	if len(site.Categories) > 0 {
		byName := make(map[string]Category, len(cats))
		for _, cat := range cats {
			byName[cat.Name] = cat
		}
		cats = cats[:0:0]
		for _, name := range site.Categories {
			if cat, ok := byName[name]; ok {
				cats = append(cats, cat)
			}
		}
	}
	for i := range cats {
		cats[i].Filters = r.filters[cats[i].ID]
	}
	return &HomeResult{Categories: cats, Items: r.items}, nil
}

// ---------------------------------------------------------------- Category

func (c *Client) Category(ctx context.Context, site Site, tid string, page int, filters map[string]string) (*PageResult, error) {
	if page < 1 {
		page = 1
	}
	params := url.Values{"t": {tid}, "pg": {strconv.Itoa(page)}}
	var r *result
	var err error
	switch site.Type {
	case SiteBuiltin:
		b := c.builtinBackend()
		if b == nil {
			return nil, unsupported(site)
		}
		return b.Category(ctx, site, tid, page, filters)
	case SiteT4:
		params.Set("ac", "detail")
		if len(filters) > 0 {
			b, _ := json.Marshal(filters)
			params.Set("ext", base64.RawURLEncoding.EncodeToString(b))
		}
		r, err = c.t4Result(ctx, site, params)
	case SiteSpider:
		fields := map[string]string{"tid": tid, "pg": strconv.Itoa(page), "filter": "true"}
		if len(filters) > 0 {
			b, _ := json.Marshal(filters)
			fields["extend"] = string(b)
		}
		r, err = c.spiderResult(ctx, site, "categoryContent", fields)
	case SiteCMSJSON, SiteCMSXML:
		params.Set("ac", cmsListAction(site))
		for k, v := range filters {
			if v != "" {
				params.Set(k, v)
			}
		}
		r, err = c.cmsResult(ctx, site, params)
	default:
		return nil, unsupported(site)
	}
	if err != nil {
		return nil, err
	}
	return r.page(page), nil
}

// ---------------------------------------------------------------- Detail

func (c *Client) Detail(ctx context.Context, site Site, vodID string) (*VodDetail, error) {
	var r *result
	var err error
	switch site.Type {
	case SiteBuiltin:
		b := c.builtinBackend()
		if b == nil {
			return nil, unsupported(site)
		}
		return b.Detail(ctx, site, vodID)
	case SiteT4:
		r, err = c.t4Result(ctx, site, url.Values{"ac": {"detail"}, "ids": {vodID}})
	case SiteSpider:
		r, err = c.spiderResult(ctx, site, "detailContent", map[string]string{"id": vodID})
	case SiteCMSJSON, SiteCMSXML:
		r, err = c.cmsResult(ctx, site, url.Values{"ac": {cmsListAction(site)}, "ids": {vodID}})
	default:
		return nil, unsupported(site)
	}
	if err != nil {
		return nil, err
	}
	if len(r.items) == 0 {
		return nil, fmt.Errorf("tvbox: %s returned no detail for %s", site.Name, vodID)
	}
	d := &VodDetail{Vod: r.items[0], Routes: r.routes[0]}
	// A site may answer under another id that it does not accept back, such as
	// the last segment of the share link asked for (#1411).
	d.Vod.ID = vodID
	return d, nil
}

// ---------------------------------------------------------------- Search

func (c *Client) Search(ctx context.Context, site Site, keyword string, page int) (*PageResult, error) {
	if page < 1 {
		page = 1
	}
	switch site.Type {
	case SiteBuiltin:
		b := c.builtinBackend()
		if b == nil {
			return nil, unsupported(site)
		}
		return b.Search(ctx, site, keyword, page)
	case SiteT4:
		params := url.Values{"wd": {keyword}, "quick": {"false"}}
		if page > 1 {
			params.Set("pg", strconv.Itoa(page))
		}
		r, err := c.t4Result(ctx, site, params)
		if err != nil {
			return nil, err
		}
		return r.page(page), nil
	case SiteSpider:
		r, err := c.spiderResult(ctx, site, "searchContent", map[string]string{"wd": keyword, "quick": "false", "pg": strconv.Itoa(page)})
		if err != nil {
			return nil, err
		}
		return r.page(page), nil
	case SiteCMSJSON, SiteCMSXML:
		r, err := c.cmsResult(ctx, site, url.Values{"ac": {cmsListAction(site)}, "wd": {keyword}, "pg": {strconv.Itoa(page)}})
		if err == nil && len(r.items) > 0 {
			return r.page(page), nil
		}
		params := url.Values{"wd": {keyword}}
		if page > 1 {
			params.Set("pg", strconv.Itoa(page))
		}
		data, err2 := c.siteGet(ctx, site, params)
		if err2 != nil {
			if err != nil {
				return nil, err
			}
			return nil, err2
		}
		r, err2 = parseResult(site, data)
		if err2 != nil {
			return nil, err2
		}
		r.items = c.fetchPic(ctx, site, r.items)
		return r.page(page), nil
	}
	return nil, unsupported(site)
}

// Some CMS engines only accept the series name. Supplement a failed
// exact search with the requested season, never a different season.
func (c *Client) searchSeason(ctx context.Context, site Site, keyword string) (*PageResult, error) {
	res, err := c.Search(ctx, site, keyword, 1)
	if (site.Type != SiteCMSJSON && site.Type != SiteCMSXML) || ctx.Err() != nil {
		return res, err
	}
	loc := chineseSeason.FindStringIndex(keyword)
	if loc == nil || strings.TrimSpace(keyword[loc[1]:]) != "" {
		return res, err
	}
	base, want := strings.TrimSpace(keyword[:loc[0]]), NormalizeTitle(keyword)
	match := func(v Vod) bool { return NormalizeTitle(v.Title) == want }
	if base == "" || err == nil && slices.ContainsFunc(res.Items, match) {
		return res, err
	}
	more, e := c.Search(ctx, site, base, 1)
	if e != nil {
		return res, err
	}
	for _, v := range more.Items {
		if !match(v) {
			continue
		}
		if err != nil {
			res, err = &PageResult{}, nil
		}
		res.Items = append(res.Items, v)
	}
	return res, err
}

// SearchSites searches sites concurrently (at most 6 at a time, each bounded
// by site.Timeout seconds or 8s), calling onHit as each finishes. The returned
// hits follow the order of sites; sites that cannot search are left out, as
// are type-3 sites while the T3 engine is not ready.
func (c *Client) SearchSites(ctx context.Context, sites []Site, keyword string, onHit func(SearchHit)) []SearchHit {
	hits := make([]SearchHit, len(sites))
	used := make([]bool, len(sites))
	sem := make(chan struct{}, searchWorkers)
	var wg sync.WaitGroup
	var cbMu sync.Mutex
	var compOnce sync.Once
	spiders := c.companionReady()
	android := c.androidSpider()
	for i, s := range sites {
		if !s.CanSearch() || s.Type == SiteSpider && !spiders {
			continue
		}
		used[i] = true
		wg.Add(1)
		go func(i int, s Site) {
			defer wg.Done()
			hit := SearchHit{SiteKey: s.Key, SiteName: s.Name}
			if s.Type == SiteSpider && android == nil {
				// Start/probe the engine once outside the per-site budget; errors surface below.
				compOnce.Do(func() { _, _ = c.StartCompanion(ctx) })
			}
			select {
			case sem <- struct{}{}:
				timeout := defaultSiteTimeout
				if s.Type == SiteSpider && android != nil && !android.online() {
					timeout = androidSearchLimit
				}
				if s.Timeout > 0 {
					timeout = time.Duration(s.Timeout) * time.Second
				}
				sctx, cancel := context.WithTimeout(ctx, timeout)
				res, err := c.searchSeason(sctx, s, keyword)
				cancel()
				<-sem
				if err != nil {
					hit.Err = err.Error()
				} else {
					hit.Items = res.Items
				}
			case <-ctx.Done():
				hit.Err = ctx.Err().Error()
			}
			hits[i] = hit
			if onHit != nil {
				cbMu.Lock()
				onHit(hit)
				cbMu.Unlock()
			}
		}(i, s)
	}
	wg.Wait()
	out := make([]SearchHit, 0, len(sites))
	for i, h := range hits {
		if used[i] {
			out = append(out, h)
		}
	}
	return out
}

// ---------------------------------------------------------------- Play

var directMediaRe = regexp.MustCompile(`(?i)\.(m3u8|mp4|mkv|flv|ts|mov|webm|mpd|avi|rmvb|wmv|m4v)(\?|#|$)|/p/|/proxy/`)

// IsDirectMediaURL reports whether raw looks like a direct playable media stream
// (HLS/MP4/etc.) rather than an HTML embed or share page.
func IsDirectMediaURL(raw string) bool {
	return directMediaRe.MatchString(strings.TrimSpace(raw))
}

// PickDefaultRoute chooses the best initial route index from routes:
// 1) the route matching wantFlag (when non-empty and non-empty episodes),
// 2) a direct-media route whose flag mentions "m3u8",
// 3) any direct-media route (e.g. .m3u8 / .mp4 episode URLs),
// 4) the first route with episodes.
func PickDefaultRoute(routes []PlayRoute, wantFlag string) int {
	if wantFlag != "" {
		for i, r := range routes {
			// Older Dongpian history included the site name in every route.
			legacy := r.Origin != nil && IsBuiltinDongpianSite(r.Origin.Site) && wantFlag == BuiltinDongpianName+" · "+r.Flag
			if (r.Flag == wantFlag || legacy) && len(r.Episodes) > 0 {
				return i
			}
		}
	}
	if len(routes) > 0 && routes[0].Origin != nil && len(routes[0].Episodes) > 0 {
		return 0
	}
	firstDirect := -1
	firstNonEmpty := -1
	for i, r := range routes {
		if len(r.Episodes) == 0 {
			continue
		}
		if firstNonEmpty < 0 {
			firstNonEmpty = i
		}
		if IsDirectMediaURL(r.Episodes[0].URL) {
			if strings.Contains(strings.ToLower(r.Flag), "m3u8") {
				return i
			}
			if firstDirect < 0 {
				firstDirect = i
			}
		}
	}
	if firstDirect >= 0 {
		return firstDirect
	}
	if firstNonEmpty >= 0 {
		return firstNonEmpty
	}
	return 0
}

func (c *Client) Play(ctx context.Context, site Site, flag, epURL string) (*PlayResult, error) {
	var res *PlayResult
	switch site.Type {
	case SiteBuiltin:
		b := c.builtinBackend()
		if b == nil {
			return nil, unsupported(site)
		}
		return b.Play(ctx, site, flag, epURL)
	case SiteT4, SiteSpider:
		var data []byte
		var err error
		if site.Type == SiteT4 {
			data, err = c.t4Call(ctx, site, url.Values{"play": {epURL}, "flag": {flag}})
		} else {
			data, err = c.spiderCall(ctx, site, "playerContent", map[string]string{"flag": flag, "id": epURL})
		}
		if err != nil {
			return nil, err
		}
		if res, err = parsePlay(site, data); err != nil {
			return nil, err
		}
	case SiteCMSJSON, SiteCMSXML:
		res = &PlayResult{URL: epURL, Headers: mergeHeaders(site.Headers, nil), PlayURL: site.PlayURL}
		res.Parse = !(directMediaRe.MatchString(epURL) && site.PlayURL == "")
	default:
		return nil, unsupported(site)
	}
	if res.Parse && res.URL != "" {
		c.jsonParse(ctx, flag, res)
	}
	if res.URL == "" {
		if res.Message != "" {
			return nil, fmt.Errorf("%w: %s", ErrNoPlayableURL, res.Message)
		}
		return nil, ErrNoPlayableURL
	}
	if len(res.Streams) > 0 {
		var kept []PlayStream
		var firstErr error
		for _, st := range res.Streams {
			u, hdrs, err := c.resolvePlayStreamURL(ctx, st.URL, res.Headers)
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			if len(hdrs) > 0 && len(kept) == 0 {
				res.Headers = mergeHeaders(res.Headers, hdrs)
			}
			st.URL = u
			kept = append(kept, st)
		}
		if len(kept) == 0 {
			if firstErr != nil {
				return nil, firstErr
			}
			return nil, ErrNoPlayableURL
		}
		res.Streams = kept
		res.URL = kept[0].URL
	} else {
		u, hdrs, err := c.resolvePlayStreamURL(ctx, res.URL, res.Headers)
		if err != nil {
			return nil, err
		}
		res.URL = u
		if len(hdrs) > 0 {
			res.Headers = mergeHeaders(res.Headers, hdrs)
		}
	}
	return res, nil
}

// resolvePlayStreamURL unwraps Android local proxy wrappers (10078/10079),
// resolves PG's type=dwnz control protocol into its real direct media URL and
// headers, strips TVBox inline @Header= suffixes, and percent-encodes unsafe
// path/query bytes.
func (c *Client) resolvePlayStreamURL(ctx context.Context, rawURL string, baseHeaders map[string]string) (string, map[string]string, error) {
	u := unwrapLocalProxyURL(strings.TrimSpace(rawURL))
	u, inline := splitTVBoxImageURL(u)
	hdrs := inline
	if isDwnzControlURL(u) {
		reqHdrs := mergeHeaders(baseHeaders, hdrs)
		resolved, extra, err := c.fetchDwnzControl(ctx, u, reqHdrs)
		if err != nil {
			return "", nil, err
		}
		if resolved != "" {
			u = resolved
			hdrs = mergeHeaders(hdrs, extra)
		}
	}
	return safeMediaURL(u), hdrs, nil
}

func isDwnzControlURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !isHTTP(raw) || !isLoopbackHost(u.Hostname()) {
		return false
	}
	if u.Path == "/proxy" && strings.EqualFold(u.Query().Get("type"), "dwnz") {
		return true
	}
	if strings.HasPrefix(u.Path, "/proxy/") && u.RawQuery == "" {
		token := strings.TrimPrefix(u.Path, "/proxy/")
		if dec := decodeBase64Loose(token); dec != nil {
			if q, err := url.ParseQuery(string(dec)); err == nil && strings.EqualFold(q.Get("type"), "dwnz") {
				return true
			}
		}
	}
	return false
}

// fetchDwnzControl fetches PG's loopback type=dwnz control endpoint. The
// endpoint returns "<directURL>@Headers={...}###TS:<n>@Headers={...}" as
// text/plain instead of video bytes; when the netdisk cookie is missing or
// expired, <directURL> is empty.
func (c *Client) fetchDwnzControl(ctx context.Context, controlURL string, headers map[string]string) (string, map[string]string, error) {
	rctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodGet, controlURL, nil)
	if err != nil {
		return "", nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.media.Do(req)
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", nil, newStatusError(resp, req)
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10+1))
	if err != nil {
		return "", nil, err
	}
	if len(data) > 64<<10 {
		// Response is larger than a control payload; treat the endpoint as a real stream.
		return "", nil, nil
	}
	text := strings.TrimSpace(string(data))
	isControl := strings.Contains(ct, "text/plain") || strings.Contains(text, "@Headers=") || strings.Contains(text, "###TS:")
	if !isControl {
		return "", nil, nil
	}
	target, extra := parseDwnzControlPayload(text)
	if target == "" {
		return "", nil, fmt.Errorf("%w: 网盘原画未返回播放直链，请先在「网盘配置」登录对应网盘，或切换到其他线路", ErrNoPlayableURL)
	}
	return target, extra, nil
}

// parseDwnzControlPayload extracts the direct http(s) URL and merged @Headers
// JSON objects from PG's "<url>@Headers={...}###TS:<n>@Headers={...}" text.
func parseDwnzControlPayload(text string) (string, map[string]string) {
	parts := strings.Split(text, "###TS:")
	var target string
	var hdrs map[string]string
	for i, part := range parts {
		part = strings.TrimSpace(part)
		if i > 0 {
			// Skip leading timestamp digits before "@Headers=" or "@...".
			if at := strings.IndexByte(part, '@'); at >= 0 {
				part = part[at:]
			} else {
				continue
			}
		}
		if i == 0 {
			if idx := strings.Index(part, "@Headers="); idx >= 0 {
				u := strings.TrimSpace(part[:idx])
				if isHTTP(u) {
					target = u
				}
				part = part[idx:]
			} else {
				u, inline := splitTVBoxImageURL(part)
				if isHTTP(u) {
					target = u
				}
				if len(inline) > 0 {
					hdrs = mergeHeaders(hdrs, inline)
				}
				continue
			}
		}
		for rest := part; rest != ""; {
			idx := strings.Index(rest, "@Headers=")
			if idx < 0 {
				break
			}
			val := rest[idx+len("@Headers="):]
			next := strings.Index(val, "@Headers=")
			if next >= 0 {
				rest = val[next:]
				val = val[:next]
			} else {
				rest = ""
			}
			val = strings.TrimSpace(val)
			if parsed := parseHeaderValue([]byte(val)); len(parsed) > 0 {
				hdrs = mergeHeaders(hdrs, parsed)
			}
		}
	}
	return target, hdrs
}

// safeMediaURL percent-encodes the bytes of an http(s) URL's path and query
// that a strict player or proxy rejects (non-ASCII, spaces, controls, and a
// '%' that starts no escape), as MacCMS sources hand out raw paths such as
// "/HD中字/index.m3u8". Escapes already present stay as they are, and other
// URLs come back unchanged.
func safeMediaURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if !isHTTP(raw) {
		return raw
	}
	authEnd := len(raw)
	if i := strings.Index(raw, "://"); i >= 0 {
		if j := strings.IndexAny(raw[i+3:], "/?#"); j >= 0 {
			authEnd = i + 3 + j
		}
	}
	var b strings.Builder
	rest := raw[authEnd:]
	fragment := ""
	if i := strings.IndexByte(rest, '#'); i >= 0 {
		rest, fragment = rest[:i], rest[i:]
	}
	const digits = "0123456789ABCDEF"
	for i := 0; i < len(rest); i++ {
		c := rest[i]
		escaped := c == '%' && i+2 < len(rest) && isHexDigit(rest[i+1]) && isHexDigit(rest[i+2])
		if c > ' ' && c < 0x7f && (c != '%' || escaped) {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(digits[c>>4])
		b.WriteByte(digits[c&15])
	}
	return raw[:authEnd] + b.String() + fragment
}

func isHexDigit(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F'
}

// jsonParse makes one attempt to resolve res.URL through a JSON parse API:
// the site's "json:" playUrl, else the first config parse rule of type 1
// whose flags include flag (or that lists no flags).
func (c *Client) jsonParse(ctx context.Context, flag string, res *PlayResult) {
	var rule *ParseRule
	if strings.HasPrefix(res.PlayURL, "json:") {
		rule = &ParseRule{Type: 1, URL: strings.TrimPrefix(res.PlayURL, "json:")}
	} else {
		c.mu.RLock()
		for i := range c.parses {
			p := c.parses[i]
			if p.Type == 1 && (len(p.Flags) == 0 || containsString(p.Flags, flag)) {
				rule = &p
				break
			}
		}
		c.mu.RUnlock()
	}
	if rule == nil {
		return
	}
	pctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	data, _, err := c.do(pctx, http.MethodGet, rule.URL+url.QueryEscape(res.URL), nil, rule.Headers, DefaultUserAgent, maxAPIBytes)
	if err != nil {
		return
	}
	var pr struct {
		URL    flexString      `json:"url"`
		Header json.RawMessage `json:"header"`
		Data   *struct {
			URL    flexString      `json:"url"`
			Header json.RawMessage `json:"header"`
		} `json:"data"`
	}
	if json.Unmarshal(data, &pr) != nil {
		return
	}
	u, h := string(pr.URL), pr.Header
	if u == "" && pr.Data != nil {
		u, h = string(pr.Data.URL), pr.Data.Header
	}
	if u = strings.TrimSpace(u); !isHTTP(u) {
		return
	}
	res.URL, res.Streams, res.Parse, res.JX = u, nil, false, false
	res.Headers = mergeHeaders(res.Headers, parseHeaderValue(h))
}

// parsePlay decodes a T4 / spider playerContent payload.
func parsePlay(site Site, data []byte) (*PlayResult, error) {
	var rp rawPlay
	if err := json.Unmarshal(bytes.TrimPrefix(bytes.TrimSpace(data), []byte("\ufeff")), &rp); err != nil {
		return nil, fmt.Errorf("tvbox: %s play response is not JSON: %w", site.Name, err)
	}
	res := &PlayResult{
		Headers: mergeHeaders(site.Headers, parseHeaderValue(rp.Header)),
		Parse:   rp.Parse.v == 1,
		JX:      rp.JX.v == 1,
		PlayURL: strings.TrimSpace(string(rp.PlayURL)),
		Format:  strings.TrimSpace(string(rp.Format)),
		Message: strings.TrimSpace(string(rp.Msg)),
	}
	res.URL, res.Streams = parsePlayURLField(rp.URL)
	for _, s := range rp.Subs {
		if u := strings.TrimSpace(string(s.URL)); u != "" {
			res.Subs = append(res.Subs, SubtitleTrack{URL: u, Name: string(s.Name), Lang: string(s.Lang), Format: string(s.Format)})
		}
	}
	res.DanmakuURL = parseDanmaku(rp.Danmaku)
	return res, nil
}

type rawPlay struct {
	URL     json.RawMessage `json:"url"`
	Header  json.RawMessage `json:"header"`
	Parse   flexInt         `json:"parse"`
	JX      flexInt         `json:"jx"`
	PlayURL flexString      `json:"playUrl"`
	Format  flexString      `json:"format"`
	Subs    []struct {
		URL    flexString `json:"url"`
		Name   flexString `json:"name"`
		Lang   flexString `json:"lang"`
		Format flexString `json:"format"`
	} `json:"subs"`
	Danmaku json.RawMessage `json:"danmaku"`
	Msg     flexString      `json:"msg"`
}

// parsePlayURLField accepts "url" as a string, [label, url, label, url, ...],
// or [{name,url}, ...].
func parsePlayURLField(raw json.RawMessage) (string, []PlayStream) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return "", nil
	}
	if raw[0] != '[' {
		var s flexString
		_ = json.Unmarshal(raw, &s)
		return strings.TrimSpace(string(s)), nil
	}
	var arr []json.RawMessage
	if json.Unmarshal(raw, &arr) != nil {
		return "", nil
	}
	var streams []PlayStream
	var strs []string
	for _, el := range arr {
		var obj struct {
			Name flexString `json:"name"`
			URL  flexString `json:"url"`
		}
		if el = bytes.TrimSpace(el); len(el) > 0 && el[0] == '{' {
			if json.Unmarshal(el, &obj) == nil && obj.URL != "" {
				streams = append(streams, PlayStream{Label: string(obj.Name), URL: string(obj.URL)})
			}
			continue
		}
		var s flexString
		_ = json.Unmarshal(el, &s)
		strs = append(strs, strings.TrimSpace(string(s)))
	}
	for i := 0; i < len(strs); i += 2 {
		if i+1 >= len(strs) {
			if strs[i] != "" {
				streams = append(streams, PlayStream{Label: fmt.Sprintf("线路%d", len(streams)+1), URL: strs[i]})
			}
			break
		}
		if strs[i+1] != "" {
			streams = append(streams, PlayStream{Label: strs[i], URL: strs[i+1]})
		}
	}
	if len(streams) == 0 {
		return "", nil
	}
	return streams[0].URL, streams
}

func parseDanmaku(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	if raw[0] == '[' {
		var arr []struct {
			URL flexString `json:"url"`
		}
		if json.Unmarshal(raw, &arr) == nil {
			for _, d := range arr {
				if d.URL != "" {
					return string(d.URL)
				}
			}
		}
		return ""
	}
	var s flexString
	_ = json.Unmarshal(raw, &s)
	return strings.TrimSpace(string(s))
}

// ---------------------------------------------------------------- Images & subtitles

func (c *Client) FetchImage(ctx context.Context, rawURL string, headers map[string]string) ([]byte, error) {
	rawURL = strings.TrimSpace(rawURL)
	if strings.HasPrefix(rawURL, "data:") {
		if idx := strings.Index(rawURL, ";base64,"); idx > 0 {
			b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(rawURL[idx+len(";base64,"):]))
			if err != nil {
				return nil, fmt.Errorf("tvbox: bad data image: %w", err)
			}
			return b, nil
		}
	}
	if strings.HasPrefix(rawURL, "//") {
		rawURL = "https:" + rawURL
	}
	rawURL, inlineHeaders := splitTVBoxImageURL(rawURL)
	if !isHTTP(rawURL) {
		return nil, fmt.Errorf("tvbox: unsupported image url %q", rawURL)
	}
	if len(inlineHeaders) > 0 {
		headers = mergeHeaders(inlineHeaders, headers)
	}
	if u, err := url.Parse(rawURL); err == nil {
		host := strings.ToLower(u.Hostname())
		if (host == "doubanio.com" || strings.HasSuffix(host, ".doubanio.com")) && !hasHeader(headers, "Referer") {
			headers = mergeHeaders(headers, map[string]string{"Referer": doubanReferer})
		}
	}
	data, _, err := c.do(ctx, http.MethodGet, rawURL, nil, headers, DefaultUserAgent, maxImageBytes)
	return data, err
}

// splitTVBoxImageURL strips TVBox inline header suffixes such as
// ".../p.jpg@Referer=https://api.douban.com/@User-Agent=Mozilla/5.0 ..."
// while leaving URL userinfo and CDN @2x/@100w suffixes untouched.
func splitTVBoxImageURL(raw string) (string, map[string]string) {
	scheme := strings.Index(raw, "://")
	if scheme < 0 {
		return raw, nil
	}
	pathStart := strings.IndexByte(raw[scheme+3:], '/')
	if pathStart < 0 {
		return raw, nil
	}
	base := scheme + 3 + pathStart
	type mark struct {
		at, eq int
		key    string
	}
	var marks []mark
	for i := base; i < len(raw); i++ {
		if raw[i] != '@' {
			continue
		}
		j := i + 1
		if j >= len(raw) || !isHeaderStart(raw[j]) {
			continue
		}
		for j < len(raw) && isHeaderChar(raw[j]) {
			j++
		}
		if j < len(raw) && raw[j] == '=' {
			marks = append(marks, mark{at: i, eq: j, key: raw[i+1 : j]})
		}
	}
	if len(marks) == 0 {
		return raw, nil
	}
	hdrs := make(map[string]string, len(marks))
	for idx, m := range marks {
		end := len(raw)
		if idx+1 < len(marks) {
			end = marks[idx+1].at
		}
		val := strings.TrimSpace(raw[m.eq+1 : end])
		if val == "" {
			continue
		}
		if strings.EqualFold(m.key, "Headers") && strings.HasPrefix(val, "{") {
			var extra map[string]string
			if json.Unmarshal([]byte(val), &extra) == nil {
				for k, v := range extra {
					if k = strings.TrimSpace(k); k != "" && v != "" {
						hdrs[k] = v
					}
				}
				continue
			}
		}
		hdrs[m.key] = val
	}
	return strings.TrimSpace(raw[:marks[0].at]), hdrs
}

func isHeaderStart(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

func isHeaderChar(b byte) bool {
	return isHeaderStart(b) || (b >= '0' && b <= '9') || b == '-'
}

func (c *Client) FetchSubtitle(ctx context.Context, track SubtitleTrack, headers map[string]string) ([]SubtitleCue, error) {
	u := strings.TrimSpace(track.URL)
	if !isHTTP(u) {
		return nil, fmt.Errorf("tvbox: refusing to fetch non-http subtitle %q", track.URL)
	}
	data, _, err := c.do(ctx, http.MethodGet, u, nil, headers, DefaultUserAgent, maxSubtitleBytes)
	if err != nil {
		return nil, err
	}
	name := track.URL
	if f := subtitleFormatExt(track.Format); f != "" {
		name = "subtitle." + f
	}
	cues := ParseSubtitle(data, name)
	if len(cues) == 0 {
		return nil, fmt.Errorf("tvbox: subtitle %s has no cues", firstNonEmpty(track.Name, pathBase(track.URL)))
	}
	return cues, nil
}

func subtitleFormatExt(format string) string {
	f := strings.ToLower(format)
	switch {
	case strings.Contains(f, "vtt"):
		return "vtt"
	case strings.Contains(f, "ssa"), strings.Contains(f, "ass"):
		return "ass"
	case strings.Contains(f, "srt"), strings.Contains(f, "subrip"):
		return "srt"
	}
	return ""
}

// ---------------------------------------------------------------- Results

// result is one decoded site response (JSON or XML) in neutral form.
type result struct {
	classes   []Category
	filters   map[string][]Filter
	items     []Vod
	routes    [][]PlayRoute // parallel to items
	pageNo    int
	pageCount int
	total     int
	limit     int
}

func (r *result) page(req int) *PageResult {
	p := &PageResult{Items: r.items, Page: r.pageNo, PageCount: r.pageCount, Total: r.total}
	if p.Page <= 0 {
		p.Page = req
	}
	if p.PageCount > 0 {
		p.HasMore = p.Page < p.PageCount
	} else {
		p.HasMore = len(r.items) > 0 && (r.limit == 0 || len(r.items) >= r.limit)
	}
	return p
}

func (c *Client) t4Result(ctx context.Context, site Site, params url.Values) (*result, error) {
	data, err := c.t4Call(ctx, site, params)
	if err != nil {
		return nil, err
	}
	return parseJSONResult(site, data)
}

func (c *Client) cmsResult(ctx context.Context, site Site, params url.Values) (*result, error) {
	data, err := c.siteGet(ctx, site, params)
	if err != nil {
		return nil, err
	}
	return parseResult(site, data)
}

func cmsListAction(site Site) string {
	if site.Type == SiteCMSXML {
		return "videolist"
	}
	return "detail"
}

func parseResult(site Site, data []byte) (*result, error) {
	if site.Type == SiteCMSXML {
		return parseXMLResult(site, data)
	}
	return parseJSONResult(site, data)
}

// fetchPic hydrates list items that lack covers with one batched detail call.
func (c *Client) fetchPic(ctx context.Context, site Site, items []Vod) []Vod {
	if len(items) == 0 || items[0].CoverURL != "" {
		return items
	}
	ids := make([]string, 0, min(len(items), maxPicIDs))
	for _, it := range items {
		if it.ID != "" && len(ids) < maxPicIDs {
			ids = append(ids, it.ID)
		}
	}
	r, err := c.cmsResult(ctx, site, url.Values{"ac": {cmsListAction(site)}, "ids": {strings.Join(ids, ",")}})
	if err != nil || len(r.items) == 0 {
		return items
	}
	byID := make(map[string]Vod, len(r.items))
	for _, v := range r.items {
		byID[v.ID] = v
	}
	out := make([]Vod, len(items))
	for i, it := range items {
		if full, ok := byID[it.ID]; ok {
			if full.Remarks == "" {
				full.Remarks = it.Remarks
			}
			out[i] = full
		} else {
			out[i] = it
		}
	}
	return out
}

type rawResult struct {
	Class []struct {
		ID   flexString `json:"type_id"`
		Name flexString `json:"type_name"`
	} `json:"class"`
	Filters   json.RawMessage `json:"filters"`
	List      []rawVod        `json:"list"`
	Page      flexInt         `json:"page"`
	PageCount flexInt         `json:"pagecount"`
	Total     flexInt         `json:"total"`
	Limit     flexInt         `json:"limit"`
	Msg       flexString      `json:"msg"`
}

type rawVod struct {
	ID       flexString `json:"vod_id"`
	Name     flexString `json:"vod_name"`
	Pic      flexString `json:"vod_pic"`
	Remarks  flexString `json:"vod_remarks"`
	TypeName flexString `json:"type_name"`
	Year     flexString `json:"vod_year"`
	Area     flexString `json:"vod_area"`
	Lang     flexString `json:"vod_lang"`
	Score    flexString `json:"vod_score"`
	Douban   flexString `json:"vod_douban_score"`
	Actor    flexString `json:"vod_actor"`
	Director flexString `json:"vod_director"`
	Content  flexString `json:"vod_content"`
	PlayFrom flexString `json:"vod_play_from"`
	PlayURL  flexString `json:"vod_play_url"`
	Action   flexString `json:"action"`
	Tag      flexString `json:"vod_tag"`
}

func parseJSONResult(site Site, data []byte) (*result, error) {
	data = bytes.TrimPrefix(bytes.TrimSpace(data), []byte("\ufeff"))
	var rr rawResult
	if err := json.Unmarshal(data, &rr); err != nil {
		return nil, fmt.Errorf("tvbox: %s returned invalid JSON: %w", site.Name, err)
	}
	r := &result{pageNo: rr.Page.v, pageCount: rr.PageCount.v, total: rr.Total.v, limit: rr.Limit.v}
	for _, cl := range rr.Class {
		if id := strings.TrimSpace(string(cl.ID)); id != "" {
			r.classes = append(r.classes, Category{ID: id, Name: strings.TrimSpace(string(cl.Name))})
		}
	}
	if len(rr.Filters) > 0 && rr.Filters[0] == '{' {
		var fm map[string][]struct {
			Key   flexString `json:"key"`
			Name  flexString `json:"name"`
			Value []struct {
				N flexString `json:"n"`
				V flexString `json:"v"`
			} `json:"value"`
		}
		if json.Unmarshal(rr.Filters, &fm) == nil {
			r.filters = make(map[string][]Filter, len(fm))
			for tid, fs := range fm {
				for _, f := range fs {
					flt := Filter{Key: string(f.Key), Name: string(f.Name)}
					for _, o := range f.Value {
						flt.Options = append(flt.Options, FilterOption{Name: string(o.N), Value: string(o.V)})
					}
					r.filters[tid] = append(r.filters[tid], flt)
				}
			}
		}
	}
	for _, v := range rr.List {
		id := strings.TrimSpace(string(v.ID))
		tag := strings.TrimSpace(string(v.Tag))
		action := strings.TrimSpace(string(v.Action))
		if action == "" && (strings.EqualFold(tag, "action") || strings.HasPrefix(strings.ToLower(id), "action://")) {
			action = id
		}
		r.items = append(r.items, Vod{
			SiteKey: site.Key, SiteName: site.Name,
			ID: id, Title: strings.TrimSpace(string(v.Name)),
			CoverURL: strings.TrimSpace(string(v.Pic)), Remarks: strings.TrimSpace(string(v.Remarks)),
			TypeName: string(v.TypeName), Year: string(v.Year), Area: string(v.Area), Lang: string(v.Lang),
			Score: firstNonEmpty(string(v.Score), string(v.Douban)), Actor: string(v.Actor),
			Director: string(v.Director), Content: stripHTML(string(v.Content)),
			Action: action,
			Folder: strings.EqualFold(tag, "folder"),
		})
		r.routes = append(r.routes, parseRoutes(string(v.PlayFrom), string(v.PlayURL), site.Type == SiteSpider))
	}
	return r, nil
}

type xmlRSS struct {
	Class struct {
		Ty []struct {
			ID   string `xml:"id,attr"`
			Name string `xml:",chardata"`
		} `xml:"ty"`
	} `xml:"class"`
	List struct {
		Page        string     `xml:"page,attr"`
		PageCount   string     `xml:"pagecount,attr"`
		PageSize    string     `xml:"pagesize,attr"`
		RecordCount string     `xml:"recordcount,attr"`
		Videos      []xmlVideo `xml:"video"`
	} `xml:"list"`
}

type xmlVideo struct {
	ID       string `xml:"id"`
	Name     string `xml:"name"`
	Type     string `xml:"type"`
	Pic      string `xml:"pic"`
	Lang     string `xml:"lang"`
	Area     string `xml:"area"`
	Year     string `xml:"year"`
	Note     string `xml:"note"`
	Actor    string `xml:"actor"`
	Director string `xml:"director"`
	Des      string `xml:"des"`
	DL       struct {
		DD []struct {
			Flag string `xml:"flag,attr"`
			Text string `xml:",chardata"`
		} `xml:"dd"`
	} `xml:"dl"`
}

func parseXMLResult(site Site, data []byte) (*result, error) {
	clean := bytes.Map(func(r rune) rune {
		if r < 0x20 && r != '\t' && r != '\n' && r != '\r' {
			return -1
		}
		return r
	}, data)
	dec := xml.NewDecoder(bytes.NewReader(clean))
	dec.Strict = false
	dec.AutoClose = xml.HTMLAutoClose
	dec.Entity = xml.HTMLEntity
	dec.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }
	var rss xmlRSS
	if err := dec.Decode(&rss); err != nil {
		return nil, fmt.Errorf("tvbox: %s returned invalid XML: %w", site.Name, err)
	}
	atoi := func(s string) int { n, _ := strconv.Atoi(strings.TrimSpace(s)); return n }
	r := &result{
		pageNo: atoi(rss.List.Page), pageCount: atoi(rss.List.PageCount),
		total: atoi(rss.List.RecordCount), limit: atoi(rss.List.PageSize),
	}
	for _, ty := range rss.Class.Ty {
		if id := strings.TrimSpace(ty.ID); id != "" {
			r.classes = append(r.classes, Category{ID: id, Name: strings.TrimSpace(ty.Name)})
		}
	}
	for _, v := range rss.List.Videos {
		r.items = append(r.items, Vod{
			SiteKey: site.Key, SiteName: site.Name,
			ID: strings.TrimSpace(v.ID), Title: strings.TrimSpace(v.Name), CoverURL: strings.TrimSpace(v.Pic),
			Remarks: strings.TrimSpace(v.Note), TypeName: strings.TrimSpace(v.Type), Year: strings.TrimSpace(v.Year),
			Area: strings.TrimSpace(v.Area), Lang: strings.TrimSpace(v.Lang), Actor: strings.TrimSpace(v.Actor),
			Director: strings.TrimSpace(v.Director), Content: stripHTML(v.Des),
		})
		var routes []PlayRoute
		for i, dd := range v.DL.DD {
			flag := strings.TrimSpace(dd.Flag)
			if flag == "" {
				flag = fmt.Sprintf("线路%d", i+1)
			}
			if eps := parseEpisodes(dd.Text); len(eps) > 0 {
				routes = append(routes, PlayRoute{Flag: flag, Episodes: eps})
			}
		}
		r.routes = append(r.routes, routes)
	}
	return r, nil
}

// parseRoutes splits vod_play_from / vod_play_url ("$$$" routes, "#"
// episodes, "name$url" pairs).
func parseRoutes(from, urls string, spider bool) []PlayRoute {
	if urls == "" && (!spider || from == "") {
		return nil
	}
	flags, parts := strings.Split(from, "$$$"), strings.Split(urls, "$$$")
	var routes []PlayRoute
	for i := range max(len(flags), len(parts)) {
		flag := ""
		if i < len(flags) {
			flag = strings.TrimSpace(flags[i])
		}
		var eps []Episode
		if i < len(parts) {
			eps = parseEpisodes(parts[i])
		}
		// A T3 spider can advertise a drive before login unlocks its files.
		if len(eps) == 0 && (!spider || flag == "") {
			continue
		}
		if flag == "" {
			if strings.TrimSpace(from) == "" && i == 0 {
				flag = "默认线路"
			} else {
				flag = fmt.Sprintf("线路%d", i+1)
			}
		}
		routes = append(routes, PlayRoute{Flag: flag, Episodes: eps})
	}
	return routes
}

func parseEpisodes(s string) []Episode {
	var eps []Episode
	for _, raw := range strings.Split(strings.TrimSpace(s), "#") {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		name, u := "", raw
		if parts := strings.Split(raw, "$"); len(parts) >= 2 {
			name, u = strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		}
		if u == "" {
			continue
		}
		if name == "" {
			name = fmt.Sprintf("第%d集", len(eps)+1)
		}
		eps = append(eps, Episode{Name: name, URL: u, Index: len(eps)})
	}
	return eps
}

var (
	htmlBreakRe = regexp.MustCompile(`(?i)<br\s*/?>|</p>`)
	htmlTagRe   = regexp.MustCompile(`<[^>]*>`)
	blankRunRe  = regexp.MustCompile(`\n{3,}`)
)

func stripHTML(s string) string {
	s = htmlBreakRe.ReplaceAllString(s, "\n")
	s = htmlTagRe.ReplaceAllString(s, "")
	s = strings.ReplaceAll(html.UnescapeString(s), "\u00a0", " ")
	return strings.TrimSpace(blankRunRe.ReplaceAllString(s, "\n\n"))
}

func mergeHeaders(base, over map[string]string) map[string]string {
	if len(base) == 0 && len(over) == 0 {
		return nil
	}
	out := make(map[string]string, len(base)+len(over))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range over {
		for ek := range out {
			if strings.EqualFold(ek, k) {
				delete(out, ek)
			}
		}
		out[k] = v
	}
	return out
}

func hasHeader(h map[string]string, name string) bool {
	for k := range h {
		if strings.EqualFold(strings.TrimSpace(k), name) {
			return true
		}
	}
	return false
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func unsupported(site Site) error {
	if site.Type == SiteSpider {
		return ErrUnsupportedType3
	}
	return errors.New("tvbox: unsupported site type " + strconv.Itoa(int(site.Type)))
}
