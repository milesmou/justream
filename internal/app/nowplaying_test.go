package app

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"

	"douyin/internal/hg"
)

// fakeNowPlaying stands for the system's media controls (mygo.NowPlaying).
type fakeNowPlaying struct {
	sets      []mygo.NowPlayingInfo
	playbacks []mygo.PlaybackState
	clears    int
	handlers  map[int]func(mygo.MediaCommand, time.Duration)
	nextID    int
}

func newFakeNowPlaying() *fakeNowPlaying {
	return &fakeNowPlaying{handlers: map[int]func(mygo.MediaCommand, time.Duration){}}
}

func (f *fakeNowPlaying) Set(info mygo.NowPlayingInfo) { f.sets = append(f.sets, info) }
func (f *fakeNowPlaying) SetPlayback(s mygo.PlaybackState, _ time.Duration) {
	f.playbacks = append(f.playbacks, s)
}
func (f *fakeNowPlaying) Clear() { f.clears++ }
func (f *fakeNowPlaying) OnCommand(fn func(mygo.MediaCommand, time.Duration)) func() {
	id := f.nextID
	f.nextID++
	f.handlers[id] = fn
	return func() { delete(f.handlers, id) }
}

// press sends a media key, as the system does to each handler.
func (f *fakeNowPlaying) press(t *testing.T, cmd mygo.MediaCommand, pos time.Duration) {
	t.Helper()
	if len(f.handlers) != 1 {
		t.Fatalf("media key %v with %d command handlers, want 1", cmd, len(f.handlers))
	}
	for _, fn := range f.handlers {
		fn(cmd, pos)
	}
}

func (f *fakeNowPlaying) last(t *testing.T) mygo.NowPlayingInfo {
	t.Helper()
	if len(f.sets) == 0 {
		t.Fatal("nothing shown in the system's media controls")
	}
	return f.sets[len(f.sets)-1]
}

func hasCommands(c, want mygo.MediaCommand) bool { return c&want == want }

func TestNowPlayingHongguoEpisodes(t *testing.T) {
	const duration = 2 * time.Minute
	svc := &playerStubHGService{
		resolveFn: func(_ context.Context, epID string) (hg.Playback, error) {
			return hg.Playback{
				EpisodeID: epID, Duration: duration,
				Streams: []hg.Stream{{Definition: "720p", Codec: "h264", URL: "https://cdn.example/" + epID + ".mp4"}},
			}, nil
		},
	}
	a, tt, opened, mu := newHGPlayerTestEnv(t, svc, duration)
	host := newFakeNowPlaying()
	a.nowPlaying.host = host
	a.switchMode(modeHongguo)
	a.hgOpenPlayer(hg.Series{ID: "np-series", Title: "总裁的短剧", EpisodeCount: 2}, []hg.Episode{
		{ID: "np-1", Index: 1, Duration: duration},
		{ID: "np-2", Index: 2, Duration: duration},
	}, 0)
	hp := a.hg.player
	waitUntil(t, a, tt, "episode 1 playing", func() bool { return hp.pl.vp != nil && !hp.loading && hp.epIdx == 0 })
	tt.Frame()

	info := host.last(t)
	if info.Title != "总裁的短剧 · 第1集" || info.Album != a.modeTitle(modeHongguo) || info.Duration != duration || info.State != mygo.PlaybackPlaying {
		t.Fatalf("shown %+v", info)
	}
	if !hasCommands(info.Commands, mygo.MediaNext|mygo.MediaSeek) || info.Commands&mygo.MediaPrevious != 0 {
		t.Fatalf("first episode commands = %b", info.Commands)
	}

	host.press(t, mygo.MediaPrevious, 0) // no episode before the first
	if hp.epIdx != 0 || hp.loading {
		t.Fatalf("previous at the first episode moved: epIdx=%d loading=%v", hp.epIdx, hp.loading)
	}
	host.press(t, mygo.MediaSeek, 30*time.Second)
	mu.Lock()
	seeks := slices.Clone((*opened)[0].player.seeks)
	mu.Unlock()
	if !slices.Contains(seeks, 30*time.Second) {
		t.Fatalf("seek from the system's scrubber: seeks=%v", seeks)
	}
	host.press(t, mygo.MediaPause, 0)
	if !hp.paused {
		t.Fatal("pause key did not pause the episode")
	}

	host.press(t, mygo.MediaNext, 0)
	waitUntil(t, a, tt, "episode 2 open", func() bool { return hp.pl.vp != nil && !hp.loading && hp.epIdx == 1 })
	tt.Frame()
	info = host.last(t)
	if info.Title != "总裁的短剧 · 第2集" || !hasCommands(info.Commands, mygo.MediaPrevious) || info.Commands&mygo.MediaNext != 0 {
		t.Fatalf("after next: %+v", info)
	}
	host.press(t, mygo.MediaNext, 0) // no episode after the last
	if hp.epIdx != 1 {
		t.Fatalf("next at the last episode moved to %d", hp.epIdx)
	}
	if !hasCommands(info.Commands, mygo.MediaStop) {
		t.Fatal("system stop unavailable")
	}
	host.press(t, mygo.MediaStop, 0)
	if a.hg.player != nil || host.clears != 1 || len(host.handlers) != 0 {
		t.Fatal("stop must leave playback and release system controls")
	}
}

func TestNowPlayingArtworkFollowsCurrentVideo(t *testing.T) {
	host := newFakeNowPlaying()
	a := &app{mode: modeHongguo, posted: make(chan func(), 2)}
	a.nowPlaying.host = host
	hp := &hgPlayer{series: hg.Series{Title: "短剧"}, poster: "old"}
	a.hg = &hgApp{player: hp, stack: []*hgPage{{kind: hgPagePlayer}}}
	old := make(chan struct{})
	a.hg.img = newImages(func(url string) ([]byte, error) {
		if url == "old" {
			<-old
		}
		return trayPNG, nil
	}, a.postQuiet)
	dispatch := func() {
		t.Helper()
		select {
		case fn := <-a.posted:
			fn()
			a.syncNowPlaying()
		case <-time.After(5 * time.Second):
			t.Fatal("cover did not finish loading")
		}
	}
	a.syncNowPlaying()
	if got := host.last(t); got.Title != "短剧" || len(got.Artwork) != 0 {
		t.Fatalf("show text before slow artwork arrives: %+v", got)
	}
	hp.poster, hp.series.Title = "new", "另一部短剧"
	a.syncNowPlaying()
	dispatch()
	if got := host.last(t); got.Title != "另一部短剧" || !bytes.Equal(got.Artwork, trayPNG) {
		t.Fatal("system card missing current cover or title")
	}
	sets := len(host.sets)
	close(old)
	dispatch()
	if len(host.sets) != sets {
		t.Fatal("late cover republished an old card")
	}
	a.inTray, hp.paused = true, true
	a.syncFollowAway()
	if len(host.playbacks) == 0 || host.playbacks[len(host.playbacks)-1] != mygo.PlaybackPaused {
		t.Fatal("hidden window left the system card playing")
	}
}

func TestNowPlayingText(t *testing.T) {
	t.Parallel()
	if got := nowPlayingText(" 一\x00二\r\n三\u0085四\xff 😀 ", 240); got != "一 二 三 四 😀" {
		t.Errorf("control characters: %q", got)
	}
	for _, s := range []string{strings.Repeat("长", 3000), strings.Repeat("a😀", 500), strings.Repeat("👨‍👩‍👧", 100)} {
		got := nowPlayingText(s, nowPlayingTitleMax)
		if len(got) > nowPlayingTitleMax || len(got) < nowPlayingTitleMax-30 || !utf8.ValidString(got) || !strings.HasSuffix(got, "…") {
			t.Errorf("cut to %d bytes: %q", len(got), got)
		}
	}
}

func TestNowPlayingJumped(t *testing.T) {
	t.Parallel()
	start := time.Now()
	n := nowPlayingShown{meta: nowPlayingMeta{dur: 10 * time.Second, rate: 1}, state: mygo.PlaybackPlaying, since: start}
	at := start.Add(23 * time.Second) // twice round, and 3 s in
	for _, tc := range []struct {
		pos         time.Duration
		loops, want bool
	}{
		{3 * time.Second, true, false},
		{3 * time.Second, false, true},
		{8 * time.Second, true, true}, // sought
	} {
		if got := n.jumped(tc.pos, at, tc.loops); got != tc.want {
			t.Errorf("at %v, loops %v: jumped = %v", tc.pos, tc.loops, got)
		}
	}
}
