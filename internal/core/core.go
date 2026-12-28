// Package core is JuStream's headless core for the Android TV and mobile app:
// the five modes' pure-Go clients behind an authenticated HTTP/WebSocket API on
// 127.0.0.1 and the loopback media proxy.
// Wire types and routes are verified by internal/core/contract_test.go and
// tv/android ContractJsonTest.kt.
package core

import (
	"context"
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"douyin/internal/hub"
	"douyin/internal/listener"
	"douyin/internal/media"
)

// Config is startCore's configJson.
type Config struct {
	DeviceID   string `json:"deviceId"`
	DeviceName string `json:"deviceName"`
	AppVersion string `json:"appVersion"`
	APIPort    int    `json:"apiPort"`
	NoHEVC     bool   `json:"noHevc"` // the device has no hardware HEVC decoder
	ConfigDir  string `json:"-"`
}

// Info is what startCore returns.
type Info struct {
	APIBaseURL   string `json:"apiBaseUrl"`
	MediaBaseURL string `json:"mediaBaseUrl"`
	Token        string `json:"token"`
	Error        string `json:"error"`
}

// Core is one running core.
type Core struct {
	cfg Config
	env *env

	modes map[Mode]*lazyMode
	info  Info

	// profileMu keeps users of an adapter's profile files consistent during resets.
	profileMu     sync.RWMutex
	progressQueue progressQueue

	api    *http.Server
	hidden *hiddenStore
	update tvUpdater

	mu            sync.Mutex
	sessions      []*PlayScope // newest last
	activeSession string       // TV currently rendering this scope
}

// keepSessions is how many play sessions keep their streams: the one
// playing, the one before (a quick back), and one preloaded.
const keepSessions = 3

// maxKeepSessions returns the session retention budget for the current OS.
// Android keeps 4 sessions so [prev, current, next1, next2] coexist during
// 3-slot warm preloading without evicting one another.
func maxKeepSessions() int {
	if runtime.GOOS == "android" {
		return 4
	}
	return keepSessions
}

// Start starts a core over dataDir and cacheDir. It points the process's
// config, cache and temp directories there, as the packages find their
// files through os.UserConfigDir.
func Start(dataDir, cacheDir string, cfg Config) (*Core, error) {
	if dataDir == "" || cacheDir == "" {
		return nil, errors.New("core: dataDir and cacheDir are required")
	}
	for _, d := range []string{dataDir, cacheDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, err
		}
	}
	// An update APK has served its purpose once the core starts again (#304).
	_ = os.RemoveAll(filepath.Join(cacheDir, "update"))
	envVars := map[string]string{"HOME": dataDir, "XDG_CONFIG_HOME": dataDir, "XDG_CACHE_HOME": cacheDir}
	if runtime.GOOS == "windows" {
		// os.UserConfigDir and os.UserCacheDir read APPDATA and
		// LOCALAPPDATA there, so redirect them too.
		envVars["APPDATA"] = dataDir
		envVars["LOCALAPPDATA"] = cacheDir
	}
	for k, v := range envVars {
		os.Setenv(k, v)
	}
	if runtime.GOOS == "android" { // its default, /data/local/tmp, is not the app's to write
		os.Setenv("TMPDIR", cacheDir)
	}
	media.SetHEVC(!cfg.NoHEVC)
	profile, err := os.UserConfigDir()
	if err != nil {
		profile = dataDir
	}
	configDir := strings.TrimSpace(cfg.ConfigDir)
	if configDir == "" {
		configDir = profile
	}
	profileDir := filepath.Join(configDir, "Douyin")
	log, err := hub.OpenLog(filepath.Join(dataDir, "hub.json"))
	if err != nil {
		return nil, err
	}
	settings := openSettings(filepath.Join(dataDir, "tv-settings.json"))
	c := &Core{
		cfg:    cfg,
		modes:  map[Mode]*lazyMode{},
		hidden: openHidden(filepath.Join(dataDir, "hub-hidden.json")),
	}
	c.env = &env{
		dataDir:    dataDir,
		cacheDir:   cacheDir,
		profileDir: profileDir,
		token:      randHex(32),
		settings:   settings,
		hub:        log,
		events:     &events{},
	}
	for _, m := range AllModes {
		c.modes[m] = &lazyMode{mode: m}
	}
	c.env.settings.updateAllModes(AllModes)
	registerEnvCore(c.env, c)
	if err := c.listen(); err != nil {
		c.Stop()
		return nil, err
	}
	return c, nil
}

func (c *Core) listen() error {
	ln, err := listener.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(c.cfg.APIPort)))
	if err != nil {
		return err
	}
	c.env.apiBase = "http://" + ln.Addr().String()
	c.api = &http.Server{Handler: c.routes(), ReadHeaderTimeout: 10 * time.Second}
	go c.api.Serve(ln)

	mediaAddr, err := media.LoopbackAddr()
	if err != nil {
		return err
	}
	c.info = Info{APIBaseURL: c.env.apiBase, MediaBaseURL: "http://" + mediaAddr, Token: c.env.token}
	return nil
}

// Info is the running core's addresses and token.
func (c *Core) Info() Info { return c.info }

// Close is an alias for Stop.
func (c *Core) Close() error {
	c.Stop()
	return nil
}

// Stop saves state and closes the listeners and every mode.
func (c *Core) Stop() {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if c.api != nil {
		_ = c.api.Shutdown(ctx)
	}
	_, _ = c.cancelDownload(nil)
	c.mu.Lock()
	sessions := c.sessions
	c.sessions = nil
	c.mu.Unlock()
	for _, s := range sessions {
		s.release()
	}
	c.profileMu.Lock()
	c.resetModes()
	c.profileMu.Unlock()
	unregisterEnvCore(c.env)
	if c.env.hub != nil {
		_ = c.env.hub.Flush()
	}
}

func (c *Core) allModes() []Mode {
	return append([]Mode(nil), AllModes...)
}

func (c *Core) parseMode(s string) (Mode, bool) {
	return parseModeIn(s, c.allModes())
}

func (c *Core) lazyModeOf(m Mode) *lazyMode {
	return c.modes[m]
}

func (c *Core) modeMetaOf(m Mode) ModeInfo {
	return modeMeta[m]
}

func (c *Core) snapshotLazyModes() []*lazyMode {
	out := make([]*lazyMode, 0, len(c.modes))
	for _, l := range c.modes {
		out = append(out, l)
	}
	return out
}

// Trim answers Android's onTrimMemory: the modes, media proxy, and HEIC cover
// caches drop their reusable entries, and the heap goes back to the OS.
func (c *Core) Trim(level int) {
	c.profileMu.RLock()
	for _, l := range c.snapshotLazyModes() {
		if a := l.loaded(); a != nil {
			a.Trim()
		}
	}
	c.profileMu.RUnlock()
	clearHEICCache()
	media.TrimCaches()
	debug.FreeOSMemory()
}

// mode builds m for callers that only read its profile state.
func (c *Core) mode(m Mode) (adapter, error) {
	c.profileMu.RLock()
	defer c.profileMu.RUnlock()
	return c.modeLocked(m)
}

// modeLocked builds m on first use. The caller holds profileMu for as
// long as the operation can write through the adapter.
func (c *Core) modeLocked(m Mode) (adapter, error) {
	l := c.lazyModeOf(m)
	if l == nil {
		return nil, errNotFound("未知模式：" + string(m))
	}
	return l.get(c.env)
}

// resetModes closes all loaded adapters while the caller holds profileMu for writing.
func (c *Core) resetModes() {
	for _, l := range c.snapshotLazyModes() {
		l.reset()
	}
}

// signInMode is m's adapter for reporting its login: the built one, else
// one built now if m has a login saved, else nil. After a restart only the
// mode opened is built, and the others still show their logins.
func (c *Core) signInMode(m Mode) adapter {
	l := c.lazyModeOf(m)
	if l == nil {
		return nil
	}
	if a := l.loaded(); a != nil {
		return a
	}
	if m == ModeLive {
		if !hasLiveCookieFiles(c.env.profileDir) {
			return nil
		}
		a, _ := c.modeLocked(m)
		return a
	}
	f, ok := sessionFiles[m]
	if !ok {
		return nil
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(c.env.profileDir), filepath.FromSlash(f))); err != nil {
		return nil
	}
	a, _ := c.modeLocked(m)
	return a
}

var envCores sync.Map // *env -> *Core

func registerEnvCore(e *env, c *Core) {
	if e != nil && c != nil {
		envCores.Store(e, c)
	}
}

func unregisterEnvCore(e *env) {
	if e != nil {
		envCores.Delete(e)
	}
}

// peerMode returns another mode's adapter on the same Core so ModeLive shares
// the configured Bilibili client without duplicating sessions.
func (e *env) peerMode(m Mode) (adapter, error) {
	v, ok := envCores.Load(e)
	if !ok {
		return nil, errors.New("core not registered")
	}
	return v.(*Core).modeLocked(m)
}

// loadedPeerMode returns another mode's adapter on the same Core only if it is
// already initialized, without triggering lazy construction.
func (e *env) loadedPeerMode(m Mode) adapter {
	v, ok := envCores.Load(e)
	if !ok {
		return nil
	}
	l := v.(*Core).lazyModeOf(m)
	if l == nil {
		return nil
	}
	return l.loaded()
}

// addSession keeps s and releases the sessions it pushes out. When s is a live
// session, older live sessions are released immediately so background FLV/TS
// live pullers never stack up across channel switches (#468).
func (c *Core) addSession(s *PlayScope) {
	c.mu.Lock()
	var drop []*PlayScope
	if s.isLive() {
		kept := make([]*PlayScope, 0, len(c.sessions))
		for _, old := range c.sessions {
			if old.isLive() {
				drop = append(drop, old)
			} else {
				kept = append(kept, old)
			}
		}
		c.sessions = kept
	}
	c.sessions = append(c.sessions, s)
	for len(c.sessions) > maxKeepSessions() {
		i := 0
		if c.sessions[0].id == c.activeSession {
			i++
		}
		drop = append(drop, c.sessions[i])
		c.sessions = slices.Delete(c.sessions, i, i+1)
	}
	c.mu.Unlock()
	for _, old := range drop {
		old.release()
	}
}

// closeSession removes and releases the play session with id (#468).
func (c *Core) closeSession(id string) bool {
	c.mu.Lock()
	var target *PlayScope
	for i, s := range c.sessions {
		if s.id == id {
			target = s
			c.sessions = slices.Delete(c.sessions, i, i+1)
			break
		}
	}
	c.mu.Unlock()
	if target != nil {
		target.release()
		return true
	}
	return false
}

// authorized checks the Bearer token, or the token query a WebSocket, an
// image loader or a subtitle fetch carries.
func (c *Core) authorized(r *http.Request) bool {
	got := r.URL.Query().Get("token")
	if h := r.Header.Get("Authorization"); len(h) > 7 && h[:7] == "Bearer " {
		got = h[7:]
	}
	return got != "" && subtle.ConstantTimeCompare([]byte(got), []byte(c.env.token)) == 1
}
