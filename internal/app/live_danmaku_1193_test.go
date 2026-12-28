package app

import (
	"os"
	"strings"
	"testing"
)

// #1193: MyLive's 弹幕 toggle starts on, and stays as the user last left it
// across a restart.
func TestMyLiveAllDanmakuKept1193(t *testing.T) {
	first := newMyLiveTestEnv(t)
	first.a.switchMode(modeLive)
	first.settle()
	if !first.a.ml.danmakuOn {
		t.Fatal("弹幕 off on a first launch")
	}
	if err := first.tt.Click(tl("弹幕")); err != nil {
		t.Fatal(err)
	}
	first.settle()
	if first.a.ml.danmakuOn {
		t.Fatal("弹幕 still on after its click")
	}
	flushTestSettings(t, first.a)
	file := first.a.settingsFile
	if b, err := os.ReadFile(file); err != nil || !strings.Contains(string(b), `"liveDanmakuOff": true`) {
		t.Fatalf("settings.json does not keep 弹幕 off: %s %v", b, err)
	}

	restarted := func() *myLiveTestEnv {
		env := newMyLiveTestEnv(t)
		env.a.loadSettings(file)
		env.a.switchMode(modeLive)
		env.settle()
		return env
	}
	second := restarted()
	if second.a.ml.danmakuOn {
		t.Fatal("弹幕 back on after a restart")
	}

	second.a.liveSetAllDanmaku(true)
	flushTestSettings(t, second.a)
	if third := restarted(); !third.a.ml.danmakuOn {
		t.Fatal("弹幕 turned on again came back off")
	}
}
