package core

import "testing"

func TestActiveSessionSurvivesPrefetchChurn(t *testing.T) {
	c := &Core{}
	active := newScope(nil)
	c.addSession(active, false)
	c.activeSession = active.id
	for range keepSessions * 2 {
		c.addSession(newScope(nil), false)
	}
	if active.released || len(c.sessions) != keepSessions {
		t.Fatal("active stream lost or session limit exceeded")
	}
	c.activeSession = c.sessions[1].id
	c.addSession(newScope(nil), false)
	if !active.released {
		t.Fatal("old stream still pinned after switch")
	}
}
