//go:build windows

package media

import (
	"io"
	"math"
	"testing"
)

type dialogueDecoder struct {
	silentPCMDecoder
	level float32
}

func TestNativeDialogueLeveling(t *testing.T) {
	for _, user := range []float64{0.35, 1, 1.5} {
		stop := make(chan struct{})
		l := &Live{leveler: NewScalarLeveler(LoudnessMeta{}), dialogue: &nativeDialogue{},
			normEnabled: true, meterStop: stop, userVol: user}
		full := min(1, user)
		vol := l.volumeLocked()
		// The native session can report the same peak across volume changes.
		step := func(peak float64, ticks int) float64 {
			t.Helper()
			for range ticks {
				l.observeMeter(stop, peak, dialogueMeterEvery)
				if v := l.levelLocked(); v >= 0 {
					vol = v
				}
				if vol > full || vol < full*dbToLinear(-4.51) {
					t.Fatalf("user=%v volume=%v outside native range", user, vol)
				}
			}
			return linearToDB(vol / full)
		}
		if step(0.1, 20) != 0 || step(1, 1) != 0 || step(0.1, 10) != 0 {
			t.Fatal("isolated peak ducked the following line")
		}
		if step(0.8, 1) != 0 || step(0.8, 50) > -4.2 {
			t.Fatalf("unexpected attack at volume %v", vol)
		}
		if step(0, 1) > -4.2 || step(0.8, 10) > -4.2 {
			t.Fatal("one missed meter period released the compressor")
		}
		if step(0.1, 1) > -3.3 || step(0.1, 36) < -0.25 {
			t.Fatalf("quiet dialogue did not recover smoothly: %v", vol)
		}
		// Feeding the gain back into the detector makes this modest peak
		// drive the compressor to its maximum cut, especially at 35%.
		if got := step(0.4, 800); math.Abs(got) > 0.11 {
			t.Fatalf("gain depends on the slider or on its own cut: %.2f dB", got)
		}
		if got := step(math.NaN(), 1); math.IsNaN(got) || step(0.16, 50) < -0.15 {
			t.Fatal("invalid reading poisoned the envelope")
		}
		step(0.8, 40)
		if step(0, 40) < -0.2 {
			t.Fatal("silence carried attenuation into the next line")
		}
		step(0.8, 40)
		l.resetDialogueLocked()
		l.normEnabled = false
		if l.volumeLocked() != full || l.meterStop != nil {
			t.Fatal("disabled leveling must preserve user volume")
		}
		l.observeMeter(stop, 1, meterEvery)
		if l.leveler.Gain() != 1 || *l.dialogue != (nativeDialogue{}) {
			t.Fatal("a stopped meter changed the next playback")
		}
	}
}

func (d *dialogueDecoder) Close() error { return nil }

func TestDialogueMeterIsolationAndRecovery(t *testing.T) {
	// Media Foundation returns AUDCLNT_S_NO_SINGLE_PROCESS on Windows
	// even when only one player owns the session.
	if !sessionOwner(0x0889000d, 42, 42) || !sessionOwner(0, 42, 42) ||
		sessionOwner(0x0889000d, 43, 42) || sessionOwner(0x80004005, 42, 42) {
		t.Fatal("wrong audio session owner")
	}
	group := newPlaybackGroup()
	stop := make(chan struct{})
	l := &Live{group: group, meterStop: stop, userVol: 1, normEnabled: true,
		leveler: NewScalarLeveler(LoudnessMeta{}), dialogue: &nativeDialogue{}}
	other := &Live{group: group, userVol: 1}
	l.syncMeterLocked()
	for range 40 {
		l.observeMeter(stop, 1, dialogueMeterEvery)
	}
	if l.leveler.Gain() > .7 {
		t.Fatal("single active session was not metered")
	}
	other.syncMeterLocked()
	for range 50 {
		l.observeMeter(stop, 1, dialogueMeterEvery)
	}
	if group.audible.Load() != 2 || l.leveler.Gain() < .999 || *l.dialogue != (nativeDialogue{}) {
		t.Fatal("concurrent player drove the meter")
	}
	other.muted = true
	other.syncMeterLocked()
	for range 40 {
		l.observeMeter(stop, 1, dialogueMeterEvery)
	}
	l.invalidateMeter(stop)
	if l.dialogue.power != 0 || l.leveler.Gain() > .7 {
		t.Fatal("device change must discard detector without jumping to full volume")
	}
	for range 50 {
		l.releaseMeterGain(stop, dialogueMeterEvery)
	}
	if l.leveler.Gain() < .999 {
		t.Fatal("missing endpoint left playback attenuated")
	}
	l.paused = true
	l.syncMeterLocked()
	if group.audible.Load() != 0 || l.meterStop != nil {
		t.Fatal("paused player retained session ownership")
	}
}

func TestNativeDialogueAdaptiveAttack(t *testing.T) {
	run := func(lead float64) float64 {
		var d nativeDialogue
		leveler := NewScalarLeveler(LoudnessMeta{})
		for range 150 {
			d.observe(leveler, lead, dialogueMeterEvery)
		}
		for range 12 {
			before := linearToDB(leveler.Gain())
			d.observe(leveler, .5, dialogueMeterEvery)
			if math.Abs(linearToDB(leveler.Gain())-before) > 1.501 {
				t.Fatal("single meter tick moved by more than 1.5 dB")
			}
		}
		return linearToDB(leveler.Gain())
	}
	afterQuiet, steady := run(.12), run(.5)
	if afterQuiet > steady-2 || steady < -1 {
		t.Fatalf("same peak after quiet %.2f dB, sustained %.2f dB", afterQuiet, steady)
	}
}

func TestDialogueSeriesIsolation(t *testing.T) {
	var series DialogueSeries
	open := func(id, ep string) *episodeLevels {
		l := &Live{vp: endedWindowsPlayer{}, split: &splitAudio{dialogue: &dialogueAudio{}}}
		series.Activate(l, id, ep)
		if l.split.dialogue.episode.Load() != &l.episode.pcm {
			t.Fatal("selected PCM decoder did not get its own episode")
		}
		return l.episode
	}
	one := open("a", "1")
	first := dialogueScene{episode: &one.pcm}
	for range 500 {
		first.trim(-60, .02)
	}
	if one.pcm.measured.Load() != 0 {
		t.Fatal("silence established a reference")
	}
	for range 250 {
		first.trim(-24, .02)
	}
	two := open("a", "2")
	for range 500 {
		first.trim(-10, .02)
	}
	if two.native.reference != 0 || math.Abs(two.pcm.reference+24) > .001 {
		t.Fatal("late publication changed the reference or crossed meter domains")
	}
	second := dialogueScene{episode: &two.pcm}
	for i := range 260 {
		g := second.trim(-18, .02)
		if g < -.75 || g > 0 || i < 149 && g != 0 || i >= 250 && g != -.75 {
			t.Fatalf("unbounded or premature trim at %d: %v", i, g)
		}
	}
	if open("b", "1").pcm.reference != 0 {
		t.Fatal("carried a correction into another series")
	}
}

func TestDialogueHandoffUsesOnlyOutgoingCut(t *testing.T) {
	source := &dialogueDecoder{silentPCMDecoder: silentPCMDecoder{frames: sampleRate}, level: .15}
	d := &dialogueAudio{audioSource: source}
	d.setEnabled(true)
	l := &Live{dialogue: &nativeDialogue{power: 1}, normEnabled: true, leveler: NewScalarLeveler(LoudnessMeta{}), split: &splitAudio{dialogue: d}}
	l.leveler.resetGainDB(-3)
	l.handoffDialogueLocked(nil)
	buf := make([]float32, 2*sampleRate/50)
	_, _ = d.Read(buf)
	if l.leveler.Gain() != 1 || l.dialogue.power != 0 || math.Abs(float64(buf[0])-.15*dbToLinear(-3)) > .001 || buf[len(buf)-2] <= buf[0] {
		t.Fatalf("native cut was stacked or dropped: %v -> %v", buf[0], buf[len(buf)-2])
	}
	old := l.split
	l.split = nil
	l.handoffDialogueLocked(old)
	if g := l.leveler.Gain(); g <= dbToLinear(-3) || g >= 1 {
		t.Fatalf("restore lost current PCM attenuation: %g", g)
	}
	d.lastGain.Store(math.Float64bits(2))
	l.handoffDialogueLocked(old)
	if l.leveler.Gain() != 1 {
		t.Fatal("transferred PCM boost to native engine")
	}
}

func (d *dialogueDecoder) Read(buf []float32) (int, error) {
	n, err := d.silentPCMDecoder.Read(buf)
	for i := 0; i < n; i += 2 {
		buf[i], buf[i+1] = d.level, -d.level/2
	}
	return n, err
}

func TestDialogueAudioAtFullVolume(t *testing.T) {
	source := &dialogueDecoder{silentPCMDecoder: silentPCMDecoder{frames: 10 * sampleRate}}
	d := &dialogueAudio{audioSource: source}
	l := &Live{split: &splitAudio{dialogue: d}, normEnabled: true, userVol: 1, leveler: NewScalarLeveler(LoudnessMeta{})}
	if v := l.volumeLocked(); v != 1 || !d.enabled.Load() || l.meterStop != nil {
		t.Fatal("split dialogue must have one leveler and keep the user's volume")
	}
	buf := make([]float32, 2*sampleRate/50)
	read := func(value float32, blocks int) float32 {
		t.Helper()
		source.level = value
		for range blocks {
			n, err := d.Read(buf)
			if err != nil || n != len(buf) {
				t.Fatalf("read %d: %v", n, err)
			}
			for i := 0; i < n; i += 2 {
				if buf[i] < value*0.707 || buf[i] > min(1, value*2.819) || buf[i+1] != -buf[i]/2 {
					t.Fatalf("unlinked or clipped PCM: %v, %v", buf[i], buf[i+1])
				}
			}
		}
		return buf[len(buf)-2]
	}
	if read(0.001, 25) != 0.001 || read(0.15, 50) != 0.15 || read(0.03, 1) > 0.032 {
		t.Fatal("raised noise, changed normal volume or jumped at the first quiet block")
	}
	if got := read(0.03, 100); got < 0.081 || got > 0.085 {
		t.Fatalf("sustained quiet output = %v", got)
	}
	if read(0, 5) != 0 || read(0.03, 1) < 0.08 || read(1, 1) != 1 || read(0.25, 1) != 0.25 {
		t.Fatal("dialogue gap or peak recovery")
	}
	if got := read(0.5, 60); got < 0.353 || got > 0.355 {
		t.Fatalf("loud return not limited to a 3 dB cut: %v", got)
	}
	read(0.03, 50)
	if err := d.SetPosition(0); err != nil || read(0.03, 1) > 0.032 {
		t.Fatal("seek carried over boost")
	}
	l.normEnabled = false
	l.volumeLocked()
	if read(0.03, 10) != 0.03 {
		t.Fatal("disabled normalization changed the samples")
	}
	source.pos = source.frames - 1
	buf[2] = 0.77
	if n, err := d.Read(buf); n != 2 || err != io.EOF || buf[2] != 0.77 {
		t.Fatalf("short read: %d, %v", n, err)
	}
}

// Same programme levels and time windows as the Android float PCM test.
func TestDialogueEnvelopeRange(t *testing.T) {
	var envelope dialogueEnvelope
	for _, frames := range []int{240, 480, 960} {
		envelope = dialogueEnvelope{}
		play := func(level float64, seconds int) float64 {
			var gain float64
			for range seconds * 48000 / frames {
				_, gain = envelope.ramp(level*level, level, float64(frames)/48000)
			}
			return level * gain
		}
		loud, quiet, back := play(0.2, 2), play(0.03, 3), play(0.2, 2)
		if math.Abs(loud-0.1705) > 0.001 || math.Abs(quiet-0.0825) > 0.001 || math.Abs(back-0.1518) > 0.001 {
			t.Fatalf("%d frames: %v -> %v -> %v", frames, loud, quiet, back)
		}
	}
}

// The session meters after the engine's volume, so the leveler must see the
// source's peak, not the turned-down one: a stream peaking at full scale
// behind the leveler's own cut is still loud, and stays cut.
func TestRecoverSourcePeakKeepsLevelStable(t *testing.T) {
	t.Parallel()
	s := NewScalarLeveler(LoudnessMeta{})
	vol := 1.0
	for range 200 { // 10 s at the meter's 20 Hz
		vol = s.EffectiveVolume(1, true)
		s.ObservePeak(recoverSourcePeak(1.0*vol, vol), meterEvery)
	}
	want := dbToLinear(scalarGainDB(-scalarCrestDB))
	if math.Abs(linearToDB(vol/want)) > 0.5 {
		t.Errorf("settled at %.1f dB, want %.1f dB", linearToDB(vol), linearToDB(want))
	}
	// #1126: at 15% a quiet stream is lifted, and the loop settles on the
	// gain its source needs even though the session meters a tick behind
	// each volume change, as levelLocked steps it.
	const userVol, source = 0.15, 0.38 // -8.4 dBFS peaks, read as -20.4 LUFS
	s = NewScalarLeveler(LoudnessMeta{})
	applied := s.EffectiveVolume(userVol, true)
	engine, metered := applied, applied
	var peakDB float64
	for range 600 { // 30 s
		observed := source * engine // what played through last tick's volume
		engine = applied
		s.ObservePeak(recoverSourcePeak(observed, metered), meterEvery)
		if v := s.EffectiveVolume(userVol, true); math.Abs(linearToDB(v/applied)) >= 0.1 {
			applied, metered = v, v
		}
		peakDB = max(peakDB, linearToDB(applied/userVol))
	}
	wantDB := -14 - (linearToDB(source) - scalarCrestDB)
	if got := linearToDB(applied / userVol); math.Abs(got-wantDB) > 0.2 || peakDB > wantDB+0.2 {
		t.Errorf("15%% quiet stream settled at %+.2f dB (peak %+.2f), want %+.2f without overshoot", got, peakDB, wantDB)
	}
	for _, c := range []struct{ observed, vol, want float64 }{
		{0.25, 0.5, 0.5},
		{0.9, 0.3, 1},        // held at 0 dBFS so transition lag never creates phantom > 0 dBFS peaks (#464)
		{0.001, 0.005, 0},    // the volume too low to tell
		{math.NaN(), 0.5, 0}, // a meter's garbage
	} {
		if got := recoverSourcePeak(c.observed, c.vol); got != c.want {
			t.Errorf("recoverSourcePeak(%g, %g) = %g, want %g", c.observed, c.vol, got, c.want)
		}
	}
}
