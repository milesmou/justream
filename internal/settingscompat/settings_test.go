package settingscompat

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestCleanLegacySettings(t *testing.T) {
	doc := map[string]json.RawMessage{}
	for _, key := range []string{
		"douyinFilter", "douyinDoubleClick", "douyinDefaultSpeed", "hideDouyinHot", "hideDouyinPicks",
		"skipLive", "skipAds", "dockOrder", "hiddenDock", "hiddenDouyinPickTabs", "hiddenDouyinChannels",
		"fqFontSize", "fqLineHeight", "fqPageWidth", "fqPaperTheme", "fqReaderFont", "fqPageAnimation",
		"fqPageMode", "fqSpineStyle", "fqTapTurn", "fqCommentsLayout", "fqParaBubbles", "fqCacheLimitMB",
		"fqRecordHistory", "fqSidecarURL", "fqSidecarAllowRemote", "fqSidecarChapterPath", "fqTTS", "tts",
	} {
		doc[key] = json.RawMessage("true")
	}
	if !RemoveRetired(doc) || len(doc) != 0 {
		t.Fatalf("remaining fields: %v", doc)
	}
	raw := []byte(`{
 "mode":"MyFanqie","defaultMode":"XM","knownModes":["live","douyin","fq","xmly","custom"],
 "hiddenModes":["MyDouyin","novel","myximalaya"],"modeOrder":["custom","fanqie","dy","live"],
 "modeSpeeds":{"ximalaya":2,"live":1.5},"keyBindings":{"dy_like":"L","fq_find":"F","play":"P"},
 "fqExtension":{"tts":true},"extension":9007199254740993
 }`)
	clean, err := Clean(raw)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"extension":9007199254740993,"fqExtension":{"tts":true},"hiddenModes":[],"keyBindings":{"play":"P"},"knownModes":["live","custom"],"modeOrder":["custom","live"],"modeSpeeds":{"live":1.5}}`
	var compact bytes.Buffer
	if err := json.Compact(&compact, clean); err != nil || compact.String() != want {
		t.Fatalf("clean: %s, %v", clean, err)
	}
	again, err := Clean(clean)
	if err != nil || !bytes.Equal(clean, again) {
		t.Fatalf("second clean: %s, %v", again, err)
	}
}

func TestCleanRejectsInvalidSettings(t *testing.T) {
	for _, raw := range []string{"null", "[]", `{"tts":{"apiKey":"secret"}`} {
		if out, err := Clean([]byte(raw)); err == nil || out != nil {
			t.Fatalf("unexpected export %s", out)
		}
	}
}
