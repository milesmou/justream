//go:build !android

package tvbox

import (
	"archive/zip"
	"bufio"
	"context"
	"crypto/sha256"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"douyin/internal/atomicfile"
	"douyin/internal/netproxy"
)

const (
	companionJar          = "companion-service.jar"
	companionEnvDir       = "MYDOUYIN_TVBOX_ENGINE"
	companionEnvReady     = "MYDOUYIN_TVBOX_READY_TIMEOUT"
	companionReadyTimeout = 60 * time.Second // a NAS CPU verifying every class (-Xverify:all) is slow (#938)
	companionIdleTimeout  = 15 * time.Minute
	companionShutdownWait = 1500 * time.Millisecond
	companionExitWait     = 2500 * time.Millisecond
	maxCompanionZipBytes  = 1 << 30
	maxCompanionUnpacked  = 2 << 30
	companionLogLines     = 20
)

var (
	companionReadyRe      = regexp.MustCompile(`\[COMPANION_READY\]\s*PORT=(\d+)`)
	engineSourceVersionRe = regexp.MustCompile(`(?i)\bxiugou-tv\s+v([0-9]+(?:\.[0-9]+)*)\b`)
)

// engineManifestURL is optional. Operators that distribute their own signed
// engine packages can set it; local ZIP import and explicit URLs work without it.
var engineManifestURL = strings.TrimSpace(os.Getenv("JUSTREAM_TVBOX_ENGINE_MANIFEST_URL"))

// enginePackage is one platform's entry in the engine manifest, keyed by
// GOOS-GOARCH under "packages".
type enginePackage struct {
	Version string `json:"-"`
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
}

// companionLocal holds the desktop/server-only local JVM subprocess state.
type companionLocal struct {
	proc       *companionProc
	starting   chan struct{} // closed when the in-flight launch finishes
	installing chan struct{} // closed when the engine directory is replaced
	repair     *unidbgRepair // the last one started, nil once stopped

	idleTimeout  time.Duration
	readyTimeout time.Duration
}

// companionProc is one launched JVM, alive until done is closed.
type companionProc struct {
	cmd     *exec.Cmd
	stdin   io.Closer
	baseURL string
	port    int
	health  companionHealth
	done    chan struct{}
	// brokenUnidbg is an engine launched before its unidbg was mended.
	brokenUnidbg bool

	inflight int
	lastUse  time.Time
	idle     *time.Timer

	logMu sync.Mutex
	log   []string
	// nativeIssue is the engine's word that it cannot run the native library
	// of the spider JAR it loaded, "" if it can (#1168).
	nativeIssue string
}

func (m *companion) initLocal() {
	m.idleTimeout = companionIdleTimeout
	m.readyTimeout = companionReadyWait()
}

func (m *companion) waitInstallingLocked(ctx context.Context) (waited bool, err error) {
	if ch := m.installing; ch != nil {
		m.mu.Unlock()
		select {
		case <-ch:
			return true, nil
		case <-ctx.Done():
			return true, ctx.Err()
		}
	}
	return false, nil
}

func (m *companion) stopLocal() error {
	m.mu.Lock()
	for m.starting != nil {
		ch := m.starting
		m.mu.Unlock()
		<-ch
		m.mu.Lock()
	}
	p, r := m.proc, m.repair
	m.proc, m.repair = nil, nil
	m.extHealthy = false
	m.setStoppedLocked("")
	m.mu.Unlock()
	if r != nil {
		r.cancel()
		<-r.done
	}
	if p == nil {
		return nil
	}
	return m.c.stopProc(p)
}

func (m *companion) resetLocalBaseLocked() string {
	if m.proc == nil {
		return ""
	}
	m.proc.logMu.Lock()
	m.proc.nativeIssue = "" // of a JAR about to be dropped
	m.proc.logMu.Unlock()
	return m.proc.baseURL
}

func (m *companion) runningLocalBaseLocked() string {
	if m.proc != nil && m.proc.baseURL != "" {
		select {
		case <-m.proc.done:
		default:
			return m.proc.baseURL
		}
	}
	return ""
}

// ---------------------------------------------------------------- detection

func (m *companion) resolvedDirLocked() string {
	if m.engineDir != "" {
		return m.engineDir
	}
	if d := strings.TrimSpace(os.Getenv(companionEnvDir)); d != "" {
		return d
	}
	if m.c.cfg.ProfileDir != "" {
		return filepath.Join(m.c.cfg.ProfileDir, "engine")
	}
	return ""
}

func (m *companion) detectLocalLocked(st *CompanionStatus) {
	if m.externalURL == "" {
		if dir := m.resolvedDirLocked(); dir != "" {
			st.EngineDir, st.JarPath = dir, filepath.Join(dir, companionJar)
			st.HasUnidbg, st.HasPyShell = isDir(filepath.Join(dir, "lib-unidbg")), isDir(filepath.Join(dir, "pyshell"))
			if fi, err := os.Stat(st.JarPath); err == nil && fi.Mode().IsRegular() && fi.Size() > 0 {
				st.Installed = true
				st.PackageVersion = readEnginePackageVersion(dir)
				if st.JavaPath = findJava(dir, m.javaPath); st.JavaPath == "" {
					st.Err = "未找到 Java 运行时：请安装 JDK 21，或在设置里指定 java 可执行文件"
				}
			}
		}
	}
	if p := m.proc; p != nil {
		st.Running, st.BaseURL, st.Port = true, p.baseURL, p.port
		st.Version, st.JavaVersion = string(p.health.Version), string(p.health.JavaVersion)
	}
}

func readEnginePackageVersion(dir string) string {
	f, err := os.Open(filepath.Join(dir, "SOURCE.txt"))
	if err != nil {
		return ""
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 4<<10))
	if err != nil {
		return ""
	}
	if m := engineSourceVersionRe.FindSubmatch(data); len(m) == 2 {
		return string(m[1])
	}
	return ""
}

// CompareEngineVersion compares dot-separated numeric release versions such as
// "1.3.1" and "1.3.3" (optional leading "v"). Returns -1, 0, or 1.
func CompareEngineVersion(a, b string) int {
	pa, pb := parseVersionParts(a), parseVersionParts(b)
	n := max(len(pa), len(pb))
	for i := range n {
		var va, vb int
		if i < len(pa) {
			va = pa[i]
		}
		if i < len(pb) {
			vb = pb[i]
		}
		if va < vb {
			return -1
		}
		if va > vb {
			return 1
		}
	}
	return 0
}

func parseVersionParts(v string) []int {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(strings.TrimPrefix(v, "v"), "V")
	if v == "" {
		return nil
	}
	raw := strings.Split(v, ".")
	out := make([]int, 0, len(raw))
	for _, s := range raw {
		n, err := strconv.Atoi(strings.TrimSpace(s))
		if err != nil {
			break
		}
		out = append(out, n)
	}
	return out
}

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

func isExecutable(p string) bool {
	fi, err := os.Stat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return false
	}
	return runtime.GOOS == "windows" || fi.Mode().Perm()&0o111 != 0
}

// findJava locates a java executable: the configured one, a JRE bundled in
// the engine dir, JAVA_HOME, common install locations, then PATH.
func findJava(engineDir, configured string) string {
	exe := "java"
	if runtime.GOOS == "windows" {
		exe = "java.exe"
	}
	if configured != "" {
		if isExecutable(configured) {
			return configured
		}
		return ""
	}
	var cands []string
	if engineDir != "" {
		cands = append(cands, filepath.Join(engineDir, "jre", "bin", exe), filepath.Join(engineDir, "runtime", "bin", exe))
	}
	if home := os.Getenv("JAVA_HOME"); home != "" {
		cands = append(cands, filepath.Join(home, "bin", exe))
	}
	var globs []string
	switch runtime.GOOS {
	case "darwin":
		cands = append(cands,
			"/opt/homebrew/opt/openjdk@21/libexec/openjdk.jdk/Contents/Home/bin/java",
			"/opt/homebrew/opt/openjdk/libexec/openjdk.jdk/Contents/Home/bin/java",
			"/usr/local/opt/openjdk@21/libexec/openjdk.jdk/Contents/Home/bin/java",
			"/usr/local/opt/openjdk/libexec/openjdk.jdk/Contents/Home/bin/java")
		globs = []string{"/Library/Java/JavaVirtualMachines/*/Contents/Home/bin/java"}
	case "windows":
		if pf := os.Getenv("ProgramFiles"); pf != "" {
			for _, vendor := range []string{`Eclipse Adoptium`, `Java`, `Microsoft`} {
				globs = append(globs, filepath.Join(pf, vendor, "jdk*", "bin", "java.exe"))
			}
		}
	}
	for _, g := range globs {
		matches, _ := filepath.Glob(g)
		cands = append(cands, matches...)
	}
	for _, p := range cands {
		if isExecutable(p) {
			return p
		}
	}
	p, err := exec.LookPath("java")
	if err != nil {
		return ""
	}
	if runtime.GOOS == "darwin" && p == "/usr/bin/java" {
		// /usr/bin/java is a stub that fails without an installed JDK.
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "/usr/libexec/java_home").Output()
		if err != nil {
			return ""
		}
		if j := filepath.Join(strings.TrimSpace(string(out)), "bin", "java"); isExecutable(j) {
			return j
		}
		return ""
	}
	return p
}

// ---------------------------------------------------------------- lifecycle

// acquireLocal handles acquiring or launching the local JVM companion while
// holding m.mu; it always releases m.mu before returning.
func (m *companion) acquireLocalLocked(ctx context.Context) (base string, release func(), retry bool, err error) {
	noop := func() {}
	if p := m.proc; p != nil {
		p.inflight++
		m.mu.Unlock()
		return p.baseURL, func() { m.release(p) }, false, nil
	}
	if ch := m.starting; ch != nil {
		m.mu.Unlock()
		select {
		case <-ch:
			return "", noop, true, nil
		case <-ctx.Done():
			return "", noop, false, ctx.Err()
		}
	}
	st := m.status
	if !st.Installed {
		m.mu.Unlock()
		return "", noop, false, ErrUnsupportedType3
	}
	if st.JavaPath == "" {
		m.mu.Unlock()
		return "", noop, false, errors.New("tvbox: " + st.Err)
	}
	ch := make(chan struct{})
	m.starting = ch
	m.mu.Unlock()

	p, err := m.c.launch(ctx, st.EngineDir, st.JarPath, st.JavaPath, m.readyTimeout)

	m.mu.Lock()
	m.starting = nil
	close(ch)
	if err != nil {
		m.setStoppedLocked(err.Error())
		m.mu.Unlock()
		return "", noop, false, err
	}
	m.proc = p
	p.lastUse = time.Now()
	p.idle = time.AfterFunc(m.idleTimeout, func() { m.idleCheck(p) })
	m.detectLocked()
	m.mu.Unlock()
	go m.watch(p)
	return "", noop, true, nil
}

func (m *companion) release(p *companionProc) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p.inflight--
	p.lastUse = time.Now()
	if m.proc == p {
		p.idle.Reset(m.idleTimeout)
	}
}

// holdForMedia counts a media request to the running engine's own RPC or
// embedded spider proxy ports (e.g. spring.jar on 5001, FongMi proxy on
// 9978/9979, auxiliary 6677) as in use until the returned release is called.
// It returns nil for any other host.
func (m *companion) holdForMedia(host string) func() {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.proc
	if p == nil || !isCompanionMediaHost(p, host) {
		return nil
	}
	p.inflight++
	var once sync.Once
	return func() { once.Do(func() { m.release(p) }) }
}

func isCompanionMediaHost(p *companionProc, host string) bool {
	if p.baseURL == "http://"+host {
		return true
	}
	h, port, err := net.SplitHostPort(host)
	if err != nil || !isLoopbackHost(h) {
		return false
	}
	switch port {
	case strconv.Itoa(p.port), "5001", "9978", "9979", "6677":
		return true
	}
	return false
}

// idleCheck stops p once it has served no call for idleTimeout.
func (m *companion) idleCheck(p *companionProc) {
	m.mu.Lock()
	if m.proc != p {
		m.mu.Unlock()
		return
	}
	if wait := m.idleTimeout - time.Since(p.lastUse); p.inflight > 0 || wait > 0 {
		p.idle.Reset(max(wait, m.idleTimeout/4))
		m.mu.Unlock()
		return
	}
	m.proc = nil
	m.setStoppedLocked("")
	m.mu.Unlock()
	_ = m.c.stopProc(p)
}

// watch clears the running state when the process exits on its own.
func (m *companion) watch(p *companionProc) {
	<-p.done
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.proc == p {
		m.proc = nil
		p.idle.Stop()
		m.setStoppedLocked("T3 引擎进程意外退出：" + p.tail())
	}
}

func (p *companionProc) appendLog(line string) {
	p.logMu.Lock()
	defer p.logMu.Unlock()
	if len(p.log) == companionLogLines {
		p.log = p.log[1:]
	}
	p.log = append(p.log, line)
	if s, ok := strings.CutPrefix(line, "[FishNative] "); ok && strings.Contains(s, nativeUnsupported) {
		p.nativeIssue = s
	}
}

// nativeIssue is the running engine's, "" without one.
func (m *companion) nativeIssue() string {
	m.mu.Lock()
	p := m.proc
	m.mu.Unlock()
	if p == nil {
		return ""
	}
	p.logMu.Lock()
	defer p.logMu.Unlock()
	return p.nativeIssue
}

func (p *companionProc) tail() string {
	p.logMu.Lock()
	defer p.logMu.Unlock()
	if len(p.log) == 0 {
		return "无输出"
	}
	return strings.Join(p.log, " | ")
}

// launch starts the JVM and waits for its ready line and a healthy /health.
func (c *Client) launch(ctx context.Context, dir, jar, javaPath string, readyTimeout time.Duration) (*companionProc, error) {
	if runtime.GOOS == "windows" {
		// javaw has no console window; a GUI parent would otherwise flash one.
		if w := filepath.Join(filepath.Dir(javaPath), "javaw.exe"); isExecutable(w) {
			javaPath = w
		}
	}
	brokenUnidbg := repairsUnidbg && hasBrokenUnidbg(dir)
	c.companion().startUnidbgRepair(dir)
	args := []string{
		"-Djava.awt.headless=true",
		"-Djava.net.useSystemProxies=false",
		"-Xverify:all",
		"-Xms24m",
		"-Xmx768m",
		"-XX:MaxMetaspaceSize=128m",
		"-XX:+UseSerialGC",
		"-XX:MaxHeapFreeRatio=30",
		"-XX:MinHeapFreeRatio=10",
		"-Djava.security.manager=allow",
	}
	if f := javaSecurityOverrides(); f != "" {
		args = append(args, "-Djava.security.properties="+f)
	}
	home := engineHome(os.Getenv("HOME"), dir)
	if home != "" {
		args = append(args, "-Duser.home="+home)
	}
	args = append(args,
		"-jar", jar,
		"--port=0",
		"--stdin-watch=on",
		"--parent-pid="+strconv.Itoa(os.Getpid()),
	)
	cmd := exec.Command(javaPath, args...)
	cmd.Dir = dir
	if home != "" {
		cmd.Env = append(os.Environ(), "HOME="+home)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	pr, pw, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		pr.Close()
		pw.Close()
		return nil, fmt.Errorf("tvbox: 启动 T3 引擎失败：%w", err)
	}
	pw.Close()
	p := &companionProc{cmd: cmd, stdin: stdin, done: make(chan struct{}), brokenUnidbg: brokenUnidbg}
	portCh := make(chan int, 1)
	go func() {
		defer pr.Close()
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			p.appendLog(line)
			if m := companionReadyRe.FindStringSubmatch(line); m != nil {
				if n, err := strconv.Atoi(m[1]); err == nil {
					select {
					case portCh <- n:
					default:
					}
				}
			}
		}
	}()
	go func() {
		_ = cmd.Wait()
		close(p.done)
	}()

	fail := func(err error) (*companionProc, error) {
		_ = c.stopProc(p)
		return nil, err
	}
	timer := time.NewTimer(readyTimeout)
	defer timer.Stop()
	select {
	case p.port = <-portCh:
	case <-p.done:
		return nil, fmt.Errorf("tvbox: T3 引擎启动后立即退出：%s", p.tail())
	case <-timer.C:
		return fail(fmt.Errorf("tvbox: T3 引擎 %s 内未就绪：%s", readyTimeout, p.tail()))
	case <-ctx.Done():
		return fail(ctx.Err())
	}
	p.baseURL = "http://127.0.0.1:" + strconv.Itoa(p.port)
	h, err := c.companionHealth(ctx, p.baseURL)
	if err != nil {
		return fail(err)
	}
	p.health = h
	return p, nil
}

// companionReadyWait is how long a starting engine has to print its port:
// MYDOUYIN_TVBOX_READY_TIMEOUT, as "90s" or seconds, or 60 seconds.
func companionReadyWait() time.Duration {
	v := strings.TrimSpace(os.Getenv(companionEnvReady))
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	if d, err := time.ParseDuration(v); err == nil && d > 0 {
		return d
	}
	return companionReadyTimeout
}

const javaSecuritySources = "securerandom.source=file:/dev/urandom\n" +
	"securerandom.strongAlgorithms=NativePRNGNonBlocking:SUN,DRBG:SUN\n"

func javaSecurityOverrides() string {
	if runtime.GOOS != "linux" {
		return ""
	}
	path, _ := writeJavaSecurity(os.TempDir())
	return path
}

func engineHome(home, fallback string) string {
	if runtime.GOOS == "windows" || fallback == "" {
		return ""
	}
	if home = strings.TrimSpace(home); home != "" && filepath.Clean(home) != "/" && dirWritable(home) {
		return ""
	}
	return fallback
}

func dirWritable(dir string) bool {
	f, err := os.CreateTemp(dir, ".mydouyin-probe-*")
	if err != nil {
		return false
	}
	f.Close()
	os.Remove(f.Name())
	return true
}

func writeJavaSecurity(dir string) (string, error) {
	p := filepath.Join(dir, "mydouyin-tvbox-java.security")
	if err := atomicfile.Write(p, []byte(javaSecuritySources), 0o600); err != nil {
		return "", err
	}
	return p, nil
}

// stopProc asks p to shut down, closes its stdin, and kills it if it has not
// exited within 2.5s.
func (c *Client) stopProc(p *companionProc) error {
	if p.idle != nil {
		p.idle.Stop()
	}
	select {
	case <-p.done:
		return nil
	default:
	}
	if p.baseURL != "" {
		ctx, cancel := context.WithTimeout(context.Background(), companionShutdownWait)
		_, _ = c.companionPost(ctx, p.baseURL+"/shutdown", []byte("{}"))
		cancel()
	}
	_ = p.stdin.Close()
	select {
	case <-p.done:
		return nil
	case <-time.After(companionExitWait):
	}
	if err := p.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	<-p.done
	return nil
}

// ---------------------------------------------------------------- install

// officialEngine reads the manifest entry for this platform.
func (c *Client) officialEngine(ctx context.Context) (enginePackage, error) {
	manifestURL := strings.TrimSpace(engineManifestURL)
	if manifestURL == "" {
		return enginePackage{}, errors.New("tvbox: 未配置安卓源引擎下载源，请使用本地 ZIP 或明确填写安装包地址")
	}
	data, _, err := c.do(ctx, http.MethodGet, manifestURL, nil, nil, DefaultUserAgent, 1<<20)
	if err != nil {
		return enginePackage{}, fmt.Errorf("tvbox: 读取安卓源引擎下载信息失败：%w", err)
	}
	return parseEnginePackage(data, runtime.GOOS+"-"+runtime.GOARCH)
}

// CompanionDownloadURL returns the same package URL used by one-click install.
func (c *Client) CompanionDownloadURL(ctx context.Context) (string, error) {
	p, err := c.officialEngine(ctx)
	return p.URL, err
}

// CompanionLatestVersion returns the latest official engine release version
// from the engine manifest (e.g. "1.3.3").
func (c *Client) CompanionLatestVersion(ctx context.Context) (string, error) {
	p, err := c.officialEngine(ctx)
	return p.Version, err
}

func parseEnginePackage(data []byte, platform string) (enginePackage, error) {
	var m struct {
		Version  string                   `json:"version"`
		Packages map[string]enginePackage `json:"packages"`
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return enginePackage{}, fmt.Errorf("tvbox: 安卓源引擎下载信息有误：%w", err)
	}
	p, ok := m.Packages[platform]
	if !ok && platform == "windows-arm64" {
		p, ok = m.Packages["windows-amd64"]
	}
	if !ok && strings.HasPrefix(platform, "linux-") {
		p, ok = m.Packages["jvm"]
	}
	if !ok {
		return enginePackage{}, fmt.Errorf("tvbox: 暂时没有适用于 %s 的安卓源引擎安装包", platform)
	}
	u, err := url.Parse(p.URL)
	if err != nil || !isHTTP(p.URL) || u.Hostname() == "" || u.User != nil {
		return enginePackage{}, errors.New("tvbox: 安卓源引擎下载地址无效")
	}
	if sum, err := hex.DecodeString(p.SHA256); err != nil || len(sum) != sha256.Size {
		return enginePackage{}, errors.New("tvbox: 安卓源引擎下载校验值无效")
	}
	p.Version = strings.TrimSpace(m.Version)
	return p, nil
}

// InstallCompanion installs a standalone companion archive from a local zip or
// HTTP(S) URL into the configured engine dir (default ProfileDir/engine).
func (c *Client) InstallCompanion(ctx context.Context, source string, onProgress func(done, total int64)) (CompanionStatus, error) {
	m := c.companion()
	m.mu.Lock()
	target := m.resolvedDirLocked()
	m.mu.Unlock()
	if target == "" {
		return c.CompanionStatus(), errors.New("tvbox: 没有可用的 T3 引擎安装目录")
	}
	source = strings.TrimSpace(source)
	wantSum := ""
	if source == "" {
		p, err := c.officialEngine(ctx)
		if err != nil {
			return c.CompanionStatus(), err
		}
		source, wantSum = p.URL, strings.ToLower(p.SHA256)
	}
	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return c.CompanionStatus(), err
	}

	zipPath := localPath(source)
	if isHTTP(source) {
		f, err := os.CreateTemp(parent, ".engine-download-*.zip")
		if err != nil {
			return c.CompanionStatus(), err
		}
		zipPath = f.Name()
		defer os.Remove(zipPath)
		sum := sha256.New()
		err = c.downloadTo(ctx, source, io.MultiWriter(f, sum), onProgress)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err == nil && wantSum != "" && hex.EncodeToString(sum.Sum(nil)) != wantSum {
			err = errors.New("tvbox: 安卓源引擎安装包下载不完整，请重试")
		}
		if err != nil {
			return c.CompanionStatus(), err
		}
	}

	staging, err := os.MkdirTemp(parent, ".engine-install-")
	if err != nil {
		return c.CompanionStatus(), err
	}
	defer os.RemoveAll(staging)
	if err := unpackEngine(zipPath, staging); err != nil {
		return c.CompanionStatus(), err
	}
	if err := validateEngine(staging); err != nil {
		return c.CompanionStatus(), err
	}
	if err := ctx.Err(); err != nil {
		return c.CompanionStatus(), err
	}

	m.mu.Lock()
	if m.installing != nil || m.resolvedDirLocked() != target {
		m.mu.Unlock()
		return c.CompanionStatus(), errors.New("tvbox: 引擎正在安装或安装目录已更改，请重试")
	}
	m.installing = make(chan struct{})
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		close(m.installing)
		m.installing = nil
		m.mu.Unlock()
	}()

	if err := c.StopCompanion(); err != nil {
		return c.CompanionStatus(), err
	}
	old := ""
	if _, err := os.Stat(target); err == nil {
		old = target + ".old-" + strconv.FormatInt(time.Now().UnixNano(), 36)
		var rerr error
		for i := range 6 {
			if rerr = os.Rename(target, old); rerr == nil {
				break
			}
			if i < 5 {
				time.Sleep(150 * time.Millisecond)
			}
		}
		if rerr != nil {
			return c.CompanionStatus(), fmt.Errorf("tvbox: 无法替换旧引擎目录：%w", rerr)
		}
	}
	if err := os.Rename(staging, target); err != nil {
		if old != "" {
			if restoreErr := os.Rename(old, target); restoreErr != nil {
				return c.CompanionStatus(), fmt.Errorf("tvbox: 无法写入引擎目录：%w；旧引擎保留在 %s，恢复失败：%v", err, old, restoreErr)
			}
		}
		return c.CompanionStatus(), fmt.Errorf("tvbox: 无法写入引擎目录：%w", err)
	}
	if old != "" {
		_ = os.RemoveAll(old)
	}

	m.mu.Lock()
	m.detectLocked()
	st := m.status
	m.mu.Unlock()
	if !st.Installed {
		return st, fmt.Errorf("tvbox: 安装后未在 %s 找到 %s", st.EngineDir, companionJar)
	}
	m.startUnidbgRepair(target)
	return st, nil
}

func (c *Client) downloadTo(ctx context.Context, src string, w io.Writer, onProgress func(done, total int64)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
	if err != nil {
		return fmt.Errorf("tvbox: 下载地址无效：%w", err)
	}
	req.Header.Set("User-Agent", DefaultUserAgent)
	resp, err := (&http.Client{Transport: netproxy.WithReleaseMirror(c.tr)}).Do(req)
	if err != nil {
		return fmt.Errorf("tvbox: 下载 T3 引擎失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("tvbox: 下载 T3 引擎失败：%w", newStatusError(resp, req))
	}
	total := resp.ContentLength
	if total > maxCompanionZipBytes {
		return fmt.Errorf("tvbox: 引擎安装包超过 %d 字节", int64(maxCompanionZipBytes))
	}
	var done int64
	buf := make([]byte, 256<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := w.Write(buf[:n]); err != nil {
				return err
			}
			if done += int64(n); done > maxCompanionZipBytes {
				return fmt.Errorf("tvbox: 引擎安装包超过 %d 字节", int64(maxCompanionZipBytes))
			}
			if onProgress != nil {
				onProgress(done, total)
			}
		}
		if rerr == io.EOF {
			return nil
		}
		if rerr != nil {
			return fmt.Errorf("tvbox: 下载 T3 引擎中断：%w", rerr)
		}
	}
}

func unpackEngine(zipPath, dst string) error {
	fi, err := os.Stat(zipPath)
	if err != nil {
		return fmt.Errorf("tvbox: 无法读取引擎安装包：%w", err)
	}
	if !fi.Mode().IsRegular() || fi.Size() > maxCompanionZipBytes {
		return errors.New("tvbox: 请选择不超过 1 GB 的引擎 ZIP 安装包")
	}
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("tvbox: 无法打开引擎安装包：%w", err)
	}
	defer zr.Close()

	names := make([]string, len(zr.File))
	for i, f := range zr.File {
		name := strings.ReplaceAll(f.Name, `\`, "/")
		if name == "" || strings.HasPrefix(name, "/") || filepath.IsAbs(name) || filepath.VolumeName(name) != "" {
			return fmt.Errorf("tvbox: 安装包包含非法路径 %q", f.Name)
		}
		for _, part := range strings.Split(name, "/") {
			if part == ".." {
				return fmt.Errorf("tvbox: 安装包包含非法路径 %q", f.Name)
			}
		}
		names[i] = path.Clean(name)
	}
	prefix := sharedTopDir(names)

	var written int64
	for i, f := range zr.File {
		name := strings.TrimPrefix(names[i], prefix)
		if name == "" || name == "." || f.Mode()&os.ModeSymlink != 0 {
			continue
		}
		localName, err := filepath.Localize(name)
		if err != nil {
			return fmt.Errorf("tvbox: 安装包包含非法路径 %q", f.Name)
		}
		out := filepath.Join(dst, localName)
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(out, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return err
		}
		n, err := extractFile(f, out, maxCompanionUnpacked-written)
		if err != nil {
			return err
		}
		written += n
	}
	return nil
}

func validateEngine(dir string) error {
	jar, err := zip.OpenReader(filepath.Join(dir, companionJar))
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("tvbox: 安装包里没有 %s", companionJar)
	}
	if err != nil {
		return fmt.Errorf("tvbox: %s 不是有效的 JAR：%w", companionJar, err)
	}
	defer jar.Close()
	manifest, err := jar.Open("META-INF/MANIFEST.MF")
	if err != nil {
		return fmt.Errorf("tvbox: %s 缺少启动清单", companionJar)
	}
	defer manifest.Close()
	var mainClass string
	scan := bufio.NewScanner(io.LimitReader(manifest, 64<<10))
	for scan.Scan() && scan.Text() != "" {
		if value, ok := strings.CutPrefix(scan.Text(), "Main-Class: "); ok {
			mainClass = strings.TrimSpace(value)
			break
		}
	}
	entry, err := jar.Open(strings.ReplaceAll(mainClass, ".", "/") + ".class")
	if mainClass == "" || err != nil {
		return fmt.Errorf("tvbox: %s 缺少启动类", companionJar)
	}
	entry.Close()
	for _, subdir := range []string{"jre", "runtime"} {
		for _, exe := range []string{"java", "java.exe"} {
			bin := filepath.Join(dir, subdir, "bin", exe)
			if _, err := os.Stat(bin); errors.Is(err, os.ErrNotExist) {
				continue
			}
			if !engineJavaMatchesPlatform(bin, exe) {
				return fmt.Errorf("tvbox: 安装包自带的 Java 无法在 %s-%s 上运行，请下载适用于本机的安装包", runtime.GOOS, runtime.GOARCH)
			}
		}
	}
	return nil
}

func engineJavaMatchesPlatform(bin, name string) bool {
	return engineJavaMatches(bin, name, runtime.GOOS, runtime.GOARCH)
}

func engineJavaMatches(bin, name, goos, goarch string) bool {
	if goos == "windows" {
		if fi, err := os.Stat(bin); err != nil || fi.IsDir() {
			return false
		}
	} else if !isExecutable(bin) {
		return false
	}
	switch goos {
	case "darwin":
		if name != "java" {
			return false
		}
		cpu := macho.CpuArm64
		if goarch == "amd64" {
			cpu = macho.CpuAmd64
		}
		if f, err := macho.Open(bin); err == nil {
			defer f.Close()
			return f.Cpu == cpu
		}
		if f, err := macho.OpenFat(bin); err == nil {
			defer f.Close()
			for _, arch := range f.Arches {
				if arch.Cpu == cpu {
					return true
				}
			}
		}
		return false
	case "windows":
		if name != "java.exe" {
			return false
		}
		f, err := pe.Open(bin)
		if err != nil {
			return false
		}
		defer f.Close()
		return (goarch == "amd64" && f.Machine == pe.IMAGE_FILE_MACHINE_AMD64) ||
			(goarch == "arm64" && (f.Machine == pe.IMAGE_FILE_MACHINE_ARM64 || f.Machine == pe.IMAGE_FILE_MACHINE_AMD64))
	case "linux":
		if name != "java" {
			return false
		}
		f, err := elf.Open(bin)
		if err != nil {
			return false
		}
		defer f.Close()
		switch goarch {
		case "amd64":
			return f.Machine == elf.EM_X86_64
		case "arm64":
			return f.Machine == elf.EM_AARCH64
		default:
			return true
		}
	default:
		return name == "java"
	}
}

func sharedTopDir(names []string) string {
	top := ""
	for _, n := range names {
		first, _, _ := strings.Cut(n, "/")
		if top == "" {
			top = first
		} else if first != top {
			return ""
		}
	}
	if top == "" {
		return ""
	}
	for _, n := range names {
		if n == top+"/"+companionJar {
			return top + "/"
		}
	}
	return ""
}

func extractFile(f *zip.File, out string, budget int64) (int64, error) {
	rc, err := f.Open()
	if err != nil {
		return 0, fmt.Errorf("tvbox: 解压 %s 失败：%w", f.Name, err)
	}
	defer rc.Close()
	mode := f.Mode().Perm() | 0o600
	w, err := os.OpenFile(out, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(w, io.LimitReader(rc, budget+1))
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return n, fmt.Errorf("tvbox: 解压 %s 失败：%w", f.Name, err)
	}
	if n > budget {
		return n, errors.New("tvbox: 引擎安装包解压后过大")
	}
	return n, nil
}
