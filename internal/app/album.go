package app

import (
	"time"
)

// clockNow is the app's wall clock, or a test override.
func (a *app) clockNow() time.Time {
	if a.now != nil {
		return a.now()
	}
	return time.Now()
}

// clipEndMargin is how early a clip that played through gives way to its
// picture: Media Foundation's loop shows the clip's start again within
// it (a 1.578 s clip went from 1.569 s to 0.056 s, MSI, 2026-12-03).
