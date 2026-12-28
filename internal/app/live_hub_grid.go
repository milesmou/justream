package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hub"
	livepkg "douyin/internal/live"
	"douyin/internal/media"
)

var (
	iconSidebar = strokeIcon(`<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M9 4v16"/>`)
)

func newLiveCell(idx int) *liveCell {
	return &liveCell{idx: idx, volume: 1, muted: idx > 0, videoFit: "contain", danmakuOn: true}
}

type liveCell struct {
	idx int

	channelID  string
	platform   livepkg.Platform
	roomID     string
	realRoomID string
	title      string
	anchor     string
	category   string
	coverURL   string
	state      livepkg.LiveState

	plan      livepkg.StreamPlan
	hasPlan   bool
	qualityID string
	lineID    string

	pl               players
	surface          nativeSurface
	videoFit         string // "contain" or "cover"
	activeURL        string
	activeProto      string // "FLV" or "HLS"
	fallbackStage    int    // Bili line attempt index, otherwise primary FLV / H.264 / HLS
	forceFlvFallback bool   // sticky H.264 preference for current room after primary HEVC failure

	loading   bool
	loadGen   int
	cancel    context.CancelFunc
	errMsg    string
	startedAt time.Time
	healthyAt time.Time

	autoReconnects  int
	lastReconnectAt time.Time

	volume     float64
	muted      bool
	volumeRect ui.Rect
	volumeHeld bool

	paused            bool
	pausedAt          time.Time
	pauseSuspended    bool
	occludedSince     time.Time
	occludedSuspended bool

	danmakuOn   bool
	dm          dmField
	bullets     []dmBullet
	delaySec    int
	dmDelay     liveDanmakuDelayQueue
	msgSeq      uint64
	messages    []liveChatItem
	chatList    ui.ListState
	chatDraft   string
	chatBox     ui.Handle
	chatSending bool
	echoed      []string // IDs of sent messages already shown, whose push echo is dropped
	wsCancel    context.CancelFunc
	wsGen       int
	wsOnline    bool
	wsStatusTxt string

	menuOpen string     // "", "quality", "line", "volume", "dmset", "sub"
	hud      hgStageHUD // its bar's auto-hide, as the other players' bars
}

type liveStreamCand struct {
	stage int
	proto string
	url   string
}

func (cell *liveCell) hasRoom() bool {
	return cell != nil && livepkg.IsLivePlatform(cell.platform) && strings.TrimSpace(cell.roomID) != ""
}

func (cell *liveCell) isCover() bool {
	return cell != nil && cell.videoFit == "cover"
}

func (cell *liveCell) displayTitle() string {
	if cell == nil || !cell.hasRoom() {
		return ""
	}
	a := strings.TrimSpace(cell.anchor)
	t := strings.TrimSpace(cell.title)
	switch {
	case a != "" && t != "" && a != t:
		return a + " · " + t
	case a != "":
		return a
	case t != "":
		return t
	default:
		return livePlatformLabel(cell.platform) + " " + cell.roomID
	}
}

func (cell *liveCell) qualityShown() string {
	if cell == nil {
		return "画质"
	}
	for _, q := range cell.plan.Qualities {
		if q.Active && strings.TrimSpace(q.Label) != "" {
			return q.Label
		}
	}
	if len(cell.plan.Qualities) > 0 && strings.TrimSpace(cell.plan.Qualities[0].Label) != "" {
		return cell.plan.Qualities[0].Label
	}
	return "原画"
}

func (cell *liveCell) lineActive(ln livepkg.Line) bool {
	if cell.platform == livepkg.PlatformBili && cell.activeURL != "" && ln.URL != "" {
		return ln.URL == cell.activeURL
	}
	return ln.Active && cell.fallbackStage == 0
}

func (cell *liveCell) lineShown() string {
	if cell == nil {
		return "线路"
	}
	if cell.platform != livepkg.PlatformBili && cell.fallbackStage == 1 {
		return "H.264 备线"
	}
	if cell.platform != livepkg.PlatformBili && cell.fallbackStage == 2 {
		return "HLS 备线"
	}
	for _, ln := range cell.plan.Lines {
		if cell.lineActive(ln) && strings.TrimSpace(ln.Label) != "" {
			return ln.Label
		}
	}
	if len(cell.plan.Lines) > 0 && strings.TrimSpace(cell.plan.Lines[0].Label) != "" {
		return cell.plan.Lines[0].Label
	}
	return "线路"
}

func (cell *liveCell) releaseStreamOnly() {
	if cell == nil {
		return
	}
	if cell.cancel != nil {
		cell.cancel()
		cell.cancel = nil
	}
	cell.loading = false
	cell.loadGen++
	cell.surface.hide()
	cell.surface.player = nil
	cell.pl.close()
	cell.pl = players{}
	cell.healthyAt = time.Time{}
}

func (cell *liveCell) stopDanmaku() {
	if cell == nil {
		return
	}
	cell.wsGen++
	if cell.wsCancel != nil {
		cell.wsCancel()
		cell.wsCancel = nil
	}
	cell.wsOnline = false
	cell.wsStatusTxt = ""
}

func (cell *liveCell) suspendForPause() {
	if cell == nil {
		return
	}
	cell.releaseStreamOnly()
	cell.pauseSuspended = true
}

func (cell *liveCell) suspendForOcclusion() {
	if cell == nil {
		return
	}
	cell.releaseStreamOnly()
	cell.occludedSuspended = true
	cell.clearBullets()
}

func (a *app) liveResumeOccludedCell(cell *liveCell) {
	cell.occludedSuspended = false
	cell.occludedSince = time.Time{}
	if !cell.paused {
		a.liveLoadStreamForCell(cell, false)
	}
	if cell.wsCancel == nil {
		a.liveConnectDanmakuForCell(cell)
	}
}

func (l *liveApp) gridCell(i int) *liveCell {
	if l == nil || i < 0 || i >= len(l.cells) {
		return nil
	}
	return l.cells[i]
}

func (l *liveApp) focusCell(_ *liveCell) {}

func (cell *liveCell) clearBullets() {
	cell.dm = dmField{}
	cell.bullets = nil
}

func (cell *liveCell) clearRoom() {
	if cell == nil {
		return
	}
	cell.releaseStreamOnly()
	cell.stopDanmaku()
	cell.channelID = ""
	cell.platform = ""
	cell.roomID = ""
	cell.realRoomID = ""
	cell.title = ""
	cell.anchor = ""
	cell.category = ""
	cell.coverURL = ""
	cell.state = ""
	cell.plan = livepkg.StreamPlan{}
	cell.hasPlan = false
	cell.qualityID = ""
	cell.lineID = ""
	cell.activeURL = ""
	cell.activeProto = ""
	cell.fallbackStage = 0
	cell.forceFlvFallback = false
	cell.errMsg = ""
	cell.paused = false
	cell.pausedAt = time.Time{}
	cell.pauseSuspended = false
	cell.occludedSince = time.Time{}
	cell.occludedSuspended = false
	cell.clearBullets()
	cell.delaySec = 0
	cell.dmDelay.reset()
	cell.messages = nil
	cell.chatList = ui.ListState{}
	cell.chatDraft = ""
	cell.chatSending = false
	cell.echoed = nil
	cell.menuOpen = ""
}

const liveMaxVolume = media.MaxVolumeGain

func (cell *liveCell) applyVolume(gain float64, muted bool) {
	if cell == nil {
		return
	}
	effGain := gain
	if muted {
		effGain = 0
	}
	if cell.pl.live != nil {
		// MyLive streams carry no LoudnessMeta; enabling ScalarLeveler on them
		// applies a static -6 dB headroom cut that halves output volume (#386).
		cell.pl.live.SetLoudnessNorm(false)
		// MyGo holds muted videos under Reduce Motion. Silence the audio
		// with gain alone so visible rooms keep playing (#595).
		cell.pl.live.SetVolume(effGain)
		cell.pl.live.SetMuted(false)
	}
	if cp, ok := cell.pl.vp.(hgClockPlayer); ok {
		cp.SetVolume(effGain)
		cp.SetMuted(false)
	}
}

// --- Audio Routing ---

func (a *app) liveEffectiveCellMuted(l *liveApp, slotIdx int) bool {
	if l == nil || slotIdx < 0 || slotIdx >= len(l.cells) {
		return true
	}
	_, paneMuted := a.sound(modeLive)
	if paneMuted {
		return true
	}
	return l.cells[slotIdx].muted
}

func (a *app) liveEffectiveCellGain(l *liveApp, slotIdx int) (float64, bool) {
	if l == nil || slotIdx < 0 || slotIdx >= len(l.cells) {
		return 0, true
	}
	muted := a.liveEffectiveCellMuted(l, slotIdx)
	if muted {
		return 0, true
	}
	paneGain, _ := a.sound(modeLive)
	vol := max(0, min(liveMaxVolume, l.cells[slotIdx].volume))
	return paneGain * vol, false
}

func (a *app) liveGainForCell(cell *liveCell) (float64, bool) {
	return a.liveEffectiveCellGain(a.ml, cell.idx)
}

func (a *app) livePlayStream(cell *liveCell) {
	volumeNow.Store(a.loudness())
	cell.pl.vp.Play()
	cell.applyVolume(a.liveGainForCell(cell))
	if cell.pl.live != nil {
		cell.pl.live.Play()
	}
}

func (a *app) liveApplyVolume() {
	l := a.ml
	if l == nil {
		return
	}
	for i := range l.cells {
		gain, muted := a.liveEffectiveCellGain(l, i)
		l.cells[i].applyVolume(gain, muted)
	}
}

func (a *app) liveCellIsOccluded(l *liveApp, slotIdx int) bool {
	if l == nil || slotIdx < 0 || slotIdx >= len(l.cells) {
		return true
	}
	return l.modeSuspended
}

func (l *liveApp) focusedPlaySlot() int {
	return 0
}

func (a *app) livePlaying() bool {
	l := a.ml
	return l != nil && l.cells[0].hasRoom()
}

func (a *app) liveAnyCellPlaying() bool {
	l := a.ml
	if l == nil {
		return false
	}
	vp := l.cells[0].pl.vp
	return vp != nil && vp.Playing()
}

// --- Fullscreen, Danmaku, Chat, PiP & Audio Controls ---

func (a *app) liveExitFullScreen() {
	a.setFullScreen(false)
}

// liveToggleTheater is the cell bar's 网页全屏.
func (a *app) liveToggleTheater() {
	if a.tookScreen && a.win == nil {
		a.takeScreen(false)
		a.theater = true
	} else {
		a.toggleTheater()
	}
}

func (a *app) liveToggleFullScreen(slotIdx int) {
	l := a.ensureLive()
	if a.videoFull() {
		a.liveExitFullScreen()
		return
	}
	if slotIdx < 0 || slotIdx >= len(l.cells) || !l.cells[slotIdx].hasRoom() {
		return
	}
	if a.pipOn && l.pipSlot == slotIdx {
		a.liveClosePip()
	}
	a.setFullScreen(true)
}

func (l *liveApp) showsDanmaku(cell *liveCell) bool {
	return l.danmakuOn && cell.danmakuOn
}

// liveToggleCellDanmaku turns the live room's 弹幕 on or off.
func (a *app) liveToggleCellDanmaku(slotIdx int) {
	a.liveToggleDanmakuForCell(a.ensureLive().gridCell(slotIdx))
}

func (a *app) liveToggleDanmakuForCell(cell *liveCell) {
	if !cell.hasRoom() {
		return
	}
	l := a.ml
	cell.danmakuOn = !l.showsDanmaku(cell)
	if !cell.danmakuOn {
		cell.clearBullets()
	} else if !l.danmakuOn {
		a.liveSetAllDanmaku(true)
	}
}

// liveSetAllDanmaku turns live danmaku on or off, kept for the next launch (#1193).
func (a *app) liveSetAllDanmaku(on bool) {
	l := a.ensureLive()
	l.danmakuOn = on
	a.liveDanmakuOff = !on
	a.saveSettings()
	if !on {
		for _, cell := range l.cells {
			cell.clearBullets()
		}
	}
}

// liveChatFor toggles the live interaction drawer.
func (a *app) liveChatFor(_ int) {
	l := a.ensureLive()
	l.chatOpen = !l.chatOpen
}

// liveTogglePip plays the live room in 小窗, or brings it back.
func (a *app) liveTogglePip(slotIdx int) {
	l := a.ensureLive()
	if a.pipOn && l.pipSlot == slotIdx {
		a.liveClosePip()
		return
	}
	if slotIdx < 0 || slotIdx >= len(l.cells) || !l.cells[slotIdx].hasRoom() {
		return
	}
	l.pipSlot = slotIdx
	if a.pipOn {
		a.pipRatio = 0
		a.redraw()
		return
	}
	a.setPip(true)
}

// liveClosePip closes 小窗 if it plays a MyLive room.
func (a *app) liveClosePip() {
	if a.ml == nil || a.ml.pipSlot < 0 {
		return
	}
	a.ml.pipSlot = -1
	if a.pipOn {
		a.setPip(false)
	}
}

// livePipCell is the cell 小窗 plays, nil when it plays none of MyLive's.
func (a *app) livePipCell() (int, *liveCell) {
	l := a.ml
	if l == nil || !a.pipOn || a.mode != modeLive || l.pipSlot < 0 || l.pipSlot >= len(l.cells) || !l.cells[l.pipSlot].hasRoom() {
		return -1, nil
	}
	return l.pipSlot, l.cells[l.pipSlot]
}

// liveNudgeCellVolume turns the live room's sound up or down by d.
func (a *app) liveNudgeCellVolume(slotIdx int, d float64) {
	l := a.ensureLive()
	if slotIdx < 0 || slotIdx >= len(l.cells) || !l.cells[slotIdx].hasRoom() {
		return
	}
	a.liveSetCellVolume(l, slotIdx, l.cells[slotIdx].volume+d)
	a.toast = fmt.Sprintf("音量 %d%%", int(math.Round(l.cells[slotIdx].volume*100)))
}

func (a *app) liveSetCellVolume(l *liveApp, slotIdx int, volume float64) {
	a.liveSetVolumeForCell(l.cells[slotIdx], volume)
}

func (a *app) liveSetVolumeForCell(cell *liveCell, volume float64) {
	cell.volume = min(liveMaxVolume, max(0, math.Round(volume*100)/100))
	if cell.volume > 0 {
		cell.muted = false
	}
	a.liveApplyVolume()
}

// liveAuthTarget is the platform 账号 opens on: the active room's, while it
// is not signed in, else the first not signed in (liveOpenAuthDialog's "").
func (a *app) liveAuthTarget(l *liveApp) livepkg.Platform {
	if cell := l.cells[0]; cell.hasRoom() && liveHasAccount(cell.platform) && !a.livePlatformLoggedIn(l, cell.platform) {
		return cell.platform
	}
	return ""
}

func (a *app) liveToggleCellMute(slotIdx int) {
	a.liveToggleMuteForCell(a.ensureLive().gridCell(slotIdx))
}

func (a *app) liveToggleMuteForCell(cell *liveCell) {
	if cell == nil {
		return
	}
	l, slotIdx := a.ml, cell.idx
	silent := a.liveEffectiveCellMuted(l, slotIdx) || cell.volume == 0
	cell.muted = !silent
	if silent && cell.volume == 0 {
		cell.volume = 1
	}
	a.liveApplyVolume()
}

func (a *app) liveToggleFocusedMute() {
	a.liveToggleCellMute(0)
}

func (a *app) liveToggleCellPlay(slotIdx int) {
	a.liveTogglePlayForCell(a.ensureLive().gridCell(slotIdx))
}

func (a *app) liveTogglePlayForCell(cell *liveCell) {
	if !cell.hasRoom() {
		return
	}
	now := a.clockNow()
	if cell.paused {
		wasPauseSuspended := cell.pauseSuspended
		pausedDur := time.Duration(0)
		if !cell.pausedAt.IsZero() {
			pausedDur = now.Sub(cell.pausedAt)
		}
		cell.paused = false
		cell.pausedAt = time.Time{}
		cell.pauseSuspended = false

		if wasPauseSuspended || cell.pl.vp == nil {
			if pausedDur > livePauseRefreshAfter || !cell.hasPlan {
				a.liveLoadStreamForCell(cell, false)
			} else {
				a.liveOpenPlanForCell(cell, cell.fallbackStage)
			}
			if cell.wsCancel == nil {
				a.liveConnectDanmakuForCell(cell)
			}
			return
		}
		a.livePlayStream(cell)
		return
	}

	cell.paused = true
	cell.pausedAt = now
	if cell.pl.vp != nil {
		cell.pl.vp.Pause()
	}
	if cell.pl.live != nil {
		cell.pl.live.Pause()
	}
}

func (a *app) liveToggleFocusedPlay() {
	l := a.ensureLive()
	a.liveToggleCellPlay(l.focusedPlaySlot())
}

// livePlayToggle pauses every MyLive room that plays, and called again plays
// those on, the rooms the user paused left alone; nil while none plays. A
// grid plays several rooms at once, which the focused room's toggle would
// leave sounding behind a closed window (#1191).
func (a *app) livePlayToggle() func() {
	l := a.ml
	if l == nil || l.modeSuspended {
		return nil
	}
	var playing []*liveCell
	for _, cell := range l.cells {
		if cell != nil && cell.hasRoom() && !cell.paused {
			playing = append(playing, cell)
		}
	}
	if len(playing) == 0 {
		return nil
	}
	paused := false
	return func() {
		paused = !paused
		for _, cell := range playing {
			if cell.hasRoom() && cell.paused != paused {
				a.liveTogglePlayForCell(cell)
			}
		}
	}
}

func (a *app) liveReloadCell(slotIdx int) {
	a.liveReloadForCell(a.ensureLive().gridCell(slotIdx))
}

func (a *app) liveReloadForCell(cell *liveCell) {
	if !cell.hasRoom() {
		return
	}
	cell.paused = false
	cell.pausedAt = time.Time{}
	cell.pauseSuspended = false
	cell.occludedSuspended = false
	cell.occludedSince = time.Time{}
	a.liveLoadStreamForCell(cell, true)
	a.liveConnectDanmakuForCell(cell)
}

// --- Opening Rooms, Stream Fallback & Danmaku Lifecycle ---

func (a *app) livePlayChannelInSlot(slotIdx int, ch livepkg.Channel) {
	l := a.ensureLive()
	st, _ := l.roomStatus(ch)
	title := st.Title
	anchor := firstNonEmptyStr(ch.Name, st.Anchor)
	cover := st.Cover
	a.liveOpenRoomInSlot(slotIdx, ch.Platform, ch.RoomID, title, anchor, cover, ch.ID)
}

func (a *app) liveOpenRoomInSlot(_ int, platform livepkg.Platform, roomID, title, anchor, cover, channelID string) {
	l := a.ensureLive()
	if !livepkg.IsLivePlatform(platform) || strings.TrimSpace(roomID) == "" {
		return
	}
	a.liveOpenRoomForCell(l.cells[0], platform, roomID, title, anchor, cover, channelID)
}

func (a *app) liveOpenRoomForCell(cell *liveCell, platform livepkg.Platform, roomID, title, anchor, cover, channelID string) {
	l := a.ml
	sameRoom := cell.platform == platform && strings.EqualFold(cell.roomID, strings.TrimSpace(roomID))
	cell.releaseStreamOnly()
	cell.stopDanmaku()

	if channelID == "" {
		if sub, ok := l.isChannelSubscribed(platform, roomID); ok {
			channelID = sub.ID
			if anchor == "" {
				anchor = sub.Name
			}
		}
	}

	cell.channelID = channelID
	cell.platform = platform
	cell.roomID = strings.TrimSpace(roomID)
	cell.realRoomID = ""
	if title != "" || !sameRoom {
		cell.title = title
	}
	if anchor != "" || !sameRoom {
		cell.anchor = anchor
	}
	if cover != "" || !sameRoom {
		cell.coverURL = cover
	}
	if !sameRoom {
		cell.category = ""
		cell.state = livepkg.StateUnknown
		cell.plan = livepkg.StreamPlan{}
		cell.hasPlan = false
		cell.qualityID = ""
		cell.lineID = ""
		cell.activeURL = ""
		cell.activeProto = ""
		cell.fallbackStage = 0
		cell.forceFlvFallback = false
		cell.clearBullets()
		cell.dmDelay.reset()
		cell.messages = nil
		cell.chatList = ui.ListState{}
		cell.chatDraft = ""
		cell.chatSending = false
		cell.echoed = nil
	}
	cell.delaySec = a.liveRoomDelaySec(platform, roomID)
	cell.errMsg = ""
	cell.paused = false
	cell.pausedAt = time.Time{}
	cell.pauseSuspended = false
	cell.occludedSince = time.Time{}
	cell.occludedSuspended = false
	cell.startedAt = a.clockNow()
	cell.autoReconnects, cell.lastReconnectAt = 0, time.Time{}
	cell.menuOpen = ""

	a.recordItem(hub.Item{
		Source:    hub.Live,
		ID:        liveEncodeHubID(cell.platform, cell.roomID),
		Title:     firstNonEmptyStr(cell.title, cell.anchor, livePlatformLabel(cell.platform)+" "+cell.roomID),
		Author:    cell.anchor,
		Cover:     cell.coverURL,
		Live:      true,
		WatchedAt: a.clockNow(),
	})

	a.liveLoadStreamForCell(cell, false)
	a.liveConnectDanmakuForCell(cell)
}

func buildLiveStreamCandidates(plan livepkg.StreamPlan, minStage int, forceFlvFallback bool) []liveStreamCand {
	var out []liveStreamCand
	seen := map[string]bool{}
	add := func(stage int, proto, u string) {
		u = strings.TrimSpace(u)
		if u == "" || stage < minStage || seen[u] {
			return
		}
		seen[u] = true
		out = append(out, liveStreamCand{stage: stage, proto: proto, url: u})
	}
	if plan.Platform == livepkg.PlatformBili && len(plan.Lines) > 0 {
		// Preserve the selected line, then try the remaining formats and CDNs.
		stage := 0
		for _, active := range []bool{true, false} {
			for _, ln := range plan.Lines {
				if ln.Active == active && ln.URL != "" {
					add(stage, strings.ToUpper(ln.Protocol), ln.URL)
					stage++
				}
			}
		}
		if stage > 0 {
			return out
		}
	}
	startPrimary := !forceFlvFallback || strings.TrimSpace(plan.FlvFallbackURL) == ""
	if startPrimary {
		add(0, "FLV", plan.FlvURL)
	}
	add(1, "FLV", plan.FlvFallbackURL)
	// HLS backs FLV up; a plan with HLS alone plays it first.
	add(onOff(plan.FlvURL == "" && plan.FlvFallbackURL == "", 0, 2), "HLS", plan.HlsURL)
	if len(out) == 0 {
		for _, ln := range plan.Lines {
			if ln.Active && ln.URL != "" {
				proto := "FLV"
				if strings.EqualFold(ln.Protocol, "hls") || strings.Contains(strings.ToLower(ln.URL), ".m3u8") {
					proto = "HLS"
				}
				add(0, proto, ln.URL)
			}
		}
	}
	return out
}

// liveRefreshAddress resolves the room again, on plan's line and quality,
// for a fresh address of cand's kind: a CDN may refuse a signed address it
// served once, so that a stream opened again after a break needs a new one
// (#1092).
func liveRefreshAddress(svc liveService, req livepkg.StreamRequest, plan livepkg.StreamPlan, cand liveStreamCand, forceFallback bool) func(context.Context) (string, error) {
	for _, ln := range plan.Lines {
		if ln.Active {
			req.LineID = ln.ID
		}
	}
	for _, q := range plan.Qualities {
		if q.Active {
			req.QualityID = q.ID
		}
	}
	return func(ctx context.Context) (string, error) {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		fresh, err := svc.ResolveStream(ctx, req)
		if err != nil {
			return "", err
		}
		for _, c := range buildLiveStreamCandidates(fresh, cand.stage, forceFallback) {
			if c.stage == cand.stage && c.proto == cand.proto {
				return c.url, nil
			}
		}
		return "", errors.New("mylive: the room has no fresh address")
	}
}

func liveSupportsHEVC() bool {
	return runtime.GOOS != "windows" && media.SupportsHEVCHardware()
}

func (a *app) openLiveStreamDefault(ctx context.Context, rawURL string, opts media.StreamOptions, native bool) (players, error) {
	var pl players
	var err error
	// Live streams have no LoudnessMeta; keep loudness levelling off at open so
	// ScalarLeveler never starts playback with a -6 dB attenuation (#386).
	opts.LoudnessNorm = false
	if native {
		pl.live, err = media.OpenNativeWithOptions(ctx, rawURL, opts, false)
	} else {
		pl.live, err = media.OpenLiveWithOptions(ctx, rawURL, opts)
	}
	if err != nil {
		return players{}, err
	}
	stream := pl.live
	stop := context.AfterFunc(ctx, func() { stream.Close() })
	newPlayer := newStreamPlayer
	if native {
		newPlayer = newNativePlayer
	}
	vp, err := newPlayer(stream, false)
	stop()
	if err == nil && vp != nil {
		vp.room = true
		pl.vp = vp
		err = ctx.Err()
	} else if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		pl.close()
		return players{}, err
	}
	return pl, nil
}

func (a *app) liveLoadCellStream(slotIdx int, resetFallback bool) {
	a.liveLoadStreamForCell(a.ensureLive().gridCell(slotIdx), resetFallback)
}

func (a *app) liveLoadStreamForCell(cell *liveCell, resetFallback bool) {
	if !cell.hasRoom() || a.ml.service() == nil {
		return
	}
	if resetFallback {
		cell.autoReconnects, cell.lastReconnectAt = 0, time.Time{}
		cell.forceFlvFallback = false
		cell.fallbackStage = 0
	}
	a.liveStartStream(cell, nil)
}

// liveOpenCellPlanStream opens an already-resolved StreamPlan starting from minStage
// (used for fast pause<=60s resume and runtime HEVC->H.264->HLS decoder error fallback).
func (a *app) liveOpenCellPlanStream(slotIdx int, minStage int) bool {
	return a.liveOpenPlanForCell(a.ml.gridCell(slotIdx), minStage)
}

func (a *app) liveOpenPlanForCell(cell *liveCell, minStage int) bool {
	if !cell.hasRoom() || !cell.hasPlan {
		return false
	}
	cands := buildLiveStreamCandidates(cell.plan, minStage, cell.forceFlvFallback)
	if len(cands) == 0 {
		return false
	}
	a.liveStartStream(cell, cands)
	return true
}

// A nil candidate list requests a fresh plan. Cached retries share the same
// cancellation, error reporting and playback setup with the first attempt.
func (a *app) liveStartStream(cell *liveCell, cands []liveStreamCand) {
	l := a.ml
	svc, plan := l.service(), cell.plan
	resolve := cands == nil
	cell.releaseStreamOnly()
	ctx, cancel := context.WithCancel(context.Background())
	cell.cancel = cancel
	cell.loading = true
	cell.errMsg = ""
	cell.dmDelay.reset()
	liveDelay := time.Duration(cell.delaySec) * time.Second

	gen := cell.loadGen
	req := livepkg.StreamRequest{
		Platform:     cell.platform,
		RoomID:       cell.roomID,
		QualityID:    cell.qualityID,
		LineID:       cell.lineID,
		AutoHighest:  cell.qualityID == "" && l.autoHighest,
		SupportsHEVC: !cell.forceFlvFallback && liveSupportsHEVC(),
	}
	forceFallback := cell.forceFlvFallback
	hc := l.mediaClient
	native := a.win != nil && media.NativeAvailable
	openFn := a.openLiveStream
	if openFn == nil {
		openFn = a.openLiveStreamDefault
	}

	go func() {
		var err error
		if resolve {
			rctx, rcancel := context.WithTimeout(ctx, 15*time.Second)
			plan, err = svc.ResolveStream(rctx, req)
			rcancel()
			cands = buildLiveStreamCandidates(plan, 0, forceFallback)
		}
		var pl players
		var picked liveStreamCand
		if err == nil && plan.State != livepkg.StateOffline {
			headers := make(map[string]string, len(plan.Headers)+2)
			for k, v := range plan.Headers {
				headers[k] = v
			}
			if plan.Referer != "" && headers["Referer"] == "" {
				headers["Referer"] = plan.Referer
			}
			if headers["User-Agent"] == "" {
				headers["User-Agent"] = livepkg.DesktopUA
			}
			opts := media.StreamOptions{
				Headers:   headers,
				Client:    hc,
				LiveDelay: liveDelay,
			}
			err = fmt.Errorf("当前房间暂无可用直播流")
			for i, cand := range cands {
				if ctx.Err() != nil {
					err = ctx.Err()
					break
				}
				attemptCtx := ctx
				var attemptCancel context.CancelFunc
				if i < len(cands)-1 {
					attemptCtx, attemptCancel = context.WithTimeout(ctx, 10*time.Second)
				}
				candidateOpts := opts
				candidateOpts.RefreshLive = liveRefreshAddress(svc, req, plan, cand, forceFallback)
				p, perr := openFn(attemptCtx, cand.url, candidateOpts, native)
				if attemptCancel != nil {
					attemptCancel()
				}
				if perr == nil {
					pl = p
					picked = cand
					err = nil
					break
				}
				if ctx.Err() == nil {
					log.Printf("mylive: open %s:%s stage %d (%s) failed: %v", req.Platform, req.RoomID, cand.stage, cand.proto, perr)
				}
				err = perr
			}
		}

		a.post(func() {
			if a.ml != l || cell.loadGen != gen || ctx.Err() != nil {
				pl.close()
				cancel()
				return
			}
			cell.loading = false
			cell.cancel = nil
			cancel()

			if resolve {
				a.liveUpdatePlan(cell, plan)
			}
			if plan.State == livepkg.StateOffline {
				pl.close()
				cell.errMsg = ""
				return
			}
			if err != nil {
				pl.close()
				cell.errMsg = err.Error()
				return
			}

			cell.pl = pl
			cell.activeURL = picked.url
			cell.activeProto = picked.proto
			cell.fallbackStage = picked.stage
			if plan.Platform != livepkg.PlatformBili && picked.stage >= 1 && strings.TrimSpace(plan.FlvURL) != "" {
				cell.forceFlvFallback = true
			}
			cell.errMsg = ""
			cell.healthyAt = time.Time{}

			if cell.paused {
				cell.pl.pause()
				return
			}
			a.livePlayStream(cell)
		})
	}()
}

func (a *app) liveUpdatePlan(cell *liveCell, plan livepkg.StreamPlan) {
	l := a.ml
	cell.plan = plan
	cell.hasPlan = true
	if plan.RealRoomID != "" {
		cell.realRoomID = plan.RealRoomID
	}
	if plan.Title != "" {
		cell.title = plan.Title
	}
	if plan.Anchor != "" {
		cell.anchor = plan.Anchor
	}
	if plan.Category != "" {
		cell.category = plan.Category
	}
	if plan.State != "" {
		cell.state = plan.State
	}

	if l.statuses != nil && cell.channelID != "" {
		prev := l.statuses[cell.channelID]
		if plan.Title != "" {
			prev.Title = plan.Title
		}
		if plan.Anchor != "" {
			prev.Anchor = plan.Anchor
		}
		if plan.Category != "" {
			prev.Category = plan.Category
		}
		if plan.State != "" {
			prev.State = plan.State
		}
		prev.Platform = cell.platform
		prev.RoomID = cell.roomID
		prev.CheckedAt = a.clockNow()
		l.statuses[cell.channelID] = prev
	}

	a.recordItem(hub.Item{
		Source:    hub.Live,
		ID:        liveEncodeHubID(cell.platform, cell.roomID),
		Title:     firstNonEmptyStr(cell.title, cell.anchor, livePlatformLabel(cell.platform)+" "+cell.roomID),
		Author:    cell.anchor,
		Cover:     cell.coverURL,
		Live:      true,
		WatchedAt: a.clockNow(),
	})
}

// A maximized video can hide a different room whose chat is still on screen.
func (a *app) liveChatSelected(slotIdx int) bool {
	return a.mode == modeLive && a.ml.chatOpen && a.ml.focusedPlaySlot() == slotIdx
}

func (a *app) liveConnectCellDanmaku(slotIdx int) {
	a.liveConnectDanmakuForCell(a.ml.gridCell(slotIdx))
}

func (a *app) liveConnectDanmakuForCell(cell *liveCell) {
	l := a.ml
	svc := l.service()
	if cell == nil || svc == nil {
		return
	}
	cell.stopDanmaku()
	if !cell.hasRoom() || l.modeSuspended || (cell.occludedSuspended && !a.liveChatSelected(cell.idx)) {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	cell.wsCancel = cancel
	cell.wsGen++
	gen := cell.wsGen
	cell.wsOnline = false
	cell.wsStatusTxt = "连接中…"
	plat, rid := cell.platform, cell.roomID

	statusCtx := livepkg.WithDanmakuStatus(ctx, func(online bool, err error) {
		if err != nil && ctx.Err() == nil {
			log.Printf("live: danmaku %s:%s disconnected: %v", plat, rid, err)
		}
		a.post(func() {
			if a.ml != l || cell.wsGen != gen || ctx.Err() != nil {
				return
			}
			cell.wsOnline = online
			if online {
				cell.wsStatusTxt = "弹幕已连接"
			} else if err != nil {
				cell.wsStatusTxt = "弹幕重连中…"
			}
		})
	})

	go func() {
		err := svc.ConnectDanmaku(statusCtx, plat, rid, func(msg livepkg.DanmakuMsg) {
			a.post(func() {
				if a.ml != l || cell.wsGen != gen || ctx.Err() != nil {
					return
				}
				if !cell.wsOnline {
					cell.wsOnline = true
					cell.wsStatusTxt = "弹幕已连接"
				}
				a.liveHandleDanmakuForCell(cell, msg)
			})
		})
		if err != nil && ctx.Err() == nil {
			log.Printf("live: danmaku %s:%s failed: %v", plat, rid, err)
		}
		a.post(func() {
			if a.ml == l && cell.wsGen == gen {
				cell.wsOnline = false
				if err != nil && ctx.Err() == nil {
					cell.wsStatusTxt = "弹幕未连接"
				} else {
					cell.wsStatusTxt = ""
				}
			}
		})
	}()
}

func (a *app) liveHandleCellDanmaku(slotIdx int, msg livepkg.DanmakuMsg) {
	a.liveHandleDanmakuForCell(a.ml.gridCell(slotIdx), msg)
}

func (a *app) liveHandleDanmakuForCell(cell *liveCell, msg livepkg.DanmakuMsg) {
	if cell == nil {
		return
	}
	if msg.ID != "" {
		if i := slices.Index(cell.echoed, msg.ID); i >= 0 {
			cell.echoed = slices.Delete(cell.echoed, i, i+1)
			return
		}
	}
	if cell.delaySec > 0 {
		cell.dmDelay.enqueue(msg, time.Duration(cell.delaySec)*time.Second, a.clockNow())
		return
	}
	a.liveDeliverDanmakuForCell(cell, msg)
}

func (a *app) liveDeliverDanmakuForCell(cell *liveCell, msg livepkg.DanmakuMsg) {
	l := a.ml
	if cell == nil {
		return
	}
	txt := strings.TrimSpace(msg.Text)
	if txt == "" {
		return
	}
	cell.msgSeq++
	badge := livePlatformLabel(cell.platform)
	cell.messages = append(cell.messages, liveChatItem{
		Key:   cell.msgSeq,
		Kind:  liveChatMessage,
		User:  msg.User,
		Badge: badge,
		BadgeColor: uint32(livePlatformColor(cell.platform).R)<<16 |
			uint32(livePlatformColor(cell.platform).G)<<8 |
			uint32(livePlatformColor(cell.platform).B),
		Text:  txt,
		Color: msg.Color,
	})
	if len(cell.messages) > liveMaxCellMessages {
		cell.messages = cell.messages[len(cell.messages)-liveMaxCellMessages:]
	}
	if !l.showsDanmaku(cell) || cell.occludedSuspended {
		return
	}
	if cell.startedAt.IsZero() {
		cell.startedAt = a.clockNow()
	}
	at := max(0, a.clockNow().Sub(cell.startedAt))
	mode := msg.Mode
	if mode == 0 {
		mode = dmModeScroll
	}

	b := dmBullet{
		At:    at,
		Text:  txt,
		Color: msg.Color,
		Mode:  mode,
		Seq:   cell.msgSeq,
	}
	cell.bullets = append(cell.bullets, b)
	if drop := len(cell.bullets) - liveMaxCellMessages; drop > 0 {
		for _, old := range cell.bullets[:drop] {
			cell.dm.drop(old)
		}
		cell.bullets = slices.Delete(cell.bullets, 0, drop)
		flightDur := cell.dm.flight
		if flightDur <= 0 {
			flightDur = a.dmVideoFlight()
		}
		cell.dm.prune(at, flightDur)
	}
}

func (a *app) liveCellFly(cell *liveCell, w, h float32, late time.Duration, pt dmPointer) ([]dmFlying, time.Duration) {
	if cell == nil || cell.startedAt.IsZero() || a.ml == nil || !a.ml.showsDanmaku(cell) {
		return nil, -1
	}
	t := max(0, a.clockNow().Sub(cell.startedAt)-late)
	return flyDanmakuBullets(a, &cell.dm, cell.bullets, t, w, h, pt)
}

func (a *app) liveSendCellDanmaku(slotIdx int) {
	a.liveSendDanmakuForCell(a.ml.gridCell(slotIdx))
}

func (a *app) liveSendDanmakuForCell(cell *liveCell) {
	l := a.ml
	svc := l.service()
	if cell == nil || svc == nil {
		return
	}
	txt := strings.TrimSpace(cell.chatDraft)
	if txt == "" || cell.chatSending || !cell.hasRoom() || !svc.CanSendDanmaku(cell.platform) {
		return
	}
	cell.chatSending = true
	plat, rid := cell.platform, cell.roomID

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		sent, err := svc.SendDanmaku(ctx, plat, rid, txt)
		cancel()
		a.post(func() {
			if a.ml != l || cell.platform != plat || cell.roomID != rid {
				return
			}
			cell.chatSending = false
			if err != nil {
				a.toast = liveChatSendError(plat, err)
				return
			}
			cell.chatDraft = ""
			// A receipt without the push's ID can't be matched to the push:
			// while the room's push is connected, it alone shows the message.
			if sent.ID == "" && cell.wsOnline {
				return
			}
			sent.Platform, sent.User, sent.Color, sent.At = plat, firstNonEmptyStr(sent.User, "我"), 0x10b981, a.clockNow()
			sent.Text = firstNonEmptyStr(sent.Text, txt)
			a.liveDeliverDanmakuForCell(cell, sent)
			if sent.ID != "" {
				cell.echoed = append(cell.echoed, sent.ID)
				if len(cell.echoed) > 16 {
					cell.echoed = cell.echoed[1:]
				}
			}
		})
	}()
}

// --- Frame Lifecycle Tick (Polling, Pause>10s Suspend, Occluded+Muted>8s Suspend, Fallback) ---

func (a *app) liveTick(c *ui.Context) {
	l := a.ml
	if l == nil {
		return
	}
	now := a.clockNow()

	// 1. Background 90s polling of the subscriptions and the signed-in
	// accounts' followed rooms while active.
	if !l.modeSuspended && !l.checking && a.liveWantsStatusPoll(l) {
		if l.lastCheckAt.IsZero() {
			l.lastCheckAt = now
		}
		elapsed := now.Sub(l.lastCheckAt)
		if elapsed >= liveStatusPollEvery {
			a.liveRefreshStatuses()
		} else if c != nil {
			c.After(liveStatusPollEvery - elapsed)
		}
	}

	for _, cell := range l.cells {
		if cell.hasRoom() {
			a.liveTickCell(c, cell, now)
		}
	}
}

func (a *app) liveTickCell(c *ui.Context, cell *liveCell, now time.Time) {
	if s, ok := cell.pl.vp.(*streamPlayer); ok {
		s.update()
	}
	ready, nextWait := cell.dmDelay.drainDue(now, cell.paused)
	for _, msg := range ready {
		a.liveDeliverDanmakuForCell(cell, msg)
	}
	if nextWait > 0 && c != nil {
		c.After(nextWait)
	}
	a.liveCheckCell(c, cell, now)
}

const liveMaxReconnects = 3

// The background player loop also calls this after advancing the stream.
func (a *app) liveCheckCell(c *ui.Context, cell *liveCell, now time.Time) {
	reconnect := false
	if cell.pl.vp != nil {
		if verr := cell.pl.vp.Err(); verr != nil && !cell.loading {
			if cell.errMsg != verr.Error() {
				log.Printf("mylive: %s:%s stage %d (%s) playback error: %v", cell.platform, cell.roomID, cell.fallbackStage, cell.activeProto, verr)
			}
			// Bili has alternate CDNs even after startup. Other platforms
			// use these stages for initial codec negotiation only.
			if cell.platform == livepkg.PlatformBili || cell.healthyAt.IsZero() || now.Sub(cell.healthyAt) < 8*time.Second {
				if cell.platform != livepkg.PlatformBili && cell.fallbackStage == 0 {
					cell.forceFlvFallback = true
				}
				if a.liveOpenPlanForCell(cell, cell.fallbackStage+1) {
					return
				}
				reconnect = cell.autoReconnects > 0
			} else {
				reconnect = true
			}
			cell.errMsg = verr.Error()
		} else if !cell.paused && cell.pl.vp.Playing() && videoPictureReady(cell.pl.vp) {
			if cell.healthyAt.IsZero() {
				cell.healthyAt = now
			} else if cell.autoReconnects > 0 && now.Sub(cell.healthyAt) >= 15*time.Second {
				cell.autoReconnects, cell.lastReconnectAt = 0, time.Time{}
			}
		} else {
			cell.healthyAt = time.Time{}
		}
	} else if cell.autoReconnects > 0 && cell.errMsg != "" && !cell.loading {
		// A failed resolve or open leaves no player to report the error.
		reconnect = true
	}
	if reconnect && !cell.paused && !cell.occludedSuspended && cell.autoReconnects < liveMaxReconnects {
		if wait := 3*time.Second - now.Sub(cell.lastReconnectAt); wait <= 0 {
			cell.autoReconnects++
			cell.lastReconnectAt = now
			log.Printf("mylive: reconnect %s:%s attempt %d: %v", cell.platform, cell.roomID, cell.autoReconnects, cell.errMsg)
			cell.forceFlvFallback = false
			cell.fallbackStage = 0
			a.liveLoadStreamForCell(cell, false)
			return
		} else if c != nil {
			c.After(wait)
		}
	}

	// Manual pause > 10s -> release stream to drop bandwidth/GPU to 0.
	if cell.paused && !cell.pauseSuspended && (cell.pl.vp != nil || cell.loading) {
		if cell.pausedAt.IsZero() {
			cell.pausedAt = now
		}
		wait := livePauseSuspendAfter - now.Sub(cell.pausedAt)
		if wait <= 0 {
			cell.suspendForPause()
		} else if c != nil {
			c.After(wait)
		}
	}

	if a.ml != nil && a.ml.modeSuspended {
		cell.surface.hide()
		cell.surface.player = nil
	} else if cell.occludedSuspended {
		a.liveResumeOccludedCell(cell)
	}
}

// --- Main MyLive View & Multi-Pane Grid ---

func (a *app) liveTopRight(c *ui.Context) {
	l := a.ml
	if l == nil {
		return
	}
	loggedCnt := a.liveLoggedInCount(l)
	btn := ui.ButtonBase(c.Key("live-top-auth")).Height(32).PaddingX(11).Gap(6).Radius(16).
		AlignItems(ui.Center).FocusRing(false).Label(tl("直播账号"))
	on := l.auth.open
	btn.Background(onOff(on || btn.Hovered(), pal.pillHoverBg, pal.pillBg)).
		Border(1, onOff(on || loggedCnt > 0, pal.accent.Alpha(0.5), pal.pillBorder)).Children(func() {
		ui.Icon(c, iconUser).Size(14, 14).TextColor(onOff(loggedCnt > 0, pal.accent, pal.text))
		label := onOff(loggedCnt > 0, fmt.Sprintf("账号 %d/%d", loggedCnt, len(liveAccountPlatforms)), "登录原画")
		ui.Text(c, tl(label)).FontSize(12.5).FontWeight(500).TextColor(pal.text).SingleLine()
	})
	if btn.Clicked() {
		a.liveOpenAuthDialog(a.liveAuthTarget(l))
	}
}

func (a *app) liveView(c *ui.Context) {
	l := a.ensureLive()
	a.liveEnsureActiveLoaded()

	// Begin/end each cell's independent nativeSurface for this frame.
	// AVPlayerLayer sits below MyGo's UI canvas and only above WebKit WebViews,
	// so pure UI overlays (brandMenu, drag drop-zones, QR auth card) render
	// cleanly over live video without blanking any playing cell.
	modalBlock := a.settingsOpen || a.upd.dialogOpen || a.hubUI.open ||
		a.picViewer.open || a.liveAuthShowsWebView()
	for i, cell := range l.cells {
		cell.surface.begin(a.win)
		cell.surface.off = modalBlock || a.liveCellIsOccluded(l, i) || cell.paused && cell.pauseSuspended
	}
	defer func() {
		for i := range l.cells {
			l.cells[i].surface.end()
		}
	}()

	a.liveTick(c)

	hasNativeHole := false
	for i := range l.cells {
		if !l.cells[i].surface.off && nativePlayer(l.cells[i].pl.vp) {
			hasNativeHole = true
			break
		}
	}

	root := ui.Box(c.Key("live-root")).Fill()
	if !hasNativeHole {
		root.Background(pal.bg)
	}
	root.Children(func() {
		if a.enlarged() && a.livePlaying() {
			a.liveStageRow(c, l) // its cell's top bar moves the window, as the top bar would
			return
		}
		a.topRight(c)
		ui.Column(c.Key("live-shell")).Fill().Children(func() {
			a.liveTopBar(c, l)
			ui.Box(c).Height(1).Background(pal.hairline)
			ui.Row(c.Key("live-body")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
				if !l.sidebarCollapsed {
					a.liveSidebar(c, l)
					ui.Box(c).Width(1).Background(pal.hairline)
				}
				a.liveStageRow(c, l)
			})
		})
	})
}

func (a *app) liveTopBar(c *ui.Context, l *liveApp) {
	w, _ := a.roomSize(c)
	right := float32(8)
	if a.topRightX > 0 {
		right = max(right, w-a.topRightX+8)
	}
	labels := w-right-brandBarLeft() >= 480
	ui.Row(c.Key("live-topbar")).Height(topBarHeight).Padding(0, right, 0, brandBarLeft()).Gap(onOff(labels, float32(8), 4)).Clip().
		AlignItems(ui.Center).Background(pal.bg).DragWindow().Children(func() {
		ui.Row(c.Key("live-top-left")).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
			a.brandSwitcher(c)

			sbLbl := onOff(l.sidebarCollapsed, "展开订阅栏", "收起订阅栏")
			sbBtn := ui.ButtonBase(c.Key("live-toggle-sidebar")).Size(30, 30).Radius(8).Center().
				FocusRing(false).Label(tl(sbLbl)).Tooltip(tl(sbLbl))
			if !l.sidebarCollapsed || sbBtn.Hovered() {
				sbBtn.Background(onOff(sbBtn.Hovered(), pal.hover, pal.pillBg))
			}
			sbBtn.Children(func() {
				ui.Icon(c, iconSidebar).Size(15, 15).TextColor(onOff(!l.sidebarCollapsed, pal.accent, pal.muted))
			})
			if sbBtn.Clicked() {
				l.sidebarCollapsed = !l.sidebarCollapsed
			}
		})

		ui.Row(c.Key("live-dm-controls")).Height(30).Radius(8).AlignItems(ui.Center).Background(vid.bg).Children(func() {
			var toggle ui.Element
			if labels {
				toggle = toggleChip(c.Key("live-dm-all"), "弹幕", l.danmakuOn)
			} else {
				toggle = ui.ButtonBase(c.Key("live-dm-all")).Size(28, 28).Center().Radius(7).FocusRing(false).
					Role(ui.RoleSwitch).Checked(l.danmakuOn).Label(tl("弹幕")).Tooltip(tl("弹幕"))
				toggle.Background(onOff(l.danmakuOn, pal.accent, vid.bg)).Children(func() {
					ui.Text(c, tl("弹")).FontSize(12).FontWeight(600).TextColor(white)
				})
			}
			if toggle.Clicked() {
				a.liveSetAllDanmaku(!l.danmakuOn)
			}
			a.danmakuSettingsButton(c, "live-top-dm-set", &l.dmSettingsOpen, nil)
		})
	})
}

func (a *app) liveStageRow(c *ui.Context, l *liveApp) {
	immersive := a.enlarged() && a.livePlaying()
	pad := onOff(immersive, float32(0), 6)
	gap := onOff(immersive && !l.chatOpen, float32(0), 6)
	ui.Row(c.Key("live-stage-row")).Grow(1).MinWidth(0).MinHeight(0).Padding(pad).Gap(gap).AlignItems(ui.Stretch).Children(func() {
		ui.Box(c.Key("live-grid-wrap")).Grow(1).MinWidth(0).MinHeight(0).Children(func() {
			a.liveCellPane(c, l, 0)
		})

		if l.chatOpen {
			a.liveCellChat(c, l, l.cells[0], func() { l.chatOpen = false })
		}
	})
}

func (a *app) liveCellChat(c *ui.Context, l *liveApp, cell *liveCell, closeChat func()) {
	slotIdx := cell.idx
	svc := l.service()
	canSend := cell.hasRoom() && svc != nil && svc.CanSendDanmaku(cell.platform)
	readOnly := "当前未打开直播间"
	var signIn func()
	if cell.hasRoom() {
		readOnly, signIn = a.liveChatReadOnly(l, cell)
	}
	title := "直播互动"
	if cell.hasRoom() {
		title = firstNonEmptyStr(cell.anchor, cell.displayTitle())
	}
	a.liveChatDrawer(c, liveChatDrawerSpec{
		ReadOnlyAction:      signIn,
		ReadOnlyActionLabel: "去登录",
		Key:                 fmt.Sprintf("mylive-chat-%d", slotIdx),
		Width:               304,
		Title:               title,
		Connected:           cell.wsOnline,
		StatusText:          cell.wsStatusTxt,
		OnClose:             closeChat,
		List:                &cell.chatList,
		Items:               cell.messages,
		CanSend:             func() bool { return canSend },
		OnSend:              func() { a.liveSendDanmakuForCell(cell) },
		Draft:               &cell.chatDraft,
		Input:               &cell.chatBox,
		Sending:             cell.chatSending,
		ReadOnlyHint:        readOnly,
	})
}

// liveChatReadOnly is what the chat drawer says while a room's chat can't
// send, and the sign-in it offers for it.
func (a *app) liveChatReadOnly(l *liveApp, cell *liveCell) (string, func()) {
	name := livePlatformLabel(cell.platform)
	signIn := func() { a.liveCellLogin(cell) }
	switch {
	case !a.livePlatformLoggedIn(l, cell.platform):
		return "登录" + name + "账号后可直接发送弹幕", signIn
	default: // signed in, without what its chat needs
		return "当前" + name + "登录缺少发言凭证，重新登录后可发送弹幕", signIn
	}
}

// liveChatSendError words why a send failed, as the toast says it.
func liveChatSendError(p livepkg.Platform, err error) string {
	name := livePlatformLabel(p)
	var rej *livepkg.ChatRejected
	switch {
	case errors.Is(err, livepkg.ErrChatSignedOut):
		return "请先登录" + name + "账号再发送弹幕"
	case errors.Is(err, livepkg.ErrChatLoginExpired):
		return name + "登录已失效，请重新登录后再发送"
	case errors.Is(err, livepkg.ErrChatNoReceipt):
		return name + "没有确认这条弹幕，可能未发出"
	case errors.As(err, &rej) && rej.Msg != "":
		return name + "未发出这条弹幕：" + rej.Msg
	case errors.As(err, &rej):
		return fmt.Sprintf("%s未发出这条弹幕（代码 %d），可能被禁言或发言太快", name, rej.Code)
	case errors.Is(err, context.DeadlineExceeded):
		return "发送弹幕超时，请检查网络后重试"
	}
	return "发送弹幕失败：" + err.Error()
}

func (a *app) liveCellLogin(cell *liveCell) {
	a.liveOpenAuthDialog(cell.platform)
}

func (a *app) liveCellPane(c *ui.Context, l *liveApp, slotIdx int) {
	cell := l.cells[slotIdx]
	hasRoom := cell.hasRoom()
	full := a.videoFull()
	inFullScreen := full && hasRoom
	edgeToEdge := full || a.theater

	paneKey := fmt.Sprintf("live-cell-%d", slotIdx)
	pane := ui.Column(c.Key(paneKey)).Fill().Radius(onOff(edgeToEdge, float32(0), 10)).Clip()
	if !edgeToEdge {
		pane.Border(1, pal.hairline)
	}
	if cell.surface.off || !nativePlayer(cell.pl.vp) {
		pane.Background(pal.raised)
	}

	pane.Children(func() {
		// 1. Cell Header Bar (docked above video normally; floating inside stage in OS fullscreen)
		if !inFullScreen {
			head := ui.Row(c.Key(paneKey + "-head")).Height(34).PaddingX(8).Gap(5).AlignItems(ui.Center).
				Background(pal.raised).Cursor(ui.CursorPointer)
			if a.theater && !full { // 网页全屏 draws no top bar to move the window by
				head.DragWindow()
				padL, padR := a.windowButtonsInset(c, 8)
				head.Padding(0, padR, 0, padL)
			}
			head.Children(func() {
				a.liveCellHeaderContent(c, l, slotIdx, paneKey, false, head.Bounds().W)
			})

			ui.Box(c).Height(1).Background(pal.hairline)
		}

		if l.cells[slotIdx] == cell {
			a.liveCellStage(c, l, cell, paneKey)
		}
	})
}

func (a *app) liveCellStage(c *ui.Context, l *liveApp, cell *liveCell, paneKey string) {
	slotIdx, hasRoom := cell.idx, cell.hasRoom()
	inFullScreen := a.videoFull() && hasRoom
	stage := ui.Box(c.Key(paneKey + "-stage")).Grow(1).MinHeight(0).Clip()
	bounds := stage.Bounds()
	// A double click toggles fullscreen; the wheel turns its sound.
	stage.HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind == ui.InputPointerDown && ev.Button == 0 {
			// A second click on a control belongs to that button.
			if ev.Clicks == 2 && hasRoom && ev.Y < bounds.H-liveCellBarHeight {
				a.liveToggleFullScreen(slotIdx)
				return true
			}
		}
		if d, ok := wheelVolume(ev); ok && hasRoom {
			a.liveNudgeCellVolume(slotIdx, d)
			return true
		}
		return false
	})
	if hasRoom {
		stage.ContextMenu(func(m *ui.Menu) { a.liveCellMenu(m, slotIdx) })
	}
	if cell.idx != slotIdx || hasRoom && !cell.hasRoom() {
		return // The menu moved or closed this room.
	}
	px, py, over := stage.PointerPosition()
	overTop := over && bounds.H > 0 && py <= 48
	overBar := over && bounds.H > 0 && py >= bounds.H-52
	pinned := cell.paused || cell.menuOpen != "" || overBar || (inFullScreen && overTop) || cell.state == livepkg.StateOffline
	wantControls, hideIn := cell.hud.want(c.Now(), px, py, over, pinned)
	if hideIn > 0 {
		c.After(hideIn)
	}
	alpha := stage.AnimateTo("live-ctrl-alpha", onOff(wantControls, float32(1), float32(0)), ui.Animation{Duration: 200 * time.Millisecond})
	pipSlot, _ := a.livePipCell()
	inPip := hasRoom && pipSlot == slotIdx

	stageBg := pal.bg
	if hasRoom {
		stageBg = ui.RGB(10, 12, 18)
	}
	stage.Children(func() {
		cell.surface.background(c, stageBg)

		if !hasRoom {
			a.liveEmptyCellStage(c, l, slotIdx)
			return
		}

		if inPip { // playing in 小窗: its cover here, and a way back
			var cover *ui.Bitmap
			if cell.coverURL != "" && l.img != nil {
				cover = l.img.getSized(cell.coverURL, coverEdge)
			}
			a.inPip(c, cover)
			return
		}
		if cell.pl.vp != nil {
			fit := onOff(cell.isCover(), ui.Cover, ui.Contain)
			cell.surface.video(c, cell.pl.vp, cell.isCover(), stage, 0).Fill().Fit(fit)
		} else if cell.state == livepkg.StateLive && !cell.loading && cell.errMsg == "" && !cell.paused {
			// Rich broadcast stage backdrop when live plan succeeded without an attached OS decoder (e.g. headless render).
			pCol := livePlatformColor(cell.platform)
			ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).
				Gradient(pCol.Alpha(0.22), ui.RGBA(8, 10, 16, 0.92), 145)
		}
		ready := videoPictureReady(cell.pl.vp)
		showCover := !ready || cell.pauseSuspended || cell.state == livepkg.StateOffline
		if showCover && cell.coverURL != "" && l.img != nil {
			if bmp := l.img.getSized(cell.coverURL, coverEdge); bmp != nil {
				alpha := float32(0.55)
				if cell.pl.vp != nil && !cell.paused && !cell.loading && cell.state == livepkg.StateLive {
					alpha = 0.94
				}
				ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Opacity(alpha)
			}
		}
		waitingPicture := cell.pl.vp != nil && !cell.paused && cell.errMsg == "" && cell.state != livepkg.StateOffline && !ready
		// Flying colored danmaku overlay
		if l.showsDanmaku(cell) && cell.state != livepkg.StateOffline && !cell.paused {
			ui.Box(c.Key(paneKey + "-dm-wrap")).Absolute().Top(0).Left(0).Right(0).Bottom(0).PassThrough().Children(func() {
				a.danmakuLayer(c, paneKey+"-dm", true, func(w, h float32, late time.Duration, pt dmPointer) ([]dmFlying, time.Duration) {
					return a.liveCellFly(cell, w, h, late, pt)
				})
			})
		}

		// Top-left LIVE status & category overlay pill: a paused or
		// offline one stays, LIVE goes with the bar.
		badgeTop := onOff(inFullScreen && (alpha > 0.01 || wantControls), float32(46), 8)
		badge := ui.Row(c.Key(paneKey + "-badge")).Absolute().Top(badgeTop).Left(8).Gap(6).AlignItems(ui.Center).PassThrough()
		if cell.state != livepkg.StateOffline && !cell.paused {
			badge.Opacity(alpha)
		}
		badge.Children(func() {
			switch {
			case cell.state == livepkg.StateOffline:
				ui.Row(c).Height(20).PaddingX(7).Radius(4).AlignItems(ui.Center).Background(ui.RGBA(0, 0, 0, 0.68)).Children(func() {
					ui.Text(c, tl("未开播")).FontSize(10.5).FontWeight(600).TextColor(ui.RGBA(255, 255, 255, 0.8)).SingleLine()
				})
			case cell.paused:
				ui.Row(c).Height(20).PaddingX(7).Radius(4).AlignItems(ui.Center).Background(ui.RGBA(0, 0, 0, 0.68)).Children(func() {
					txt := onOff(cell.pauseSuspended, "已暂停 · 省流待机", "已暂停")
					ui.Text(c, tl(txt)).FontSize(10.5).FontWeight(600).TextColor(white).SingleLine()
				})
			default:
				liveTxt := "LIVE"
				if cell.platform != livepkg.PlatformBili && cell.fallbackStage == 1 {
					liveTxt = "LIVE · H.264"
				} else if cell.activeProto != "" {
					liveTxt = "LIVE · " + cell.activeProto
				}
				ui.Row(c).Height(20).PaddingX(7).Gap(4).Radius(4).AlignItems(ui.Center).Background(livePlatformColor(cell.platform)).Children(func() {
					ui.Box(c).Size(5, 5).Radius(2.5).Background(white)
					rawText(c, liveTxt).FontSize(9.5).FontWeight(800).TextColor(white).SingleLine()
				})
			}
			if cell.delaySec > 0 && cell.state != livepkg.StateOffline {
				delayLabel := fmt.Sprintf("+%ds", cell.delaySec)
				if s, ok := cell.pl.vp.(*streamPlayer); ok && s.isDelayBuffering() {
					delayLabel = tl(fmt.Sprintf("延迟缓冲 +%ds", cell.delaySec))
				}
				ui.Row(c).Height(20).PaddingX(7).Radius(4).AlignItems(ui.Center).Background(pal.accent.Alpha(0.82)).Children(func() {
					rawText(c, delayLabel).FontSize(10.5).FontWeight(700).TextColor(white).SingleLine()
				})
			}
			if cell.category != "" {
				ui.Row(c).Height(20).PaddingX(7).Radius(4).AlignItems(ui.Center).Background(ui.RGBA(0, 0, 0, 0.55)).Children(func() {
					rawText(c, cell.category).FontSize(10.5).TextColor(ui.RGBA(255, 255, 255, 0.9)).SingleLine()
				})
			}
		})

		// Center state overlays: Loading / Offline / Error / Paused Resume Button
		switch {
		case cell.loading || waitingPicture:
			msg := onOff(cell.loading, "正在连接纯净直连流…", "正在缓冲直播画面…")
			ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Gap(8).PassThrough().Children(func() {
				ui.Spinner(c).Size(24, 24).TextColor(white).Label(tl("正在连接直播流"))
				ui.Text(c, tl(msg)).FontSize(12).TextColor(ui.RGBA(255, 255, 255, 0.86))
			})
		case cell.state == livepkg.StateOffline:
			ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Gap(8).Padding(16).Children(func() {
				ui.Text(c, tl("主播当前未开播")).FontSize(14).FontWeight(600).TextColor(white)
				if ui.Button(c.Key(paneKey+"-check-again"), tl("重新检测")).Clicked() {
					l.focusCell(cell)
					a.liveReloadForCell(cell)
				}
			})
		case cell.errMsg != "":
			ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Gap(8).Padding(16).Children(func() {
				ui.Text(c, tl("直播流连接失败")).FontSize(13.5).FontWeight(600).TextColor(white)
				rawText(c, cell.errMsg).FontSize(11.5).TextColor(ui.RGBA(255, 255, 255, 0.78)).TextAlign(ui.Center).MaxLines(3)
				ui.Row(c).Gap(8).Children(func() {
					if ui.Button(c.Key(paneKey+"-retry"), tl("重试连接")).Clicked() {
						l.focusCell(cell)
						a.liveReloadForCell(cell)
					}
					if liveHasAccount(cell.platform) && !a.livePlatformLoggedIn(l, cell.platform) {
						if ui.Button(c.Key(paneKey+"-err-login"), tl("账号登录")).Clicked() {
							a.liveCellLogin(cell)
						}
					}
				})
			})
		case cell.paused:
			ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Children(func() {
				playBtn := ui.ButtonBase(c.Key(paneKey+"-center-play")).Size(52, 52).Radius(26).Center().
					FocusRing(false).Background(ui.RGBA(0, 0, 0, 0.62)).Border(1, ui.RGBA(255, 255, 255, 0.25)).
					Label(tl("继续播放"))
				playBtn.Children(func() {
					ui.Icon(c, iconPlay).Size(22, 22).TextColor(white)
				})
				if playBtn.Clicked() {
					l.focusCell(cell)
					a.liveTogglePlayForCell(cell)
				}
			})
		}

		// Floating cell header in OS fullscreen: auto-hides with the HUD so
		// it never permanently eats vertical video space, and stays pinned
		// when hovering near the top edge or while a menu is open.
		if inFullScreen && (alpha > 0.01 || wantControls) {
			right := stageClock(c, 12, alpha)
			head := ui.Row(c.Key(paneKey+"-head")).Absolute().Top(0).Left(0).Right(0).Height(40).Padding(0, right, 0, 12).Gap(6).
				AlignItems(ui.Center).Opacity(alpha).Gradient(ui.RGBA(0, 0, 0, 0.72), ui.RGBA(0, 0, 0, 0), 180)
			if !wantControls {
				head.PassThrough()
			}
			head.Children(func() {
				a.liveCellHeaderContent(c, l, slotIdx, paneKey, true, head.Bounds().W-(right-12))
			})
		}

		// The bar, as the other players': at the bottom, gone 2.5 s after
		// the pointer stops. 弹幕 and 互动 are at its right, 互动 last, at
		// the cell's bottom right, where the hand already is.
		if alpha > 0.01 || wantControls {
			a.liveCellBar(c, l, cell, paneKey, bounds.W, alpha, wantControls)
		}
	})
}

func (a *app) liveCellHeaderContent(c *ui.Context, l *liveApp, slotIdx int, paneKey string, floating bool, w float32) {
	cell := l.cells[slotIdx]
	hasRoom := cell.hasRoom()
	full := a.videoFull()

	titleCol := onOff(floating, white, pal.strong)
	iconCol := onOff(floating, white, pal.muted)

	if !hasRoom {
		ui.Text(c, tl("未打开直播间")).FontSize(12).TextColor(pal.faint).SingleLine().Grow(1)
		return
	}

	livePlatformBadge(c, cell.platform, 18).Tooltip(tl(livePlatformLabel(cell.platform)))

	rawText(c, cell.displayTitle()).FontSize(12).FontWeight(600).TextColor(titleCol).
		SingleLine().Grow(1).Shrink(1).MinWidth(32)

	// Subscribe quick button if not yet in follows
	if _, subbed := l.isChannelSubscribed(cell.platform, cell.roomID); !subbed {
		subBtn := ui.ButtonBase(c.Key(paneKey+"-sub")).Height(20).PaddingX(6).Radius(5).Center().
			FocusRing(false).Background(pal.accent.Alpha(onOff(floating, float32(0.28), 0.16))).Border(1, pal.accent.Alpha(0.5)).
			Label(tl("订阅"))
		subBtn.Children(func() {
			ui.Text(c, tl("订阅")).FontSize(10.5).FontWeight(600).TextColor(onOff(floating, white, pal.accent)).SingleLine()
		})
		if subBtn.Clicked() {
			a.liveSubscribeCell(slotIdx)
		}
	}

	if w >= 360 && len(cell.plan.Qualities) > 0 {
		a.liveCellQualityMenu(c, l, cell, paneKey)
	}

	if w >= 430 && len(cell.plan.Lines) > 1 {
		a.liveCellLineMenu(c, l, cell, paneKey)
	}

	// Reload stream
	if w >= 285 && iconButton(c.Key(paneKey+"-reload"), iconRefresh, 13, iconCol, "刷新画面").
		Tooltip(tl("重新连接直播流 (R)")).Clicked() {
		a.liveReloadCell(slotIdx)
	}

	// Fullscreen / Exit Fullscreen
	fsLbl := onOff(full, "退出全屏", "全屏")
	if w >= 285 && iconButton(c.Key(paneKey+"-fs"), onOff(full, iconShrink, iconExpand), 13, iconCol, fsLbl).
		Tooltip(tl(onOff(full, "退出全屏 (F)", "全屏播放 (F)"))).Clicked() {
		a.liveToggleFullScreen(slotIdx)
	}

	// Clear slot
	if iconButton(c.Key(paneKey+"-close"), iconClose, 13, iconCol, "关闭画面").
		Tooltip(tl("关闭该画面直播")).Clicked() {
		a.liveCloseCell(slotIdx)
	}
}

const liveCellBarHeight = 44

// Volume precedes fit and window controls on the right, as on the Bili player.
func (a *app) liveCellBar(c *ui.Context, l *liveApp, cell *liveCell, paneKey string, w, alpha float32, want bool) {
	slotIdx := cell.idx
	live := cell.state != livepkg.StateOffline
	narrow := w < 440
	pipSlot, _ := a.livePipCell()
	inPip := pipSlot == slotIdx
	bar := ui.Row(c.Key(paneKey+"-hud")).Absolute().Left(0).Right(0).Bottom(0).Height(liveCellBarHeight).PaddingX(8).Gap(2).
		AlignItems(ui.Center).Opacity(alpha).Gradient(ui.RGBA(0, 0, 0, 0), ui.RGBA(0, 0, 0, 0.68), 180)
	if !want {
		bar.PassThrough()
	}
	bar.Children(func() {
		if live {
			if iconButton(c.Key(paneKey+"-pp"), onOff(cell.paused, iconPlay, iconPause), 15, white, onOff(cell.paused, "继续播放", "暂停播放")).Clicked() {
				a.liveTogglePlayForCell(cell)
			}
			dmOn := l.showsDanmaku(cell)
			if chip(c.Key(paneKey+"-dm-tog"), "弹", dmOn).Label(tl(onOff(dmOn, "关闭弹幕", "开启弹幕"))).
				Tooltip(tl(onOff(dmOn, "关闭弹幕 (B)", "开启弹幕 (B)"))).Clicked() {
				a.liveToggleDanmakuForCell(cell)
			}
			if !narrow {
				open := cell.menuOpen == "dmset"
				a.danmakuSettingsButton(c, paneKey+"-dm-set", &open, nil)
				switch {
				case open:
					cell.menuOpen = "dmset"
				case cell.menuOpen == "dmset":
					cell.menuOpen = ""
				}
			}
			if !inPip && (w >= 340 || cell.menuOpen == "delay") {
				a.liveCellDelayMenu(c, l, cell, paneKey)
			}
		}
		ui.Box(c).Grow(1)
		if live {
			a.liveCellVolumeControl(c, l, cell, paneKey)
			if !narrow && !inPip {
				fitLbl := onOff(cell.isCover(), "适应画面", "铺满去黑边")
				if chip(c.Key(paneKey+"-fit"), onOff(cell.isCover(), "铺满", "适应"), cell.isCover()).Label(tl(fitLbl)).Tooltip(tl(fitLbl)).Clicked() {
					cell.videoFit = onOff(cell.isCover(), "contain", "cover")
				}
			}
			if w >= 260 && iconButton(c.Key(paneKey+"-pip"), iconPip, 15, onOff(inPip, vid.accent, white), onOff(inPip, "关闭小窗", "小窗 (P)")).Clicked() {
				a.liveTogglePip(slotIdx)
			}
			theater := a.theater && !a.fullScreen()
			if w >= 295 && iconButton(c.Key(paneKey+"-theater"), onOff(theater, iconUnfill, iconFillWindow), 15, white, onOff(theater, "退出网页全屏 (Y)", "网页全屏 (Y)")).Clicked() {
				if a.fullScreen() && a.win == nil {
					a.winFS = false
					a.theater = true
				} else {
					a.toggleTheater()
				}
			}
			full := a.videoFull()
			if iconButton(c.Key(paneKey+"-fs-bar"), onOff(full, iconShrink, iconExpand), 15, white, onOff(full, "退出全屏", "全屏播放")).
				Tooltip(tl(onOff(full, "退出全屏 (F)", "全屏播放 (F)"))).Clicked() {
				a.liveToggleFullScreen(slotIdx)
			}
		}
		chatHere := l.chatOpen
		chatLbl := onOff(chatHere, "收起互动栏 (X)", "互动：看弹幕、发弹幕 (X)")
		b := ui.ButtonBase(c.Key(paneKey + "-chat")).Row().Height(26).PaddingX(onOff(narrow, float32(7), 10)).Gap(5).Radius(13).
			AlignItems(ui.Center).FocusRing(false).Label(tl(onOff(chatHere, "收起互动栏", "互动"))).Tooltip(tl(chatLbl))
		switch {
		case chatHere:
			b.Background(pal.accent)
		case b.Hovered():
			b.Background(ui.RGBA(255, 255, 255, 0.24))
		default:
			b.Background(ui.RGBA(255, 255, 255, 0.14))
		}
		b.Children(func() {
			ui.Icon(c, iconComment).Size(13, 13).TextColor(white)
			if !narrow {
				ui.Text(c, tl("互动")).FontSize(12).FontWeight(600).TextColor(white).SingleLine()
			}
		})
		if b.Clicked() {
			a.liveChatFor(slotIdx)
		}
	})
}

// liveCellMenu is the live room's right-click menu.
func (a *app) liveCellMenu(m *ui.Menu, slotIdx int) {
	l := a.ensureLive()
	cell := l.cells[slotIdx]
	if !cell.hasRoom() {
		return
	}
	pipSlot, _ := a.livePipCell()
	if m.Item(tl(onOff(cell.paused, "继续播放", "暂停播放"))).Chosen() {
		a.liveToggleCellPlay(slotIdx)
	}
	if m.Item(tl("刷新画面")).Shortcut(0, ui.KeyR).Chosen() {
		a.liveReloadCell(slotIdx)
	}
	m.Separator()
	if m.Item(tl("弹幕")).Checked(l.showsDanmaku(cell)).Shortcut(0, ui.KeyB).Chosen() {
		a.liveToggleCellDanmaku(slotIdx)
	}
	if m.Item(tl("互动")).Checked(l.chatOpen).Shortcut(0, ui.KeyX).Chosen() {
		a.liveChatFor(slotIdx)
	}
	if m.Item(tl("小窗播放")).Checked(pipSlot == slotIdx).Shortcut(0, ui.KeyP).Chosen() {
		a.liveTogglePip(slotIdx)
	}
	a.liveStreamMenu(m, cell)
	a.liveDelaySubmenu(m, cell)
	m.Separator()
	full := a.videoFull()
	if m.Item(tl(onOff(full, "退出全屏", "全屏播放"))).Shortcut(0, ui.KeyF).Chosen() {
		a.liveToggleFullScreen(slotIdx)
	}
	if m.Item(tl("复制直播间链接")).Chosen() {
		a.biliCopy(livepkg.CanonicalURL(cell.platform, cell.roomID), "已复制直播间链接")
	}
	if m.Item(tl("关闭画面")).Danger().Chosen() {
		a.liveCloseCell(slotIdx)
	}
}

func (a *app) liveStreamMenu(m *ui.Menu, cell *liveCell) {
	if len(cell.plan.Qualities) > 1 {
		m.Submenu(tl("画质"), func(m *ui.Menu) {
			for _, q := range cell.plan.Qualities {
				label := q.Label
				if q.Locked {
					label += " · 扫码解锁"
				}
				if m.Item(rawStr(label)).Radio(q.Active).Chosen() {
					a.livePickQualityForCell(cell, q)
				}
			}
		})
	}
	if len(cell.plan.Lines) > 1 {
		m.Submenu(tl("线路"), func(m *ui.Menu) {
			for _, ln := range cell.plan.Lines {
				if m.Item(rawStr(ln.Label)).Radio(cell.lineActive(ln)).Chosen() {
					cell.lineID = ln.ID
					a.liveLoadStreamForCell(cell, true)
				}
			}
		})
	}
}

// livePickQuality plays a cell at quality q; one locked behind signing in
// opens that platform's 扫码 instead.
func (a *app) livePickQuality(slotIdx int, q livepkg.Quality) {
	a.livePickQualityForCell(a.ensureLive().cells[slotIdx], q)
}

func (a *app) livePickQualityForCell(cell *liveCell, q livepkg.Quality) {
	cell.menuOpen = ""
	if q.Locked {
		a.liveCellLogin(cell)
		return
	}
	cell.qualityID = q.ID
	a.liveLoadStreamForCell(cell, false)
}

func (a *app) liveCloseCell(slotIdx int) {
	l := a.ensureLive()
	if !l.cells[slotIdx].hasRoom() {
		return
	}
	if l.pipSlot == slotIdx {
		a.liveClosePip()
	}
	l.cells[slotIdx].clearRoom()
	a.liveSlotEmptied(slotIdx)
}

func (a *app) liveSlotEmptied(_ int) {
	if a.mode == modeLive && !a.livePlaying() && a.enlarged() {
		a.liveExitFullScreen()
	}
	a.liveApplyVolume()
	a.redraw()
}

func (a *app) liveEmptyCellStage(c *ui.Context, l *liveApp, slotIdx int) {
	ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Padding(20).Gap(8).Children(func() {
		ui.Box(c).Size(38, 38).Radius(19).Center().Background(pal.pillBg).Border(1, pal.pillBorder).Children(func() {
			ui.Icon(c, iconLive).Size(18, 18).TextColor(pal.muted)
		})
		ui.Text(c, tl("等待选择直播间")).FontSize(13.5).FontWeight(600).TextColor(pal.muted)
		ui.Text(c, tl("点击左侧已关注主播，或粘贴直播间链接 / 口令立即开看")).FontSize(11.5).TextColor(pal.faint).TextAlign(ui.Center).MaxLines(2)

		// Offer quick-open pills for up to 3 live followed streamers not currently playing.
		var quick []livepkg.Channel
		for _, ch := range l.filteredChannels() {
			if l.isChannelPlaying(ch) {
				continue
			}
			if st, ok := l.roomStatus(ch); ok && st.State == livepkg.StateLive {
				quick = append(quick, ch)
				if len(quick) == 3 {
					break
				}
			}
		}
		if len(quick) > 0 {
			ui.Row(c).Gap(6).Wrap().Justify(ui.Center).Padding(4, 0, 0, 0).Children(func() {
				for _, qch := range quick {
					ch := qch
					pCol := livePlatformColor(ch.Platform)
					b := ui.ButtonBase(c.Key(fmt.Sprintf("empty-quick-%d-%s", slotIdx, ch.ID))).
						Row().Height(24).PaddingX(9).Gap(4).Radius(12).AlignItems(ui.Center).FocusRing(false).
						Background(pCol.Alpha(0.14)).Border(1, pCol.Alpha(0.45)).Label(rawStr(ch.Name))
					b.Children(func() {
						ui.Box(c).Size(5, 5).Radius(2.5).Background(ui.Hex("#10b981"))
						rawText(c, ch.Name).FontSize(11.5).FontWeight(600).TextColor(pal.text).SingleLine()
					})
					if b.Clicked() {
						a.livePlayChannelInSlot(slotIdx, ch)
					}
				}
			})
		}
	})
}

func (a *app) liveCellQualityMenu(c *ui.Context, l *liveApp, cell *liveCell, paneKey string) {
	btn := ui.ButtonBase(c.Key(paneKey+"-qbtn")).Height(20).PaddingX(6).Radius(5).Center().
		FocusRing(false).Background(pal.pillBg).Border(1, pal.pillBorder).Label(tl("切换画质"))
	btn.Children(func() {
		rawText(c, cell.qualityShown()).FontSize(10.5).FontWeight(500).TextColor(pal.text).SingleLine()
	})
	if btn.Clicked() {
		l.focusCell(cell)
		cell.menuOpen = onOff(cell.menuOpen == "quality", "", "quality")
	}
	open := cell.menuOpen == "quality"
	ui.PopoverBase(c.Key(paneKey+"-qmenu"), btn, &open, func(panel ui.Element) {
		panel.AttachTo(btn, ui.AnchorBottomRight, ui.AnchorTopRight).Margin(4, 0, 0, 0)
		panel.Padding(5).Gap(2).
			Width(156).Radius(10).Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 10, 24, -6, pal.cardShadow)
		panel.Children(func() {
			for _, q := range cell.plan.Qualities {
				opt := q
				// A locked one is no dead end: it opens the platform's 扫码.
				item := ui.ButtonBase(c.Key(paneKey + "-q:" + opt.ID)).Row().Height(28).PaddingX(8).Gap(6).Radius(6).
					AlignItems(ui.Center).FocusRing(false).Label(rawStr(opt.Label))
				if opt.Active {
					item.Background(pal.accent.Alpha(0.14))
				} else if item.Hovered() {
					item.Background(pal.popoverHover)
				}
				item.Children(func() {
					rawText(c, opt.Label).FontSize(12).FontWeight(onOff(opt.Active, 700, 500)).
						TextColor(onOff(opt.Active, pal.accent, onOff(opt.Locked, pal.muted, pal.text))).Grow(1).SingleLine()
					if opt.Locked {
						ui.Text(c, tl("扫码解锁")).FontSize(10.5).FontWeight(600).TextColor(pal.accent).SingleLine()
					}
					if opt.Active {
						ui.Icon(c, iconCheck).Size(12, 12).TextColor(pal.accent)
					}
				})
				if item.Clicked() {
					a.livePickQualityForCell(cell, opt)
				}
			}
		})
	})
	if !open && cell.menuOpen == "quality" {
		cell.menuOpen = ""
	}
}

func (a *app) liveCellLineMenu(c *ui.Context, l *liveApp, cell *liveCell, paneKey string) {
	btn := ui.ButtonBase(c.Key(paneKey+"-lbtn")).Height(20).PaddingX(6).Radius(5).Center().
		FocusRing(false).Background(pal.pillBg).Border(1, pal.pillBorder).Label(tl("切换线路"))
	btn.Children(func() {
		rawText(c, cell.lineShown()).FontSize(10.5).FontWeight(500).TextColor(pal.text).SingleLine()
	})
	if btn.Clicked() {
		l.focusCell(cell)
		cell.menuOpen = onOff(cell.menuOpen == "line", "", "line")
	}
	open := cell.menuOpen == "line"
	ui.PopoverBase(c.Key(paneKey+"-lmenu"), btn, &open, func(panel ui.Element) {
		panel.AttachTo(btn, ui.AnchorBottomRight, ui.AnchorTopRight).Margin(4, 0, 0, 0)
		panel.Padding(5).Gap(2).
			Width(172).Radius(10).Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 10, 24, -6, pal.cardShadow)
		panel.Children(func() {
			for _, ln := range cell.plan.Lines {
				opt := ln
				opt.Active = cell.lineActive(ln)
				item := ui.ButtonBase(c.Key(paneKey + "-ln:" + opt.ID)).Row().Height(28).PaddingX(8).Gap(6).Radius(6).
					AlignItems(ui.Center).FocusRing(false).Label(rawStr(opt.Label))
				if opt.Active {
					item.Background(pal.accent.Alpha(0.14))
				} else if item.Hovered() {
					item.Background(pal.popoverHover)
				}
				item.Children(func() {
					rawText(c, opt.Label).FontSize(12).FontWeight(onOff(opt.Active, 700, 500)).
						TextColor(onOff(opt.Active, pal.accent, pal.text)).Grow(1).SingleLine()
					if opt.Active {
						ui.Icon(c, iconCheck).Size(12, 12).TextColor(pal.accent)
					}
				})
				if item.Clicked() {
					cell.lineID = opt.ID
					cell.menuOpen = ""
					a.liveLoadStreamForCell(cell, true)
				}
			}
		})
	})
	if !open && cell.menuOpen == "line" {
		cell.menuOpen = ""
	}
}

func (a *app) liveCellVolumeControl(c *ui.Context, l *liveApp, cell *liveCell, paneKey string) {
	_, muted := a.liveGainForCell(cell)
	silent := muted || cell.volume == 0
	b := iconButton(c.Key(paneKey+"-mute"), onOff(silent, iconMuted, iconVolume), 17, white, onOff(silent, "取消静音", "静音"))
	if b.Clicked() {
		l.focusCell(cell)
		a.liveToggleMuteForCell(cell)
	}
	open := volumeHovered(b, cell.volumeRect, cell.volumeHeld)
	if open {
		cell.menuOpen = "volume"
	} else {
		cell.volumeRect, cell.volumeHeld = ui.Rect{}, false
	}
	barMenuRect(c, paneKey+"-vmenu", b, &open, 48, func() {
		v := onOff(silent, 0, cell.volume)
		ui.Text(c, fmt.Sprintf("%d%%", int(math.Round(v*100)))).FontSize(12).TextColor(vid.text).AlignSelf(ui.Center).Margin(4, 0)
		if volumeSlider(c.Key(paneKey+"-vslider"), &v, liveMaxVolume, 0.05, "画面音量", &cell.volumeHeld) {
			l.focusCell(cell)
			a.liveSetVolumeForCell(cell, v)
		}
		reset := ui.ButtonBase(c.Key(paneKey + "-vreset")).Height(24).FillWidth().Center().Radius(5).FocusRing(false).Label(tl("重置为 100%"))
		if reset.Hovered() {
			reset.Background(vid.press)
		}
		reset.Children(func() { ui.Text(c, "100%").FontSize(11).TextColor(vid.text).SingleLine() })
		if reset.Clicked() {
			l.focusCell(cell)
			a.liveSetVolumeForCell(cell, 1)
		}
	}, &cell.volumeRect)
	if !open && cell.menuOpen == "volume" {
		cell.menuOpen = ""
	}
}

func (a *app) livePlayback() (playbackState, bool) {
	l := a.ml
	if l == nil {
		return playbackState{}, false
	}
	idx := l.focusedPlaySlot()
	cell := l.cells[idx]
	if !cell.hasRoom() {
		return playbackState{}, false
	}
	return playbackState{
		vp: cell.pl.vp, title: cell.displayTitle(), artist: cell.anchor,
		paused: cell.paused, toggle: func() { a.liveToggleCellPlay(idx) }, live: true,
	}, true
}
