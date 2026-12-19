package app

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
)

type fakeTray struct {
	onClick      func()
	onRightClick func()
	menu         *mygo.Menu
	icon         []byte
	tip          string
	popUps       int
	hidden       bool
	destroyed    bool
}

func (f *fakeTray) OnClick(fn func()) func() {
	f.onClick = fn
	return func() { f.onClick = nil }
}

func (f *fakeTray) OnRightClick(fn func()) func() {
	f.onRightClick = fn
	return func() { f.onRightClick = nil }
}

func (f *fakeTray) SetIcon(icon []byte, _ bool) error { f.icon = icon; return nil }
func (f *fakeTray) SetToolTip(tip string)             { f.tip = tip }
func (f *fakeTray) SetMenu(m *mygo.Menu)              { f.menu = m }
func (f *fakeTray) SetVisible(on bool)                { f.hidden = !on }
func (f *fakeTray) PopUpMenu()                        { f.popUps++ }
func (f *fakeTray) Destroy()                          { f.destroyed = true }

func fakeTrayFactory() (func() (trayHandle, error), *[]*fakeTray) {
	var created []*fakeTray
	return func() (trayHandle, error) {
		tr := &fakeTray{}
		created = append(created, tr)
		return tr, nil
	}, &created
}

func TestAlwaysShowTrayLifecycle(t *testing.T) {
	factory, created := fakeTrayFactory()
	a := &app{
		newTray: factory,
	}

	// Default (alwaysShowTray == false): launch sync creates no tray icon.
	a.syncTray()
	if len(*created) != 0 || a.tray != nil {
		t.Fatalf("expected no tray by default, got created=%d tray=%v", len(*created), a.tray)
	}

	// Hide to tray creates an icon; restore removes it when alwaysShowTray is off.
	if !a.hideToTray() {
		t.Fatal("hideToTray() returned false")
	}
	if len(*created) != 1 || a.tray == nil || !a.inTray {
		t.Fatalf("after hideToTray: created=%d tray=%v inTray=%v", len(*created), a.tray, a.inTray)
	}
	first := (*created)[0]
	a.showFromTray()
	if a.inTray || a.tray != nil || !first.destroyed {
		t.Fatalf("restore with alwaysShowTray=false should remove tray: inTray=%v tray=%v destroyed=%v", a.inTray, a.tray, first.destroyed)
	}

	// Live toggle ON creates tray icon immediately while window is visible.
	a.setAlwaysShowTray(true)
	if len(*created) != 2 || a.tray == nil {
		t.Fatalf("setAlwaysShowTray(true) did not create tray: created=%d tray=%v", len(*created), a.tray)
	}
	resident := (*created)[1]
	resident.onRightClick()
	if resident.popUps != 1 || resident.menu != nil {
		t.Fatal("popup tray should clear its menu after right click")
	}

	// Hide and restore keep the resident tray icon intact.
	if !a.hideToTray() {
		t.Fatal("hideToTray() failed with resident tray")
	}
	if len(*created) != 2 || resident.destroyed {
		t.Fatalf("hideToTray should reuse resident tray: created=%d destroyed=%v", len(*created), resident.destroyed)
	}
	resident.onClick()
	if a.inTray || a.tray != resident || resident.destroyed {
		t.Fatalf("tray click restore with alwaysShowTray=true failed: inTray=%v sameTray=%v destroyed=%v", a.inTray, a.tray == resident, resident.destroyed)
	}

	// Disabling alwaysShowTray while hidden in tray keeps tray until restore.
	if !a.hideToTray() {
		t.Fatal("second hideToTray() failed")
	}
	a.setAlwaysShowTray(false)
	if a.tray != resident || resident.destroyed {
		t.Fatalf("disabling alwaysShowTray while hidden must keep tray: sameTray=%v destroyed=%v", a.tray == resident, resident.destroyed)
	}
	a.showFromTray()
	if a.tray != nil || !resident.destroyed {
		t.Fatalf("restoring after disabling alwaysShowTray should destroy tray: tray=%v destroyed=%v", a.tray, resident.destroyed)
	}

	// Live toggle ON then OFF while visible destroys tray immediately.
	a.setAlwaysShowTray(true)
	if len(*created) != 3 || a.tray == nil {
		t.Fatalf("re-enabling alwaysShowTray failed: created=%d tray=%v", len(*created), a.tray)
	}
	third := (*created)[2]
	a.setAlwaysShowTray(false)
	if a.tray != nil || !third.destroyed {
		t.Fatalf("setAlwaysShowTray(false) while visible should destroy tray: tray=%v destroyed=%v", a.tray, third.destroyed)
	}

	// Quit tears down resident tray cleanly and refuses creating a new one.
	a.setAlwaysShowTray(true)
	if len(*created) != 4 || a.tray == nil {
		t.Fatalf("enable before quit failed: created=%d tray=%v", len(*created), a.tray)
	}
	fourth := (*created)[3]
	a.quitting = true
	a.syncTray()
	if a.tray != nil || !fourth.destroyed {
		t.Fatalf("quit should destroy resident tray: tray=%v destroyed=%v", a.tray, fourth.destroyed)
	}
	if a.makeTray() || len(*created) != 4 {
		t.Fatalf("makeTray while quitting should fail: created=%d", len(*created))
	}
}

func TestAlwaysShowTrayStartupPersistence(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	a := &app{}
	a.loadSettings(file)
	a.setAlwaysShowTray(true)
	if err := a.flushSettings(); err != nil {
		t.Fatalf("flushSettings: %v", err)
	}

	factory, created := fakeTrayFactory()
	reloaded := &app{
		newTray: factory,
	}
	reloaded.loadSettings(file)
	if !reloaded.alwaysShowTray {
		t.Fatal("alwaysShowTray did not persist across reload")
	}
	if len(*created) != 1 || reloaded.tray == nil || (*created)[0].destroyed {
		t.Fatalf("expected tray created on launch with alwaysShowTray=true: created=%d tray=%v", len(*created), reloaded.tray)
	}
}

// Visible window: menu offers play/pause, mute, show, hide to tray, and quit.

// Play/pause toggles playback state and updates menu label.

// Mute toggles audio state and updates menu label.

// Hide to tray hides window, pauses playback, and omits 隐藏到托盘 while hidden.

// Show restores window and keeps resident tray icon.

// Quit invokes app.quit cleanly.

// #785: minimized to the tray, 切走窗口时 still decides what plays. 自动暂停
// pauses it and coming back plays it on, unless the user paused it first;
// 自动小窗播放 opens 小窗 in place of the tray, closed as the window comes
// back; 不处理 pauses as the tray did. 缩到托盘时继续播放 overrides each and
// plays on in the tray, and closing to the tray pauses without 小窗 or resume.

// as the window goes
// after going
// after coming back

// the minimize's blur, once settled

// the window's focus

// Dock activated the window without a tray click

// #785: closing to the tray is not leaving the app: it pauses, opens no
// 小窗 and plays nothing on as the window comes back, whatever 切走窗口时.

// #744 and #785: a search result playing in the single-column list is let
// go as the window is minimized to the tray, so 自动暂停 has nothing to play
// on as it comes back.
