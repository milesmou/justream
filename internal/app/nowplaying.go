package app

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"runtime"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo"

	"douyin/internal/bili"
)

// The system's media controls (#786): the media keys of keyboards and
// headsets, Windows' media flyout and lock screen, macOS's Now Playing and
// Linux's MPRIS clients show and drive one session, the player the app's
// own 播放/暂停 key goes to. mygo.NowPlaying is one per app, so only this
// file talks to it.

// mediaSession is a player as the system's media controls show and drive it.
type mediaSession struct {
	title, artist, album string
	images               *images
	cover                string
	at, dur              time.Duration // dur is 0 for a live stream, which shows no progress
	rate                 float64
	playing              bool
	toggle               func()
	stop                 func()              // nil where the player has no stop
	step                 func(d int)         // nil without another episode, track or video
	canPrev, canNext     bool                // where step goes
	seek                 func(time.Duration) // nil for a live stream
	swiped               bool                // one of a feed, told once it stays (nowPlayingSettle)
}

// nowPlayingHost is the subset of *mygo.NowPlayingModule the app uses, which
// a test replaces.
type nowPlayingHost interface {
	Set(mygo.NowPlayingInfo)
	SetPlayback(mygo.PlaybackState, time.Duration)
	Clear()
	OnCommand(func(mygo.MediaCommand, time.Duration)) (off func())
}

// nowPlayingShown is what the system was last told, to tell it again only
// what changed: the track's metadata, the state, or a position that jumped.
type nowPlayingShown struct {
	refresh func() // updates the registered session while no window frames are drawn
	art     *mediaArtwork
	host    nowPlayingHost // nil uses mygo.NowPlaying
	off     func()         // the command handler, while the system shows a session
	meta    nowPlayingMeta
	state   mygo.PlaybackState
	at      time.Duration // the position as told, at since
	since   time.Time

	next   nowPlayingMeta // a swiped feed's video not told yet, showing from nextAt
	nextAt time.Time
}

type nowPlayingMeta struct {
	art                  *mediaArtwork
	title, artist, album string
	dur                  time.Duration
	rate                 float64
	commands             mygo.MediaCommand
}

// nowPlayingDrift is how far the position may stray from where the system
// counts it to be before it is told again: a seek, a stall or a reload.
const nowPlayingDrift = 2 * time.Second

// nowPlayingSettle is how long a video swiped to has to stay before the
// system is told of it. Windows passes each on to a Bluetooth speaker, and one
// (天猫精灵 X5) dropped its connection after a few videos (#1613).
const nowPlayingSettle = time.Second

// What the system is told of a track, in bytes of UTF-8. Together these fit
// the 512 bytes of one AVRCP packet (#1613).
const (
	nowPlayingTitleMax  = 240
	nowPlayingArtistMax = 90
	nowPlayingAlbumMax  = 60
)

// nowPlayingText is s on one line, without control characters, in limit bytes.
func nowPlayingText(s string, limit int) string {
	s = strings.Join(strings.FieldsFunc(strings.ToValidUTF8(s, ""), func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}), " ")
	if len(s) <= limit {
		return s
	}
	cut := limit - len("…")
	for !utf8.RuneStart(s[cut]) {
		cut--
	}
	return strings.TrimRight(s[:cut], " \u200d\ufe0f") + "…"
}

func (n *nowPlayingShown) hostOrDefault() nowPlayingHost {
	if n.host != nil {
		return n.host
	}
	return mygo.NowPlaying
}

// syncNowPlaying tells the system what mediaSession finds, if it changed.
func (a *app) syncNowPlaying() {
	n := &a.nowPlaying
	host := n.hostOrDefault()
	s, ok := a.mediaSession()
	if !ok {
		n.art, n.meta, n.next = nil, nowPlayingMeta{}, nowPlayingMeta{}
		if n.off != nil {
			n.off()
			n.off = nil
			n.refresh = nil
			host.Clear()
		}
		return
	}
	state := onOff(s.playing, mygo.PlaybackPlaying, mygo.PlaybackPaused)
	meta := nowPlayingMeta{
		art:   a.mediaArtwork(s),
		title: nowPlayingText(s.title, nowPlayingTitleMax), artist: nowPlayingText(s.artist, nowPlayingArtistMax),
		album: nowPlayingText(s.album, nowPlayingAlbumMax), dur: s.dur, rate: s.rate, commands: s.commands(),
	}
	now := a.clockNow()
	if n.off == nil || meta == n.meta {
		n.next = nowPlayingMeta{}
	} else if s.swiped {
		if meta != n.next {
			n.next, n.nextAt = meta, now
			time.AfterFunc(nowPlayingSettle, func() { a.postQuiet(a.syncNowPlaying) })
		}
		if now.Sub(n.nextAt) < nowPlayingSettle {
			return
		}
	}
	switch {
	case n.off == nil || meta != n.meta:
		if n.off == nil {
			n.off = host.OnCommand(a.mediaCommand)
			n.refresh = a.syncNowPlaying
		}
		info := mygo.NowPlayingInfo{
			Title: rawStr(meta.title), Artist: meta.artist, Album: meta.album,
			Duration: s.dur, Position: s.at, Rate: s.rate, State: state, Commands: meta.commands,
		}
		if meta.art != nil {
			info.Artwork = meta.art.data
		}
		host.Set(info)
	case state != n.state || n.jumped(s.at, now, runtime.GOOS == "windows"):
		host.SetPlayback(state, s.at)
	default:
		return
	}
	n.meta, n.state, n.at, n.since = meta, state, s.at, now
}

// counted is where the system counts playback to be now.
func (n *nowPlayingShown) counted(now time.Time) time.Duration {
	if n.state != mygo.PlaybackPlaying {
		return n.at
	}
	return n.at + time.Duration(float64(now.Sub(n.since))*max(n.meta.rate, 0))
}

// jumped is whether playback is at a place the system does not count it to be.
// With loops, a video starting over is none (#1613).
func (n *nowPlayingShown) jumped(at time.Duration, now time.Time, loops bool) bool {
	if n.meta.dur <= 0 {
		return false
	}
	d := absDuration(at - n.counted(now))
	if loops {
		d %= n.meta.dur
		d = min(d, n.meta.dur-d)
	}
	return d > nowPlayingDrift
}

func absDuration(d time.Duration) time.Duration { return max(d, -d) }

func (s mediaSession) commands() mygo.MediaCommand {
	c := mygo.MediaPlay | mygo.MediaPause
	if s.stop != nil {
		c |= mygo.MediaStop
	}
	if s.step != nil && s.canPrev {
		c |= mygo.MediaPrevious
	}
	if s.step != nil && s.canNext {
		c |= mygo.MediaNext
	}
	if s.seek != nil && s.dur > 0 {
		c |= mygo.MediaSeek
	}
	return c
}

// mediaCommand does a command of the media keys or the system's controls,
// which mygo calls on the main thread, to the session as it is now.
func (a *app) mediaCommand(cmd mygo.MediaCommand, pos time.Duration) {
	s, ok := a.mediaSession()
	if !ok {
		return
	}
	switch cmd {
	case mygo.MediaPlay, mygo.MediaPause:
		if s.playing == (cmd == mygo.MediaPlay) {
			return
		}
		a.blurResume = nil // the user decided, as 全局播放 / 暂停 does (#531)
		s.toggle()
	case mygo.MediaStop:
		if s.stop == nil {
			return
		}
		s.stop()
	case mygo.MediaNext, mygo.MediaPrevious:
		d := onOff(cmd == mygo.MediaNext, 1, -1)
		if s.step == nil || !onOff(d > 0, s.canNext, s.canPrev) {
			return
		}
		s.step(d)
	case mygo.MediaSeek:
		if s.seek == nil || s.dur <= 0 {
			return
		}
		s.seek(min(max(pos, 0), s.dur))
	default:
		return
	}
	a.syncNowPlaying()
	a.syncFollowAway()
	a.syncAwake()
	a.redraw()
}

// mediaSession is the player the media keys go to, false while none is.
func (a *app) mediaSession() (mediaSession, bool) {
	if a.quitting {
		return mediaSession{}, false
	}
	return a.videoSession()
}

// videoSession is the main pane's video player, false while it shows none.
func (a *app) videoSession() (mediaSession, bool) {
	shows := a.hgPlaying() || a.biliPlaying() || a.biliLivePlaying() || a.rrPlaying() ||
		a.tvPlaying() || a.mode == modeLive && a.livePlaying()
	if !shows {
		return mediaSession{}, false
	}
	sp, ok := a.playback(a.mode)
	if !ok || sp.toggle == nil {
		return mediaSession{}, false
	}
	album := a.modeTitle(a.mode)
	s := mediaSession{
		title: firstNonEmptyStr(sp.title, album), artist: firstNonEmptyStr(sp.artist, album), album: album,
		toggle: sp.toggle, step: sp.step, canPrev: sp.canPrev, canNext: sp.canNext, rate: 1,
	}
	_, s.playing = a.mainPlayControl()
	if !sp.live {
		s.at, s.dur, s.seek, s.rate = sp.at, sp.dur, sp.seek, a.rateOf(a.mode)
	}
	switch a.mode {
	case modeHongguo:
		s.images, s.cover, s.stop = a.hg.img, a.hg.player.stageCover(), a.hgLeavePlayerPage
	case modeBili:
		s.images, s.stop = a.bili.img, a.biliPop
		if sp.live {
			s.cover = a.bili.live.room.Cover
		} else {
			bp := a.bili.player
			s.cover = bp.video.Cover
			if bp.pgc != nil && len(bp.pgc.Episodes) > 1 {
				if ep, ok := bp.currentPGCEpisode(); ok {
					s.cover = firstNonEmptyStr(ep.Cover, s.cover)
					s.title = mediaEpisodeTitle(s.title, firstNonEmptyStr(ep.LongTitle, ep.Title))
				}
			} else {
				if pg, ok := bp.currentPart(); ok && len(bp.detail.Pages) > 1 {
					s.title = mediaEpisodeTitle(s.title, firstNonEmptyStr(pg.Part, fmt.Sprintf("P%d", bp.partIdx+1)))
				}
				if bp.hasPlaylist() {
					s.canPrev = s.canPrev || bp.playlist.pos > 0
					s.canNext = s.canNext || bp.playlist.pos+1 < len(bp.playlist.queue)
				} else if i := bp.seasonEpIndex(); i >= 0 {
					s.canPrev = s.canPrev || i > 0
					s.canNext = s.canNext || i+1 < len(bp.detail.Season.Episodes)
				}
			}
		}
		s.cover = bili.ResizeImageURL(s.cover, 960, 540)
	case modeRenren:
		rp := a.rr.player
		s.images, s.cover, s.stop = a.rr.img, firstNonEmptyStr(rp.drama.CoverURL, rp.detail.Drama.CoverURL), a.rrPop
		if !rp.playingTrailer && len(rp.detail.Episodes) > 1 {
			s.title = mediaEpisodeTitle(s.title, fmt.Sprintf("第%d集", rp.currentEpisodeNo()))
		}
	case modeTVBox:
		tp := a.tv.player
		s.images, s.cover, s.stop = a.tv.img, firstNonEmptyStr(tp.vod.CoverURL, tp.detail.Vod.CoverURL), a.tvPop
		if ep, ok := tp.episode(); ok && tp.series() {
			s.title = mediaEpisodeTitle(s.title, ep.Name)
		}
	case modeLive:
		idx := a.ml.focusedPlaySlot()
		s.images, s.cover, s.stop = a.ml.img, a.ml.cells[idx].coverURL, func() { a.liveCloseCell(idx) }
	}
	return s, true
}

func mediaEpisodeTitle(title, episode string) string {
	if episode == "" || strings.HasSuffix(title, episode) {
		return title
	}
	return title + " · " + episode
}

type mediaArtwork struct {
	source *images
	url    string
	data   []byte
}

// Publish text immediately. Only the current cover can update the card, even
// when a previous request completes after switching videos or closing playback.
func (a *app) mediaArtwork(s mediaSession) *mediaArtwork {
	n, im := &a.nowPlaying, s.images
	if im == nil || im.fetch == nil || s.cover == "" {
		n.art = nil
		return nil
	}
	if art := n.art; art != nil && art.source == im && art.url == s.cover {
		if len(art.data) != 0 {
			return art
		}
		return nil
	}
	n.art = nil
	// Share the stage's cache key and in-flight download, including Bilibili's
	// resized URL. A frame after the normal image callback will pick it up.
	p := im.picture(s.cover, s.cover, pictureEdge, false, false, imageLaneSoft)
	if p == nil || len(p.encoded) == 0 {
		return nil
	}
	raw := p.encoded
	art := &mediaArtwork{source: im, url: s.cover}
	if w, h := p.bmp.Size(); max(w, h) <= thumbEdge && systemCoverFormat(raw) {
		art.data = raw
		n.art = art
		return art
	}
	select {
	case im.soft <- struct{}{}:
	default:
		return nil
	}
	n.art = art
	go func() {
		data := im.systemCover(raw)
		<-im.soft
		a.postQuiet(func() {
			if n.art == art && len(data) > 0 {
				art.data = data
				a.syncNowPlaying()
			}
		})
	}()
	return nil
}

func systemCoverFormat(data []byte) bool {
	return bytes.HasPrefix(data, []byte{0xff, 0xd8}) || bytes.HasPrefix(data, []byte("\x89PNG"))
}

func (im *images) systemCover(raw []byte) []byte {
	im.decoding <- struct{}{}
	defer func() { <-im.decoding }()
	_, data, err := decodePictureEdgeBytes(raw, thumbEdge)
	if err != nil || len(data) == 0 {
		return nil
	}
	// NowPlaying accepts only JPEG and PNG, including for small WebP covers.
	if !systemCoverFormat(data) {
		img, _, err := image.Decode(bytes.NewReader(data))
		var buf bytes.Buffer
		if err != nil || png.Encode(&buf, img) != nil {
			return nil
		}
		data = buf.Bytes()
	}
	return data
}
