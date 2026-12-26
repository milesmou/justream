package bili

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// wbiMixinTab is the official 32-byte permutation applied to img_key + sub_key.
// Strict 32-char truncation is required by risk-checked endpoints such as
// getDanmuInfo (longer keys trigger code -352).
var wbiMixinTab = [32]int{
	46, 47, 18, 2, 53, 8, 23, 32,
	15, 50, 10, 31, 58, 3, 45, 35,
	27, 43, 5, 49, 33, 9, 42, 19,
	29, 28, 14, 39, 12, 38, 41, 13,
}

const wbiTTL = 12 * time.Hour

type deviceFingerprint struct {
	Buvid3   string `json:"buvid3"`
	Buvid4   string `json:"buvid4"`
	AppBuvid string `json:"app_buvid,omitempty"`
	FPLocal  string `json:"fp_local,omitempty"`
}

// wbiMixinKey derives the 32-character WBI mixin key from imgKey and subKey.
func wbiMixinKey(imgKey, subKey string) string {
	orig := imgKey + subKey
	if len(orig) == 0 {
		return ""
	}
	var out [32]byte
	n := 0
	for _, idx := range wbiMixinTab {
		if idx < len(orig) {
			out[n] = orig[idx]
			n++
		}
	}
	return string(out[:n])
}

// extractWBIKey extracts the filename stem from a Bilibili wbi_img URL.
func extractWBIKey(rawURL string) string {
	if rawURL == "" {
		return ""
	}
	s := rawURL
	if i := strings.IndexByte(s, '?'); i >= 0 {
		s = s[:i]
	}
	if i := strings.LastIndexByte(s, '/'); i >= 0 {
		s = s[i+1:]
	}
	if i := strings.IndexByte(s, '.'); i >= 0 {
		s = s[:i]
	}
	return s
}

// filterWBIValue strips characters disallowed by Bilibili's WBI signer.
func filterWBIValue(s string) string {
	if !strings.ContainsAny(s, "!'()*") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '!', '\'', '(', ')', '*':
			continue
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// wbiEncodeQuery encodes parameters matching JS encodeURIComponent (spaces as %20).
func wbiEncodeQuery(params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(wbiEscape(k))
		b.WriteByte('=')
		b.WriteString(wbiEscape(filterWBIValue(params[k])))
	}
	return b.String()
}

func wbiEscape(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}

// SignWBI returns a signed copy of params containing wts and w_rid.
func SignWBI(params map[string]string, mixinKey string, now time.Time) map[string]string {
	out := make(map[string]string, len(params)+2)
	for k, v := range params {
		out[k] = v
	}
	out["wts"] = strconv.FormatInt(now.Unix(), 10)
	query := wbiEncodeQuery(out)
	sum := md5.Sum([]byte(query + mixinKey))
	out["w_rid"] = hex.EncodeToString(sum[:])
	return out
}

func (c *Client) deviceFile() string {
	if strings.TrimSpace(c.cfg.ProfileDir) == "" {
		return ""
	}
	return filepath.Join(c.cfg.ProfileDir, "bilibili-device.json")
}

func (c *Client) loadSavedDevice() {
	path := c.deviceFile()
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var fp deviceFingerprint
	if json.Unmarshal(data, &fp) == nil {
		if fp.Buvid3 != "" {
			c.buvid3 = fp.Buvid3
			c.buvid4 = fp.Buvid4
		}
		if fp.AppBuvid != "" {
			c.appBuvid = fp.AppBuvid
		}
		if fp.FPLocal != "" {
			c.fpLocal = fp.FPLocal
		}
	}
}

func (c *Client) saveDeviceLocked() {
	path := c.deviceFile()
	if path == "" || (c.buvid3 == "" && c.appBuvid == "" && c.fpLocal == "") {
		return
	}
	fp := deviceFingerprint{
		Buvid3:   c.buvid3,
		Buvid4:   c.buvid4,
		AppBuvid: c.appBuvid,
		FPLocal:  c.fpLocal,
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	raw, err := json.MarshalIndent(fp, "", "  ")
	if err != nil {
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err == nil {
		_ = os.Rename(tmp, path)
	}
}

func randomHexBytes(n int) string {
	buf := make([]byte, n)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

func generateAppBuvid() string {
	return "XY" + strings.ToUpper(randomHexBytes(18)[:35])
}

// ensureAppDevice returns the client's stable Android AppBuvid ("XY" + 35
// uppercase hex chars), FPLocal (64 lowercase hex chars), and per-client
// appSessionID (8 lowercase hex chars), generating and persisting AppBuvid
// and FPLocal to bilibili-device.json without clobbering buvid3/buvid4.
func (c *Client) ensureAppDevice() (appBuvid, fpLocal, sessionID string) {
	c.mu.RLock()
	appBuvid, fpLocal, sessionID = c.appBuvid, c.fpLocal, c.appSessionID
	c.mu.RUnlock()
	if appBuvid != "" && fpLocal != "" && sessionID != "" {
		return appBuvid, fpLocal, sessionID
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	dirty := false
	if c.appBuvid == "" {
		c.appBuvid = generateAppBuvid()
		dirty = true
	}
	if c.fpLocal == "" {
		c.fpLocal = randomHexBytes(32)
		dirty = true
	}
	if c.appSessionID == "" {
		c.appSessionID = randomHexBytes(4)
	}
	if dirty {
		c.saveDeviceLocked()
	}
	return c.appBuvid, c.fpLocal, c.appSessionID
}

// ensureBuvid fetches buvid3/buvid4 from /x/frontend/finger/spi at most once
// concurrently (serialized by buvidMu) and persists them to disk.
type buvidFlight struct {
	done chan struct{}
	b3   string
	b4   string
}

type wbiFlight struct {
	done chan struct{}
	key  string
	err  error
}

func (c *Client) ensureBuvid(ctx context.Context) (string, string) {
	c.mu.RLock()
	b3, b4 := c.buvid3, c.buvid4
	c.mu.RUnlock()
	if b3 != "" {
		return b3, b4
	}

	c.buvidMu.Lock()
	c.mu.RLock()
	b3, b4 = c.buvid3, c.buvid4
	c.mu.RUnlock()
	if b3 != "" {
		c.buvidMu.Unlock()
		return b3, b4
	}
	if call := c.buvidCall; call != nil {
		c.buvidMu.Unlock()
		select {
		case <-call.done:
			return call.b3, call.b4
		case <-ctx.Done():
			return "", ""
		}
	}
	call := &buvidFlight{done: make(chan struct{})}
	c.buvidCall = call
	c.buvidMu.Unlock()

	var resp struct {
		Code int `json:"code"`
		Data struct {
			B3 string `json:"b_3"`
			B4 string `json:"b_4"`
		} `json:"data"`
	}
	if err := c.doRawJSON(ctx, c.baseURL+"/x/frontend/finger/spi", nil, defaultReferer, "", &resp); err == nil && resp.Code == 0 && resp.Data.B3 != "" {
		c.mu.Lock()
		c.buvid3 = resp.Data.B3
		c.buvid4 = resp.Data.B4
		c.saveDeviceLocked()
		c.mu.Unlock()
		call.b3, call.b4 = resp.Data.B3, resp.Data.B4
	}
	c.buvidMu.Lock()
	c.buvidCall = nil
	close(call.done)
	c.buvidMu.Unlock()
	return call.b3, call.b4
}

// ensureWBI returns the cached 32-char WBI mixin key, refreshing from
// /x/web-interface/nav when absent, expired, or forced after a -352/-403 error.
func (c *Client) ensureWBI(ctx context.Context, force bool) (string, error) {
	now := c.now()
	if !force {
		c.mu.RLock()
		key, at := c.wbiKey, c.wbiAt
		c.mu.RUnlock()
		if key != "" && now.Sub(at) < wbiTTL {
			return key, nil
		}
	}

	c.wbiMu.Lock()
	if !force {
		c.mu.RLock()
		key, at := c.wbiKey, c.wbiAt
		c.mu.RUnlock()
		if key != "" && c.now().Sub(at) < wbiTTL {
			c.wbiMu.Unlock()
			return key, nil
		}
	}
	if call := c.wbiCall; call != nil {
		c.wbiMu.Unlock()
		select {
		case <-call.done:
			return call.key, call.err
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	call := &wbiFlight{done: make(chan struct{})}
	c.wbiCall = call
	c.wbiMu.Unlock()

	cookie := c.cookieHeader(ctx)
	// Note: /x/web-interface/nav returns code=-101 when logged out, yet still
	// populates data.wbi_img; never reject it on code != 0.
	var resp struct {
		Code int `json:"code"`
		Data struct {
			WbiImg struct {
				ImgURL string `json:"img_url"`
				SubURL string `json:"sub_url"`
			} `json:"wbi_img"`
		} `json:"data"`
	}
	if err := c.doRawJSON(ctx, c.baseURL+"/x/web-interface/nav", nil, defaultReferer, cookie, &resp); err != nil {
		call.err = err
	} else {
		imgKey := extractWBIKey(resp.Data.WbiImg.ImgURL)
		subKey := extractWBIKey(resp.Data.WbiImg.SubURL)
		mixin := wbiMixinKey(imgKey, subKey)
		if len(mixin) < 32 {
			call.err = errors.New("bili: failed to obtain WBI keys from nav")
		} else {
			c.mu.Lock()
			c.wbiKey = mixin
			c.wbiAt = c.now()
			c.mu.Unlock()
			call.key = mixin
		}
	}
	c.wbiMu.Lock()
	c.wbiCall = nil
	close(call.done)
	c.wbiMu.Unlock()
	return call.key, call.err
}
