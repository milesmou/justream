package media

import (
	"math"
	"sync/atomic"
)

// DialogueSeries belongs to one player, never to a preloader or a global
// source ID. Meter peaks and decoded PCM use different reference scales.
type DialogueSeries struct {
	series, episode string
	levels          *episodeLevels
}

type episodeLevels struct {
	native, pcm episodeLevel
	discarded   atomic.Bool
}

type episodeLevel struct {
	reference float64
	measured  atomic.Uint64
}

// Activate binds only the selected episode. A retired decoder can still
// finish a read, but its publication cannot change the new reference.
func (s *DialogueSeries) Activate(l *Live, series, episode string) {
	if l == nil || !l.lockOpen() {
		return
	}
	defer l.mu.Unlock()
	next := &episodeLevels{}
	if series != "" && s.series == series && episode != s.episode && s.levels != nil && !s.levels.discarded.Load() {
		next.native.reference = math.Float64frombits(s.levels.native.measured.Load())
		next.pcm.reference = math.Float64frombits(s.levels.pcm.measured.Load())
	}
	s.series, s.episode, s.levels = series, episode, next
	l.episode = next
	if l.split != nil && l.split.dialogue != nil {
		l.split.dialogue.episode.Store(&next.pcm)
	}
}

// Only non-silent programme contributes. Take three seconds to qualify
// a reference, then fade the correction in over two more seconds.
func (s *dialogueScene) trim(db, seconds float64) float64 {
	if s.episode == nil || db < -38 {
		return 0
	}
	s.seconds += seconds
	s.mean += (db - s.mean) * seconds / s.seconds
	if s.seconds < 3 {
		return 0
	}
	anchor := s.mean
	ref := s.episode.reference
	if ref < 0 {
		anchor += 0.75 * (ref - anchor)
	}
	s.episode.measured.Store(math.Float64bits(anchor))
	if ref >= 0 {
		return 0
	}
	return clamp((ref-s.mean)*0.35, -0.75, 0.75) * min(1, (s.seconds-3)/2)
}
