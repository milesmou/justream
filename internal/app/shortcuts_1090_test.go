package app

import (
	"testing"
	"time"
)

// #1090: a lost KeyUp during window blur must not leave the app-side
// long-press forward state active after the window comes back.
func TestShortcut1090BlurClearsHeldForward(t *testing.T) {
	a := &app{mode: modeBili}
	a.settingsSave.boostRate = 2
	a.fwd = forward{held: true, boosted: true, downAt: time.Now()}
	if got := a.rate(); got != a.boostRateValue() {
		t.Fatalf("setup rate = %g, want boost rate %g", got, a.boostRateValue())
	}

	a.leftApp() // the window blur path can lose KeyUp before this is called

	if a.fwd != (forward{}) {
		t.Fatalf("blur left forward state %+v", a.fwd)
	}
	if got, want := a.rate(), a.speedOf(modeBili); got != want {
		t.Fatalf("blur rate = %g, want configured rate %g", got, want)
	}
}
