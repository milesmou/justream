package app

import (
	"context"
	"time"

	"douyin/internal/media"
)

type sourceAudioPlayer struct {
	music *media.Music
}

func (p *sourceAudioPlayer) Play()                   { p.music.Play() }
func (p *sourceAudioPlayer) Pause()                  { p.music.Pause() }
func (p *sourceAudioPlayer) Playing() bool           { return p.music.Playing() }
func (p *sourceAudioPlayer) Close()                  { p.music.Close() }
func (p *sourceAudioPlayer) Err() error              { return p.music.Err() }
func (p *sourceAudioPlayer) Size() (int, int)        { return 0, 0 }
func (p *sourceAudioPlayer) Position() time.Duration { return p.music.Position() }
func (p *sourceAudioPlayer) Duration() time.Duration { return p.music.Duration() }
func (p *sourceAudioPlayer) Seek(pos time.Duration)  { p.music.Seek(pos) }
func (p *sourceAudioPlayer) SetVolume(volume float64) {
	p.music.SetVolume(volume)
}
func (p *sourceAudioPlayer) SetMuted(muted bool)      { p.music.SetMuted(muted) }
func (p *sourceAudioPlayer) SetSpeed(speed float64)   { p.music.SetSpeed(speed) }
func (p *sourceAudioPlayer) SetLoudnessNorm(on bool)  { p.music.SetLoudnessNorm(on) }
func (p *sourceAudioPlayer) Ended() bool              { return p.music.Ended() }

func openSourceAudioPlayers(ctx context.Context, rawURL string, live bool, opts media.StreamOptions) (players, error) {
	opts.LoudnessNorm = loudnessNormNow.Load()
	var (
		music *media.Music
		err   error
	)
	if live {
		music, err = media.OpenLiveAudio(ctx, rawURL, opts)
	} else {
		music, err = media.OpenAudio(ctx, rawURL, opts)
	}
	if err != nil {
		return players{}, err
	}
	if ctx.Err() != nil {
		music.Close()
		return players{}, ctx.Err()
	}
	music.Pause()
	return players{vp: &sourceAudioPlayer{music: music}}, nil
}
