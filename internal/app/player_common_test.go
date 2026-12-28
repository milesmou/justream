package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSettingsMatchSavedEquivalenceAndAllocs(t *testing.T) {
	a := &app{
		volume: 0.75,
		mode:   modeBili,
	}
	a.saved = a.current()
	if !a.settingsMatchSaved(&a.saved) {
		t.Fatal("settingsMatchSaved returned false on unchanged state")
	}

	// Changing a scalar or map field must flip settingsMatchSaved to false.
	a.autoNext = true
	if a.settingsMatchSaved(&a.saved) {
		t.Fatal("settingsMatchSaved missed scalar change")
	}
	a.saved = a.current()
	if !a.settingsMatchSaved(&a.saved) {
		t.Fatal("settingsMatchSaved should match after updating saved snapshot")
	}

	a.settingsSave.liveRoomDelays = map[string]int{"huya:123": 5}
	if a.settingsMatchSaved(&a.saved) {
		t.Fatal("settingsMatchSaved missed liveRoomDelays map change")
	}
	a.saved = a.current()
	if !a.settingsMatchSaved(&a.saved) {
		t.Fatal("settingsMatchSaved should match normalized liveRoomDelays")
	}

	allocs := testing.AllocsPerRun(50, func() {
		if !a.settingsMatchSaved(&a.saved) {
			t.Fatal("unexpected mismatch")
		}
	})
	if allocs > 0 {
		t.Fatalf("settingsMatchSaved allocated %.1f times per call on unchanged state, want 0", allocs)
	}
}

func TestVisibleModeGroupsCacheInvalidation(t *testing.T) {
	a := &app{}
	g1 := a.visibleModeGroups()
	g2 := a.visibleModeGroups()
	if len(g1) == 0 || len(g1) != len(g2) || &g1[0] != &g2[0] {
		t.Fatal("visibleModeGroups should return cached slice when modeLayout is unchanged")
	}

	a.modes.hide(modeLive, true)
	g3 := a.visibleModeGroups()
	for _, g := range g3 {
		if slices.Contains(g.modes, modeLive) {
			t.Fatal("visibleModeGroups returned stale cache after hiding modeLive")
		}
	}
}

func TestPlayerVolumeButtonWheelNudgesVolume(t *testing.T) {
	a := &app{volume: 0.5}
	var open bool
	var nudged float64
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Fill().Center().Children(func() {
			playerVolumeButton(c, playerVolumeConfig{
				key:         "test-volume",
				menuKey:     "test-volume-menu",
				sliderKey:   "test-volume-slider",
				muteKey:     "test-mute",
				volume:      a.volume,
				muted:       a.muted,
				open:        &open,
				onNudge:     func(delta float64) { nudged += delta },
				onSetVolume: func(v float64, m bool) { a.volume, a.muted = v, m },
			})
		})
	}, 400, 300)
	tt.Frame()
	tt.Wheel(200, 150, 0, -120)
	if nudged <= 0 {
		t.Fatalf("wheel up over playerVolumeButton did not nudge volume up: got %v", nudged)
	}
}
