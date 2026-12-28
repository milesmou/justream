package tvbox

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	companionCallTimeout    = 25 * time.Second
	companionInitTimeout    = 90 * time.Second // cold JAR download + dex2jar + unidbg init on homeContent
	companionCancelWait     = 2 * time.Second
	companionHealthWait     = 5 * time.Second
	companionRecheck        = 10 * time.Second // between /health probes while the device has its own engine
	spiderPendingMaxRetries = 2                // non-home catalog calls
	spiderPendingRetryDelay = 2 * time.Second
)

var (
	_ CompanionService        = (*Client)(nil)
	_ CompanionVersionChecker = (*Client)(nil)
)

// companion owns the T3 engine configuration, its detected status, and either
// the configured external server or (on non-Android platforms) a local JVM.
type companion struct {
	c *Client

	mu          sync.Mutex
	engineDir   string // configured; empty falls back to env, then ProfileDir/engine
	javaPath    string // configured java executable
	externalURL string // configured external companion server
	status      CompanionStatus
	detected    bool
	extHealthy  bool           // external server answered /health
	extChecked  time.Time      // when it last did
	android     *androidSpider // optional fallback over the TV's authenticated native bridge

	companionLocal

	httpClient *http.Client
}

type companionHealth struct {
	Status      string     `json:"status"`
	Version     flexString `json:"version"`
	JavaVersion flexString `json:"javaVersion"`
	Port        flexInt    `json:"port"`
}

func (c *Client) companion() *companion {
	c.compOnce.Do(func() {
		tr := &http.Transport{
			// A switched-off desktop drops the SYN. Without a bound a call
			// waits out the OS connect timeout before the TV's own engine
			// can take it (#812).
			DialContext:         (&net.Dialer{Timeout: companionHealthWait, KeepAlive: 30 * time.Second}).DialContext,
			MaxIdleConns:        16,
			MaxIdleConnsPerHost: 16,
			IdleConnTimeout:     60 * time.Second,
		}
		c.comp = &companion{
			c:          c,
			httpClient: &http.Client{Transport: tr},
		}
		c.comp.initLocal()
	})
	return c.comp
}

// LoopbackRelaySegment is where an external engine on another machine relays
// its loopback URLs: <engine>/_loopback/<port>/<path>. It matches
// companion.LoopbackSegment, the paired desktop's side.
const LoopbackRelaySegment = "_loopback"

// relayURL is where to send a request for u, a loopback http URL, when the
// configured external engine runs on another machine: there a loopback URL
// the engine handed out names that machine, not this one (#298). It is nil
// for any other URL, with a local or loopback engine, or when this device's
// own DEX engine serves it (#1542).
func (m *companion) relayURL(u *url.URL) *url.URL {
	port, ok := loopbackPort(u)
	if !ok {
		return nil
	}
	m.mu.Lock()
	base, android := m.externalURL, m.android
	m.mu.Unlock()
	if android != nil && (!android.online() || u.Query().Has(androidProxyParam)) {
		return nil
	}
	b, err := url.Parse(base)
	if base == "" || err != nil || isLoopbackHost(b.Hostname()) {
		return nil
	}
	rel := LoopbackRelaySegment + "/" + port + u.EscapedPath()
	if u.RawQuery != "" {
		rel += "?" + u.RawQuery
	}
	out, err := url.Parse(strings.TrimRight(base, "/") + "/" + rel)
	if err != nil {
		return nil
	}
	return out
}

// LoopbackPort is the port of raw, a loopback http URL: an address a site or
// engine handed out for a service on the machine the engine runs on. ok is
// false for any other URL.
func LoopbackPort(raw string) (port string, ok bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", false
	}
	return loopbackPort(u)
}

func loopbackPort(u *url.URL) (string, bool) {
	if u == nil || u.Scheme != "http" || !isLoopbackHost(u.Hostname()) {
		return "", false
	}
	if p := u.Port(); p != "" {
		return p, true
	}
	return "80", true
}

// companionReady reports whether type-3 sites can run: an engine is installed
// and either an external server or a local Java runtime is available.
func (c *Client) companionReady() bool {
	m := c.companion()
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.detected {
		m.detectLocked()
	}
	return m.android != nil || m.status.Installed && (m.externalURL != "" || m.status.JavaPath != "")
}

// CompanionStatus returns the current status of the standalone T3 engine.
func (c *Client) CompanionStatus() CompanionStatus {
	m := c.companion()
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.detected {
		m.detectLocked()
	}
	return m.status
}

// ConfigureCompanion updates the local engine dir, Java path, or external URL.
// A running local engine is stopped when the configuration changes.
func (c *Client) ConfigureCompanion(engineDir, javaPath, externalURL string) CompanionStatus {
	m := c.companion()
	engineDir, javaPath = strings.TrimSpace(engineDir), strings.TrimSpace(javaPath)
	externalURL = strings.TrimRight(strings.TrimSpace(externalURL), "/")
	m.mu.Lock()
	changed := m.engineDir != engineDir || m.javaPath != javaPath || m.externalURL != externalURL
	m.mu.Unlock()
	if changed {
		_ = c.StopCompanion()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.engineDir, m.javaPath, m.externalURL = engineDir, javaPath, externalURL
	m.extHealthy = false
	m.detectLocked()
	return m.status
}

// StartCompanion ensures the standalone T3 companion is running and healthy.
func (c *Client) StartCompanion(ctx context.Context) (CompanionStatus, error) {
	m := c.companion()
	_, release, err := m.acquire(ctx)
	if err != nil {
		return c.CompanionStatus(), err
	}
	release()
	return c.CompanionStatus(), nil
}

// StopCompanion stops the managed local companion subprocess. An external
// server is only marked stopped locally; it belongs to the user.
func (c *Client) StopCompanion() error {
	return c.companion().stopLocal()
}

// ResetCompanion resets loaded spiders inside the running companion.
func (c *Client) ResetCompanion(ctx context.Context) error {
	m := c.companion()
	m.mu.Lock()
	base := m.resetLocalBaseLocked()
	if base == "" && m.externalURL != "" && m.extHealthy {
		base = m.externalURL
	}
	m.mu.Unlock()
	if base == "" {
		return nil // nothing is loaded
	}
	rctx, cancel := context.WithTimeout(ctx, companionHealthWait)
	defer cancel()
	_, err := c.companionPost(rctx, base+"/spider/reset", []byte("{}"))
	return err
}

// Close releases any managed local companion subprocess.
func (c *Client) Close() error { return c.StopCompanion() }

// detectLocked refreshes the on-disk part of status, keeping run state.
func (m *companion) detectLocked() {
	m.detected = true
	st := CompanionStatus{}
	if m.externalURL != "" {
		st.Installed, st.BaseURL = true, m.externalURL
	}
	m.detectLocalLocked(&st)
	if !st.Running && m.externalURL != "" && m.extHealthy {
		st.Running = true
		st.Port, st.Version, st.JavaVersion = m.status.Port, m.status.Version, m.status.JavaVersion
	}
	m.status = st
}

func (m *companion) setStoppedLocked(errMsg string) {
	m.detectLocked()
	if errMsg != "" {
		m.status.Err = errMsg
	}
}

// ---------------------------------------------------------------- lifecycle

// acquire returns the companion base URL, launching the local engine when
// needed (one launch at a time). release must be called after the RPC.
func (m *companion) acquire(ctx context.Context) (string, func(), error) {
	noop := func() {}
	for {
		m.mu.Lock()
		if waited, err := m.waitInstallingLocked(ctx); waited {
			if err != nil {
				return "", noop, err
			}
			continue
		}
		if !m.detected {
			m.detectLocked()
		}
		if m.externalURL != "" {
			base, healthy := m.externalURL, m.extHealthy
			if m.android != nil && time.Since(m.extChecked) > companionRecheck {
				healthy = false
			}
			m.mu.Unlock()
			if healthy {
				return base, noop, nil
			}
			h, err := m.c.companionHealth(ctx, base)
			m.mu.Lock()
			if err == nil && m.externalURL == base {
				m.extHealthy, m.extChecked = true, time.Now()
				m.detectLocked()
				m.status.Port, m.status.Version, m.status.JavaVersion = h.Port.v, string(h.Version), string(h.JavaVersion)
			} else if err != nil {
				if m.externalURL == base && m.extHealthy && ctx.Err() == nil {
					m.extHealthy = false
					m.detectLocked()
				}
				m.status.Err = err.Error()
			}
			m.mu.Unlock()
			return base, noop, err
		}
		base, rel, retry, err := m.acquireLocalLocked(ctx)
		if retry {
			continue
		}
		return base, rel, err
	}
}

type releaseOnClose struct {
	io.ReadCloser
	release func()
}

func (r *releaseOnClose) Close() error {
	err := r.ReadCloser.Close()
	r.release()
	return err
}

// ---------------------------------------------------------------- RPC

func (c *Client) companionHTTP() *http.Client { return c.companion().httpClient }

func (c *Client) companionHealth(ctx context.Context, base string) (companionHealth, error) {
	hctx, cancel := context.WithTimeout(ctx, companionHealthWait)
	defer cancel()
	var h companionHealth
	req, err := http.NewRequestWithContext(hctx, http.MethodGet, base+"/health", nil)
	if err != nil {
		return h, fmt.Errorf("tvbox: T3 引擎地址无效：%w", err)
	}
	resp, err := c.companionHTTP().Do(req)
	if err != nil {
		return h, fmt.Errorf("tvbox: T3 引擎 %s 无法连接：%w", base, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 400 || json.Unmarshal(data, &h) != nil || h.Status != "ok" {
		return h, fmt.Errorf("tvbox: T3 引擎 %s 健康检查失败（HTTP %d）", base, resp.StatusCode)
	}
	return h, nil
}

func (c *Client) companionPost(ctx context.Context, target string, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.companionHTTP().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAPIBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxAPIBytes {
		return nil, fmt.Errorf("tvbox: T3 引擎响应超过 %d 字节", maxAPIBytes)
	}
	if resp.StatusCode >= 400 && !bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) {
		return nil, newStatusError(resp, req)
	}
	return data, nil
}

type spiderReply struct {
	Code   flexInt         `json:"code"`
	Data   json.RawMessage `json:"data"`
	Error  flexString      `json:"error"`
	Detail flexString      `json:"detail"`
	Stage  flexString      `json:"stage"`
}

// spiderCall runs one spider method in the companion and returns the
// method's JSON payload (TVBox's homeContent/categoryContent/... shape).
func (c *Client) spiderCall(ctx context.Context, site Site, method string, fields map[string]string) ([]byte, error) {
	if !c.companionReady() {
		return nil, ErrUnsupportedType3
	}
	m := c.companion()
	m.mu.Lock()
	android, external := m.android, m.externalURL
	m.mu.Unlock()
	if android != nil && (external == "" || !android.online()) {
		return android.call(ctx, site, method, fields)
	}
	base, release, err := m.acquire(ctx)
	if err != nil {
		if android != nil && ctx.Err() == nil {
			return android.call(ctx, site, method, fields)
		}
		return nil, err
	}
	defer release()

	timeout := companionCallTimeout
	if site.Timeout > 0 {
		timeout = time.Duration(site.Timeout) * time.Second
	}
	if method == "homeContent" && timeout < companionInitTimeout {
		// First-load homeContent can download a multi-MB spider JAR, run
		// dex2jar + verification repair, and boot unidbg native helpers.
		timeout = companionInitTimeout
	}
	if (method == "detailContent" || method == "playerContent") && timeout < 45*time.Second {
		// Netdisk spiders (e.g. Quark/UC/Baidu) may pop a 30s QR login dialog
		// via /ui/events while waiting for the user to scan.
		timeout = 45 * time.Second
	}
	st := c.CompanionStatus()
	engine := t3Paired
	if st.EngineDir != "" {
		engine = t3Desktop
	}

	deadline := time.Now().Add(timeout)
	delay := spiderPendingRetryDelay
	var pending error // what the engine said before the retry under way
	timedOut := func(err error) error {
		if pending != nil && errors.Is(err, context.DeadlineExceeded) {
			return pending
		}
		return err
	}
	for attempt := 0; ; attempt++ {
		attemptTimeout := timeout
		if dl, ok := ctx.Deadline(); ok {
			rem := time.Until(dl)
			if rem <= 0 {
				return nil, timedOut(context.DeadlineExceeded)
			}
			if rem < attemptTimeout {
				attemptTimeout = max(rem, time.Second)
			}
		}
		rpcID := newRPCID()
		body := spiderParams(site, method, fields, rpcID, attemptTimeout)
		payload, _ := json.Marshal(body)
		cctx, cancel := context.WithTimeout(ctx, attemptTimeout+5*time.Second)
		data, err := c.companionPost(cctx, base+"/spider/call", payload)
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				go c.cancelSpider(base, rpcID)
				return nil, timedOut(ctx.Err())
			}
			if android != nil && base == external {
				// A desktop can disappear after its cached health check. Only
				// retry transport failures, never a spider's own error reply.
				m.mu.Lock()
				if m.externalURL == base {
					m.extHealthy = false
					m.detectLocked()
				}
				m.mu.Unlock()
				return android.call(ctx, site, method, fields)
			}
			return nil, fmt.Errorf("tvbox: %s 的 T3 调用失败：%w", site.Name, err)
		}
		var rep spiderReply
		if err := json.Unmarshal(data, &rep); err != nil {
			return nil, fmt.Errorf("tvbox: %s 的 T3 引擎返回了无效 JSON：%w", site.Name, err)
		}
		if rep.Code.v == 0 {
			return rep.payload(site)
		}
		if rep.Code.v == spiderTimedOut {
			return nil, timedOut(fmt.Errorf("tvbox: %s 的 T3 爬虫 %s 超时：%w", site.Name, method, context.DeadlineExceeded))
		}
		retries := spiderPendingMaxRetries
		if engine == t3Desktop {
			rep.Detail = flexString(c.explainShell(rep))
		}
		notReady := isPendingSpiderInit(method, rep)
		if notReady {
			if why := m.nativeIssue(); why != "" {
				rep.Detail = flexString(why) // it will never be ready
			} else if method == "homeContent" {
				retries = math.MaxInt // until the deadline
			}
		}
		if engine == t3Paired && android != nil && needsDexLoader(rep) {
			// The TV's own runtime has the class loader the paired JVM lacks (#1058).
			if data, err := android.call(ctx, site, method, fields); err == nil || ctx.Err() != nil {
				return data, err
			}
			return nil, spiderError(site, method, rep, t3PairedThenTV, st.PackageVersion)
		}
		failed := spiderError(site, method, rep, engine, st.PackageVersion)
		if !notReady || attempt >= retries {
			return nil, failed
		}
		pending = failed
		if method == "homeContent" && attempt == 0 {
			// The JVM can serve RPCs before the catalog is ready (__host_pending__).
			// Allow one normal call budget for readiness, within the cold-start deadline.
			var stop context.CancelFunc
			ctx, stop = context.WithTimeout(ctx, min(time.Until(deadline), companionCallTimeout))
			defer stop()
		}
		if !waitForSpiderRetry(ctx, delay) {
			if err := ctx.Err(); err != nil {
				return nil, timedOut(err)
			}
			return nil, failed
		}
		if method == "homeContent" {
			delay = min(delay*2, 8*time.Second)
		}
	}
}

// loadSpider has the engine load site's JAR, which cold takes it up to a
// minute to download and convert, and leaves the answer to the next call. The
// engine drops a load whose caller hangs up, so it runs on past ctx.
func (c *Client) loadSpider(ctx context.Context, site Site) {
	base, release, err := c.companion().acquire(ctx)
	if err != nil {
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer release()
		lctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), companionInitTimeout+5*time.Second)
		defer cancel()
		body, _ := json.Marshal(spiderParams(site, "homeContent", map[string]string{"filter": "true"}, newRPCID(), companionInitTimeout))
		_, _ = c.companionPost(lctx, base+"/spider/call", body)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

func spiderParams(site Site, method string, fields map[string]string, rpcID string, timeout time.Duration) map[string]string {
	body := map[string]string{
		"siteKey": site.Key, "api": site.API, "ext": site.Ext, "jar": site.Jar,
		"method": method, "rpcId": rpcID, "timeoutMs": strconv.FormatInt(timeout.Milliseconds(), 10),
	}
	for k, v := range fields {
		body[k] = v
	}
	return body
}

func (rep spiderReply) payload(site Site) ([]byte, error) {
	out := bytes.TrimSpace(rep.Data)
	if len(out) > 0 && out[0] == '"' {
		var s string
		if err := json.Unmarshal(out, &s); err != nil {
			return nil, fmt.Errorf("tvbox: %s 的 T3 数据无法解码：%w", site.Name, err)
		}
		out = bytes.TrimSpace([]byte(s))
	}
	if len(out) == 0 || string(out) == "null" {
		out = []byte("{}")
	}
	return out, nil
}

func isPendingSpiderInit(method string, rep spiderReply) bool {
	switch method {
	case "homeContent", "homeVideoContent", "categoryContent", "searchContent":
	default:
		return false
	}
	return strings.EqualFold(strings.TrimSpace(string(rep.Stage)), "init") &&
		strings.Contains(string(rep.Detail), "尚未就绪")
}

// waitForSpiderRetry pauses delay before retrying a pending-init spider call,
// returning false without sleeping when the caller's deadline cannot fit both
// the pause and another call.
func waitForSpiderRetry(ctx context.Context, delay time.Duration) bool {
	if dl, ok := ctx.Deadline(); ok && time.Until(dl) <= delay+time.Second {
		return false
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return ctx.Err() == nil
	case <-ctx.Done():
		return false
	}
}

// dexLoaders are Android's dex class loaders. A spider that reaches for one
// unpacks a second, often encrypted, dex at run time, and the JVM engines
// have none of them (#1058).
var dexLoaders = []string{"DexClassLoader", "PathClassLoader", "BaseDexClassLoader", "InMemoryDexClassLoader"}

func missingClass(text string) bool {
	return strings.Contains(text, "NoClassDefFoundError") || strings.Contains(text, "ClassNotFoundException")
}

// needsDexLoader reports a spider that failed for want of one of [dexLoaders].
func needsDexLoader(rep spiderReply) bool {
	text := string(rep.Detail) + " " + string(rep.Error)
	return missingClass(text) && slices.ContainsFunc(dexLoaders, func(name string) bool {
		return strings.Contains(text, "dalvik/system/"+name) || strings.Contains(text, "dalvik.system."+name)
	})
}

// needsEngineUpdateHint reports bytecode or an Android API the engine's
// bridge lacks, which a newer engine can bring.
func needsEngineUpdateHint(rep spiderReply) bool {
	text := string(rep.Detail) + " " + string(rep.Error)
	if strings.Contains(text, "ClassFormatError") || strings.Contains(text, "VerifyError") {
		return true
	}
	missing := missingClass(text) ||
		strings.Contains(text, "NoSuchMethodError") ||
		strings.Contains(text, "NoSuchFieldError")
	return missing && !needsDexLoader(rep) && (strings.Contains(text, "android/") || strings.Contains(text, "android.") ||
		strings.Contains(text, "dalvik/") || strings.Contains(text, "dalvik."))
}

// nativeUnsupported is in what the engine says of a spider whose native
// library is newer than the ones it was verified with (#1168).
const nativeUnsupported = "原生库版本尚未验证"

// spiderTimedOut is the reply code of a call the engine itself gave up on.
const spiderTimedOut = -2

// spiderFailed is the error text of a spider's failed method.
func spiderFailed(site Site, method, why string) string {
	return fmt.Sprintf("tvbox: %s 的 T3 爬虫 %s 失败：%s", site.Name, method, why)
}

// t3Engine is the engine a type-3 spider failed on.
type t3Engine int

const (
	// t3Paired is a paired NAS or computer's engine.
	t3Paired t3Engine = iota
	// t3Desktop is this computer's own engine.
	t3Desktop
	// t3PairedThenTV is a paired engine, and then the TV's own (local T3).
	t3PairedThenTV
)

// ErrNeedsAndroidDexLoader is a spider that loads a second dex through
// Android's dalvik.system class loaders, which no JVM engine has (#1058).
var ErrNeedsAndroidDexLoader = errors.New("tvbox: spider needs Android's dex class loader")

type dexLoaderError struct{ error }

func (dexLoaderError) Is(target error) bool { return target == ErrNeedsAndroidDexLoader }

func spiderError(site Site, method string, rep spiderReply, engine t3Engine, pkgVer string) error {
	msg := firstNonEmpty(string(rep.Error), "未知错误")
	if d := strings.TrimSpace(string(rep.Detail)); d != "" && d != msg {
		msg += "（" + d + "）"
	}
	if rep.Stage == "interaction" {
		return interactionError{fmt.Errorf("tvbox: %s 需要先完成交互操作（如扫码登录或网页验证）：%s", site.Name, msg)}
	}
	if needsDexLoader(rep) {
		var why string
		switch engine {
		case t3Desktop:
			why = "这个源是带壳的安卓源：爬虫要用 Android 的 dalvik.system.DexClassLoader 动态加载第二段（常为加密的）dex，" +
				"电脑端的 JVM 安卓源引擎暂不支持这种加载。这通常不是引擎版本过旧，不必反复「更新引擎」：请在电视或手机上开启本机解析 T3 后观看，或换用常规 TVBox 源"
		case t3PairedThenTV:
			why = "这个源是带壳的安卓源：爬虫要用 Android 的 dalvik.system.DexClassLoader 动态加载第二段（常为加密的）dex，" +
				"伴侣端的 JVM 安卓源引擎运行不了，电视本机解析也没能运行它。请换用常规 TVBox 源"
		default:
			why = "这个源是带壳的安卓源：爬虫要用 Android 的 dalvik.system.DexClassLoader 动态加载第二段（常为加密的）dex，" +
				"已配对伴侣（NAS / 电脑）的 JVM 安卓源引擎暂时运行不了这类源。可以在电视「设置 → 平台与账号」或 MyTV「片源管理」里" +
				"开启「允许电视本机解析 T3 源（实验）」，由电视自己的安卓运行时解析；或换用常规 TVBox 源"
		}
		return dexLoaderError{fmt.Errorf("tvbox: %s 的 T3 爬虫 %s 失败：%s。原始错误：%s", site.Name, method, why, msg)}
	}
	if needsEngineUpdateHint(rep) {
		switch {
		case engine == t3Desktop && pkgVer != "":
			msg += fmt.Sprintf("。当前安卓源引擎为 v%s，请到「设置 → MyTV」点击「更新引擎」升级后重试", pkgVer)
		case engine == t3Desktop:
			msg += "。请到「设置 → MyTV」点击「更新引擎」升级安卓源引擎后重试"
		default:
			msg += "。已配对伴侣（NAS / 电脑）的安卓源引擎缺少这个源要用的安卓接口：请在伴侣端把 JuStream 和安卓源引擎升级到最新后重试"
		}
	}
	if strings.Contains(msg, nativeUnsupported) {
		if engine == t3Desktop && pkgVer != "" {
			msg += fmt.Sprintf("。当前安卓源引擎（v%s）还不支持这个源用的原生库，和网络无关，重试也没用：请先换用其他源，等引擎更新后再试", pkgVer)
		} else {
			msg += "。安卓源引擎还不支持这个源用的原生库，和网络无关，重试也没用：请先换用其他源，等引擎更新后再试"
		}
	}
	return errors.New(spiderFailed(site, method, msg))
}

// interactionError is a spider that gave up waiting for the user: a QR code
// to scan or a page to verify, which the engine's /ui/events shows.
type interactionError struct{ error }

func (interactionError) Is(target error) bool { return target == ErrNeedInteraction }

func (c *Client) cancelSpider(base, rpcID string) {
	ctx, cancel := context.WithTimeout(context.Background(), companionCancelWait)
	defer cancel()
	body, _ := json.Marshal(map[string]string{"rpcId": rpcID})
	_, _ = c.companionPost(ctx, base+"/spider/cancel", body)
}

func newRPCID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// spiderResult calls a list-returning spider method and parses it like T4.
func (c *Client) spiderResult(ctx context.Context, site Site, method string, fields map[string]string) (*result, error) {
	data, err := c.spiderCall(ctx, site, method, fields)
	if err != nil {
		return nil, err
	}
	return parseJSONResult(site, data)
}

// ---------------------------------------------------------------- UI bridge

// CompanionUIService exposes the companion's Android dialog/toast bridge
// (/ui/events and /ui/input) used by T3 spiders for QR-code login dialogs.
type CompanionUIService interface {
	CompanionUIEvents(ctx context.Context, after int64, waitMs int) (*CompanionUIEventsResp, error)
	SendCompanionUIInput(ctx context.Context, payload map[string]any) error
	SpiderAction(ctx context.Context, site Site, action string) (string, error)
}

type CompanionUIEventsResp struct {
	Cursor int64              `json:"cursor"`
	Reset  bool               `json:"reset"`
	Events []CompanionUIEvent `json:"events"`
}

type CompanionUIEvent struct {
	Type   string             `json:"type"` // "show", "update", "dismiss", "toast", "openUri", "clipboard"
	Seq    int64              `json:"seq"`
	ID     int                `json:"id"`
	Text   string             `json:"text"`
	URI    string             `json:"uri"`
	Dialog *CompanionUIDialog `json:"dialog"`
}

type CompanionUIDialog struct {
	ID         int                 `json:"id"`
	Title      string              `json:"title"`
	Message    string              `json:"message"`
	Cancelable bool                `json:"cancelable"`
	Buttons    []CompanionUIButton `json:"buttons"`
	List       *CompanionUIList    `json:"list"`
	Content    *CompanionUINode    `json:"content"`
}

type CompanionUIButton struct {
	Which   int    `json:"which"`
	Text    string `json:"text"`
	Enabled bool   `json:"enabled"`
}

type CompanionUIList struct {
	Mode         string   `json:"mode"`
	Items        []string `json:"items"`
	Checked      int      `json:"checked"`
	CheckedMulti []bool   `json:"-"`
}

func (l *CompanionUIList) UnmarshalJSON(data []byte) error {
	var raw struct {
		Mode    string          `json:"mode"`
		Items   []string        `json:"items"`
		Checked json.RawMessage `json:"checked"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	l.Mode = raw.Mode
	l.Items = raw.Items
	l.Checked = 0
	l.CheckedMulti = nil
	if len(raw.Checked) > 0 {
		var idx int
		if json.Unmarshal(raw.Checked, &idx) == nil {
			l.Checked = idx
		} else {
			var multi []bool
			if json.Unmarshal(raw.Checked, &multi) == nil {
				l.CheckedMulti = multi
			}
		}
	}
	return nil
}

type CompanionUINode struct {
	ID            int                `json:"id"`
	Kind          string             `json:"kind"` // "group", "grid", "text", "button", "image", "input", "check", "radio", "switch", "select", "progress"
	Axis          string             `json:"axis"` // "h" or "v"
	Scroll        bool               `json:"scroll"`
	Text          string             `json:"text"`
	Hint          string             `json:"hint"`
	Bold          bool               `json:"bold"`
	Password      bool               `json:"password"`
	Multiline     bool               `json:"multiline"`
	PNG           string             `json:"png"`
	Width         int                `json:"width"`
	Height        int                `json:"height"`
	Enabled       bool               `json:"enabled"`
	Clickable     bool               `json:"clickable"`
	Checked       bool               `json:"checked"`
	Options       []string           `json:"options"`
	Selected      int                `json:"selected"`
	Columns       int                `json:"columns"`
	Indeterminate bool               `json:"indeterminate"`
	Max           int                `json:"max"`
	Value         int                `json:"value"`
	Children      []*CompanionUINode `json:"children"`
}

// SpiderActionOption is one selectable menu entry inside a FongMi / OK
// Spider.action() JSON response.
type SpiderActionOption struct {
	Name   string `json:"name"`
	Action string `json:"action"`
}

// SpiderActionInput is one input field inside a FongMi / OK multiInput
// Spider.action() JSON response.
type SpiderActionInput struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Value string `json:"value"`
	Tip   string `json:"tip"`
}

// SpiderActionPayload is the structured JSON payload returned by FongMi / OK /
// CatVod spiders from Spider.action() when they do not use Android UiBridge
// dialogs directly.
type SpiderActionPayload struct {
	ActionID string               `json:"actionId"`
	ID       string               `json:"id"`
	Type     string               `json:"type"` // "input", "edit", "msg", "menu", "multiInput", "help"
	Title    string               `json:"title"`
	Msg      string               `json:"msg"`
	Tip      string               `json:"tip"`
	Value    string               `json:"value"`
	ImageURL string               `json:"imageUrl"`
	QRCode   string               `json:"qrcode"`
	Option   []SpiderActionOption `json:"option"`
	Items    []SpiderActionInput  `json:"item"`
}

// Interactive reports whether the payload requires a dialog instead of a toast.
func (p *SpiderActionPayload) Interactive() bool {
	if p == nil {
		return false
	}
	t := strings.ToLower(strings.TrimSpace(p.Type))
	return len(p.Option) > 0 || len(p.Items) > 0 ||
		t == "input" || t == "edit" || t == "multiinput" || t == "menu" ||
		strings.TrimSpace(p.ImageURL) != "" || strings.TrimSpace(p.QRCode) != ""
}

// ParseSpiderActionPayload decodes a FongMi / OK Spider.action() JSON object.
// It returns (nil, false) for plain text or empty JSON objects.
func ParseSpiderActionPayload(raw string) (*SpiderActionPayload, bool) {
	raw = strings.TrimSpace(raw)
	if len(raw) < 2 || raw[0] != '{' {
		return nil, false
	}
	var p SpiderActionPayload
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return nil, false
	}
	if p.ActionID == "" && p.ID == "" && p.Type == "" && p.Title == "" &&
		p.Msg == "" && p.Tip == "" && p.ImageURL == "" && p.QRCode == "" &&
		len(p.Option) == 0 && len(p.Items) == 0 {
		return nil, false
	}
	return &p, true
}

func (c *Client) companionPanProxyBases() []string {
	if base := strings.TrimRight(strings.TrimSpace(c.panProxyBase), "/"); base != "" {
		return []string{base}
	}
	m := c.companion()
	m.mu.Lock()
	ext := m.externalURL
	m.mu.Unlock()
	if ext == "" {
		return []string{"http://127.0.0.1:9978"}
	}
	u, err := url.Parse(ext)
	if err != nil || u.Hostname() == "" || isLoopbackHost(u.Hostname()) {
		return []string{"http://127.0.0.1:9978"}
	}
	var bases []string
	if u9978, err := url.Parse("http://127.0.0.1:9978"); err == nil {
		if rel := m.relayURL(u9978); rel != nil {
			bases = append(bases, strings.TrimRight(rel.String(), "/"))
		}
	}
	scheme := u.Scheme
	if scheme == "" {
		scheme = "http"
	}
	direct := fmt.Sprintf("%s://%s", scheme, net.JoinHostPort(u.Hostname(), "9978"))
	if len(bases) == 0 || bases[0] != direct {
		bases = append(bases, direct)
	}
	return bases
}

// CompanionPanConfigURL returns the active companion's port-9978 web config
// center URL, resolving external LAN/paired companion hosts instead of blindly
// using 127.0.0.1.
func (c *Client) CompanionPanConfigURL() string {
	bases := c.companionPanProxyBases()
	if len(bases) == 0 {
		return "http://127.0.0.1:9978/proxy?do=pan&action=config"
	}
	// When an external companion has a sub-path (paired desktop relay), prefer
	// its _loopback/9978 relay URL; for a bare LAN/Docker host URL (no path),
	// prefer direct host:9978 so embedded WebViews and browsers reach it directly.
	if len(bases) > 1 {
		m := c.companion()
		m.mu.Lock()
		ext := m.externalURL
		m.mu.Unlock()
		if u, err := url.Parse(ext); err == nil && (u.Path == "" || u.Path == "/") {
			return bases[1] + "/proxy?do=pan&action=config"
		}
	}
	return bases[0] + "/proxy?do=pan&action=config"
}

func (m *companion) runningBase() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.externalURL != "" {
		return m.externalURL
	}
	return m.runningLocalBaseLocked()
}

// CompanionUIEvents long-polls /ui/events on an already-running companion.
// If the companion is not running yet, it returns (nil, nil) without starting it.
func (c *Client) CompanionUIEvents(ctx context.Context, after int64, waitMs int) (*CompanionUIEventsResp, error) {
	base := c.companion().runningBase()
	if base == "" {
		return nil, nil
	}
	if waitMs <= 0 {
		waitMs = 10000
	}
	target := fmt.Sprintf("%s/ui/events?after=%d&waitMs=%d", base, after, waitMs)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.companionHTTP().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAPIBytes))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, newStatusError(resp, req)
	}
	var out CompanionUIEventsResp
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SendCompanionUIInput delivers a user click/selection/cancel event to /ui/input.
func (c *Client) SendCompanionUIInput(ctx context.Context, payload map[string]any) error {
	base := c.companion().runningBase()
	if base == "" {
		return errors.New("tvbox: T3 引擎未运行")
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = c.companionPost(ctx, base+"/ui/input", body)
	return err
}

// SpiderAction invokes a T3 spider's action() method (used by netdisk config
// centers such as MDrive's "LoginShow" / "quarkClean" cards).
func (c *Client) SpiderAction(ctx context.Context, site Site, action string) (string, error) {
	data, err := c.spiderCall(ctx, site, "action", map[string]string{"action": action})
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

var _ CompanionUIService = (*Client)(nil)
