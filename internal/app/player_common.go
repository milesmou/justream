package app

import (
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
)

// --- Shared media playback controls on players ---

func (pl *players) at(fallback time.Duration) time.Duration {
	switch {
	case pl.live != nil:
		if p, ok := pl.vp.(*streamPlayer); ok {
			p.update()
		}
		return pl.live.Position()
	case pl.vp != nil:
		if cp, ok := pl.vp.(hgClockPlayer); ok {
			return cp.Position()
		}
	}
	return fallback
}

func (pl *players) duration(preferLive bool) time.Duration {
	if preferLive && pl.live != nil {
		if d := pl.live.Duration(); d > 0 {
			return d
		}
	}
	if pl.vp != nil {
		if sp, ok := pl.vp.(*streamPlayer); ok && sp.engine != nil && sp.engine.Duration() > 0 {
			return sp.engine.Duration()
		}
		if cp, ok := pl.vp.(hgClockPlayer); ok && cp.Duration() > 0 {
			return cp.Duration()
		}
	}
	return 0
}

func (pl *players) applyVolume(gain float64, muted bool) {
	if pl.live != nil {
		pl.live.SetLoudnessNorm(loudnessNormNow.Load())
		pl.live.SetMuted(muted)
		pl.live.SetVolume(gain)
	}
	if cp, ok := pl.vp.(hgClockPlayer); ok {
		cp.SetMuted(muted)
		cp.SetVolume(gain)
	}
}

func (pl *players) applySpeed(speed float64) {
	if speed <= 0 {
		return
	}
	if pl.live != nil {
		pl.live.SetSpeed(speed)
	}
	if cp, ok := pl.vp.(hgClockPlayer); ok {
		cp.SetSpeed(speed)
	}
}

func (pl *players) playMedia(gain float64, muted bool) {
	if pl.vp == nil {
		return
	}
	pl.vp.Play()
	pl.applyVolume(gain, muted)
	if pl.live != nil {
		pl.live.Play()
	}
}

func (pl *players) pauseMedia() {
	if pl.vp == nil {
		return
	}
	pl.vp.Pause()
	if pl.live != nil {
		pl.live.Pause()
	}
}

func (pl *players) seekMedia(t time.Duration) {
	if pl.live != nil {
		pl.live.Seek(t)
	}
	if cp, ok := pl.vp.(hgClockPlayer); ok {
		cp.Seek(t)
	}
}

// --- Shared player bar widgets (progress, speed, volume) ---

type playerProgressConfig struct {
	key      string
	at, dur  time.Duration
	ready    bool
	paused   bool
	dragging *bool
	dragAt   *float32
	liveAt   func() time.Duration
	onSeek   func(time.Duration)
	drawOver func(p *ui.Painter, r ui.Rect, y, h float32)
	onHover  func(w, pointer float32, hoverAt time.Duration)
}

func playerProgressBar(c *ui.Context, cfg playerProgressConfig) {
	bar := ui.Box(c.Key(cfg.key)).Height(18).Margin(0, 12).Cursor(ui.CursorPointer).Label(tl("进度"))
	w := bar.Bounds().W
	frac := func(x float32) float32 {
		if w <= 0 {
			return 0
		}
		return max(0, min(1, x/w))
	}
	bar.HandleInput(func(ev ui.InputEvent) bool {
		switch {
		case ev.Kind == ui.InputPointerDown && ev.Button == 0 && cfg.dur > 0 && cfg.ready:
			*cfg.dragging, *cfg.dragAt = true, frac(ev.X)
			return true
		case ev.Kind == ui.InputPointerMove && *cfg.dragging:
			*cfg.dragAt = frac(ev.X)
			return true
		case ev.Kind == ui.InputPointerUp && *cfg.dragging:
			*cfg.dragging = false
			if !ev.Canceled && cfg.onSeek != nil {
				cfg.onSeek(time.Duration(float64(cfg.dur) * float64(frac(ev.X))))
			}
			return true
		}
		return false
	})

	f := float32(0)
	if cfg.dur > 0 {
		f = min(1, float32(cfg.at)/float32(cfg.dur))
	}
	if *cfg.dragging {
		f = *cfg.dragAt
	}
	px, _, over := bar.PointerPosition()
	hot := over || *cfg.dragging
	pointer := frac(px)
	if *cfg.dragging {
		pointer = *cfg.dragAt
	}
	accent := pal.accent
	bar.Draw(func(p *ui.Painter, r ui.Rect) {
		f := f
		if cfg.ready && !*cfg.dragging && cfg.dur > 0 && cfg.liveAt != nil {
			f = min(1, float32(cfg.liveAt())/float32(cfg.dur))
			if !cfg.paused {
				p.AnimationFrameRate(progressFPS)
			}
		}
		h := onOff(hot, float32(5), 3)
		y := r.Y + r.H/2 - h/2
		p.Fill(ui.Rect{X: r.X - 1, Y: y - 1, W: r.W + 2, H: h + 2}, ui.RGBA(0, 0, 0, 0.25), h/2+1)
		p.Fill(ui.Rect{X: r.X, Y: y, W: r.W, H: h}, ui.RGBA(255, 255, 255, 0.3), h/2)
		if hot && !*cfg.dragging && pointer > f {
			p.Fill(ui.Rect{X: r.X, Y: y, W: r.W * pointer, H: h}, ui.RGBA(255, 255, 255, 0.5), h/2)
		}
		p.Fill(ui.Rect{X: r.X, Y: y, W: r.W * f, H: h}, accent, h/2)
		if cfg.drawOver != nil {
			cfg.drawOver(p, r, y, h)
		}
		if hot {
			const k = 13
			p.Fill(ui.Rect{X: r.X + r.W*f - k/2, Y: y + h/2 - k/2, W: k, H: k}, white, k/2)
		}
	})
	if hot && cfg.dur > 0 && w > 0 && cfg.onHover != nil {
		hoverAt := time.Duration(float64(cfg.dur) * float64(pointer))
		bar.Children(func() {
			cfg.onHover(w, pointer, hoverAt)
		})
	}
}

type playerSpeedConfig struct {
	key      string
	menuKey  string
	current  float64
	options  []float64
	open     *bool
	onOpen   func()
	onSelect func(float64)
}

func playerSpeedMenu(c *ui.Context, cfg playerSpeedConfig) {
	active := math.Abs(cfg.current-1) > 0.01
	label := "倍速"
	if active {
		label = strconv.FormatFloat(cfg.current, 'f', -1, 64) + "x"
	}
	btn := chip(c.Key(cfg.key), label, active)
	btn.Label(tl("倍速：" + label))
	if btn.Clicked() {
		next := !*cfg.open
		if next && cfg.onOpen != nil {
			cfg.onOpen()
		}
		*cfg.open = next
	}
	barMenu(c, cfg.menuKey, btn, cfg.open, 84, func() {
		for _, sp := range cfg.options {
			name := strconv.FormatFloat(sp, 'f', -1, 64) + "x"
			if choice(c, name, math.Abs(sp-cfg.current) < 0.01).Clicked() {
				*cfg.open = false
				cfg.onSelect(sp)
			}
		}
	})
}

type playerVolumeConfig struct {
	key         string
	menuKey     string
	sliderKey   string
	muteKey     string
	volume      float64
	muted       bool
	open        *bool
	onOpen      func()
	onNudge     func(float64)
	onSetVolume func(vol float64, muted bool)
}

func playerVolumeButton(c *ui.Context, cfg playerVolumeConfig) {
	icon := onOff(cfg.muted || cfg.volume == 0, iconMuted, iconVolume)
	wheel := volumeWheel(cfg.onNudge)
	btn := iconButton(c.Key(cfg.key), icon, 17, white, "音量").HandleInput(wheel)
	if btn.Clicked() {
		next := !*cfg.open
		if next && cfg.onOpen != nil {
			cfg.onOpen()
		}
		*cfg.open = next
	}
	barMenu(c, cfg.menuKey, btn, cfg.open, 48, func() {
		loud := onOff(cfg.muted, 0.0, cfg.volume)
		ui.Text(c, tl(fmt.Sprint(int(math.Round(loud*100))))).FontSize(12).TextColor(vid.text).AlignSelf(ui.Center).Margin(4, 0)
		const knob, track = 14, 4
		v := loud
		sl := ui.SliderBase(c.Key(cfg.sliderKey), &v, 0, 1).Vertical().Size(knob+12, 110).PaddingY(knob / 2).Step(0.01).
			AlignSelf(ui.Center).FocusRing(false).Label(tl("音量大小"))
		if sl.Changed() {
			cfg.onSetVolume(v, false)
		}
		accent := pal.accent
		sl.Draw(func(p *ui.Painter, r ui.Rect) {
			top, foot := r.Y+knob/2, r.Y+r.H-knob/2
			x := r.X + (r.W-track)/2
			y := foot - (foot-top)*float32(v)
			p.Fill(ui.Rect{X: x, Y: top - track/2, W: track, H: foot - top + track}, ui.RGBA(255, 255, 255, 0.2), track/2)
			p.Fill(ui.Rect{X: x, Y: y, W: track, H: foot - y + track/2}, accent, track/2)
			p.Fill(ui.Rect{X: r.X + (r.W-knob)/2, Y: y - knob/2, W: knob, H: knob}, white, knob/2)
		})
		m := iconButton(c.Key(cfg.muteKey), onOff(cfg.muted, iconMuted, iconVolume), 15, vid.text, onOff(cfg.muted, "取消静音", "静音")).AlignSelf(ui.Center)
		if m.Clicked() {
			nextVol := cfg.volume
			if nextVol == 0 {
				nextVol = 0.5
			}
			cfg.onSetVolume(nextVol, !cfg.muted)
		}
	}).HandleInput(wheel)
}
