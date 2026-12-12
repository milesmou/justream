package main

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

type mygoConfig struct {
	Out              string   `json:"out"`
	ResourcesExclude []string `json:"resourcesExclude"`
	MacOS            struct {
		MinimumSystemVersion string `json:"minimumSystemVersion"`
	} `json:"macos"`
	Updates struct {
		GitHub string `json:"github"`
		Deltas int    `json:"deltas"`
	} `json:"updates"`
}

// TestReleaseConfigInvariants enforces release packaging, R2 mirror config,
// delta count, and release retention defaults in code instead of prose.
func TestReleaseConfigInvariants(t *testing.T) {
	raw, err := os.ReadFile("mygo.json")
	if err != nil {
		t.Fatalf("read mygo.json: %v", err)
	}
	var cfg mygoConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatalf("parse mygo.json: %v", err)
	}
	if cfg.Out != "build.noindex" {
		t.Errorf("mygo.json out = %q, want %q", cfg.Out, "build.noindex")
	}
	// Go 1.27 links darwin binaries with minos 13.0; mygo's Info.plist default
	// is 12.0, which let macOS 12 install an app that cannot launch (#248).
	if cfg.MacOS.MinimumSystemVersion != "13.0" {
		t.Errorf("mygo.json macos.minimumSystemVersion = %q, want %q to match the binary's minos", cfg.MacOS.MinimumSystemVersion, "13.0")
	}
	if cfg.Updates.Deltas != 1 {
		t.Errorf("mygo.json updates.deltas = %d, want 1 (avoid fetching many historical full archives)", cfg.Updates.Deltas)
	}
	if cfg.Updates.GitHub == "" {
		t.Fatalf("mygo.json missing updates.github: %+v", cfg.Updates)
	}

	pubRaw, err := os.ReadFile(filepath.Join("scripts", "publish-release.sh"))
	if err != nil {
		t.Fatalf("read scripts/publish-release.sh: %v", err)
	}
	pub := string(pubRaw)
	wantAssign := "${GH_REPO:-" + cfg.Updates.GitHub + "}"
	if !strings.Contains(pub, wantAssign) {
		t.Errorf("scripts/publish-release.sh default for GH_REPO drifted from mygo.json (want %q)", wantAssign)
	}

	buildSh, err := os.ReadFile(filepath.Join("scripts", "build-release.sh"))
	if err != nil {
		t.Fatalf("read scripts/build-release.sh: %v", err)
	}
	if !strings.Contains(string(buildSh), "keep_releases=${KEEP_RELEASES:-1}") {
		t.Errorf("scripts/build-release.sh must default KEEP_RELEASES to 1")
	}

	buildPS1, err := os.ReadFile(filepath.Join("scripts", "build-windows.ps1"))
	if err != nil {
		t.Fatalf("read scripts/build-windows.ps1: %v", err)
	}
	if !strings.Contains(string(buildPS1), "$KeepReleases = 1") {
		t.Errorf("scripts/build-windows.ps1 must default $KeepReleases to 1")
	}
}

// TestNoBundledFFmpegBinaries ensures Windows playback stays on native Media
// Foundation with no FFmpeg executables or DLLs checked into the repo.
func TestNoBundledFFmpegBinaries(t *testing.T) {
	forbidden := regexp.MustCompile(`^(ffmpeg|ffprobe)(\.exe)?$|^(avcodec|avformat|avutil|avfilter|swresample|swscale).*\.dll$`)
	skipDirs := map[string]bool{
		".git":          true,
		"build.noindex": true,
		".gradle":       true,
		".wrangler":     true,
		"build":         true,
	}
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if forbidden.MatchString(strings.ToLower(d.Name())) {
			t.Errorf("forbidden bundled FFmpeg binary/DLL in repo: %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk repo: %v", err)
	}
}

// TestTestsIsolateTempAndCacheDirs checks that Go tests and shell scripts do
// not leak files into ~/Library/Caches or leave uncleaned os.MkdirTemp dirs.
func TestTestsIsolateTempAndCacheDirs(t *testing.T) {
	fset := token.NewFileSet()
	skipDirs := map[string]bool{
		".git":          true,
		"build.noindex": true,
		"tv":            true,
		".wrangler":     true,
		".artideck":     true,
		".alma":         true,
	}
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, "_test.go") || filepath.Clean(path) == "repo_invariants_test.go" {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Errorf("parse %s: %v", path, err)
			return nil
		}
		fileIsolatesHome := astHasEnvIsolation(file)
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			fnName := fn.Name.Name
			isTestMain := fnName == "TestMain"
			hasRemoveAll := astCallsSelector(fn.Body, "os", "RemoveAll")
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.BasicLit:
					if x.Kind == token.STRING && strings.Contains(x.Value, "Library/Caches") {
						pos := fset.Position(x.Pos())
						t.Errorf("%s:%d: test must not write or reference ~/Library/Caches directly; use t.TempDir()", pos.Filename, pos.Line)
					}
				case *ast.CallExpr:
					sel, ok := x.Fun.(*ast.SelectorExpr)
					if !ok {
						return true
					}
					pkg, ok := sel.X.(*ast.Ident)
					if !ok || pkg.Name != "os" {
						return true
					}
					pos := fset.Position(x.Pos())
					switch sel.Sel.Name {
					case "MkdirTemp":
						if !isTestMain || !hasRemoveAll {
							t.Errorf("%s:%d: use t.TempDir() instead of os.MkdirTemp in %s", pos.Filename, pos.Line, fnName)
						}
					case "UserCacheDir":
						if !fileIsolatesHome && !astHasEnvIsolation(fn.Body) {
							t.Errorf("%s:%d: os.UserCacheDir() in test without HOME/XDG_CACHE_HOME isolation", pos.Filename, pos.Line)
						}
					}
				}
				return true
			})
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk Go tests: %v", err)
	}

	scripts, err := filepath.Glob(filepath.Join("scripts", "*.sh"))
	if err != nil {
		t.Fatalf("glob scripts: %v", err)
	}
	for _, s := range scripts {
		b, err := os.ReadFile(s)
		if err != nil {
			t.Fatalf("read %s: %v", s, err)
		}
		if strings.Contains(string(b), "Library/Caches") {
			t.Errorf("%s references Library/Caches; use $TMPDIR instead", s)
		}
	}
}

// TestUnitTestsNeverOpenWildcardNetworkListeners keeps local unit tests from
// triggering Windows Firewall prompts. Test code may bind loopback addresses
// directly, while production discovery/listener paths must use the
// testing.Testing guards below.
func TestUnitTestsNeverOpenWildcardNetworkListeners(t *testing.T) {
	fset := token.NewFileSet()
	skipDirs := map[string]bool{
		".git":          true,
		"build.noindex": true,
		"tv":            true,
		".wrangler":     true,
		".artideck":     true,
		".alma":         true,
	}
	listenFns := map[string]bool{
		"Listen":             true,
		"ListenTCP":          true,
		"ListenUDP":          true,
		"ListenPacket":       true,
		"ListenMulticastUDP": true,
	}

	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, "_test.go") || filepath.Clean(path) == "repo_invariants_test.go" {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Errorf("parse %s: %v", path, err)
			return nil
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || !listenFns[sel.Sel.Name] || len(call.Args) < 2 {
				return true
			}
			pkg, ok := sel.X.(*ast.Ident)
			if !ok || pkg.Name != "net" || !isWildcardListenExpr(call.Args[1]) {
				return true
			}
			pos := fset.Position(call.Pos())
			t.Errorf("%s:%d: unit test opens a wildcard network listener; bind 127.0.0.1 or [::1]", pos.Filename, pos.Line)
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatalf("walk Go tests: %v", err)
	}

	guards := []struct {
		file string
		want []string
	}{
		{"internal/media/proxy.go", []string{
			"listen: lanProxyListenAddr(testing.Testing()),",
		}},
		{"internal/core/core.go", []string{
			`net.Listen("tcp", remoteListenAddr(c.cfg.RemotePort))`,
		}},
		{"internal/companion/server.go", []string{
			"go s.srv.Serve(ln)\n\tif !testing.Testing() {",
			"func companionListenAddr(port int) string {\n\thost := \"\"\n\tif testing.Testing() {",
		}},
		{"internal/companion/discover.go", []string{
			"func Discover(ctx context.Context, wait time.Duration) ([]Peer, error) {\n\tif testing.Testing() {",
			"if testing.Testing() && (sendMDNS || !allLoopbackIPs(bcasts)) {",
			"if testing.Testing() && !ip4.IsLoopback() {",
		}},
		{"internal/app/companion.go", []string{
			"func (a *app) checkCompanionFirewall(allow bool) {\n\tif testing.Testing() {",
		}},
		{"internal/tvbox/cast.go", []string{"if ssdpAddr != nil && ssdpAddr.IP.IsLoopback()", "listenAddr.IP = net.IPv4(127, 0, 0, 1)"}},
	}
	for _, guard := range guards {
		raw, err := os.ReadFile(guard.file)
		if err != nil {
			t.Fatalf("read %s: %v", guard.file, err)
		}
		source := strings.ReplaceAll(string(raw), "\r\n", "\n")
		for _, want := range guard.want {
			if !strings.Contains(source, want) {
				t.Errorf("%s lost its unit-test network guard %q", guard.file, want)
			}
		}
	}
}

func isWildcardListenExpr(expr ast.Expr) bool {
	switch x := expr.(type) {
	case *ast.BasicLit:
		if x.Kind != token.STRING {
			return false
		}
		addr := strings.Trim(x.Value, "`\"")
		if addr == "" || strings.HasPrefix(addr, ":") {
			return true
		}
		host, _, err := net.SplitHostPort(addr)
		return err == nil && (host == "" || host == "0.0.0.0" || host == "::")
	case *ast.BinaryExpr:
		lit, ok := x.X.(*ast.BasicLit)
		return ok && lit.Kind == token.STRING && strings.HasPrefix(strings.Trim(lit.Value, "`\""), ":")
	case *ast.UnaryExpr:
		comp, ok := x.X.(*ast.CompositeLit)
		return ok && isWildcardUDPAddr(comp)
	case *ast.CompositeLit:
		return isWildcardUDPAddr(x)
	case *ast.CallExpr:
		sel, ok := x.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		pkg, ok := sel.X.(*ast.Ident)
		if !ok || pkg.Name != "net" || sel.Sel.Name != "JoinHostPort" || len(x.Args) != 2 {
			return false
		}
		host, ok := x.Args[0].(*ast.BasicLit)
		if !ok || host.Kind != token.STRING {
			return false
		}
		value := strings.Trim(host.Value, "`\"")
		return value == "" || value == "0.0.0.0" || value == "::"
	default:
		return false
	}
}

func isWildcardUDPAddr(comp *ast.CompositeLit) bool {
	if len(comp.Elts) == 0 {
		return true
	}
	foundIP := false
	for _, elt := range comp.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			return true
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok || key.Name != "IP" {
			continue
		}
		foundIP = true
		switch value := kv.Value.(type) {
		case *ast.BasicLit:
			ip := strings.Trim(value.Value, "`\"")
			return ip == "" || ip == "0.0.0.0" || ip == "::"
		case *ast.SelectorExpr:
			pkg, ok := value.X.(*ast.Ident)
			return ok && pkg.Name == "net" && (value.Sel.Name == "IPv4zero" || value.Sel.Name == "IPv6unspecified")
		case *ast.CallExpr:
			sel, ok := value.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "ParseIP" || len(value.Args) != 1 {
				return false
			}
			lit, ok := value.Args[0].(*ast.BasicLit)
			if !ok {
				return false
			}
			ip := strings.Trim(lit.Value, "`\"")
			return ip == "0.0.0.0" || ip == "::"
		}
	}
	return !foundIP
}

func astCallsSelector(root ast.Node, pkg, fn string) bool {
	found := false
	ast.Inspect(root, func(n ast.Node) bool {
		if found {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		id, ok := sel.X.(*ast.Ident)
		if ok && id.Name == pkg && sel.Sel.Name == fn {
			found = true
			return false
		}
		return true
	})
	return found
}

func astHasEnvIsolation(root ast.Node) bool {
	found := false
	ast.Inspect(root, func(n ast.Node) bool {
		if found {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) == 0 {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || (sel.Sel.Name != "Setenv") {
			return true
		}
		lit, ok := call.Args[0].(*ast.BasicLit)
		if ok && lit.Kind == token.STRING {
			v := strings.Trim(lit.Value, `"`)
			if v == "HOME" || v == "XDG_CACHE_HOME" || v == "LOCALAPPDATA" {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

// TestPRTemplateMatchesCI ensures every required section and checklist item
// enforced by .github/workflows/pr-check.yml exists in .github/pull_request_template.md.
func TestPRTemplateMatchesCI(t *testing.T) {
	ciRaw, err := os.ReadFile(filepath.Join(".github", "workflows", "pr-check.yml"))
	if err != nil {
		t.Fatalf("read pr-check.yml: %v", err)
	}
	tplRaw, err := os.ReadFile(filepath.Join(".github", "pull_request_template.md"))
	if err != nil {
		t.Fatalf("read pull_request_template.md: %v", err)
	}
	ci := string(ciRaw)
	tpl := string(tplRaw)
	tplLower := strings.ToLower(tpl)

	secBlock := regexp.MustCompile(`(?s)required\s*=\s*\[(.*?)\]`).FindStringSubmatch(ci)
	if len(secBlock) < 2 {
		t.Fatal("could not locate required sections list in .github/workflows/pr-check.yml")
	}
	secRe := regexp.MustCompile(`\(\s*"([^"]+)"\s*,\s*\d+\s*\)`)
	secMatches := secRe.FindAllStringSubmatch(secBlock[1], -1)
	if len(secMatches) == 0 {
		t.Fatal("no required section entries parsed from pr-check.yml")
	}
	for _, m := range secMatches {
		header := "## " + m[1]
		if !strings.Contains(tpl, header) {
			t.Errorf("pull_request_template.md missing section %q required by pr-check.yml", header)
		}
	}

	chkBlock := regexp.MustCompile(`(?s)mandatory_checks\s*=\s*\[(.*?)\]`).FindStringSubmatch(ci)
	if len(chkBlock) < 2 {
		t.Fatal("could not locate mandatory_checks list in .github/workflows/pr-check.yml")
	}
	chkRe := regexp.MustCompile(`\(\s*"([^"]+)"\s*,\s*"([^"]+)"\s*\)`)
	chkMatches := chkRe.FindAllStringSubmatch(chkBlock[1], -1)
	if len(chkMatches) == 0 {
		t.Fatal("no mandatory_checks entries parsed from pr-check.yml")
	}
	for _, m := range chkMatches {
		needle := strings.ToLower(m[1])
		if !strings.Contains(tplLower, needle) {
			t.Errorf("pull_request_template.md missing checklist item matching %q (%s) required by pr-check.yml", m[1], m[2])
		}
	}
}

// TestNoCommittedAgentSkillTooling prevents local agent skill installations
// (e.g. `npx skills add` dumping .agents/skills and skills-lock.json) from
// polluting the repository.
func TestNoCommittedAgentSkillTooling(t *testing.T) {
	forbiddenPaths := []string{
		"skills-lock.json",
		filepath.Join(".agents", "skills"),
		filepath.Join(".claude", "skills"),
		filepath.Join(".cursor", "rules"),
	}
	for _, p := range forbiddenPaths {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("forbidden local agent tooling artifact in repo: %s", p)
		}
	}
}

// The app embeds its icons (internal/app/logo.go) and mygo reads the app
// icon straight from resources/icon.png, so none of resources/ ships: on
// Windows and Linux it would land next to the executable (#264).
func TestDesignIconsExcludedFromAppResources(t *testing.T) {
	raw, err := os.ReadFile("mygo.json")
	if err != nil {
		t.Fatal(err)
	}
	var cfg mygoConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir("resources")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") || slices.ContainsFunc(cfg.ResourcesExclude, func(p string) bool {
			ok, _ := path.Match(p, e.Name())
			return ok
		}) {
			continue
		}
		t.Errorf("resources/%s would ship next to JuStream.exe: exclude it in mygo.json, or change this test if the app reads it at run time", e.Name())
	}
}
