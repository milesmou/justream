package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// Keep fork-specific expectations in one place when reviewing an upstream merge.
func TestJuStreamPolicy(t *testing.T) {
	const repo = "milesmou/JuStream"
	const tv = "tv/android/app/src/main/"
	const kt = tv + "java/dev/margbug/mydouyin/tv/"
	checks := map[string][]string{
		"mygo.json":                       {`"name": "JuStream"`, `"github": "` + repo + `"`},
		"internal/core/update.go":         {"https://github.com/" + repo + "/releases/latest/download/"},
		"scripts/publish-release.sh":      {"GH_REPO:-" + repo},
		".github/workflows/release.yml":   {"-platform windows/amd64", "-platform darwin/arm64", "-arm64-v8a.apk"},
		tv + "res/values/strings.xml":     {`name="app_name">聚合视频</string>`},
		"tv/android/app/build.gradle.kts": {`applicationId = "com.tv.justream"`, `"arm64-v8a"`},
		kt + "core/Models.kt":             {"val defaultMode: Mode = Mode.HONGGUO"},
		kt + "ui/AppRoot.kt":              {"it != Mode.YOUTUBE && it != Mode.TIKTOK && it != Mode.DONGPIAN"},
		kt + "player/PlayerScreens.kt":    {"val docked = state.phase == ShortPhase.ACTION_DOCK", "if (docked && !cleanScreen)"},
	}
	for path, wants := range checks {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range wants {
			if !strings.Contains(string(raw), want) {
				t.Errorf("%s: missing JuStream setting %q", path, want)
			}
		}
	}
	// Pin the complete TV menu, including the two intentionally excluded platforms.
	root, err := os.ReadFile(kt + "ui/AppRoot.kt")
	if err != nil {
		t.Fatal(err)
	}
	compact := strings.Join(strings.Fields(string(root)), "")
	if !strings.Contains(compact, "modePickerOrder=listOf(Mode.HONGGUO,Mode.BILI,Mode.RENREN,Mode.TVBOX,Mode.DOUYIN,Mode.FANQIE,Mode.LIVE,Mode.XIMALAYA,)") {
		t.Error("check Android TV channel order after upstream merge")
	}
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	baseline := regexp.MustCompile("对齐基线版本.*?`(v[0-9.]+)`.*?/commit/[0-9a-f]{40}.*?[0-9]{4}-[0-9]{2}-[0-9]{2}").FindSubmatch(readme)
	if baseline == nil || !strings.Contains(string(readme), "Upstream%20Baseline-MyDouyin%20"+string(baseline[1])+"-") {
		t.Error("README baseline badge, version, full commit and date must agree")
	}
}
