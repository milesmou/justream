package app

import "time"

type playbackDanmaku struct {
	At   time.Duration
	Text string
}

type commentPic struct{ Thumb, Origin string }

func (p commentPic) Full() string {
	if p.Origin != "" {
		return p.Origin
	}
	return p.Thumb
}

type localSubtitleTrack struct{ Lang, Label, URL string }
