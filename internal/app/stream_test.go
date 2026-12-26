package app

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"io"
	"log"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"douyin/internal/media"
	"github.com/egoist/mygo/ui"
)

type streamFrames struct{ n int }

type pictureCountingEngine struct {
	*ui.VideoPlayer
	pictures uint64
}

func (e *pictureCountingEngine) PictureCount() uint64 { return e.pictures }

func TestStreamPictureCount(t *testing.T) {
	e := &pictureCountingEngine{pictures: 3}
	if got := streamPictureCount(e, nil); got != 3 {
		t.Fatalf("picture count = %d, want 3", got)
	}
	if got := streamPictureCount(&ui.VideoPlayer{}, nil); got != 0 {
		t.Fatalf("picture count without counter = %d, want 0", got)
	}
}

func (d *streamFrames) Next() (ui.VideoFrame, error) {
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.SetRGBA(0, 0, color.RGBA{R: uint8(d.n), A: 255})
	d.n++
	return ui.VideoFrame{Image: img, Duration: 500 * time.Millisecond}, nil
}
func (d *streamFrames) Rewind() error { d.n = 0; return nil }
func (d *streamFrames) Seek(at time.Duration) (time.Duration, error) {
	d.n = int(at / (time.Second / 2))
	return time.Duration(d.n) * (time.Second / 2), nil
}

func TestStreamSourceReaderWithReducedMotion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		vp, err := media.NewSourcePlayer(&streamFrames{})
		if err != nil {
			t.Fatal(err)
		}
		defer vp.Close()
		vp.SetMuted(false)
		vp.Play()
		p := &streamPlayer{engine: vp}
		tt := ui.NewTesterWith(func(c *ui.Context) {
			video(c, p).Fill()
		}, 4, 4, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}, Now: time.Unix(1, 0)})
		tt.Frame()
		for i := 1; i <= 52; i++ {
			synctest.Wait()
			tt.Advance(500 * time.Millisecond)
			if err := p.Err(); err != nil {
				t.Fatalf("position=%v pictures=%d: %v", vp.Position(), vp.PictureCount(), err)
			}
			if vp.Muted() || vp.Position() != time.Duration(i)*time.Second/2 || vp.PictureCount() != uint64(i+1) || tt.Image().RGBAAt(2, 2).R != uint8(i) {
				t.Fatalf("tick %d: position=%v pictures=%d pixel=%v", i, vp.Position(), vp.PictureCount(), tt.Image().RGBAAt(2, 2))
			}
		}
	})
}

func TestStreamPlayerDrawsAndLoops(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping slow playback/wall-clock test in short mode")
	}
	path, err := filepath.Abs("../../testdata/silent.mp4")
	if err != nil {
		t.Fatal(err)
	}
	live, err := media.OpenVideo(t.Context(), "file://"+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	p, err := newStreamPlayer(live, true)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	tt := ui.NewTester(func(c *ui.Context) { video(c, p).Fill() }, 160, 90)
	tt.Frame()
	first := tt.Image().RGBAAt(80, 45)
	bitmap := p.bitmap
	changed, looped := false, false
	previous := live.Position()
	end := time.Now().Add(4 * time.Second)
	for time.Now().Before(end) && (!changed || !looped) {
		time.Sleep(16 * time.Millisecond)
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
		at := live.Position()
		changed = changed || tt.Image().RGBAAt(80, 45) != first
		looped = looped || at+500*time.Millisecond < previous
		previous = at
		if p.Err() != nil {
			t.Fatal(p.Err())
		}
		if p.bitmap != bitmap {
			t.Fatal("created a new bitmap while playing")
		}
	}
	if !changed || !looped {
		t.Fatalf("picture changed=%v looped=%v", changed, looped)
	}
	pl := players{vp: p, live: live}
	pl.pause()
	tt.Frame()
	frozen := tt.Image().RGBAAt(80, 45)
	// Looping seeks and their last decoded picture complete asynchronously after Pause.
	stableSince := time.Now()
	end = time.Now().Add(time.Second)
	for time.Now().Before(end) && (live.Seeking() || time.Since(stableSince) < 100*time.Millisecond) {
		time.Sleep(10 * time.Millisecond)
		tt.Advance(10 * time.Millisecond)
		tt.Frame()
		if picture := tt.Image().RGBAAt(80, 45); picture != frozen || live.Seeking() {
			frozen, stableSince = picture, time.Now()
		}
	}
	if live.Seeking() || time.Since(stableSince) < 100*time.Millisecond {
		t.Fatal("paused picture did not settle after the loop")
	}
	time.Sleep(100 * time.Millisecond)
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	if p.Playing() || tt.Image().RGBAAt(80, 45) != frozen {
		t.Fatal("paused picture kept moving")
	}
	pl.play(false)
	if !p.Playing() {
		t.Fatal("player did not resume")
	}
}

type liveEndEngine struct {
	*ui.VideoPlayer
	ended bool
}

func (e *liveEndEngine) Ended() bool { return e.ended }

func TestStreamLiveEnded(t *testing.T) {
	for _, muted := range []bool{false, true} {
		vp, err := ui.NewVideoPlayer(still{})
		if err != nil {
			t.Fatal(err)
		}
		defer vp.Close()
		vp.SetMuted(muted)
		e := &liveEndEngine{VideoPlayer: vp}
		p := &streamPlayer{room: true, engine: e}
		tt := ui.NewTester(p.watch, 4, 4)
		tt.Frame()
		if err := p.Err(); err != nil {
			t.Fatal(err)
		}
		e.ended = true
		tt.Frame()
		if err := p.Err(); err != io.ErrUnexpectedEOF {
			t.Errorf("muted=%v: ended live error = %v, want unexpected EOF", muted, err)
		}
	}
}

func TestLivePictureTimeoutAfterWindowReturns(t *testing.T) {
	t.Parallel()
	vp, err := ui.NewVideoPlayer(still{})
	if err != nil {
		t.Fatal(err)
	}
	defer vp.Close()
	p := &streamPlayer{room: true, engine: vp}
	now := time.Now()
	p.watchState(now, true, false, true, 0, 0)
	now = now.Add(time.Minute) // no draws while minimized
	for i := 0; i <= 5; i++ {
		p.Play() // a feed sync during playback must not restart the timer
		p.watchState(now.Add(time.Duration(i)*time.Second), true, false, true, time.Duration(i+60)*time.Second, 0)
		if i < 5 && p.Err() != nil {
			t.Fatalf("timed out after %d visible seconds", i)
		}
	}
	if p.Err() != errLivePictureStalled {
		t.Fatalf("frozen picture with advancing audio: %v", p.Err())
	}
}

func TestStreamWatchDoesNotFailWhileAdvancingAndClearsRecoveredTimeout(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	p := &streamPlayer{}

	// Engine reports ready+buffering (e.g. Media Foundation waiting event without
	// a matching playing event), while playback position keeps advancing past 20s.
	for i := 0; i <= 50; i++ {
		now := t0.Add(time.Duration(i) * 500 * time.Millisecond)
		pos := time.Duration(i) * 500 * time.Millisecond
		p.watchState(now, true, true, true, pos, 0)
		if p.Err() != nil {
			t.Fatalf("step %d (%v): false error while position advanced: %v", i, now.Sub(t0), p.Err())
		}
	}

	// Genuine stall (position frozen while buffering for >20s) must still fail.
	stallStart := t0.Add(26 * time.Second)
	for i := 0; i <= 45; i++ {
		now := stallStart.Add(time.Duration(i) * 500 * time.Millisecond)
		p.watchState(now, true, true, true, 25*time.Second, 0)
	}
	if p.Err() != errNoPicture {
		t.Fatalf("expected errNoPicture after genuine stall, got %v", p.Err())
	}

	// Once playback resumes (not buffering, or position advances), the transient
	// timeout error must clear so the error overlay does not stay over playing video.
	p.watchState(stallStart.Add(23*time.Second), true, false, true, 26*time.Second, 0)
	if p.Err() != nil {
		t.Fatalf("expected errNoPicture to clear once playback resumed, got %v", p.Err())
	}
}

// Media Foundation waiting on a stream that stopped sending reports no
// buffering (measured on Windows 11, 2026-11-28): a video with sound whose
// position stands still fails all the same, while a muted one, which MyGo
// may hold still, does not.
func TestStreamWatchFailsAStillVideoWithSoundThatReportsNoBuffering(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 11, 28, 15, 0, 0, 0, time.UTC)
	for _, mustAdvance := range []bool{true, false} {
		p := &streamPlayer{}
		for i := 0; i <= 50; i++ {
			p.watchState(t0.Add(time.Duration(i)*500*time.Millisecond), true, false, mustAdvance, 37*time.Second, 0)
		}
		if got := p.Err() == errNoPicture; got != mustAdvance {
			t.Errorf("mustAdvance=%v: still for 25 s gave %v", mustAdvance, p.Err())
		}
	}
}

// #1617: while no window draws a video, a stream that stops sending fails, for
// the mode to open it again; one that moves, if only now and then, and one the
// computer slept through do not.
func TestStreamFailsStandingStillUnseen(t *testing.T) {
	t.Parallel()
	vp, err := ui.NewVideoPlayer(&streamFrames{})
	if err != nil {
		t.Fatal(err)
	}
	defer vp.Close()
	p := &streamPlayer{engine: vp}
	now, pos := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC), time.Duration(0)
	for i := range 90 { // a video without sound, woken every 15 s
		now = now.Add(time.Second)
		if i%15 < 2 {
			pos += time.Second
		}
		p.watchUnseen(now, pos, false)
	}
	now = now.Add(8 * time.Hour)
	p.watchUnseen(now, pos, false)
	if p.Err() != nil {
		t.Fatalf("failed as it played: %v", p.Err())
	}
	for range 31 {
		now = now.Add(time.Second)
		p.watchUnseen(now, pos, false)
	}
	if !errors.Is(p.Err(), errNoPicture) {
		t.Fatalf("still for 31 s gave %v", p.Err())
	}
	p.watchUnseen(now.Add(time.Second), pos+time.Second, false)
	if p.Err() != nil {
		t.Fatalf("playing on, it keeps %v", p.Err())
	}
}

// #310: a seek Media Foundation never confirms holds the position at its
// target while the video plays on. New pictures keep it playing: it must
// not fail as showing no picture and reopen from the start every 20 s.
func TestStreamWatchKeepsAVideoShowingNewPicturesAtAHeldPosition(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 7, 17, 28, 0, 0, time.UTC)
	p := &streamPlayer{}
	for i := 0; i <= 60; i++ {
		p.watchState(t0.Add(time.Duration(i)*500*time.Millisecond), true, false, true, 42*time.Second, uint64(15*i))
		if p.Err() != nil {
			t.Fatalf("after %v of new pictures at a held position: %v", time.Duration(i)*500*time.Millisecond, p.Err())
		}
	}
}

// stallFor has p play for d with no new picture, drawn every half second
// as the feed draws it.
func stallFor(p *streamPlayer, from time.Time, d time.Duration) {
	for at := time.Duration(0); at <= d; at += 500 * time.Millisecond {
		p.watchState(from.Add(at), false, false, true, 0, 0)
	}
}

func TestStreamLiveLoopbackTimeoutAndRecovery(t *testing.T) {
	vp, err := ui.NewVideoPlayer(still{})
	if err != nil {
		t.Fatal(err)
	}
	defer vp.Close()
	vp.SetMuted(false)
	var buf bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&buf)
	const hint = "请检查代理软件是否绕过本地回环地址（127.0.0.1）"
	p := &streamPlayer{
		room: true, engine: vp,
		unreachedFn: func() bool { return true },
		stallDiagFn: func(reason string) (string, string) {
			if reason != errNoPicture.Error() {
				t.Errorf("stall reason = %q", reason)
			}
			return "requests=1 media_requests=0 self_probe=(ok)", hint
		},
	}
	start := time.Now()
	stallFor(p, start, 5500*time.Millisecond)
	if err := p.Err(); err != nil {
		t.Fatalf("failed before 6 s: %v", err)
	}
	p.watchState(start.Add(6*time.Second), false, true, false, 0, 0)
	if err := p.Err(); !errors.Is(err, errNoPicture) || err.Error() != hint {
		t.Fatalf("expected loopback hint wrapping errNoPicture at 6 s, got %v", err)
	}
	p.watchState(start.Add(7*time.Second), false, true, false, 0, 0)
	if got := buf.String(); strings.Count(got, "player stall:") != 1 || !strings.Contains(got, "wait=6s room=true ready=false buffering=true pos=0s pictures=0 requests=1 media_requests=0 self_probe=(ok)") {
		t.Fatalf("stall log = %q", got)
	}
	p.watchState(start.Add(8*time.Second), true, false, true, time.Second, 1)
	if err := p.Err(); err != nil {
		t.Fatalf("error after first picture: %v", err)
	}
}

func TestStreamLiveMediaRequestKeepsOriginalTimeout(t *testing.T) {
	start := time.Now()
	unreached := true
	p := &streamPlayer{room: true, unreachedFn: func() bool { return unreached }}
	stallFor(p, start, 5500*time.Millisecond)
	unreached = false
	stallFor(p, start.Add(6*time.Second), 13500*time.Millisecond)
	if err := p.Err(); err != nil {
		t.Fatalf("failed before 20 s despite a media request: %v", err)
	}
	p.watchState(start.Add(20*time.Second), false, false, true, 0, 0)
	if p.Err() != errNoPicture {
		t.Fatalf("error at 20 s = %v", p.Err())
	}
}

func TestStreamStallLogOncePerEpisode(t *testing.T) {
	var buf bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&buf)
	p := &streamPlayer{}
	start := time.Now()
	stallFor(p, start, 22*time.Second)
	if !errors.Is(p.Err(), errNoPicture) || strings.Count(buf.String(), "player stall:") != 1 {
		t.Fatalf("VOD stall error=%v log=%q", p.Err(), buf.String())
	}
	p.watchState(start.Add(23*time.Second), true, false, true, time.Second, 1)
	stallFor(p, start.Add(24*time.Second), 22*time.Second)
	if strings.Count(buf.String(), "player stall:") != 2 {
		t.Fatalf("second stall log=%q", buf.String())
	}
}

type failedEngine struct {
	*ui.VideoPlayer
	err error
}

func (e failedEngine) Err() error  { return e.err }
func (e failedEngine) Ready() bool { return false }

// #772: Media Foundation failed the last DASH candidate with 0xc00d0035 and
// showed that error; 20 s later the stall timer logged "player stall" and
// replaced it with "no picture for 20 s".
func TestStreamWatchLeavesAFailedEngineError(t *testing.T) {
	vp, err := ui.NewVideoPlayer(still{})
	if err != nil {
		t.Fatal(err)
	}
	defer vp.Close()
	vp.SetMuted(false)
	vp.Play()
	var buf bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&buf)
	mfErr := errors.New("video: Media Foundation could not play the video (error 4, 0xc00d0035)")
	p := &streamPlayer{
		engine:      failedEngine{VideoPlayer: vp, err: mfErr},
		stallDiagFn: func(string) (string, string) { return "url=<test>", "" },
	}
	tt := ui.NewTester(p.watch, 4, 4)
	for range 50 {
		tt.Frame()
		tt.Advance(500 * time.Millisecond)
	}
	if err := p.Err(); err != mfErr {
		t.Fatalf("error after 25 s = %v, want the engine's", err)
	}
	if strings.Contains(buf.String(), "player stall:") {
		t.Fatalf("logged a stall for a failed engine: %q", buf.String())
	}
}

// #121: an on-demand stream that stops sending on a reused connection
// waits out timeouts past the 20 s before 重新加载 shows. The feed opens it
// again on its own after 10 s with no picture, once: a reopened stream
// that stalls as well shows 重新加载.

// #408: on a 50-150 KB/s link, actively downloading initial MP4 bytes must
// NOT be killed at 10 s by reloadStalledVideo or failed at 20 s by errNoPicture,
// while a truly dead 0-byte connection still triggers reloadStalledVideo at 10 s
// and a stream that stops receiving bytes (or hits vodSlowMaxWait) still recovers.

// 1) Dead stream (0 new bytes after initial 256 KiB preflight): reopens at 10 s.

// 2) Slow stream trickle-feeding ~64 KB/s (32 KiB every 500 ms): survives past 10 s and 25 s.

// 0..25 s

// 64 KB/s

// 3) Once the slow stream stops receiving bytes for 10 s, reloadStalledVideo fires.

// 4) Hard ceiling: even continuous bytes without any picture for 60 s triggers reload.

// 0..60 s

// #437: an audio-only VOD stream (e.g. music played in MyTV) never produces a
// video frame, so ready stays false while position advances continuously. It
// must not trigger errNoPicture at 20 s or vodStallReload at 10 s, yet a
// stalled audio-only stream or stalled VOD/live stream must still fail.

// 0..30 s

// Stalling mid-song (position stops advancing for 20 s) must still report errNoPicture.

// Resuming audio playback clears the transient errNoPicture.

// Frozen ready live room picture with advancing audio clock fails at 5 s.

// Unready live room with advancing audio clock (no video ever arrived) still fails at 20 s.
