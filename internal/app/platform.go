package app

import (
	"time"
)

const accountCooldown = 30 * time.Second

type syncGate struct {
	busy bool
	at   time.Time
}

func (g *syncGate) start() bool {
	if g.busy || time.Since(g.at) < accountCooldown {
		return false
	}
	g.busy, g.at = true, time.Now()
	return true
}
