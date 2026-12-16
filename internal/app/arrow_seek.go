package app

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
)

// The desktop drives the same 5/30/60 second steps as RemoteMachine.seekStep
// from elapsed time, independent of the OS key-repeat preference.
const (
	arrowHoldDelay = 300 * time.Millisecond
	arrowInterval  = 200 * time.Millisecond
)

func arrowOffset(elapsed time.Duration) time.Duration {
	n := 1
	if elapsed >= arrowHoldDelay {
		n += 1 + int((elapsed-arrowHoldDelay)/arrowInterval)
	}
	seconds := min(n, 10)*5 + min(max(n-10, 0), 20)*30 + max(n-30, 0)*60
	return time.Duration(seconds) * time.Second
}

type arrowTimeline struct {
	owner   any // current video player or short-video slot; never seek a replacement
	at, dur time.Duration
}

func (a *app) arrowTimeline() arrowTimeline {
	if s := a.shownVideo(); s != nil && !s.v.IsAlbum() && s.v.Live == nil {
		return arrowTimeline{s, s.at(), slotDuration(s)}
	}
	if a.mode == modeXimalaya && a.xmPlaying() {
		p := &a.xm.player
		return arrowTimeline{p.audio, p.position(), p.duration()}
	}
	sp, ok := a.playback(a.mode)
	if !ok || sp.live || sp.seek == nil {
		return arrowTimeline{}
	}
	return arrowTimeline{sp.vp, sp.at, sp.dur}
}

type arrowSeek struct {
	key                      ui.Key
	direction                int
	start                    time.Time
	owner                    any
	pip                      bool
	offset, target, duration time.Duration
}

func (h *arrowSeek) press(c *ui.Context, key ui.Key, direction int, pip bool, t arrowTimeline) {
	if c.ShortcutRepeated() || t.owner == nil || h.owner != nil {
		return
	}
	*h = arrowSeek{key: key, direction: direction, start: c.Now(), owner: t.owner, pip: pip}
	c.After(arrowHoldDelay)
}

// update returns a single relative seek on release. The preview follows the
// moving playback clock, as it does on TV, without seeking the decoder.
func (h *arrowSeek) update(c *ui.Context, t arrowTimeline) time.Duration {
	if t.owner == nil || h.owner != t.owner {
		*h = arrowSeek{}
		return 0
	}
	elapsed := c.Now().Sub(h.start)
	offset := time.Duration(h.direction) * arrowOffset(elapsed)
	if !c.KeyDown(h.key) {
		*h = arrowSeek{}
		return offset
	}
	if elapsed < arrowHoldDelay {
		c.After(arrowHoldDelay - elapsed)
		return 0
	}
	h.offset, h.duration = offset, t.dur
	h.target = max(0, t.at+offset)
	if t.dur > 0 {
		h.target = min(t.dur, h.target)
	}
	c.After(arrowInterval - (elapsed-arrowHoldDelay)%arrowInterval)
	return 0
}

func (h *arrowSeek) draw(c *ui.Context) {
	if h.offset == 0 {
		return
	}
	ui.Box(c.Key("arrow-preview")).Absolute().Left(0).Right(0).Top(0).Bottom(0).Center().PassThrough().ZIndex(50).Children(func() {
		ui.Column(c).AlignItems(ui.Center).Padding(10, 16).Gap(8).Radius(10).Background(ui.RGBA(0, 0, 0, 0.76)).Children(func() {
			text := fmt.Sprintf("%+ds → %s", h.offset/time.Second, biliClock(h.target))
			ui.Text(c, rawStr(text)).FontSize(16).FontWeight(600).FontFeatures("tnum").TextColor(white).SingleLine()
			if h.duration > 0 {
				ui.Box(c).Width(168).Height(4).Radius(2).Background(white.Alpha(0.3)).Children(func() {
					ui.Box(c).Height(4).WidthPercent(100 * float32(h.target) / float32(h.duration)).Radius(2).Background(pal.accent)
				})
			}
		})
	})
}

// Keep letter shortcuts (including D for temporary speed) separate from arrows.
func (h *arrowSeek) bind(c *ui.Context, k keyCombo, direction int, pip bool, timeline func() arrowTimeline, other func()) {
	if k.key != ui.KeyLeft && k.key != ui.KeyRight {
		c.OnShortcut(k.mods, k.key, other)
		return
	}
	c.OnShortcut(k.mods, k.key, func() {
		h.press(c, k.key, direction, pip, timeline())
	})
}

func arrowIndicator(offset time.Duration) (string, string) {
	return onOff(offset < 0, "快退", "快进"), fmt.Sprintf("%+d秒", offset/time.Second)
}
