//go:build darwin && !headless

package media

import (
	"encoding/binary"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"
)

// writeToneWAV writes secs of a 440 Hz stereo tone, 16-bit 44.1 kHz.
func writeToneWAV(t *testing.T, path string, secs float64) {
	t.Helper()
	const rate = 44100
	n := int(secs * rate)
	data := make([]byte, 44+n*4)
	copy(data, "RIFF")
	binary.LittleEndian.PutUint32(data[4:], uint32(36+n*4))
	copy(data[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(data[16:], 16)
	binary.LittleEndian.PutUint16(data[20:], 1)
	binary.LittleEndian.PutUint16(data[22:], 2)
	binary.LittleEndian.PutUint32(data[24:], rate)
	binary.LittleEndian.PutUint32(data[28:], rate*4)
	binary.LittleEndian.PutUint16(data[32:], 4)
	binary.LittleEndian.PutUint16(data[34:], 16)
	copy(data[36:], "data")
	binary.LittleEndian.PutUint32(data[40:], uint32(n*4))
	for i := range n {
		v := int16(8000 * math.Sin(2*math.Pi*440*float64(i)/rate))
		binary.LittleEndian.PutUint16(data[44+i*4:], uint16(v))
		binary.LittleEndian.PutUint16(data[46+i*4:], uint16(v))
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// musicServer serves dir as Douyin's CDN serves music: by Range, and only
// with the page's Referer; an extensionless name goes as audio/mp4.
func musicServer(t *testing.T, dir string) *httptest.Server {
	files := http.FileServer(http.Dir(dir))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Referer") != "https://example.com/" {
			http.Error(w, "no referer", http.StatusForbidden)
			return
		}
		if filepath.Ext(r.URL.Path) == "" {
			w.Header().Set("Content-Type", "audio/mp4")
		}
		files.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

var musicOpts = StreamOptions{Headers: map[string]string{"Referer": "https://example.com/"}}

// Without the Referer the CDN refuses it: OpenAudio says so rather than
// waiting the whole of its bound.
func TestAudioRefusedFails(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeToneWAV(t, filepath.Join(dir, "tone.wav"), 1)
	srv := musicServer(t, dir)
	start := time.Now()
	if m, err := OpenAudio(t.Context(), srv.URL+"/tone.wav", StreamOptions{}); err == nil {
		m.Close()
		t.Fatal("opened audio the server refused")
	}
	if took := time.Since(start); took >= musicReadyWait {
		t.Fatalf("failed after %v", took)
	}
}

func TestOpenAudioEndsWithoutLoopAndResumesAfterSeek(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeToneWAV(t, filepath.Join(dir, "clip.wav"), 0.6)
	srv := musicServer(t, dir)

	m, err := OpenAudio(t.Context(), srv.URL+"/clip.wav", musicOpts)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()

	if m.Ended() || m.Playing() {
		t.Fatalf("initial state: ended=%v playing=%v", m.Ended(), m.Playing())
	}
	m.SetMuted(true)
	m.SetSpeed(2.5)
	m.Play()

	waitEnded := func() bool {
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if m.Ended() {
				return true
			}
			time.Sleep(25 * time.Millisecond)
		}
		return false
	}
	if !waitEnded() {
		t.Fatalf("OpenAudio did not reach Ended(); pos=%v dur=%v err=%v", m.Position(), m.Duration(), m.Err())
	}
	if m.Playing() {
		t.Fatal("expected paused once non-looping audio reached EOF")
	}

	m.Seek(100 * time.Millisecond)
	if m.Ended() {
		t.Fatal("Seek did not clear Ended()")
	}
	m.Play()
	if !waitEnded() {
		t.Fatalf("OpenAudio did not reach Ended() after Seek+Play; pos=%v dur=%v err=%v", m.Position(), m.Duration(), m.Err())
	}
}

// OpenAudio hands back music that sounds once played, as it does on Linux and
// Windows: callers such as Fanqie's chapter reader only set the volume.
func TestOpenAudioComesBackUnmuted(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeToneWAV(t, filepath.Join(dir, "clip.wav"), 0.6)
	srv := musicServer(t, dir)

	m, err := OpenAudio(t.Context(), srv.URL+"/clip.wav", musicOpts)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if objc.Send[bool](m.l.player, sel("isMuted")) {
		t.Fatal("OpenAudio returned a muted player; Play would advance silently")
	}
}

func TestOpenLiveAudioSkipsVODPreflightAndInfersExtension(t *testing.T) {
	t.Parallel()
	var sawRange bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "" {
			sawRange = true
		}
		switch r.URL.Path {
		case "/live/mp3":
			w.Header().Set("Content-Type", "audio/mpeg")
			_, _ = w.Write([]byte{0xff, 0xfb, 0x90, 0x00, 0x00, 0x00, 0x00, 0x00})
		case "/live/aac":
			w.Header().Set("Content-Type", "audio/aacp")
			_, _ = w.Write([]byte{0xff, 0xf1, 0x50, 0x80, 0x02, 0x1f, 0xfc})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	uMP3, relMP3, err := localProxy.registerOptions(t.Context(), srv.URL+"/live/mp3", StreamOptions{Client: srv.Client()}, false)
	if err != nil {
		t.Fatalf("registerOptions live mp3: %v", err)
	}
	relMP3()
	if got := urlExt(uMP3, ""); got != ".mp3" {
		t.Fatalf("live extensionless audio/mpeg proxy URL = %q (ext %q), want .mp3", uMP3, got)
	}

	uAAC, relAAC, err := localProxy.registerOptions(t.Context(), srv.URL+"/live/aac", StreamOptions{Client: srv.Client()}, false)
	if err != nil {
		t.Fatalf("registerOptions live aac: %v", err)
	}
	relAAC()
	if got := urlExt(uAAC, ""); got != ".aac" {
		t.Fatalf("live extensionless audio/aacp proxy URL = %q (ext %q), want .aac", uAAC, got)
	}
	if sawRange {
		t.Fatal("live audio preflight unexpectedly sent Range header")
	}

	dir := t.TempDir()
	writeToneWAV(t, filepath.Join(dir, "live.wav"), 1.5)
	wavSrv := musicServer(t, dir)
	opts := StreamOptions{Headers: musicOpts.Headers, Client: wavSrv.Client()}
	m, err := OpenLiveAudio(t.Context(), wavSrv.URL+"/live.wav", opts)
	if err != nil {
		t.Fatalf("OpenLiveAudio: %v", err)
	}
	defer m.Close()
	if m.Playing() {
		t.Fatal("OpenLiveAudio should return paused until Play()")
	}
	m.SetMuted(true)
	m.Play()
	if !m.Playing() {
		t.Fatal("OpenLiveAudio not playing after Play()")
	}
}
