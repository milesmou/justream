package app

import (
	"fmt"
	"runtime"
	"time"

	"github.com/egoist/mygo/ui"
)

// modeNone is no mode: used by plugin mode numbering and other app state
// that is not tied to a built-in mode.
const modeNone appMode = 0xffff

// windowTitleBarRight returns the width of OS caption buttons at the window's
// top-right corner (Windows/Linux minimize/maximize/close; 0 on macOS).
func windowTitleBarRight(c *ui.Context) float32 {
	if bar := c.TitleBar(); bar.Right > 0 {
		return bar.Right
	}
	if runtime.GOOS == "windows" || runtime.GOOS == "linux" {
		return 138 // three native caption buttons, 46 DIPs each
	}
	return 0
}

// sound is the gain and mute state for the window's playback.
func (a *app) sound(_ appMode) (float64, bool) {
	if a.muted {
		return 0, true
	}
	return a.volume, false
}

// roomSize is the size available to the current mode.
func (a *app) roomSize(c *ui.Context) (float32, float32) {
	return c.Size()
}

// dropPicture hides the main player's picture and releases its surface.
func (a *app) dropPicture(_ appMode) {
	a.mainVideo.hide()
	a.mainVideo.player = nil
}

// playbackState is the current mode's player state used by media controls and
// arrow-key seeking.
type playbackState struct {
	vp               videoPlayer
	title, artist    string
	paused           bool
	at, dur          time.Duration
	toggle           func()
	seek             func(time.Duration)
	step             func(int)
	canPrev, canNext bool
	live             bool
}

// playback reads m's player; false while it has none.
func (a *app) playback(m appMode) (playbackState, bool) {
	switch m {
	case modeHongguo:
		if a.hg == nil || a.hg.player == nil {
			break
		}
		hp := a.hg.player
		title := hp.series.Title
		if _, ok := hp.currentEpisode(); ok {
			title += fmt.Sprintf(" · 第%d集", hp.episodeNumber(hp.epIdx))
		}
		return playbackState{
			vp: hp.pl.vp, title: title, paused: hp.paused,
			at: hp.at(), dur: hp.duration(), toggle: a.hgTogglePlay,
			seek:    func(t time.Duration) { a.hgSeek(hp, t) },
			step:    func(d int) { a.hgPlayEpisode(hp.epIdx + d) },
			canPrev: hp.epIdx > 0, canNext: hp.epIdx+1 < len(hp.episodes),
		}, true
	case modeBili:
		if a.bili == nil {
			break
		}
		if top := a.bili.top(); top != nil && top.kind == biliPageLive && a.bili.live != nil {
			lp := a.bili.live
			return playbackState{
				vp: lp.pl.vp, title: lp.room.Title, artist: lp.room.UName,
				paused: lp.paused, toggle: a.biliToggleLivePlay, live: true,
			}, true
		}
		bp := a.bili.player
		if bp == nil {
			break
		}
		idx, n := bp.partIdx, len(bp.detail.Pages)
		if bp.pgc != nil && len(bp.pgc.Episodes) > 1 {
			idx, n = bp.pgcEpIdx, len(bp.pgc.Episodes)
		}
		return playbackState{
			vp: bp.pl.vp, title: bp.video.Title, artist: bp.video.Owner.Name,
			paused: bp.paused, at: bp.at(), dur: bp.duration(),
			toggle: a.biliTogglePlay, step: a.biliStepPart,
			seek:    func(t time.Duration) { a.biliSeek(bp, t) },
			canPrev: n > 1 && idx > 0, canNext: n > 1 && idx+1 < n,
		}, true
	case modeRenren:
		if a.rr == nil || a.rr.player == nil {
			break
		}
		rp := a.rr.player
		eps := len(rp.detail.Episodes)
		episodic := eps > 1 && !rp.playingTrailer
		return playbackState{
			vp: rp.pl.vp, title: rp.detail.Drama.Title, paused: rp.paused,
			at: rp.at(), dur: rp.duration(), toggle: a.rrTogglePlay, step: a.rrStepEpisode,
			seek:    func(t time.Duration) { a.rrSeek(rp, t) },
			canPrev: episodic && rp.epIdx > 0, canNext: episodic && rp.epIdx+1 < eps,
		}, true
	case modeTVBox:
		if a.tv == nil || a.tv.player == nil {
			break
		}
		tp := a.tv.player
		eps := len(tp.episodes())
		var seek func(time.Duration)
		if !tp.live {
			seek = func(t time.Duration) { a.tvSeek(tp, t) }
		}
		return playbackState{
			vp: tp.pl.vp, title: tp.title(), paused: tp.paused,
			at: tp.at(), dur: tp.duration(), toggle: a.tvTogglePlay, step: a.tvStepEpisode, seek: seek,
			canPrev: !tp.live && tp.epIdx > 0, canNext: !tp.live && tp.epIdx+1 < eps,
			live: tp.live,
		}, true
	case modeLive:
		return a.livePlayback()
	default:
		if !m.isPlugin() {
			break
		}
		p := a.pluginOfMode(m)
		if p == nil || p.player == nil {
			break
		}
		pl := p.player
		title := pluginFirstNonEmpty(pl.detail.Card.Title, pl.card.Title, pl.card.ID)
		if epTitle := pl.currentEpisodeTitle(); epTitle != "" {
			title += " · " + epTitle
		}
		return playbackState{
			vp: pl.pl.vp, title: title, paused: pl.paused,
			at: pl.at(), dur: pl.duration(),
			toggle:  func() { a.pluginTogglePlayFor(p) },
			step:    func(d int) { a.pluginStepEpisodeFor(p, d) },
			seek:    func(t time.Duration) { a.pluginSeek(p, pl, t) },
			canPrev: pl.canPrev(), canNext: pl.canNext(),
		}, true
	}
	return playbackState{}, false
}
