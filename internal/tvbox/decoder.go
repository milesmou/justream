package tvbox

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	maxConfigBytes       = 32 << 20
	maxDepotDepth        = 3
	maxSkipNames         = 12
	configFetchUserAgent = "okhttp/3.15"
)

// depotError marks failures after a multi-repo subscription's top-level JSON
// already parsed, so loadConfig does not re-fetch the parent URL with a
// fallback User-Agent.
type depotError struct {
	err error
}

func (e *depotError) Error() string { return e.err.Error() }
func (e *depotError) Unwrap() error { return e.err }

type configLoader struct {
	*Client
	anonymous bool
}

// LoadConfig retains the anonymous source client's HTTP fallback for legacy
// configurations. Saved subscriptions use LoadSubscription instead.
func (c *Client) LoadConfig(ctx context.Context, subURL string, depotURL string) (*LoadedConfig, error) {
	return configLoader{Client: c, anonymous: true}.load(ctx, Subscription{URL: subURL}, depotURL)
}

// LoadSubscription fetches sub (applying sub.UserAgent when set to both the
// config request and any live sources it produces), decodes FongMi wrappers,
// and resolves multi-repo depots.
func (c *Client) LoadSubscription(ctx context.Context, sub Subscription, depotURL string) (*LoadedConfig, error) {
	return configLoader{Client: c}.load(ctx, sub, depotURL)
}

func (c configLoader) load(ctx context.Context, sub Subscription, depotURL string) (*LoadedConfig, error) {
	subURL := strings.TrimSpace(sub.URL)
	if subURL == "" {
		return nil, ErrEmptySubscription
	}
	if IsBuiltinCineFlowURL(subURL) {
		return c.useConfig(c.loadBuiltinCineFlow(ctx), nil)
	}
	allowLocal := !isHTTP(subURL)
	return c.useConfig(c.loadConfig(ctx, subURL, strings.TrimSpace(depotURL), strings.TrimSpace(sub.UserAgent), 0, allowLocal))
}

// SubscriptionErrorMessage describes a failed load without repeating a URL,
// a nested depot address or any server-controlled error text.
func SubscriptionErrorMessage(err error) string {
	var host x509.HostnameError
	var invalid x509.CertificateInvalidError
	var cert *tls.CertificateVerificationError
	var dns *net.DNSError
	var network net.Error
	var syntax *json.SyntaxError
	switch {
	case errors.As(err, &host):
		return "订阅域名与 HTTPS 证书不匹配。请检查地址，或更换可用的加速镜像或原始链接。"
	case errors.As(err, &invalid) && invalid.Reason == x509.Expired:
		return "订阅站点的 HTTPS 证书已过期或尚未生效。请检查设备时间，或更换订阅链接。"
	case errors.As(err, &cert):
		return "无法验证订阅站点的 HTTPS 证书。请检查网络或更换可信的订阅链接。"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &network) && network.Timeout():
		return "连接订阅站点超时。请检查网络或代理设置后重试。"
	case errors.As(err, &dns):
		return "无法解析订阅域名。请检查地址和网络设置后重试。"
	case errors.As(err, &network):
		return "无法连接订阅站点。请检查地址、网络或代理设置后重试。"
	case HTTPStatus(err) != 0:
		return fmt.Sprintf("订阅站点返回 HTTP %d。请检查链接是否有效或更换镜像。", HTTPStatus(err))
	case errors.As(err, &syntax):
		return "订阅 JSON 格式有误。请检查链接是否指向有效的 TVBox 配置。"
	default:
		return "无法读取订阅。请检查订阅地址和配置内容后重试。"
	}
}

// ParseTextConfig parses pasted config text: a TVBox JSON config, a JSON array
// of sites, an M3U/TXT live playlist, or "名称|接口地址" lines.
func (c *Client) ParseTextConfig(ctx context.Context, rawText string) (*LoadedConfig, error) {
	text := strings.TrimSpace(decodeConfigText(rawText))
	if text == "" {
		return nil, ErrEmptySubscription
	}
	return c.useConfig(configLoader{Client: c}.parseConfig(ctx, text, "", "", "", "", 0, false))
}

// useConfig makes cfg's parse rules the ones Play uses.
func (c *Client) useConfig(cfg *LoadedConfig, err error) (*LoadedConfig, error) {
	if err != nil {
		return nil, err
	}
	if sites := c.BuiltinSites(); len(sites) > 0 {
		EnsureBuiltinSites(cfg, sites)
	}
	c.mu.Lock()
	c.parses = cfg.Parses
	c.mu.Unlock()
	return cfg, nil
}

func (c configLoader) loadConfig(ctx context.Context, subURL, depotURL, customUA string, depth int, allowLocal bool) (*LoadedConfig, error) {
	if !isHTTP(subURL) {
		return c.loadConfigWithHeaders(ctx, subURL, depotURL, customUA, depth, allowLocal, nil)
	}
	if customUA != "" {
		return c.loadConfigWithHeaders(ctx, subURL, depotURL, customUA, depth, allowLocal, map[string]string{"User-Agent": customUA})
	}
	// Disguised TVBox shortlinks (e.g. y456y.com) serve HTML to browser UAs
	// and only return the real config to a TVBox okhttp User-Agent (#425).
	// Fall back once to c.ua when the okhttp attempt fails to fetch or parse.
	cfg, err := c.loadConfigWithHeaders(ctx, subURL, depotURL, customUA, depth, allowLocal, map[string]string{"User-Agent": configFetchUserAgent})
	if err == nil || c.ua == configFetchUserAgent || ctx.Err() != nil {
		return cfg, err
	}
	var de *depotError
	var cert *tls.CertificateVerificationError
	if errors.As(err, &de) || errors.As(err, &cert) {
		return nil, err
	}
	return c.loadConfigWithHeaders(ctx, subURL, depotURL, customUA, depth, allowLocal, nil)
}

func (c configLoader) loadConfigWithHeaders(ctx context.Context, subURL, depotURL, customUA string, depth int, allowLocal bool, headers map[string]string) (*LoadedConfig, error) {
	var body []byte
	var finalURL string
	var err error
	if !c.anonymous && isHTTP(subURL) {
		// Subscription paths and queries may carry credentials. Never use a
		// site's cached HTTP preference, downgrade retry or insecure redirect.
		body, finalURL, err = c.sendNoDowngrade(ctx, http.MethodGet, subURL, nil, "", headers, c.ua, maxConfigBytes)
	} else {
		body, finalURL, err = c.fetchSource(ctx, subURL, headers, maxConfigBytes, allowLocal)
	}
	if err != nil {
		return nil, err
	}
	text := strings.TrimSpace(decodeConfigText(string(body)))
	if text == "" {
		return nil, fmt.Errorf("tvbox: subscription %s is empty", subURL)
	}
	if isHTTP(finalURL) && strings.HasPrefix(text, "{") {
		text = fixRelativeRefs(finalURL, text)
	}
	return c.parseConfig(ctx, text, subURL, finalURL, depotURL, customUA, depth, allowLocal && !isHTTP(finalURL))
}

// jsURIRe is FongMi's JS_URI kept inside one quoted string: its ".+?" can
// run across quotes on a config written on one line.
var jsURIRe = regexp.MustCompile(`"\.{1,2}/[^"]*?\.js\?[^"]*"`)

// fixRelativeRefs rewrites every "./" and "../" in config text against the
// config's URL, as FongMi's Decoder.fix does, so references inside a value
// resolve too: PG's ext "./lib/tokenm.json$$$./lib/douban.json" and
// {'token': './lib/tokenm.json'}. In a quoted ".js?" address only the
// leading reference resolves; its query keeps its own.
func fixRelativeRefs(base, data string) string {
	dot, dotdot := resolveRef(base, "./"), resolveRef(base, "../")
	const js1, js2 = "\x00JS1\x00", "\x00JS2\x00"
	data = jsURIRe.ReplaceAllStringFunc(data, func(m string) string {
		m = strings.ReplaceAll(m, `"./`, `"`+dot)
		m = strings.ReplaceAll(m, `"../`, `"`+dotdot)
		return strings.NewReplacer("../", js2, "./", js1).Replace(m)
	})
	data = strings.ReplaceAll(data, "../", dotdot)
	data = strings.ReplaceAll(data, "./", dot)
	return strings.NewReplacer(js1, "./", js2, "../").Replace(data)
}

// parseConfig parses decoded config text fetched from finalURL (empty for
// pasted text, where relative references stay as written).
func (c configLoader) parseConfig(ctx context.Context, text, subURL, finalURL, depotURL, customUA string, depth int, allowLocal bool) (*LoadedConfig, error) {
	var rc rawConfig
	switch {
	case strings.HasPrefix(text, "{"):
		if err := json.Unmarshal([]byte(stripJSONComments(text)), &rc); err != nil {
			return nil, fmt.Errorf("tvbox: subscription is not valid TVBox JSON: %w", err)
		}
	case strings.HasPrefix(text, "["):
		if err := json.Unmarshal([]byte(stripJSONComments(text)), &rc.Sites); err != nil {
			return nil, fmt.Errorf("tvbox: site array is not valid JSON: %w", err)
		}
		inferSiteTypes(rc.Sites)
	default:
		rc.Sites = parseSiteLines(text)
	}
	if len(rc.Sites) == 0 && !strings.HasPrefix(text, "{") {
		return nil, ErrNotSubscription
	}

	if len(rc.URLs) > 0 && len(rc.Sites) == 0 {
		childAllowLocal := allowLocal && !isHTTP(finalURL)
		depots := make([]Depot, 0, len(rc.URLs))
		for _, d := range rc.URLs {
			u := strings.TrimSpace(string(d.URL))
			if u == "" {
				continue
			}
			resolved := resolveRef(finalURL, u)
			if isUNCPath(u) || isUNCPath(resolved) {
				continue
			}
			if !childAllowLocal && !isHTTP(resolved) {
				continue
			}
			depots = append(depots, Depot{Name: strings.TrimSpace(string(d.Name)), URL: resolved})
		}
		if len(depots) == 0 {
			return nil, &depotError{fmt.Errorf("tvbox: multi-repo subscription has no depot urls")}
		}
		if depth >= maxDepotDepth {
			return nil, &depotError{fmt.Errorf("tvbox: multi-repo nesting deeper than %d", maxDepotDepth)}
		}
		active := depots[0].URL
		if depotURL != "" && slices.ContainsFunc(depots, func(d Depot) bool { return d.URL == depotURL }) {
			active = depotURL
		}
		child, err := c.loadConfig(ctx, active, "", customUA, depth+1, childAllowLocal)
		if err != nil {
			return nil, &depotError{fmt.Errorf("tvbox: load depot %s: %w", active, err)}
		}
		child.Depots = depots
		child.ActiveDepot = active
		return child, nil
	}

	cfg := &LoadedConfig{
		SourceURL: finalURL,
		Logo:      resolveRef(finalURL, strings.TrimSpace(string(rc.Logo))),
		Notice:    strings.TrimSpace(string(rc.Notice)),
		Wallpaper: resolveRef(finalURL, strings.TrimSpace(string(rc.Wallpaper))),
		Flags:     rc.Flags,
	}

	// A bare site endpoint answers with home content instead of a config;
	// treat the subscription URL as that one site. A 苹果CMS API (e.g.
	// .../api.php/provide/vod) wraps its list in code and msg ("数据列表"),
	// which T4 (e.g. alist-tvbox /t4/{t4token}) has not: asked as T4 to play,
	// it would answer that list again and the episode not play (#123).
	if len(rc.Sites) == 0 && (rc.Class != nil || rc.List != nil) {
		key, t := "t4", SiteT4
		if rc.Code != nil && rc.Msg != nil {
			key, t = "cms", SiteCMSJSON
		}
		cfg.Sites = []Site{{
			Key: key, Name: bareSiteName(t, finalURL), Type: t, API: finalURL,
			Searchable: 1, QuickSearch: 1, Filterable: 1, Changeable: 1,
		}}
		cfg.Diag = LoadDiagnostics{TotalSites: 1, SupportedSites: 1}
		return cfg, nil
	}

	for _, rs := range rc.Sites {
		cfg.Diag.TotalSites++
		t := SiteType(rs.Type.v)
		if t == SiteSpider {
			cfg.Diag.SkippedType3++
			if len(cfg.Diag.SkippedNames) < maxSkipNames {
				cfg.Diag.SkippedNames = append(cfg.Diag.SkippedNames, firstNonEmpty(string(rs.Name), string(rs.Key)))
			}
			continue
		}
		api := strings.TrimSpace(string(rs.API))
		if !t.Supported() || api == "" || rs.Hide.v == 1 {
			continue
		}
		api = unwrapLocalProxyURL(resolveRef(finalURL, api))
		s := Site{
			Key:         strings.TrimSpace(string(rs.Key)),
			Name:        strings.TrimSpace(string(rs.Name)),
			Type:        t,
			API:         api,
			Ext:         resolveRef(finalURL, rawText(rs.Ext)),
			PlayURL:     resolveRef(finalURL, strings.TrimSpace(string(rs.PlayURL))),
			Searchable:  rs.Searchable.or(1),
			QuickSearch: rs.QuickSearch.or(1),
			Filterable:  rs.Filterable.or(1),
			Changeable:  rs.Changeable.or(1),
			Hide:        rs.Hide.v,
			Categories:  rs.Categories,
			Headers:     parseSiteHeaders(rs.Header, rs.Headers),
			Timeout:     rs.Timeout.v,
		}
		if s.Key == "" {
			s.Key = s.API
		}
		if s.Name == "" {
			s.Name = s.Key
		}
		cfg.Sites = append(cfg.Sites, s)
	}
	cfg.Diag.SupportedSites = len(cfg.Sites)

	for _, p := range rc.Parses {
		u := strings.TrimSpace(string(p.URL))
		if u == "" {
			continue
		}
		rule := ParseRule{Name: strings.TrimSpace(string(p.Name)), Type: p.Type.v, URL: u}
		var ext struct {
			Flag   []string        `json:"flag"`
			Header json.RawMessage `json:"header"`
		}
		if len(p.Ext) > 0 && json.Unmarshal(p.Ext, &ext) == nil {
			rule.Flags = ext.Flag
			rule.Headers = parseHeaderValue(ext.Header)
		}
		cfg.Parses = append(cfg.Parses, rule)
	}

	cfg.Diag.Hint = diagHint(cfg.Diag)
	return cfg, nil
}

// parseSiteLines reads "名称|接口地址" lines (also "名称,https://...").
func parseSiteLines(text string) []rawSite {
	var sites []rawSite
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(strings.ReplaceAll(line, "｜", "|"))
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		name, api, ok := strings.Cut(line, "|")
		if !ok {
			if name, api, ok = strings.Cut(line, ","); !ok || !isHTTP(strings.TrimSpace(api)) {
				continue
			}
		}
		api, _, _ = strings.Cut(strings.TrimSpace(api), "|")
		if api = strings.TrimSpace(api); !isHTTP(api) || seen[api] {
			continue
		}
		seen[api] = true
		sites = append(sites, rawSite{
			Name: flexString(firstNonEmpty(name, subscriptionName(api))),
			API:  flexString(api),
			Type: flexInt{v: int(inferSiteType(api)), set: true},
		})
	}
	return sites
}

// inferSiteTypes fills in the type of array-pasted sites that omit it.
func inferSiteTypes(sites []rawSite) {
	for i := range sites {
		if !sites[i].Type.set {
			sites[i].Type = flexInt{v: int(inferSiteType(string(sites[i].API))), set: true}
		}
	}
}

func inferSiteType(api string) SiteType {
	l := strings.ToLower(api)
	switch {
	case strings.Contains(l, "/t4/"):
		return SiteT4
	case strings.Contains(l, "/xml"):
		return SiteCMSXML
	}
	return SiteCMSJSON
}

func diagHint(d LoadDiagnostics) string {
	switch {
	case d.SkippedType3 > 0 && d.SupportedSites == 0:
		return fmt.Sprintf("这个订阅的 %d 个站点都是 type 3（安卓 JAR / 脚本爬虫），当前不支持，请换用 T4 / CMS 订阅。", d.SkippedType3)
	case d.SkippedType3 > 0:
		return fmt.Sprintf("已跳过 %d 个不支持的 type 3（安卓 JAR / 脚本爬虫）站点。", d.SkippedType3)
	}
	return ""
}

func bareSiteName(t SiteType, rawURL string) string {
	if u, err := url.Parse(rawURL); err == nil && u.Host != "" {
		return t.Label() + " · " + u.Host
	}
	return t.Label()
}

// rawConfig mirrors the subset of a TVBox config MyDouyin understands.
type rawConfig struct {
	URLs      []rawDepot      `json:"urls"`
	Sites     []rawSite       `json:"sites"`
	Parses    []rawParse      `json:"parses"`
	Flags     []string          `json:"flags"`
	Logo      flexString        `json:"logo"`
	Notice    flexString        `json:"notice"`
	Wallpaper flexString        `json:"wallpaper"`
	Spider    flexString        `json:"spider"`
	Class     json.RawMessage   `json:"class"`
	List      json.RawMessage   `json:"list"`
	Code      json.RawMessage   `json:"code"` // with msg, a 苹果CMS API's envelope
	Msg       json.RawMessage   `json:"msg"`
}

type rawDepot struct {
	Name flexString `json:"name"`
	URL  flexString `json:"url"`
}

type rawSite struct {
	Key         flexString      `json:"key"`
	Name        flexString      `json:"name"`
	Type        flexInt         `json:"type"`
	API         flexString      `json:"api"`
	Ext         json.RawMessage `json:"ext"`
	Jar         flexString      `json:"jar"`
	PlayURL     flexString      `json:"playUrl"`
	Searchable  flexInt         `json:"searchable"`
	QuickSearch flexInt         `json:"quickSearch"`
	Filterable  flexInt         `json:"filterable"`
	Changeable  flexInt         `json:"changeable"`
	Hide        flexInt         `json:"hide"`
	Categories  []string        `json:"categories"`
	Header      json.RawMessage `json:"header"`
	Headers     json.RawMessage `json:"headers"`
	Timeout     flexInt         `json:"timeout"`
}

func parseSiteHeaders(primary, fallback json.RawMessage) map[string]string {
	if h := parseHeaderValue(primary); len(h) > 0 {
		return h
	}
	return parseHeaderValue(fallback)
}

type rawParse struct {
	Name flexString      `json:"name"`
	Type flexInt         `json:"type"`
	URL  flexString      `json:"url"`
	Ext  json.RawMessage `json:"ext"`
}

// flexInt accepts 1, 1.0, true, "1", "true" and null.
type flexInt struct {
	v   int
	set bool
}

func (f *flexInt) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	switch strings.ToLower(s) {
	case "", "null":
		return nil
	case "true":
		f.v, f.set = 1, true
		return nil
	case "false":
		f.v, f.set = 0, true
		return nil
	}
	if n, err := strconv.ParseFloat(s, 64); err == nil {
		f.v, f.set = int(n), true
	}
	return nil
}

func (f flexInt) or(def int) int {
	if f.set {
		return f.v
	}
	return def
}

// flexString accepts strings, numbers and booleans; null becomes "".
type flexString string

func (f *flexString) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*f = flexString(s)
		return nil
	}
	*f = flexString(b) // numbers, booleans, raw objects
	return nil
}

// rawText returns a JSON string's value, or compact JSON for objects/arrays.
func rawText(b json.RawMessage) string {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		return ""
	}
	if b[0] == '"' {
		var s string
		if json.Unmarshal(b, &s) == nil {
			return strings.TrimSpace(s)
		}
	}
	var buf bytes.Buffer
	if json.Compact(&buf, b) == nil {
		return buf.String()
	}
	return string(b)
}

// parseHeaderValue accepts a header object or a JSON string holding one.
func parseHeaderValue(b json.RawMessage) map[string]string {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		return nil
	}
	if b[0] == '"' {
		var s string
		if json.Unmarshal(b, &s) != nil {
			return nil
		}
		b = []byte(strings.TrimSpace(s))
		if len(b) == 0 || b[0] != '{' {
			return nil
		}
	}
	var m map[string]flexString
	if json.Unmarshal(b, &m) != nil || len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		if k = strings.TrimSpace(k); k != "" {
			out[k] = string(v)
		}
	}
	return out
}

var base64MarkRe = regexp.MustCompile(`[A-Za-z0-9]{8}\*\*`)

// decodeConfigText unwraps FongMi Decoder.java payloads: "**" base64 and
// "2423" hex AES-CBC. Plain JSON passes through unchanged.
func decodeConfigText(data string) string {
	trimmed := strings.TrimSpace(strings.TrimPrefix(data, "\ufeff"))
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		return trimmed
	}
	if strings.Contains(data, "**") {
		payload := ""
		if loc := base64MarkRe.FindStringIndex(data); loc != nil {
			payload = data[loc[1]:]
		} else {
			payload = data[strings.Index(data, "**")+2:]
		}
		if dec := decodeBase64Loose(payload); dec != nil {
			trimmed = strings.TrimSpace(string(dec))
		}
	}
	if strings.HasPrefix(trimmed, "2423") {
		if dec, err := decryptCBC(trimmed); err == nil {
			trimmed = strings.TrimSpace(dec)
		}
	}
	return trimmed
}

func decryptCBC(data string) (string, error) {
	raw, err := hex.DecodeString(data)
	if err != nil {
		return "", err
	}
	decoded := strings.ToLower(string(raw))
	ks, ke := strings.Index(decoded, "$#"), strings.Index(decoded, "#$")
	start := strings.Index(data, "2324")
	if ks < 0 || ke < ks+2 || len(decoded) < 13 || start < 0 || len(data)-26 < start+4 {
		return "", errors.New("tvbox: malformed 2423 payload")
	}
	key := padZeros(decoded[ks+2 : ke])
	iv := padZeros(decoded[len(decoded)-13:])
	ct, err := hex.DecodeString(data[start+4 : len(data)-26])
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher([]byte(key))
	if err != nil {
		return "", err
	}
	if len(ct) == 0 || len(ct)%aes.BlockSize != 0 {
		return "", errors.New("tvbox: 2423 ciphertext is not block aligned")
	}
	plain := make([]byte, len(ct))
	cipher.NewCBCDecrypter(block, []byte(iv)).CryptBlocks(plain, ct)
	n := int(plain[len(plain)-1])
	if n == 0 || n > aes.BlockSize || n > len(plain) {
		return "", errors.New("tvbox: bad 2423 padding")
	}
	return string(plain[:len(plain)-n]), nil
}

// padZeros right-pads with '0' characters to 16 bytes, like FongMi's padEnd.
func padZeros(s string) string {
	if len(s) >= 16 {
		return s[:16]
	}
	return s + strings.Repeat("0", 16-len(s))
}

func decodeBase64Loose(s string) []byte {
	s = strings.Map(func(r rune) rune {
		if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
			return -1
		}
		return r
	}, s)
	s = strings.TrimRight(s, "=")
	if s == "" {
		return nil
	}
	if b, err := base64.RawStdEncoding.DecodeString(s); err == nil {
		return b
	}
	if b, err := base64.RawURLEncoding.DecodeString(s); err == nil {
		return b
	}
	return nil
}

// stripJSONComments removes // and /* */ comments outside quoted strings.
func stripJSONComments(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	inStr, esc := false, false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inStr {
			b.WriteByte(ch)
			switch {
			case esc:
				esc = false
			case ch == '\\':
				esc = true
			case ch == '"':
				inStr = false
			}
			continue
		}
		if ch == '"' {
			inStr = true
			b.WriteByte(ch)
			continue
		}
		if ch == '/' && i+1 < len(s) {
			if s[i+1] == '/' {
				for i < len(s) && s[i] != '\n' {
					i++
				}
				b.WriteByte('\n')
				continue
			}
			if s[i+1] == '*' {
				end := strings.Index(s[i+2:], "*/")
				if end < 0 {
					break
				}
				i += end + 3
				continue
			}
		}
		b.WriteByte(ch)
	}
	return b.String()
}

// resolveRef resolves "./" and "../" references against the config location
// (an http(s) URL or a local file path). Other values pass through.
func resolveRef(base, ref string) string {
	if base == "" || !(strings.HasPrefix(ref, "./") || strings.HasPrefix(ref, "../")) {
		return ref
	}
	if isHTTP(base) {
		b, err := url.Parse(base)
		if err != nil {
			return ref
		}
		r, err := url.Parse(ref)
		if err != nil {
			return ref
		}
		return b.ResolveReference(r).String()
	}
	return filepath.Join(filepath.Dir(localPath(base)), filepath.FromSlash(ref))
}

var scriptPathRe = regexp.MustCompile(`(?i)\.(js|py|php)(\?|;|#|$)`)

// resolveSpiderAPI resolves a type-3 site's api when it is a path ("./x.js",
// "/lib/x.py", "drpy/x.js"); a Java class name such as "csp_Wogg" and URLs
// with a scheme stay as written.
func isHTTP(s string) bool {
	l := strings.ToLower(s)
	return strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://")
}

// unwrapLocalProxyURL strips Android TVBox go-proxy wrappers (ports 10078 and
// 10079) when the desktop client has no local go-proxy service:
//   - "/p/<threads>/<proxy>/<chunk>/<base64>[/<name>]" (PG multi-threaded proxy)
//   - "/<mode>/<ttl>/<proxy|null>/<target>" (plain http(s) target, non-loopback)
//   - "/dovi/stream.mkv?u=<target>" (PG Dolby Vision proxy)
func unwrapLocalProxyURL(raw string) string {
	s := strings.TrimSpace(raw)
	if !isHTTP(s) {
		return raw
	}
	u, err := url.Parse(s)
	if err != nil || !isLoopbackHost(u.Hostname()) {
		return raw
	}
	port := u.Port()
	if port != "10078" && port != "10079" {
		return raw
	}
	// 1. Base64-wrapped proxy path on either 10078 or 10079:
	//    /p/<threads>/<proxy>/<chunk>/<base64>[/<filename>]
	segs := strings.Split(strings.TrimPrefix(u.EscapedPath(), "/"), "/")
	if len(segs) >= 5 && segs[0] == "p" {
		b64 := segs[4]
		if unescaped, err := url.PathUnescape(b64); err == nil {
			b64 = unescaped
		}
		if dec := decodeBase64Loose(b64); dec != nil {
			inner := strings.TrimSpace(string(dec))
			if iu, err := url.Parse(inner); err == nil && isHTTP(inner) && iu.Hostname() != "" {
				if !(isLoopbackHost(iu.Hostname()) && (iu.Port() == "10078" || iu.Port() == "10079")) {
					return inner
				}
			}
		}
	}
	// 2. Dolby Vision proxy query: /dovi/stream.mkv?u=<http(s)://...>
	if strings.HasPrefix(u.Path, "/dovi/") {
		if inner := strings.TrimSpace(u.Query().Get("u")); isHTTP(inner) {
			if iu, err := url.Parse(inner); err == nil && iu.Hostname() != "" {
				if !(isLoopbackHost(iu.Hostname()) && (iu.Port() == "10078" || iu.Port() == "10079")) {
					return inner
				}
			}
		}
	}
	// 3. Plain URL suffix after /<mode>/<ttl>/<proxy|null>/: keep inner query intact.
	afterScheme := strings.Index(s, "://")
	if afterScheme < 0 {
		return raw
	}
	pathStart := strings.IndexByte(s[afterScheme+3:], '/')
	if pathStart < 0 {
		return raw
	}
	rest := s[afterScheme+3+pathStart:]
	idx := strings.Index(rest, "/https://")
	if idx < 0 {
		idx = strings.Index(rest, "/http://")
	}
	if idx < 0 {
		return raw
	}
	inner := rest[idx+1:]
	iu, err := url.Parse(inner)
	if err != nil || !isHTTP(inner) || iu.Hostname() == "" || isLoopbackHost(iu.Hostname()) {
		return raw
	}
	return inner
}

// isUNCPath reports whether s is a Windows UNC / network share path
// (\\host\share, //host/share, or mixed slashes) or a file:// URI targeting
// a remote host.
func isUNCPath(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '\\' || s[0] == '/') && (s[1] == '\\' || s[1] == '/') {
		return true
	}
	if strings.HasPrefix(strings.ToLower(s), "file://") {
		if u, err := url.Parse(s); err == nil {
			host := strings.TrimSpace(u.Host)
			isDrive := len(host) == 2 && host[1] == ':' && ((host[0] >= 'A' && host[0] <= 'Z') || (host[0] >= 'a' && host[0] <= 'z'))
			if host != "" && !strings.EqualFold(host, "localhost") && !isDrive {
				return true
			}
			if len(u.Path) >= 2 && (u.Path[0] == '\\' || u.Path[0] == '/') && (u.Path[1] == '\\' || u.Path[1] == '/') {
				return true
			}
		}
	}
	return false
}

// localPath converts file:// URLs and ~/ paths into filesystem paths.
func localPath(s string) string {
	if strings.HasPrefix(strings.ToLower(s), "file://") {
		if u, err := url.Parse(s); err == nil {
			if len(u.Host) == 2 && u.Host[1] == ':' && ((u.Host[0] >= 'A' && u.Host[0] <= 'Z') || (u.Host[0] >= 'a' && u.Host[0] <= 'z')) {
				return filepath.FromSlash(u.Host + u.Path)
			}
			if u.Path != "" {
				p := u.Path
				if len(p) > 2 && p[0] == '/' && p[2] == ':' { // file:///C:/x on Windows
					p = p[1:]
				}
				return filepath.FromSlash(p)
			}
		}
		return filepath.FromSlash(s[len("file://"):])
	}
	if strings.HasPrefix(s, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, s[2:])
		}
	}
	return s
}

func pathBase(s string) string {
	if isHTTP(s) {
		if u, err := url.Parse(s); err == nil {
			s = u.Path
		}
	}
	b := filepath.Base(filepath.FromSlash(s))
	if b == "." || b == "/" || b == string(filepath.Separator) {
		return ""
	}
	return b
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}
