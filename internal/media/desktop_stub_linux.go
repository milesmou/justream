//go:build linux && !android && !headless

// Desktop Linux is not a JuStream release target; this stub keeps Linux CI
// (go vet and go test -short ./internal/...) compiling without a GStreamer backend.
package media

import (
	"context"
	"errors"
	"image"
	"time"

	"github.com/egoist/mygo/ui"
)

const NativeAvailable = false

var ErrNoSystemPlayer = errors.New("media: desktop Linux playback is not supported")

var PreferH264 = true

const (
	fragStartBack = 3000 // ms
	fragStartHold = 0    // ms
)

func SupportsHEVCHardware() bool { return false }
func SupportsAV1Hardware() bool  { return false }

type WarmVideo struct {
	done chan struct{}
	err  error
}

func PreloadVideo(source string, headers map[string]string) *WarmVideo { return nil }
func PreloadStream(ctx context.Context, source string, opts StreamOptions) *WarmVideo {
	return nil
}
func (w *WarmVideo) Close() {}
func (w *WarmVideo) OpenContext(ctx context.Context, _ bool) (*Live, error) {
	return nil, ErrNoSystemPlayer
}

type Live struct {
	route         *proxyRoute
	subtitleInput subtitleLocation
}

func OpenLiveWithOptions(ctx context.Context, source string, opts StreamOptions) (*Live, error) {
	return nil, ErrNoSystemPlayer
}
func OpenNative(ctx context.Context, source string, headers map[string]string, vod bool) (*Live, error) {
	return nil, ErrNoSystemPlayer
}
func OpenVideo(ctx context.Context, source string, headers map[string]string) (*Live, error) {
	return nil, ErrNoSystemPlayer
}
func OpenVideoWithOptions(ctx context.Context, source string, opts StreamOptions) (*Live, error) {
	return nil, ErrNoSystemPlayer
}
func OpenNativeWithOptions(ctx context.Context, source string, opts StreamOptions, vod bool) (*Live, error) {
	return nil, ErrNoSystemPlayer
}

func (l *Live) BytesProgress() (int64, time.Time) { return 0, time.Time{} }
func (l *Live) loopbackRoute() *proxyRoute {
	if l == nil {
		return nil
	}
	return l.route
}
func (l *Live) LoopbackMediaUnreached() bool                     { return false }
func (l *Live) LoopbackStallDiagnostic(string) (string, string)  { return "", "" }
func (l *Live) SourcePlayer() *SourcePlayer                      { return nil }
func (l *Live) UsedSourceReader() bool                           { return false }
func (l *Live) IsLiveStream() bool                               { return false }
func (l *Live) Player() *ui.VideoPlayer                          { return nil }
func (l *Live) Sync()                                            {}
func (l *Live) Position() time.Duration                          { return 0 }
func (l *Live) Duration() time.Duration                          { return 0 }
func (l *Live) Play()                                            {}
func (l *Live) Pause()                                           {}
func (l *Live) SetSpeed(float64)                                 {}
func (l *Live) SetMuted(bool)                                    {}
func (l *Live) SetVolume(float64)                                {}
func (l *Live) SetLoudnessNorm(bool)                             {}
func (l *Live) SetLoudnessMeta(LoudnessMeta)                     {}
func (l *Live) Seeking() bool                                    { return false }
func (l *Live) Seek(time.Duration)                               {}
func (l *Live) Rewind() error                                    { return ErrNoSystemPlayer }
func (l *Live) Frame() (ui.VideoFrame, error)                    { return ui.VideoFrame{}, ErrNoSystemPlayer }
func (l *Live) SetLoop(bool)                                     {}
func (l *Live) Next() (ui.VideoFrame, error)                     { return ui.VideoFrame{}, ErrNoSystemPlayer }
func (l *Live) WaitReady() (int, int, error)                     { return 0, 0, ErrNoSystemPlayer }
func (l *Live) UntilEnd() time.Duration                          { return 0 }
func (l *Live) UsePixels() error                                 { return nil }
func (l *Live) Snapshot() (*image.RGBA, error)                   { return nil, ErrNoSystemPlayer }
func (l *Live) Close() error                                     { return nil }
func (l *Live) NewLayer() (*Layer, error)                        { return nil, ErrNoSystemPlayer }

type Layer struct{}

func (l *Layer) PlaceIn(window uintptr, picture, clip ui.Rect, cover bool, radius float32, turns int) error {
	return ErrNoSystemPlayer
}
func (l *Layer) Ready() bool                   { return false }
func (l *Layer) Hidden() bool                  { return false }
func (l *Layer) VisibleIn(window uintptr) bool { return false }
func (l *Layer) Hide(window uintptr)           {}
func (l *Layer) Close()                        {}

type Music struct{}

func OpenAudio(ctx context.Context, source string, opts StreamOptions) (*Music, error) {
	return nil, ErrNoSystemPlayer
}
func OpenLiveAudio(ctx context.Context, source string, opts StreamOptions) (*Music, error) {
	return nil, ErrNoSystemPlayer
}
func (m *Music) Play()                   {}
func (m *Music) Pause()                  {}
func (m *Music) SetMuted(bool)           {}
func (m *Music) SetVolume(float64)       {}
func (m *Music) SetLoudnessNorm(bool)    {}
func (m *Music) Position() time.Duration { return 0 }
func (m *Music) Duration() time.Duration { return 0 }
func (m *Music) Playing() bool           { return false }
func (m *Music) Seek(time.Duration)      {}
func (m *Music) SetSpeed(float64)        {}
func (m *Music) Ended() bool             { return false }
func (m *Music) Err() error              { return nil }
func (m *Music) Close()                  {}
