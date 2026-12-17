package app

import (
	"errors"
	"time"

	"douyin/internal/dy"
	"douyin/internal/media"
)

func (a *app) videoOptions(_ dy.Video) media.StreamOptions {
	return media.StreamOptions{Headers: videoHeaders}
}

func (a *app) liveOptions() media.StreamOptions {
	return media.StreamOptions{Headers: liveHeaders}
}

func (a *app) fetchImage(u string) ([]byte, error) {
	if a.c != nil {
		return a.c.Image(u)
	}
	return nil, errors.New("image client unavailable")
}

func (a *app) openActiveLogin() {
	a.openLogin()
}

func allUsers(next dy.Pager[dy.User]) ([]dy.User, error) {
	var us []dy.User
	for {
		batch, err := next()
		if err != nil || len(batch) == 0 {
			return us, err
		}
		us = append(us, batch...)
	}
}

func (a *app) setFollows(us []dy.User, err error) {
	switch {
	case err == nil || len(us) > 0:
		a.follows, a.followMsg = us, ""
	case len(a.follows) == 0:
		a.followMsg = "关注列表没载入：" + err.Error()
	}
}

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

type accountSync struct{ me, follows syncGate }

func (a *app) accountSync() *accountSync {
	return &a.dySync
}

func (a *app) refreshMe() {
	if a.c == nil || a.me.ID == "" || !a.accountSync().me.start() {
		return
	}
	g, gen := &a.accountSync().me, a.acctGen
	go func() {
		me, err := a.c.Self()
		a.post(func() {
			g.busy = false
			if err != nil || a.acctGen != gen || a.me.ID != me.ID {
				return
			}
			a.me = me
		})
	}()
}

func (a *app) refreshFollows() {
	if a.c == nil || a.me.ID == "" || !a.signedIn || !a.accountSync().follows.start() {
		return
	}
	g, gen := &a.accountSync().follows, a.acctGen
	next := a.c.Following(a.me.ID)
	go func() {
		us, err := allUsers(next)
		a.post(func() {
			g.busy = false
			if a.acctGen != gen {
				return
			}
			a.setFollows(us, err)
		})
	}()
}

func douyinSave(c *dy.Client) func(dy.Video, bool) error {
	return func(v dy.Video, on bool) error { return c.SetSaved(v.ID, v.AwemeType, on) }
}
