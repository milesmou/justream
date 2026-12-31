//go:build windows

package media

import (
	"errors"
	"math"
	"os"
	"runtime"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Loudness levelling on Windows (issue #21): Media Foundation's engine plays
// its sound itself, so ScalarLeveler drives its volume. Without LoudnessMeta
// the leveler follows the peaks WASAPI meters on this process's audio session.

// SetLoudnessNorm turns loudness levelling on or off.
func (l *Live) SetLoudnessNorm(enabled bool) {
	if !l.lockOpen() {
		return
	}
	l.normEnabled = enabled
	if !enabled {
		l.resetDialogueLocked()
		if l.episode != nil {
			l.episode.discarded.Store(true)
			l.episode = nil
			if l.split != nil && l.split.dialogue != nil {
				l.split.dialogue.episode.Store(nil)
			}
		}
	}
	vol := l.volumeLocked()
	vp := l.unlockPinned()
	defer l.unpin()
	vp.SetVolume(vol)
}

// SetLoudnessMeta adopts the stream's loudness learnt after it opened.
func (l *Live) SetLoudnessMeta(meta LoudnessMeta) {
	if !l.lockOpen() {
		return
	}
	if l.dialogue != nil && l.meta.Valid && !meta.Valid {
		*l.dialogue = nativeDialogue{}
		l.leveler.Reset(meta)
	}
	l.meta = meta
	l.leveler.SetMeta(meta)
	vol := l.volumeLocked()
	vp := l.unlockPinned()
	defer l.unpin()
	vp.SetVolume(vol)
}

// volumeLocked returns the user's volume, levelled when levelling is on,
// for the caller to hand the engine once mu is unlocked (Live). It gives the
// split sound its volume and starts or stops the meter to match.
func (l *Live) volumeLocked() float64 {
	pcm := l.split != nil && l.split.dialogue != nil && !l.meta.Valid
	if l.split != nil && l.split.dialogue != nil {
		l.split.dialogue.setEnabled(l.normEnabled && !l.meta.Valid)
	}
	// Ignore any gain the native peak meter accumulated before the handoff.
	l.appliedVol = l.effectiveVolumeLocked(l.normEnabled && !pcm)
	engVol := min(1, l.appliedVol)
	if l.split != nil && l.split.p != nil {
		l.split.p.SetVolume(l.splitVolumeLocked())
	}
	l.syncMeterLocked()
	if l.muted {
		// Not SetMuted: MyGo takes a muted video for a moving background, and
		// holds it still out of sight or with animations off (#595, #1381).
		return 0
	}
	return engVol
}

func (l *Live) effectiveVolumeLocked(enabled bool) float64 {
	user := l.userVol
	if enabled && l.dialogue != nil && l.split == nil && !l.meta.Valid {
		// The native engine caps its input at 1 even for a boosted slider.
		user = min(user, 1)
	}
	return l.leveler.EffectiveVolume(user, enabled)
}

// splitVolumeLocked is the volume of the split sound, which mygo/audio plays
// apart from the engine's mute.
func (l *Live) splitVolumeLocked() float64 {
	if l.muted {
		return 0
	}
	return l.appliedVol
}

// levelLocked, from Sync on the thread that shows the player, returns what
// the meter moved the leveler to, for the engine, once it moved 0.1 dB or
// more; -1 otherwise.
func (l *Live) levelLocked() float64 {
	if l.split != nil && l.split.dialogue != nil && !l.meta.Valid {
		return -1
	}
	v := l.effectiveVolumeLocked(true)
	if v != l.appliedVol && (v == 0 || l.appliedVol == 0 || v == min(1, l.userVol) || math.Abs(linearToDB(v/l.appliedVol)) >= 0.1) {
		return l.volumeLocked()
	}
	return -1
}

// Media Engine cannot lift a quiet passage at full volume. Compress the
// louder passages instead, using the mean square of the session's peak
// readings. This is an envelope, not a measurement of integrated LUFS.
type nativeDialogue struct {
	power          float64
	last, previous float64
	scene          dialogueScene
}

func (d *nativeDialogue) observe(leveler *ScalarLeveler, peak float64, dt time.Duration) {
	// Bound the influence of the first sample after a blocked meter.
	dt = min(dt, 2*dialogueMeterEvery)
	if dt <= 0 || math.IsNaN(peak) || math.IsInf(peak, 0) {
		return
	}
	peak = clamp(peak, 0, 1)
	// A single transient or a missing meter period must not change the
	// level of the following line. Take the median of three readings.
	median := clamp(peak, min(d.last, d.previous), max(d.last, d.previous))
	d.previous, d.last = d.last, peak
	d.power += (median*median - d.power) * (1 - math.Exp(-dt.Seconds()/0.030))
	db := 10 * math.Log10(max(d.power, 1e-10))
	delta := d.scene.update(db, dt.Seconds())
	// A loud onset after quiet dialogue merits more attenuation than
	// the same peak in steady sound. Never boost the native engine.
	cut := 0.85*(db+6.5) + 0.65*max(0, delta-2)
	target := clamp(d.scene.trim(db, dt.Seconds())-cut, -4.5, 0)
	current := linearToDB(leveler.Gain())
	next := smoothDB(current, target, dt.Seconds(), 0.030, 0.060)
	step := 75 * dt.Seconds()
	leveler.resetGainDB(clamp(next, current-step, current+step))
}

// Track the local centre in dB. Silence must not pull the detector down
// and turn the first line after a pause into a loud event.
type dialogueScene struct {
	db            float64
	ready         bool
	episode       *episodeLevel
	mean, seconds float64
}

func (s *dialogueScene) update(db, seconds float64) float64 {
	if db < -38 {
		return 0
	}
	if !s.ready {
		s.db, s.ready = db, true
	}
	s.db += (db - s.db) * (1 - math.Exp(-seconds/3))
	return db - s.db
}

func (l *Live) resetDialogueLocked() {
	if l.dialogue != nil && !l.meta.Valid {
		*l.dialogue = nativeDialogue{}
		l.leveler.Reset(LoudnessMeta{})
	}
}

// syncMeterLocked runs the meter only while it has something to learn: a
// levelled stream playing aloud whose loudness is not known.
func (l *Live) syncMeterLocked() {
	// Two Media Engines may share a single Windows session. Count active
	// players even when the other one doesn't use normalization.
	audible := !l.paused && !l.muted && !l.closed && l.userVol > 0
	if l.group != nil && l.audible != audible {
		l.audible = audible
		if audible {
			l.group.audible.Add(1)
		} else {
			l.group.audible.Add(-1)
		}
	}
	want := audible && l.normEnabled && !l.meta.Valid &&
		(l.split == nil || l.split.dialogue == nil)
	switch {
	case want && l.meterStop == nil:
		stop := make(chan struct{})
		l.meterStop = stop
		playback.jobs.Go(func() { l.runMeter(stop) })
	case !want && l.meterStop != nil:
		close(l.meterStop)
		l.meterStop = nil
		if !audible {
			l.resetDialogueLocked()
		}
	}
}

// dialogueAudio works before time stretching and user volume. Only the
// decoder owns the envelope. Keep this curve in sync with TV's DialogueLeveler.
type dialogueAudio struct {
	audioSource
	enabled            atomic.Bool
	reset              atomic.Bool
	startCut, lastGain atomic.Uint64
	episode            atomic.Pointer[episodeLevel]
	envelope           dialogueEnvelope
}

func (d *dialogueAudio) setEnabled(on bool) {
	if !on {
		d.startCut.Store(0)
		d.lastGain.Store(0)
		d.reset.Store(true)
	}
	d.enabled.Store(on)
}

// On a decoder change only the outgoing attenuation can bridge the cut.
// Discard its detector and never transfer a PCM boost to Media Engine.
func (l *Live) handoffDialogueLocked(old *splitAudio) {
	if l.dialogue == nil || l.meta.Valid {
		return
	}
	gain := l.leveler.Gain()
	if old != nil && old.dialogue != nil {
		gain = math.Float64frombits(old.dialogue.lastGain.Load())
	}
	l.resetDialogueLocked()
	if l.split != nil && l.split.dialogue != nil && l.episode != nil {
		l.split.dialogue.episode.Store(&l.episode.pcm)
	}
	if !l.normEnabled || l.muted || l.paused || !(gain > 0 && gain < 1) {
		return
	}
	if l.split != nil && l.split.dialogue != nil {
		l.split.dialogue.startCut.Store(math.Float64bits(gain))
	} else if l.split == nil {
		l.leveler.resetGainDB(linearToDB(gain))
	}
}

type dialogueEnvelope struct {
	power, gainDB, last float64
	gap                 float64
	scene               dialogueScene
}

// Use a shared gain for all channels. Keep the slow gain separate from
// the peak limit so one transient cannot reset a quiet passage.
func (e *dialogueEnvelope) ramp(power, peak, seconds float64) (float64, float64) {
	if e.last == 0 {
		e.last = 1
	}
	const noisePower = 0.005 * 0.005
	// Start the envelope at the incoming level after silence. Ramping
	// the detector from zero would boost the first normal syllable.
	if e.power < noisePower {
		e.power = power
	}
	e.power += (power - e.power) * (1 - math.Exp(-seconds/0.035))
	db := 10 * math.Log10(max(e.power, 1e-10))
	// Lift weak lines more than we cut loud ones. The gate keeps the
	// noise floor from requesting additional gain between words.
	gate := clamp((db+48)/10, 0, 1)
	delta := e.scene.update(db, seconds)
	lift := (-19.5-db)*0.75 + 0.25*max(0, -delta-4)
	cut := min(1.5, (db+16.5)*0.55) + 0.40*max(0, delta-3)
	target := clamp(gate*clamp(lift, 0, 9)-max(0, cut)+e.scene.trim(db, seconds), -3, 9)
	if power < noisePower {
		// Hold across short gaps, then decay toward unity in silence.
		e.gap += seconds
		if e.gap > 0.1 {
			e.gainDB *= math.Exp(-seconds / 0.4)
		}
	} else {
		e.gap = 0
		e.gainDB = smoothDB(e.gainDB, target, seconds, 0.035, 0.120)
	}
	// Reserve 1 dB of peak headroom when lifting. Drop the boost
	// immediately on a loud return and ease back after the transient.
	limit := max(1, min(LoudnessLimiterCeiling/max(peak, 1e-5), 0.14/math.Sqrt(max(power, 1e-10))))
	from := min(e.last, limit)
	e.last = min(dbToLinear(e.gainDB), limit, from*math.Exp(2.4*seconds))
	return from, e.last
}

func (d *dialogueAudio) SetPosition(frame int64) error {
	d.envelope = dialogueEnvelope{}
	d.lastGain.Store(0)
	return d.audioSource.SetPosition(frame)
}

func (d *dialogueAudio) Read(buf []float32) (int, error) {
	n, err := d.audioSource.Read(buf)
	if !d.enabled.Load() {
		d.envelope = dialogueEnvelope{}
		return n, err
	}
	if d.reset.Swap(false) {
		d.envelope = dialogueEnvelope{}
	}
	if n > 0 {
		if gain := math.Float64frombits(d.startCut.Swap(0)); gain > 0 {
			d.envelope = dialogueEnvelope{gainDB: linearToDB(gain), last: gain}
		}
	}
	ch, rate := d.Channels(), d.SampleRate()
	d.envelope.scene.episode = d.episode.Load()
	if ch <= 0 || rate <= 0 {
		return n, err
	}
	pcm := buf[:n]
	for len(pcm) >= ch {
		frames := min(len(pcm)/ch, max(1, rate/50))
		block := pcm[:frames*ch]
		var energy, peak float64
		for _, v := range block {
			x := finitePCM(v)
			energy += x * x
			peak = max(peak, math.Abs(x))
		}
		from, to := d.envelope.ramp(energy/float64(len(block)), peak, float64(frames)/float64(rate))
		step := (to - from) / float64(frames)
		for i := range frames {
			scale := from + step*float64(i+1)
			for j := range ch {
				k := i*ch + j
				block[k] = float32(clamp(finitePCM(block[k])*scale, -1, 1))
			}
		}
		pcm = pcm[len(block):]
	}
	d.lastGain.Store(math.Float64bits(d.envelope.last))
	return n, err
}

const (
	dialogueMeterEvery = 20 * time.Millisecond
	meterEvery         = 50 * time.Millisecond
	meterRetryFirst    = 250 * time.Millisecond
	meterRetryMax      = 2 * time.Second
	meterRefresh       = time.Second
)

// runMeter feeds the leveler the session's peak until stop
// closes. Media Foundation makes the session only once sound starts, so the
// meter looks for it again with backoff. A retired endpoint can keep
// returning successful reads, so re-enumerate even on success.
func (l *Live) runMeter(stop <-chan struct{}) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if hr, _, _ := procCoInitializeEx.Call(0, 0); hr == 0 || hr == 1 { // COINIT_MULTITHREADED: S_OK or S_FALSE
		defer procCoUninitialize.Call()
	}
	var binding sessionMeter
	defer binding.close()
	interval := meterEvery
	if l.dialogue != nil {
		interval = dialogueMeterEvery
	}
	tick := time.NewTicker(interval)
	defer tick.Stop()
	last := time.Now()
	var retryAt time.Time
	backoff := meterRetryFirst
	for {
		select {
		case <-stop:
			return
		case now := <-tick.C:
			dt := now.Sub(last)
			last = now
			if !now.Before(retryAt) {
				next, err := activeSessionMeter(uint32(os.Getpid()))
				if binding.id != next.id {
					l.invalidateMeter(stop)
				}
				binding.close()
				binding = next
				if err != nil {
					retryAt, backoff = now.Add(backoff), min(2*backoff, meterRetryMax)
				} else {
					retryAt, backoff = now.Add(meterRefresh), meterRetryFirst
				}
			}
			if binding.meter == 0 {
				l.releaseMeterGain(stop, dt)
				continue
			}
			var peak float32
			if hr := mfCall(binding.meter, vtGetPeakValue, uintptr(unsafe.Pointer(&peak))); mfFailed(hr) {
				binding.close()
				l.invalidateMeter(stop)
				retryAt = now.Add(meterRetryFirst)
				continue
			}
			l.observeMeter(stop, float64(peak), dt)
		}
	}
}

func (l *Live) invalidateMeter(stop <-chan struct{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.meterStop == stop && l.dialogue != nil {
		*l.dialogue = nativeDialogue{}
	}
}

func (l *Live) releaseMeterGain(stop <-chan struct{}, dt time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.meterStop == stop {
		l.leveler.observe(0, min(dt, 2*meterEvery), 0.12, 0.12)
	}
}

func (l *Live) observeMeter(stop <-chan struct{}, peak float64, dt time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	// Ignore a sample still in flight when playback switched to split PCM,
	// adopted metadata, paused or turned leveling off.
	if l.meterStop != stop || l.seeking || l.hasPending {
		return
	}
	if l.group != nil && l.group.audible.Load() > 1 {
		if l.dialogue != nil {
			*l.dialogue = nativeDialogue{}
		}
		l.leveler.observe(0, min(dt, 2*meterEvery), 0.12, 0.12)
		return
	}
	if l.dialogue != nil && l.split == nil {
		if l.episode != nil {
			l.dialogue.scene.episode = &l.episode.native
		}
		// On the native Media Engine path the session meter can precede
		// player gain. Dividing by our own cut would feed it back into
		// the compressor and make ordinary lines progressively quieter.
		l.dialogue.observe(l.leveler, peak, dt)
	} else {
		l.leveler.ObservePeak(recoverSourcePeak(peak, l.appliedVol), dt)
	}
}

// recoverSourcePeak is the stream's peak before the volume, from the peak
// the session meters after it. It returns 0, which the leveler takes for
// silence, when the volume is too low to tell, and clamps to 0 dBFS (1.0)
// so volume-transition lag or concurrent process audio cannot synthesize
// phantom > 0 dBFS spikes (#464).
func recoverSourcePeak(observedPeak, appliedVol float64) float64 {
	if math.IsNaN(observedPeak) || observedPeak <= 0 || math.IsNaN(appliedVol) || appliedVol < 0.01 {
		return 0
	}
	return min(observedPeak/appliedVol, 1)
}

// Verified against the Windows SDK's mmdeviceapi.h, audiopolicy.h and
// endpointvolume.h.
var (
	procCoCreateInstance = dllOle32.NewProc("CoCreateInstance")

	clsidMMDeviceEnumerator   = mfGUID{0xbcde0395, 0xe52f, 0x467c, [8]byte{0x8e, 0x3d, 0xc4, 0x57, 0x92, 0x91, 0x69, 0x2e}}
	iidIMMDeviceEnumerator    = mfGUID{0xa95664d2, 0x9614, 0x4f35, [8]byte{0xa7, 0x46, 0xde, 0x8d, 0xb6, 0x36, 0x17, 0xe6}}
	iidIAudioSessionManager2  = mfGUID{0x77aa99a0, 0x1bd6, 0x484f, [8]byte{0x8b, 0xc7, 0x2c, 0x65, 0x4c, 0x9a, 0x9b, 0x6f}}
	iidIAudioSessionControl2  = mfGUID{0xbfb7ff88, 0x7239, 0x4fc9, [8]byte{0x8f, 0xa2, 0x07, 0xc9, 0x50, 0xbe, 0x9c, 0x6d}}
	iidIAudioMeterInformation = mfGUID{0xc02216f6, 0x8c67, 0x4b5b, [8]byte{0x9d, 0x00, 0xd0, 0x08, 0xe7, 0x3e, 0x00, 0x64}}
)

const (
	clsctxAll = 0x17 // CLSCTX_INPROC_SERVER | INPROC_HANDLER | LOCAL_SERVER | REMOTE_SERVER
	eRender   = 0
	eConsole  = 0

	vtQueryInterface = 0
	// IMMDeviceEnumerator
	vtGetDefaultAudioEndpoint = 4
	// IMMDevice
	vtActivate = 3
	// IAudioSessionManager2 (IAudioSessionManager: 3, 4)
	vtGetSessionEnumerator = 5
	// IAudioSessionEnumerator
	vtSessionGetCount = 3
	vtGetSession      = 4
	// IAudioSessionControl2 (IAudioSessionControl: 3..11)
	vtSessionState      = 3
	vtSessionInstanceID = 13
	vtGetProcessID      = 14
	audioSessionActive  = 1
	// IAudioMeterInformation
	vtGetPeakValue = 3
)

var errNoAudioSession = errors.New("media: no audio session of this process yet")

type sessionMeter struct {
	meter uintptr
	id    string
}

func (m *sessionMeter) close() {
	mfRelease(&m.meter)
	m.id = ""
}

// A PID is insufficient to distinguish two active sessions. In that case
// bypass metering rather than letting another player drive this one's gain.
func activeSessionMeter(pid uint32) (sessionMeter, error) {
	var enum, dev, mgr, sessions uintptr
	defer mfRelease(&sessions)
	defer mfRelease(&mgr)
	defer mfRelease(&dev)
	defer mfRelease(&enum)
	if hr, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidMMDeviceEnumerator)), 0, clsctxAll,
		uintptr(unsafe.Pointer(&iidIMMDeviceEnumerator)), uintptr(unsafe.Pointer(&enum))); mfFailed(hr) {
		return sessionMeter{}, errors.New("media: no MMDeviceEnumerator")
	}
	if hr := mfCall(enum, vtGetDefaultAudioEndpoint, eRender, eConsole, uintptr(unsafe.Pointer(&dev))); mfFailed(hr) {
		return sessionMeter{}, errors.New("media: no default audio endpoint")
	}
	if hr := mfCall(dev, vtActivate, uintptr(unsafe.Pointer(&iidIAudioSessionManager2)), clsctxAll, 0, uintptr(unsafe.Pointer(&mgr))); mfFailed(hr) {
		return sessionMeter{}, errors.New("media: no audio session manager")
	}
	if hr := mfCall(mgr, vtGetSessionEnumerator, uintptr(unsafe.Pointer(&sessions))); mfFailed(hr) {
		return sessionMeter{}, errors.New("media: no audio session enumerator")
	}
	var n int32
	if hr := mfCall(sessions, vtSessionGetCount, uintptr(unsafe.Pointer(&n))); mfFailed(hr) {
		return sessionMeter{}, errors.New("media: cannot count audio sessions")
	}
	var result sessionMeter
	for i := range n {
		var ctl uintptr
		if hr := mfCall(sessions, vtGetSession, uintptr(i), uintptr(unsafe.Pointer(&ctl))); mfFailed(hr) {
			continue
		}
		candidate, match := bindSession(ctl, pid)
		mfRelease(&ctl)
		if !match {
			continue
		}
		if result.meter != 0 || candidate.meter == 0 {
			result.close()
			candidate.close()
			return sessionMeter{}, errNoAudioSession
		}
		result = candidate
	}
	if result.meter == 0 {
		return sessionMeter{}, errNoAudioSession
	}
	return result, nil
}

// Media Engine can return a nonzero success HRESULT for a session shared
// with its audio host. Require the creator PID even in that case.
func sessionOwner(hr uintptr, owner, pid uint32) bool {
	return !mfFailed(hr) && owner == pid && pid != 0
}

func bindSession(ctl uintptr, pid uint32) (sessionMeter, bool) {
	var state, owner uint32
	var ctl2 uintptr
	defer mfRelease(&ctl2)
	if mfFailed(mfCall(ctl, vtSessionState, uintptr(unsafe.Pointer(&state)))) || state != audioSessionActive ||
		mfFailed(mfCall(ctl, vtQueryInterface, uintptr(unsafe.Pointer(&iidIAudioSessionControl2)), uintptr(unsafe.Pointer(&ctl2)))) {
		return sessionMeter{}, false
	}
	hr := mfCall(ctl2, vtGetProcessID, uintptr(unsafe.Pointer(&owner)))
	if !sessionOwner(hr, owner, pid) {
		return sessionMeter{}, false
	}
	var id *uint16
	if mfFailed(mfCall(ctl2, vtSessionInstanceID, uintptr(unsafe.Pointer(&id)))) || id == nil {
		return sessionMeter{}, true
	}
	defer procCoTaskMemFree.Call(uintptr(unsafe.Pointer(id)))
	var meter uintptr
	if mfFailed(mfCall(ctl, vtQueryInterface, uintptr(unsafe.Pointer(&iidIAudioMeterInformation)), uintptr(unsafe.Pointer(&meter)))) {
		return sessionMeter{}, true
	}
	return sessionMeter{meter: meter, id: windows.UTF16PtrToString(id)}, true
}
