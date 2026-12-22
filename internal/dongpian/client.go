package dongpian

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"douyin/internal/netproxy"
)

const (
	DefaultBaseURL       = "https://www.dongpian.ai"
	defaultHMACSecret    = "8b9a908a05eac640e1ee06f52acaa741bfe4ba9e004eeffdbeb635e532e06666"
	sessionCookieName    = "ai_movie_session"
	defaultSiteHost      = "www.dongpian.ai"
	defaultClientName    = "movie-search-frontend"
	defaultClientVersion = "1.0.0"
	defaultProtocol      = "2026-07-05.library-v2.playback-v1"
	defaultUserAgent     = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	maxResponseBytes     = 8 << 20
	maxDeadProviderTTL   = 5 * time.Minute
)

type Config struct {
	BaseURL        string
	HTTPClient     *http.Client
	ProfileDir     string
	AllowAdSources func() bool
	Now            func() time.Time
}

type Client struct {
	baseURL   string
	http      *http.Client
	mediaHTTP *http.Client
	profile   string
	allowAds  func() bool
	now       func() time.Time

	mu          sync.Mutex
	loaded      bool
	secret      string
	session     string
	anonymousID string
	dead        map[string]time.Time
}

type persistedSession struct {
	Cookie      string            `json:"cookie,omitempty"`
	AnonymousID string            `json:"anonymous_id,omitempty"`
	Cookies     []persistedCookie `json:"cookies,omitempty"`
}

type persistedCookie struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

func New(cfg Config) *Client {
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		base = DefaultBaseURL
	}
	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{Transport: netproxy.NewDirectTransport(nil), Timeout: 25 * time.Second}
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	allow := cfg.AllowAdSources
	if allow == nil {
		allow = func() bool { return false }
	}
	return &Client{
		baseURL:   base,
		http:      hc,
		mediaHTTP: &http.Client{Transport: hc.Transport},
		profile:   strings.TrimSpace(cfg.ProfileDir),
		allowAds:  allow,
		now:       now,
		dead:      map[string]time.Time{},
	}
}

func (c *Client) AllowAdSources() bool {
	return c != nil && c.allowAds != nil && c.allowAds()
}

func (c *Client) MediaClient() *http.Client {
	if c == nil {
		return &http.Client{}
	}
	return c.mediaHTTP
}

func (c *Client) loadStateLocked() {
	if c.loaded {
		return
	}
	c.loaded = true
	c.secret = defaultHMACSecret
	if c.profile == "" {
		return
	}
	raw, err := os.ReadFile(filepath.Join(c.profile, "dongpian-session.json"))
	if err != nil {
		return
	}
	var stored persistedSession
	if json.Unmarshal(raw, &stored) != nil {
		return
	}
	c.anonymousID = strings.TrimSpace(stored.AnonymousID)
	for _, ck := range stored.Cookies {
		if ck.Name == sessionCookieName {
			c.session = strings.TrimSpace(ck.Value)
			break
		}
	}
	if c.session == "" {
		c.session = parseSessionToken(stored.Cookie)
	}
}

func parseSessionToken(raw string) string {
	raw = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "cookie:"))
	if raw == "" || strings.ContainsAny(raw, "\r\n") {
		return ""
	}
	if !strings.Contains(raw, "=") {
		return strings.Trim(raw, "\"' ")
	}
	for _, part := range strings.Split(raw, ";") {
		name, value, ok := strings.Cut(strings.TrimSpace(part), "=")
		if ok && strings.TrimSpace(name) == sessionCookieName {
			return strings.Trim(strings.TrimSpace(value), "\"'")
		}
	}
	return ""
}

func (c *Client) saveStateLocked() {
	if c.profile == "" {
		return
	}
	var stored persistedSession
	stored.AnonymousID = c.anonymousID
	if c.session != "" {
		stored.Cookie = c.session
		stored.Cookies = []persistedCookie{{Name: sessionCookieName, Value: c.session}}
	}
	raw, err := json.MarshalIndent(stored, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(c.profile, 0o700); err != nil {
		return
	}
	path := filepath.Join(c.profile, "dongpian-session.json")
	tmp, err := os.CreateTemp(c.profile, ".dongpian-session-*.tmp")
	if err != nil {
		return
	}
	tmpPath := tmp.Name()
	_, writeErr := tmp.Write(raw)
	closeErr := tmp.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(tmpPath)
		return
	}
	_ = os.Chmod(tmpPath, 0o600)
	if os.Rename(tmpPath, path) != nil {
		_ = os.Remove(tmpPath)
	}
}

func (c *Client) currentSecret() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.loadStateLocked()
	if c.secret == "" {
		return defaultHMACSecret
	}
	return c.secret
}

func (c *Client) currentSession() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.loadStateLocked()
	return c.session
}

func (c *Client) setSecret(secret string) {
	c.mu.Lock()
	c.loadStateLocked()
	c.secret = secret
	c.mu.Unlock()
}

func (c *Client) setSession(token, anonymousID string) {
	c.mu.Lock()
	c.loadStateLocked()
	if token != "" {
		c.session = token
	}
	if anonymousID != "" {
		c.anonymousID = anonymousID
	}
	c.saveStateLocked()
	c.mu.Unlock()
}

func randomHex(n int) string {
	buf := make([]byte, n)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

func canonicalRequest(method, pathAndQuery, timestamp, nonce string) string {
	u, _ := url.Parse(pathAndQuery)
	path := "/"
	query := ""
	if u != nil {
		if u.EscapedPath() != "" {
			path = u.EscapedPath()
		}
		if u.RawQuery != "" {
			query = "?" + u.RawQuery
		}
	}
	return strings.ToUpper(method) + "\n" + path + query + "\n" + timestamp + "\n" + nonce
}

func (c *Client) signedRequest(ctx context.Context, method, pathAndQuery string, payload any, withSession bool) (int, []byte, error) {
	var body []byte
	var err error
	if payload != nil {
		body, err = json.Marshal(payload)
		if err != nil {
			return 0, nil, err
		}
	}
	secret := c.currentSecret()
	status, raw, err := c.sendSigned(ctx, method, pathAndQuery, body, secret, withSession)
	if err != nil {
		return 0, nil, err
	}
	if status == http.StatusUnauthorized && isInvalidSignature(status, raw) {
		rotated, refreshErr := c.refreshSecret(ctx, secret)
		if refreshErr == nil && rotated != "" {
			secret = rotated
			status, raw, err = c.sendSigned(ctx, method, pathAndQuery, body, secret, withSession)
		}
	}
	if err == nil && (status == http.StatusBadGateway || status == http.StatusServiceUnavailable || status == http.StatusGatewayTimeout) {
		timer := time.NewTimer(250 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return 0, nil, ctx.Err()
		case <-timer.C:
		}
		status, raw, err = c.sendSigned(ctx, method, pathAndQuery, body, secret, withSession)
	}
	return status, raw, err
}

func (c *Client) sendSigned(ctx context.Context, method, pathAndQuery string, body []byte, secret string, withSession bool) (int, []byte, error) {
	full := c.baseURL + pathAndQuery
	req, err := http.NewRequestWithContext(ctx, method, full, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	ts := fmt.Sprintf("%d", c.now().UnixMilli())
	nonce := randomHex(16)
	canonical := canonicalRequest(method, pathAndQuery, ts, nonce)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(canonical))
	req.Header.Set("User-Agent", defaultUserAgent)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-AI-Movie-Site-Host", defaultSiteHost)
	req.Header.Set("x-ai-movie-timestamp", ts)
	req.Header.Set("x-ai-movie-nonce", nonce)
	req.Header.Set("x-ai-movie-signature", hex.EncodeToString(mac.Sum(nil)))
	req.Header.Set("x-ai-movie-client-name", defaultClientName)
	req.Header.Set("x-ai-movie-client-version", defaultClientVersion)
	req.Header.Set("x-ai-movie-protocol-version", defaultProtocol)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if withSession {
		if token := c.currentSession(); token != "" {
			req.Header.Set("Cookie", sessionCookieName+"="+token)
		}
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return 0, nil, err
	}
	if len(raw) > maxResponseBytes {
		return 0, nil, errors.New("dongpian: response too large")
	}
	if token := responseSessionToken(resp); token != "" {
		c.setSession(token, "")
	}
	return resp.StatusCode, raw, nil
}

func responseSessionToken(resp *http.Response) string {
	for _, ck := range resp.Cookies() {
		if ck.Name == sessionCookieName && strings.TrimSpace(ck.Value) != "" {
			return strings.TrimSpace(ck.Value)
		}
	}
	return ""
}

func isInvalidSignature(status int, raw []byte) bool {
	if status != http.StatusUnauthorized {
		return false
	}
	if bytes.Contains(raw, []byte("invalid_request_signature")) {
		return true
	}
	var env struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	return json.Unmarshal(raw, &env) == nil && env.Error.Code == "invalid_request_signature"
}

func (c *Client) doJSON(ctx context.Context, method, pathAndQuery string, payload any, out any) error {
	status, raw, err := c.signedRequest(ctx, method, pathAndQuery, payload, true)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return apiError(status, raw)
	}
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("dongpian: decode response: %w", err)
	}
	return nil
}

type ResponseError struct {
	Status  int
	Code    string
	Message string
}

func (e *ResponseError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("dongpian: HTTP %d: %s", e.Status, e.Message)
	}
	if e.Code != "" {
		return fmt.Sprintf("dongpian: HTTP %d: %s", e.Status, e.Code)
	}
	return fmt.Sprintf("dongpian: HTTP %d", e.Status)
}

func apiError(status int, raw []byte) error {
	var env struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Error   any    `json:"error"`
	}
	_ = json.Unmarshal(raw, &env)
	message := strings.TrimSpace(env.Message)
	code := strings.TrimSpace(env.Code)
	switch e := env.Error.(type) {
	case string:
		if strings.TrimSpace(e) != "" {
			message = strings.TrimSpace(e)
		}
	case map[string]any:
		if s, _ := e["message"].(string); strings.TrimSpace(s) != "" {
			message = strings.TrimSpace(s)
		}
		if s, _ := e["code"].(string); strings.TrimSpace(s) != "" {
			code = strings.TrimSpace(s)
		}
	}
	return &ResponseError{Status: status, Code: code, Message: message}
}

var (
	scriptRefPattern = regexp.MustCompile(`(?i)(?:src|href)=["']([^"']*(?:movie-card-runtime-[^"']*|assets/[^"']+)\.js[^"']*)["']`)
	hexSecretPattern = regexp.MustCompile(`["']([0-9a-fA-F]{64,68})["']`)
)

func (c *Client) refreshSecret(ctx context.Context, failed string) (string, error) {
	if cur := c.currentSecret(); cur != "" && cur != failed {
		return cur, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", defaultUserAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("dongpian: bootstrap root HTTP %d", resp.StatusCode)
	}
	html, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return "", err
	}
	matches := scriptRefPattern.FindAllSubmatch(html, -1)
	seen := map[string]bool{}
	for i, match := range matches {
		if i >= 6 {
			break
		}
		ref := strings.TrimSpace(string(match[1]))
		if ref == "" {
			continue
		}
		base, _ := url.Parse(c.baseURL + "/")
		rel, err := url.Parse(ref)
		if err != nil {
			continue
		}
		bundleURL := base.ResolveReference(rel).String()
		if seen[bundleURL] {
			continue
		}
		seen[bundleURL] = true
		secret, err := c.fetchSecret(ctx, bundleURL)
		if err == nil && secret != "" {
			c.setSecret(secret)
			return secret, nil
		}
	}
	return "", errors.New("dongpian: could not extract HMAC secret from runtime bundle")
}

func (c *Client) fetchSecret(ctx context.Context, bundleURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, bundleURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", defaultUserAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("dongpian: bundle HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return "", err
	}
	idx := bytes.Index(raw, []byte("x-ai-movie-signature"))
	if idx >= 0 {
		start := max(0, idx-512)
		end := min(len(raw), idx+1024)
		if m := hexSecretPattern.FindSubmatch(raw[start:end]); len(m) == 2 && !allSameHex(m[1]) {
			return string(m[1]), nil
		}
	}
	for _, m := range hexSecretPattern.FindAllSubmatch(raw, -1) {
		if len(m) == 2 && !allSameHex(m[1]) {
			return string(m[1]), nil
		}
	}
	return "", nil
}

func allSameHex(raw []byte) bool {
	if len(raw) == 0 {
		return true
	}
	for _, b := range raw[1:] {
		if b != raw[0] {
			return false
		}
	}
	return true
}

func (c *Client) ensureSession(ctx context.Context) error {
	if c.currentSession() != "" {
		return nil
	}
	c.mu.Lock()
	c.loadStateLocked()
	anon := c.anonymousID
	if anon == "" {
		anon = "web_" + randomHex(16)
		c.anonymousID = anon
		c.saveStateLocked()
	}
	c.mu.Unlock()
	var out map[string]any
	if err := c.doJSON(ctx, http.MethodPost, "/v1/users/anonymous", map[string]string{"anonymous_id": anon}, &out); err != nil {
		return err
	}
	if token := strings.TrimSpace(asString(out["session_token"])); token != "" {
		c.setSession(token, anon)
	}
	return nil
}

func (c *Client) providerDead(provider string, now time.Time) bool {
	provider = strings.ToLower(strings.TrimSpace(provider))
	if provider == "" {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	until, ok := c.dead[provider]
	if !ok {
		return false
	}
	if now.After(until) {
		delete(c.dead, provider)
		return false
	}
	return true
}

func (c *Client) markProviderDead(provider string) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	if provider == "" {
		return
	}
	c.mu.Lock()
	c.dead[provider] = c.now().Add(maxDeadProviderTTL)
	c.mu.Unlock()
}

func (c *Client) clearProviderDead(provider string) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	if provider == "" {
		return
	}
	c.mu.Lock()
	delete(c.dead, provider)
	c.mu.Unlock()
}

func asString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if s := strings.TrimSpace(value); s != "" {
			return s
		}
	}
	return ""
}

func compactStrings(v any) []string {
	raw, ok := v.([]any)
	if !ok {
		if typed, ok := v.([]string); ok {
			return slices.Clone(typed)
		}
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if s := strings.TrimSpace(asString(item)); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func flexibleInt(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case json.Number:
		i, _ := n.Int64()
		return int(i)
	case string:
		s := strings.TrimSpace(n)
		if i, err := parseIntPrefix(s); err == nil {
			return i
		}
	}
	return 0
}

func parseIntPrefix(raw string) (int, error) {
	end := 0
	for end < len(raw) && (raw[end] == '-' || raw[end] >= '0' && raw[end] <= '9') {
		end++
		if end > 1 && (raw[end-1] < '0' || raw[end-1] > '9') {
			break
		}
	}
	if end == 0 || raw[:end] == "-" {
		return 0, errors.New("not an integer")
	}
	var n int
	_, err := fmt.Sscanf(raw[:end], "%d", &n)
	return n, err
}

func flexibleFloat(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case json.Number:
		f, _ := n.Float64()
		return f
	case string:
		var f float64
		_, _ = fmt.Sscanf(strings.TrimSpace(n), "%f", &f)
		return f
	}
	return 0
}

func flexibleScore(v any) string {
	switch n := v.(type) {
	case string:
		s := strings.TrimSpace(n)
		if s == "" || s == "0" || s == "0.0" {
			return ""
		}
		return s
	case float64:
		if n > 0 {
			return fmt.Sprintf("%.1f", n)
		}
	case json.Number:
		if f, _ := n.Float64(); f > 0 {
			return fmt.Sprintf("%.1f", f)
		}
	}
	return ""
}
