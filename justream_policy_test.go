package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// Keep JuStream release and product invariants in one place.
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
		kt + "ui/AppRoot.kt":              {"val all = modePickerOrder"},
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
	// Pin the complete TV menu to the 8 fixed channels.
	root, err := os.ReadFile(kt + "ui/AppRoot.kt")
	if err != nil {
		t.Fatal(err)
	}
	compact := strings.Join(strings.Fields(string(root)), "")
	if !strings.Contains(compact, "modePickerOrder=listOf(Mode.HONGGUO,Mode.BILI,Mode.RENREN,Mode.TVBOX,Mode.DOUYIN,Mode.FANQIE,Mode.LIVE,Mode.XIMALAYA,)") {
		t.Error("check Android TV channel order")
	}
	for _, forbidden := range []string{"Mode.DONGPIAN", "isPlugin", "moejs"} {
		raw, err := os.ReadFile(kt + "core/Models.kt")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), forbidden) {
			t.Errorf("Android TV models still contain removed plugin/mode marker %q", forbidden)
		}
	}
	gomod, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"github.com/MoeForge/moejs", "github.com/MoeForge/moego"} {
		if strings.Contains(string(gomod), forbidden) {
			t.Errorf("go.mod still depends on removed JS engine %q", forbidden)
		}
	}
	for path, wants := range map[string][]string{
		"AGENTS.md": {
			"选择性吸收",
			"数据源新增、更新和修复",
			"缺陷修复和优化",
			"无关重构",
			"已退役功能",
			"保留本地品牌、版本号、发布与更新配置",
			"README.md",
			"docs/local-changes.md",
		},
		"README.md": {
			"## 上游参考与选择性同步",
			"margbug01/MyDouyin",
			"最近一次选择性吸收",
			"数据源新增、更新和修复",
			"缺陷修复和优化",
			"已退役功能",
		},
		"docs/local-changes.md": {
			"### 上游选择性同步",
			"margbug01/MyDouyin",
			"最近一次选择性吸收",
			"数据源新增、更新和修复",
			"缺陷修复和优化",
			"TestJuStreamPolicy",
		},
	} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range wants {
			if !strings.Contains(string(raw), want) {
				t.Errorf("%s: missing selective upstream sync rule %q", path, want)
			}
		}
	}
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	reference := regexp.MustCompile("最近一次选择性吸收[^\\n]*`(v[0-9]+\\.[0-9]+\\.[0-9]+)`[^\\n]*/commit/[0-9a-f]{40}[^\\n]*[0-9]{4}-[0-9]{2}-[0-9]{2}").FindString(string(readme))
	if reference == "" {
		t.Error("README must record the last selective upstream reference with tag, full commit and date")
	}
}
