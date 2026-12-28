package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
	"douyin/internal/hub"
	"douyin/internal/media"
	"douyin/internal/tvbox"
)

const (
	tvDrawerEpisodes   = 0
	tvDrawerDetail     = 1
	tvEpisodeGroupSize = 30
	tvEpisodeGroupMin  = 40 // fewer episodes show in one list
	tvSaveEvery        = 5 * time.Second
)

// tvTrackProvider exposes container audio tracks and live-collected embedded
// subtitles from the active playback stream (implemented by *media.Live).
type tvTrackProvider interface {
	MKVTracks() (audio []media.AudioTrack, activeAudio uint64, subs []media.SubtitleTrack)
	MKVSubtitleAt(trackNum uint64, at time.Duration) string
}

// tvPlayer is MyTV's active player: a VOD episode on one route.
type tvPlayer struct {
	// VOD
	site          tvbox.Site
	vod           tvbox.Vod
	detail        tvbox.VodDetail
	detailLoading bool
	detailLoaded  bool
	detailErr     string
	detailGen     int
	routeIdx      int
	manualRoute   bool
	showCuts      bool
	epIdx         int
	epGroup       int
	wantRoute   string
	wantEp      int
	favorite    bool

	// 片源: the same title on other sites, from 同片归并.
	collection  []tvbox.DetailSource
	altSources  []tvbox.Vod
	altIdx      int
	triedRoutes map[int]bool
	triedAlts   map[int]bool

	res       *tvbox.PlayResult
	streamIdx int

	pl       players
	loading  bool
	status   string
	cancel   context.CancelFunc
	loadGen  int
	errMsg   string
	paused   bool
	finished bool
	seeking  bool
	dragging bool
	resume   time.Duration
	lastAt   time.Duration
	seekTo   time.Duration
	seekWait seekWait
	dragAt   float32

	dm            tvDanmaku
	hud           hgStageHUD
	speedOpen     bool
	volumeOpen    bool
	streamOpen    bool
	audioMenuOpen bool
	subMenuOpen   bool

	// 片头片尾: the title's skip rule, and where a freshly opened stream
	// starts, settled once its duration is known (AVPlayer reports 0 at first).
	skip         dramaSkip
	introDone    bool // the intro was skipped once this episode
	startPending bool
	startAt      time.Duration

	drawerOpen   bool
	drawerInit   bool
	drawerFull   theaterDrawer
	drawerTab    int
	epScroll     ui.ScrollState
	detailScroll ui.ScrollState

	cues       []tvbox.SubtitleCue
	cueIndex   tvbox.SubtitleIndex
	subIdx     int // -1 off
	subLoading bool
	subGen     int

	// Container-embedded MKV tracks (multi-audio + live-extracted text subtitles).
	audioTracks   []media.AudioTrack
	audioTrackNum uint64
	wantAudioNum  uint64
	embedSubs     []media.SubtitleTrack
	embedSubNum   uint64 // active embedded subtitle track number; 0 = off
	embedSubAuto  bool   // true once initial auto-selection ran or user chose/cleared

	lastSave time.Time
}

func (tp *tvPlayer) failed() bool {
	return tp != nil && (tp.errMsg != "" || tp.detailErr != "")
}

func (tp *tvPlayer) route() (tvbox.PlayRoute, bool) {
	if tp == nil || tp.routeIdx < 0 || tp.routeIdx >= len(tp.detail.Routes) {
		return tvbox.PlayRoute{}, false
	}
	return tp.detail.Routes[tp.routeIdx], true
}

func (tp *tvPlayer) episodes() []tvbox.Episode {
	r, _ := tp.route()
	return r.Episodes
}

func (tp *tvPlayer) episode() (tvbox.Episode, bool) {
	eps := tp.episodes()
	if tp.epIdx < 0 || tp.epIdx >= len(eps) {
		return tvbox.Episode{}, false
	}
	return eps[tp.epIdx], true
}

// sourceLabel names where the VOD comes from: the site's protocol.
func (tp *tvPlayer) sourceLabel() string {
	return tvJoin(tp.site.Name, tp.site.Type.Label())
}

func (tp *tvPlayer) title() string {
	return tvFirst(tp.vod.Title, tp.detail.Vod.Title, tp.vod.ID)
}

// series reports whether the VOD has multiple episodes.
func (tp *tvPlayer) series() bool {
	return len(tp.episodes()) > 1
}

// streamURL is the address playing (or to play): the chosen quality or the
// resolved URL.
func (tp *tvPlayer) streamURL() string {
	if tp.res == nil {
		return ""
	}
	if tp.streamIdx >= 0 && tp.streamIdx < len(tp.res.Streams) && tp.res.Streams[tp.streamIdx].URL != "" {
		return tp.res.Streams[tp.streamIdx].URL
	}
	return tp.res.URL
}

func (tp *tvPlayer) headers() map[string]string {
	if tp.res == nil {
		return nil
	}
	return tp.res.Headers
}

func (tp *tvPlayer) stageKey() string {
	return fmt.Sprintf("%s:%s:%d:%d", tp.site.Key, tp.vod.ID, tp.routeIdx, tp.vodEpisodeIndex())
}

func (tp *tvPlayer) resetContainerTracks() {
	tp.audioMenuOpen = false
	tp.audioTracks, tp.audioTrackNum, tp.wantAudioNum = nil, 0, 0
	tp.embedSubs, tp.embedSubNum, tp.embedSubAuto = nil, 0, false
}

func (tp *tvPlayer) trackProvider() tvTrackProvider {
	if tp == nil {
		return nil
	}
	if tp.pl.live != nil {
		return tp.pl.live
	}
	if p, ok := tp.pl.vp.(tvTrackProvider); ok {
		return p
	}
	return nil
}

func (tp *tvPlayer) hasSubtitleActive() bool {
	return (tp.subIdx >= 0 && len(tp.cues) > 0) || tp.embedSubNum != 0
}

func (tp *tvPlayer) activeSubtitle(at time.Duration) string {
	if tp.embedSubNum != 0 {
		if prov := tp.trackProvider(); prov != nil {
			return prov.MKVSubtitleAt(tp.embedSubNum, at)
		}
		return ""
	}
	if tp.subIdx >= 0 && len(tp.cues) > 0 {
		return tp.cueIndex.Active(at)
	}
	return ""
}

func (tp *tvPlayer) releasePlayer() {
	if tp == nil {
		return
	}
	if tp.cancel != nil {
		tp.cancel()
		tp.cancel = nil
	}
	tp.dm.stop()
	tp.loading = false
	tp.loadGen++
	tp.pl.close()
	tp.pl = players{}
	tp.seeking = false
}

func (tp *tvPlayer) isSeeking() bool {
	if tp.pl.live != nil {
		return tp.pl.live.Seeking()
	}
	if cp, ok := tp.pl.vp.(hgClockPlayer); ok {
		return cp.Seeking()
	}
	return false
}

func (tp *tvPlayer) at() time.Duration {
	return tp.pl.at(tp.resume)
}

func (tp *tvPlayer) currentPos() time.Duration {
	if tp.seeking && tp.isSeeking() {
		return tp.seekTo
	}
	return tp.at()
}

func (tp *tvPlayer) duration() time.Duration {
	if tp.pl.vp == nil {
		return 0
	}
	return tp.pl.duration(true)
}

func (tp *tvPlayer) ended(at, dur time.Duration) bool {
	if tp.pl.vp == nil || tp.paused || tp.finished || (tp.seeking && tp.isSeeking()) {
		return false
	}
	if errors.Is(tp.pl.vp.Err(), io.EOF) {
		return true
	}
	if sp, ok := tp.pl.vp.(*streamPlayer); ok && sp.engine != nil && sp.engine.Ended() {
		return true
	}
	return dur > 2*time.Second && at >= dur-300*time.Millisecond
}

func (tp *tvPlayer) applyVolume(gain float64, muted bool) {
	tp.pl.applyVolume(gain, muted)
}

func (tp *tvPlayer) applySpeed(speed float64) {
	tp.pl.applySpeed(speed)
}

func (tp *tvPlayer) playMedia(gain float64, muted bool) {
	tp.pl.playMedia(gain, muted)
}

func (tp *tvPlayer) pauseMedia() {
	tp.pl.pauseMedia()
}

func (tp *tvPlayer) seekMedia(t time.Duration) {
	tp.pl.seekMedia(t)
	tp.dm.field.seek(t)
	tp.seekTo, tp.seeking = t, true
	tp.lastAt, tp.resume = t, t
	tp.finished = false
}

// --- App-level lifecycle & controls ---

func (a *app) tvPlaying() bool {
	if a.mode != modeTVBox || a.tv == nil {
		return false
	}
	top := a.tv.top()
	return top != nil && top.kind == tvPagePlayer
}

func (a *app) tvApplyVolume(gain float64, muted bool) {
	if a.tv != nil && a.tv.player != nil {
		a.tv.player.applyVolume(gain, muted)
	}
}

func (a *app) tvApplySpeed(speed float64) {
	if a.tv != nil && a.tv.player != nil {
		a.tv.player.applySpeed(speed)
	}
}

func (a *app) tvStopPlayer() {
	if a.tv != nil && a.tv.player != nil {
		a.tvCheckpoint(true)
		tp := a.tv.player
		tp.releasePlayer()
		tp.detailGen++
		tp.subGen++
		a.tv.player = nil
	}
	a.dropPicture(modeTVBox)
	if a.enlarged() {
		a.setFullScreen(false)
	}
}

// tvEnsurePlayerResumed reopens the stream at its saved position when
// returning to MyTV after tvSuspend released it.
func (a *app) tvEnsurePlayerResumed() {
	t := a.tv
	if t == nil || t.player == nil {
		return
	}
	tp := t.player
	if tp.pl.vp != nil || tp.loading || tp.detailLoading || tp.failed() || tp.finished {
		return
	}
	switch {
	case tp.res != nil:
		a.tvOpenStream(tp, tp.resume)
	case !tp.detailLoaded:
		a.tvLoadDetail(tp)
	default: // suspended while the address was resolving
		a.tvPlayEpisode(tp.routeIdx, max(0, tp.epIdx), tp.resume)
	}
}

func (a *app) tvPlayerEscape() bool {
	if a.tv == nil || a.tv.player == nil {
		return false
	}
	tp := a.tv.player
	if tp.menuOpen() {
		a.tvCloseMenus(tp)
		return true
	}
	return false
}

// tvCheckpoint saves the VOD episode and position to MyTV's history and the
// cross-mode timeline, at most every tvSaveEvery unless forced.
func (a *app) tvCheckpoint(force bool) {
	t := a.tv
	if t == nil || t.player == nil {
		return
	}
	tp := t.player
	ep, ok := tp.episode()
	if !ok || tp.vod.ID == "" {
		return
	}
	pos := tp.currentPos()
	if pos <= 0 {
		return
	}
	now := time.Now()
	if !force && !tp.lastSave.IsZero() && now.Sub(tp.lastSave) < tvSaveEvery {
		return
	}
	tp.lastSave = now
	route, _ := tp.route()
	dur := tp.duration()
	epIdx := tp.vodEpisodeIndex()
	if t.store != nil {
		_ = t.store.SaveHistory(tvbox.HistoryEntry{
			SiteKey:     tp.site.Key,
			SiteName:    tp.site.Name,
			VodID:       tp.vod.ID,
			Title:       tp.title(),
			CoverURL:    tp.vod.CoverURL,
			RouteFlag:   route.Flag,
			EpisodeIdx:  epIdx,
			EpisodeName: ep.Name,
			Position:    pos,
			Duration:    dur,
			UpdatedAt:   now,
		})
	}
	a.recordItem(hub.Item{
		Source:   hub.TVBox,
		ID:       tvHubEncodeID(tp.site.Key, tp.vod.ID),
		Episode:  epIdx + 1,
		Title:    tp.title(),
		Author:   tvJoin(tp.site.Name, ep.Name),
		Cover:    tp.vod.CoverURL,
		Duration: dur,
		Progress: pos,
	})
}

// vodEpisodeIndex identifies the episode within its VOD.
func (tp *tvPlayer) vodEpisodeIndex() int {
	return tp.epIdx
}

func (a *app) tvTogglePlay() {
	if a.tv == nil || a.tv.player == nil {
		return
	}
	tp := a.tv.player
	if tp.pl.vp == nil {
		return
	}
	if tp.finished {
		tp.finished = false
		tp.dm.field = dmField{}
		tp.seekMedia(0)
		tp.seekWait.start()
		tp.paused = false
		tp.playMedia(a.sound(modeTVBox))
		return
	}
	tp.paused = !tp.paused
	if tp.paused {
		a.tvCheckpoint(true)
		tp.pauseMedia()
	} else {
		volumeNow.Store(a.loudness())
		tp.playMedia(a.sound(modeTVBox))
	}
}

func (a *app) tvSeek(tp *tvPlayer, target time.Duration) {
	if tp == nil || tp.pl.vp == nil {
		return
	}
	dur := tp.duration()
	if a.tv != nil && seekRunsOut(tp.paused, tp.currentPos(), target, dur) {
		if !tp.finished {
			a.tvFinish(tp)
		}
		return
	}
	if dur > time.Second {
		target = min(target, dur-time.Second)
	}
	tp.seekMedia(max(0, target))
	tp.seekWait.start()
}

func (a *app) tvSeekRelative(d time.Duration) {
	if a.tv != nil && a.tv.player != nil {
		tp := a.tv.player
		a.tvSeek(tp, tp.currentPos()+d)
	}
}

func (a *app) tvStepEpisode(delta int) {
	if a.tv == nil || a.tv.player == nil {
		return
	}
	tp := a.tv.player
	next := tp.epIdx + delta
	if next >= 0 && next < tvbox.MainCount(tp.episodes()) {
		a.tvPlayEpisode(tp.routeIdx, next, 0)
	}
}

// --- Opening a VOD ---

// tvOpenVod opens v, resuming its saved episode and position if any.
func (a *app) tvOpenVod(v tvbox.Vod) { a.tvOpenCollection(v, nil) }

func (a *app) tvOpenCollection(v tvbox.Vod, sources []tvbox.DetailSource) {
	t := a.ensureTV()
	epIdx, route, pos := -1, "", time.Duration(0)
	if t.store != nil {
		if h, ok := t.store.LookupHistory(v.SiteKey, v.ID); ok {
			epIdx, route, pos = h.EpisodeIdx, h.RouteFlag, h.Position
		}
	}
	a.tvOpenCollectionAt(v.SiteKey, v, epIdx, route, pos, sources)
}

// tvOpenVodAt opens v on siteKey at episode epIdx of route (or the first
// route) from progress, waiting for the subscription when it is not loaded.
func (a *app) tvOpenVodAt(siteKey string, v tvbox.Vod, epIdx int, route string, progress time.Duration) {
	a.tvOpenCollectionAt(siteKey, v, epIdx, route, progress, nil)
}

func (a *app) tvOpenCollectionAt(siteKey string, v tvbox.Vod, epIdx int, route string, progress time.Duration, sources []tvbox.DetailSource) {
	t := a.ensureTV()
	if v.Folder && v.ID != "" {
		// Posted: the click comes from inside the poster list, whose state
		// opening the folder resets.
		a.post(func() { a.tvOpenFolder(siteKey, v) })
		return
	}
	if v.SearchOnly() {
		// Recommendation walls (e.g. 豆瓣 / 片单) emit items with empty vod_id;
		// clicking them jumps to global search across playable sites.
		if title := strings.TrimSpace(v.Title); title != "" {
			a.tvSearch(title)
		}
		return
	}
	if t.loaded == nil {
		if len(t.state.Subscriptions) == 0 && t.activeSub.URL == "" {
			a.toast = "请先添加 TVBox 订阅"
			return
		}
		t.pendingOpen = &tvOpenReq{siteKey: siteKey, vod: v, epIdx: epIdx, route: route, progress: progress}
		a.tvEnsureActiveLoaded()
		a.tvEnsureSubLoaded()
		return
	}
	site, ok := t.site(siteKey)
	if !ok {
		a.toast = "当前订阅中没有站点「" + tvFirst(v.SiteName, siteKey) + "」"
		return
	}
	if v.Action != "" {
		a.toast = "当前版本不支持该交互动作"
		return
	}
	v.SiteKey = site.Key
	v.SiteName = tvFirst(v.SiteName, site.Name)
	tp := &tvPlayer{
		site:       site,
		vod:        v,
		epIdx:      -1,
		wantRoute:  route,
		collection: sources,
		wantEp:     epIdx,
		resume:     max(0, progress),
		subIdx:     -1,
	}
	if t.store != nil {
		tp.favorite = t.store.IsFavorite(site.Key, v.ID)
	}
	a.tvPushPlayer(&tvPage{kind: tvPagePlayer, title: tp.title()}, tp)
	a.tvLoadDetail(tp)
}

// tvOpenMergedVod opens one title found on several sources: the one watched
// before, else the fastest probed site, else the first; the others become
// the player's 片源.
func (a *app) tvOpenMergedVod(m tvbox.MergedVod) {
	t := a.ensureTV()
	if len(m.Hits) == 0 {
		return
	}
	pick := -1
	if t.store != nil {
		for i, v := range m.Hits {
			if _, ok := t.store.LookupHistory(v.SiteKey, v.ID); ok {
				pick = i
				break
			}
		}
	}
	if pick < 0 {
		pick = max(0, t.fastestProbe(m.Hits))
	}
	prev := t.player
	lead := m.Hits[pick]
	sources := tvbox.CollectionSources(m.Hits, t.sites(), lead)
	a.tvOpenCollection(lead, sources)
	if tp := t.player; tp != nil && tp != prev && len(m.Hits) > 1 {
		if len(sources) == 0 {
			tp.altSources, tp.altIdx = m.Hits, pick
			return
		}
		tp.altSources = []tvbox.Vod{lead}
		for _, v := range m.Hits {
			if !slices.ContainsFunc(sources, func(s tvbox.DetailSource) bool { return s.Site.Key == v.SiteKey && s.ID == v.ID }) {
				tp.altSources = append(tp.altSources, v)
			}
		}
	}
}

// tvSwitchAltSource plays the same title from another 片源, at the same
// episode and position.
func (a *app) tvSwitchAltSource(tp *tvPlayer, idx int) {
	t := a.tv
	if t == nil || tp == nil || idx < 0 || idx >= len(tp.altSources) || idx == tp.altIdx {
		return
	}
	alts, v := tp.altSources, tp.altSources[idx]
	ep, pos := max(0, tp.epIdx), tp.currentPos()
	if tp.epIdx < 0 {
		ep, pos = max(0, tp.wantEp), tp.resume
	}
	a.tvOpenCollectionAt(v.SiteKey, v, ep, "", pos, tp.collection)
	if nt := t.player; nt != nil && nt != tp {
		nt.altSources, nt.altIdx = alts, idx
		nt.drawerOpen, nt.drawerInit, nt.drawerTab = tp.drawerOpen, true, tvDrawerEpisodes
	}
}

func (a *app) tvSwitchFallback(tp *tvPlayer, route, ep int, resume time.Duration) {
	if tp.triedRoutes == nil {
		tp.triedRoutes = map[int]bool{}
	}
	tp.triedRoutes[tp.routeIdx] = true
	a.tvPlayEpisodeCore(tp, route, ep, resume)
	tp.status = fmt.Sprintf("当前线路不可用，正在切换 %s…", tvFirst(tp.detail.Routes[route].Flag, fmt.Sprintf("线路 %d", route+1)))
}

// Keep season numbers when matching filenames, but allow EP02 and 第2集
// on routes that omit the season. A duplicate episode number is ambiguous.
func tvEpisodeNumbers(name string) (season, episode int) {
	if m := tvEpSeasonEpRe.FindStringSubmatch(name); m != nil {
		season, _ = strconv.Atoi(m[1])
		episode, _ = strconv.Atoi(m[2])
	} else if m := tvEpShortEpRe.FindStringSubmatch(name); m != nil {
		episode, _ = strconv.Atoi(m[1])
	} else if m := tvEpLeadNumRe.FindStringSubmatch(name); m != nil && len(m[1]) <= 3 {
		episode, _ = strconv.Atoi(m[1])
	}
	return season, episode
}

// Transcoded episodes can arrive in a different order, or omit a file.
func (tp *tvPlayer) transcodeEpisode(eps []tvbox.Episode) int {
	current, ok := tp.episode()
	if !ok {
		return -1
	}
	name := tvCleanEpisodeRaw(current.Name)
	match := -1
	for i, ep := range eps {
		if name == "" || !strings.EqualFold(tvCleanEpisodeRaw(ep.Name), name) {
			continue
		}
		if match >= 0 {
			return -1
		}
		match = i
	}
	if match >= 0 {
		return match
	}
	if season, number := tvEpisodeNumbers(name); number > 0 {
		for i, ep := range eps {
			s, n := tvEpisodeNumbers(tvCleanEpisodeRaw(ep.Name))
			if n != number || season != 0 && s != 0 && season != s {
				continue
			}
			if match >= 0 {
				return -1
			}
			match = i
		}
		return match
	}
	if !tp.series() && len(eps) == 1 {
		// A single movie may be labelled 正片 on one route and by title on the other.
		for _, s := range []string{name, tvCleanEpisodeRaw(eps[0].Name)} {
			if tvEpShortEpRe.MatchString(s) || tvEpSeasonEpRe.MatchString(s) || tvEpLeadNumRe.MatchString(s) {
				return -1
			}
		}
		return 0
	}
	return match
}

var tvPanAliases = [][]string{
	{"夸克", "夸父", "QUARK"},
	{"UC", "优汐"},
	{"百度", "嘟嘟", "BAIDU"},
	{"阿里", "阿狸", "ALI"},
	{"115", "PAN115"},
	{"天翼", "189", "TIANYI"},
	{"移动", "139", "YIDONG"},
	{"迅雷", "XUNLEI"},
	{"123", "PAN123"},
	{"光鸭", "GUANGYA"},
}

func tvMatchesPanApp(text, app string) bool {
	upperApp := strings.ToUpper(strings.TrimSpace(app))
	upperTxt := strings.ToUpper(text)
	if upperApp == "" || upperTxt == "" {
		return false
	}
	for _, names := range tvPanAliases {
		appHit := false
		for _, alias := range names {
			if strings.HasPrefix(upperApp, alias) || strings.Contains(upperApp, alias) {
				appHit = true
				break
			}
		}
		if !appHit {
			continue
		}
		for _, alias := range names {
			if strings.Contains(upperTxt, alias) {
				return true
			}
		}
	}
	return false
}

var tvOriginalRoute = regexp.MustCompile(`原[画畫]|直[链鏈连連]`)

func tvTranscodeRoute(flag string) bool {
	name, _, _ := strings.Cut(flag, "#")
	return strings.Contains(name, "转码") || strings.Contains(name, "轉碼") || strings.HasSuffix(name, "智") && tvMatchesPanApp(name, "夸克")
}

func (a *app) tvTryTranscode(tp *tvPlayer, resume time.Duration) bool {
	src, ok := tp.route()
	if !ok || !tvOriginalRoute.MatchString(src.Flag) || tvTranscodeRoute(src.Flag) {
		return false
	}
	name, group, _ := strings.Cut(src.Flag, "#")
	bare := strings.Trim(tvOriginalRoute.ReplaceAllString(name, ""), " /、-_") == ""
	route, episode := -1, -1
	for i, r := range tp.detail.Routes {
		if tp.triedRoutes[i] || !tvTranscodeRoute(r.Flag) {
			continue
		}
		target, otherGroup, _ := strings.Cut(r.Flag, "#")
		if group != "" && otherGroup != "" && group != otherGroup {
			continue
		}
		if !bare && !tvMatchesPanApp(target, name) {
			continue
		}
		if match := tp.transcodeEpisode(r.Episodes); match >= 0 {
			if route >= 0 { // A bare direct link must have a unique counterpart.
				return false
			}
			route, episode = i, match
			if !bare {
				break
			}
		}
	}
	if route < 0 {
		return false
	}
	a.tvSwitchFallback(tp, route, episode, resume)
	return true
}

// Try another direct route on the same site, then an untried 片源.
func (a *app) tvFallbackVOD(tp *tvPlayer, resume time.Duration) bool {
	if tp == nil {
		return false
	}
	for i, r := range tp.detail.Routes {
		if i == tp.routeIdx || tp.triedRoutes[i] || tvTranscodeRoute(r.Flag) {
			continue
		}
		idx := tp.epIdx
		if r.Unified && !r.HasEpisode(idx) {
			continue
		}
		if r.Origin != nil && !r.Unified {
			idx = tvbox.MatchEpisode(tp.episodes(), tp.epIdx, r.Episodes)
		}
		if idx < 0 || idx >= len(r.Episodes) || (r.Origin == nil && !tvbox.IsDirectMediaURL(r.Episodes[idx].URL)) {
			continue
		}
		a.tvSwitchFallback(tp, i, idx, resume)
		return true
	}
	if len(tp.altSources) <= 1 {
		return false
	}
	tried := tp.triedAlts
	if tried == nil {
		tried = map[int]bool{}
	}
	tried[tp.altIdx] = true
	if len(tried) >= 4 {
		return false
	}
	for off := 1; off < len(tp.altSources); off++ {
		next := (tp.altIdx + off) % len(tp.altSources)
		if tried[next] {
			continue
		}
		name := tvFirst(tp.altSources[next].SiteName, tp.altSources[next].SiteKey)
		a.tvSwitchAltSource(tp, next)
		if nt := a.tv.player; nt != nil && nt != tp {
			nt.triedAlts = tried
			nt.status = fmt.Sprintf("当前片源不可用，正在切换 %s…", name)
		}
		return true
	}
	return false
}

// tvPushPlayer shows tp on page pg, replacing a player already on top.
func (a *app) tvPushPlayer(pg *tvPage, tp *tvPlayer) {
	t := a.tv
	t.siteMenuOpen = false
	if top := t.top(); top != nil && top.kind != tvPageSearch {
		if t.player != nil {
			a.tvCheckpoint(true)
			t.player.releasePlayer()
			t.player.detailGen++
			t.player.subGen++
		}
		a.dropPicture(modeTVBox)
		t.stack[len(t.stack)-1] = pg
	} else {
		a.tvStopPlayer()
		t.stack = append(t.stack, pg)
	}
	t.player = tp
}

func (a *app) tvLoadDetail(tp *tvPlayer) {
	t := a.tv
	if t == nil || t.svc == nil {
		return
	}
	tp.detailGen++
	gen := tp.detailGen
	tp.detailLoading, tp.detailErr = true, ""
	svc, site, id := t.svc, tp.site, tp.vod.ID
	sources := tp.collection
	var sites []tvbox.Site
	if tvbox.IsBuiltinDongpianSite(site) && len(sources) == 0 {
		sites = t.searchSites(tvSearchMaxSites)
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), tvRequestTimeout)
		var d *tvbox.VodDetail
		var err error
		if len(sources) > 0 && sources[0].Site.Key == site.Key && sources[0].ID == id {
			d, err = tvbox.MergedDetail(ctx, svc.Detail, sources)
		} else {
			d, err = svc.Detail(ctx, site, id)
			if err == nil && (site.Type == tvbox.SiteCMSJSON || site.Type == tvbox.SiteCMSXML) {
				tvbox.FilterVariety(d)
			}
			if err == nil && len(sites) > 0 {
				d = tvbox.CompleteDongpianDetail(ctx, svc, site, id, d, sites)
			}
		}
		tvbox.OrganizeIssues(d)
		cancel()
		a.post(func() {
			if a.tv != t || t.player != tp || tp.detailGen != gen {
				return
			}
			a.tvShowDetail(tp, d, err)
		})
	}()
}

// tvShowDetail shows the detail fetched for the current player tp and plays
// its wanted episode.
func (a *app) tvShowDetail(tp *tvPlayer, d *tvbox.VodDetail, err error) {
	tp.detailLoading = false
	if err == nil && d == nil {
		err = tvbox.ErrNoPlayableURL
	}
	if err != nil {
		tp.detailErr = tvErrorText(err)
		return
	}
	tp.detail = *d
	tp.vod = tvMergeVod(tp.vod, d.Vod)
	routeIdx := tvbox.PickDefaultRoute(d.Routes, tp.wantRoute)
	tp.detailLoaded = len(d.Routes) > 0 && len(d.Routes[routeIdx].Episodes) > 0
	if !tp.detailLoaded {
		tp.detailErr = "这部影片没有可播放的剧集"
		return
	}
	epIdx, resume := tp.wantEp, tp.resume
	if epIdx >= 0 && (d.Routes[routeIdx].Unified || d.Routes[routeIdx].Filtered) && a.tv.store != nil {
		if h, ok := a.tv.store.LookupHistory(tp.site.Key, tp.vod.ID); ok && h.EpisodeIdx == epIdx && h.RouteFlag == tp.wantRoute {
			epIdx = tvbox.HistoryIndex(d.Routes[routeIdx], h)
		}
	}
	if epIdx < 0 || epIdx >= len(d.Routes[routeIdx].Episodes) {
		epIdx, resume = 0, 0
	}
	a.tvPlayEpisode(routeIdx, epIdx, resume)
}

// tvMergeVod keeps what the list knew where the detail leaves it out.
func tvMergeVod(base, d tvbox.Vod) tvbox.Vod {
	out := d
	out.SiteKey, out.SiteName = base.SiteKey, tvFirst(d.SiteName, base.SiteName)
	out.ID = tvFirst(d.ID, base.ID)
	out.Title = tvFirst(d.Title, base.Title)
	out.CoverURL = tvFirst(d.CoverURL, base.CoverURL)
	out.Remarks = tvFirst(d.Remarks, base.Remarks)
	out.Year = tvFirst(d.Year, base.Year)
	out.Area = tvFirst(d.Area, base.Area)
	out.TypeName = tvFirst(d.TypeName, base.TypeName)
	return out
}

// tvPlayEpisode plays episode epIdx of route routeIdx from resume.
func (a *app) tvPlayEpisode(routeIdx, epIdx int, resume time.Duration) {
	t := a.tv
	if t == nil || t.player == nil {
		return
	}
	tp := t.player
	tp.triedRoutes = nil
	if eps := tp.episodes(); len(eps) > 0 && eps[0].Issue > 0 && tp.epIdx != epIdx && !tp.manualRoute {
		routeIdx = 0
	}
	a.tvPlayEpisodeCore(tp, routeIdx, epIdx, resume)
}

// tvPlayEpisodeCore resets for the episode and resolves it from the site.
func (a *app) tvPlayEpisodeCore(tp *tvPlayer, routeIdx, epIdx int, resume time.Duration) {
	t := a.tv
	if t == nil || t.player != tp {
		return
	}
	if routeIdx < 0 || routeIdx >= len(tp.detail.Routes) || epIdx < 0 || epIdx >= len(tp.detail.Routes[routeIdx].Episodes) {
		return
	}
	if tp.detail.Routes[routeIdx].Unified {
		routeIdx = tvbox.RouteForEpisode(tp.detail.Routes, routeIdx, epIdx)
		if routeIdx < 0 {
			return
		}
	}
	if tp.pl.vp != nil && !tp.finished {
		a.tvCheckpoint(true)
	}
	tp.releasePlayer()
	if epIdx != tp.epIdx || routeIdx != tp.routeIdx {
		tp.dm = tvDanmaku{}
	}
	ep := tp.detail.Routes[routeIdx].Episodes[epIdx]
	if tp.detailLoading {
		tp.detailGen++
		tp.detailLoading = false
	}
	tp.routeIdx, tp.epIdx = routeIdx, epIdx
	tp.showCuts = ep.Cut
	tp.epGroup = epIdx / tvEpisodeGroupSize
	tp.wantRoute, tp.wantEp = tp.detail.Routes[routeIdx].Flag, epIdx
	tp.res, tp.streamIdx = nil, 0
	tp.cues, tp.subIdx, tp.subLoading = nil, -1, false
	tp.cueIndex = tvbox.SubtitleIndex{}
	tp.subGen++
	tp.resetContainerTracks()
	tp.errMsg, tp.finished, tp.paused, tp.dragging = "", false, false, false
	tp.resume, tp.lastAt, tp.lastSave = max(0, resume), 0, time.Time{}
	tp.introDone, tp.startPending = false, false
	if t.store != nil {
		site, id := tp.site.Key, tp.vod.ID
		tp.skip = dramaSkip{SkipRule: t.store.GetSkipRule(site, id), save: func(rule tvbox.SkipRule) error {
			state, err := t.store.SetSkipRule(site, id, rule)
			if err == nil {
				t.state = state
			}
			return err
		}}
	}
	a.tvResolve(tp)
}

// tvResolve asks the site for the episode's playable address, then opens it.
func (a *app) tvResolve(tp *tvPlayer) {
	t := a.tv
	ep, ok := tp.episode()
	if t == nil || t.svc == nil || !ok {
		return
	}
	route, _ := tp.route()
	if tp.cancel != nil {
		tp.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	tp.cancel = cancel
	tp.loadGen++
	gen := tp.loadGen
	tp.loading, tp.status, tp.errMsg = true, "正在解析播放地址…", ""
	svc, site := t.svc, tp.site
	routes, index := tp.detail.Routes, tp.epIdx
	site, flag := route.EpisodeSource(site, index)
	go func() {
		rctx, rcancel := context.WithTimeout(ctx, tvRequestTimeout)
		res, err := svc.Play(rctx, site, flag, ep.URL)
		if err == nil && site.Type != tvbox.SiteBuiltin {
			tvbox.CheckEpisodeMenu(rctx, svc, routes, index, res)
		}
		rcancel()
		a.post(func() {
			if a.tv != t || t.player != tp || tp.loadGen != gen || ctx.Err() != nil {
				return
			}
			tp.loading, tp.cancel, tp.status = false, nil, ""
			cancel()
			if err == nil && res == nil {
				err = tvbox.ErrNoPlayableURL
			}
			if err != nil {
				if a.tvTryTranscode(tp, tp.resume) || (route.Origin != nil && a.tvFallbackVOD(tp, tp.resume)) {
					return
				}
				tp.errMsg = tvErrorText(err)
				return
			}
			tp.res = res
			if res.Message != "" {
				a.toast = res.Message
			}
			if len(res.Subs) > 0 {
				a.tvLoadSubtitle(tp, tvPickSubtitle(res.Subs))
			}
			if tp.streamURL() == "" {
				if a.tvTryTranscode(tp, tp.resume) || (route.Origin != nil && a.tvFallbackVOD(tp, tp.resume)) {
					return
				}
				tp.errMsg = tvErrorText(onOff(res.Parse || res.JX, tvbox.ErrNeedWebSniff, tvbox.ErrNoPlayableURL))
				return
			}
			if res.Parse && !tvbox.IsDirectMediaURL(tp.streamURL()) {
				if a.tvTryTranscode(tp, tp.resume) || a.tvFallbackVOD(tp, tp.resume) {
					return
				}
				tp.errMsg = tvErrorText(tvbox.ErrNeedWebSniff)
				return
			}
			a.tvOpenStream(tp, tp.resume)
		})
	}()
}

// tvOpenStream opens tp's current stream address in the built-in player.
func (a *app) tvOpenStream(tp *tvPlayer, resume time.Duration) {
	a.tvOpenStreamCore(tp, resume, false)
}

func (a *app) tvOpenStreamCore(tp *tvPlayer, resume time.Duration, keepPaused bool) {
	t := a.tv
	if t == nil || t.svc == nil {
		return
	}
	url := tp.streamURL()
	if url == "" {
		tp.errMsg = tvErrorText(tvbox.ErrNoPlayableURL)
		return
	}
	tp.releasePlayer()
	ctx, cancel := context.WithCancel(context.Background())
	tp.cancel = cancel
	gen := tp.loadGen
	pauseOnOpen := a.pauseOnOpen()
	tp.loading, tp.errMsg = true, ""
	tp.status = "正在打开视频流…"
	openFn := a.openTVStream
	if openFn == nil {
		openFn = openStreamPlayers
	}
	native := a.win != nil && media.NativeAvailable
	// SplitAudio: a change of speed would stall a video Media Foundation
	// plays with its sound (#26).
	opts := media.StreamOptions{
		Headers:    tp.headers(),
		Client:     t.svc.MediaClient(),
		FilterAds:  t.state.AdsFiltered(),
		SplitAudio: true,
		AudioTrack: tp.wantAudioNum,
	}
	go func() {
		pl, err := openFn(ctx, url, opts, native, true)
		a.post(func() { a.tvFinishStream(tp, gen, ctx, cancel, pl, resume, keepPaused || pauseOnOpen(), err) })
	}()
}

func (a *app) tvFinishStream(tp *tvPlayer, gen int, ctx context.Context, cancel context.CancelFunc, pl players, resume time.Duration, paused bool, err error) {
	t := a.tv
	if t == nil || t.player != tp || tp.loadGen != gen || ctx.Err() != nil {
		pl.close()
		cancel()
		return
	}
	tp.loading, tp.cancel, tp.status = false, nil, ""
	cancel()
	if err != nil {
		pl.close()
		if a.tvTryTranscode(tp, resume) {
			return
		}
		if errors.Is(err, media.ErrNeedsExternalPlayer) {
			reason := strings.TrimPrefix(err.Error(), media.ErrNeedsExternalPlayer.Error()+": ")
			tp.errMsg = fmt.Sprintf("内置播放器暂不支持此片源（%s）", reason)
			return
		}
		if a.tvFallbackVOD(tp, resume) {
			return
		}
		tp.errMsg = "播放失败：" + tvErrorText(err)
		return
	}
	tp.pl = pl
	tp.errMsg, tp.finished = "", false
	a.tvSyncMKVTracks(tp)
	tp.applySpeed(a.rateOf(modeTVBox))
	tp.lastAt, tp.resume = 0, 0
	tp.startAt, tp.startPending = max(0, resume), true
	if !a.tvApplyStart(tp, tp.duration()) && resume > 0 {
		tp.seekMedia(resume) // checked again once the duration is known
	}
	volumeNow.Store(a.loudness())
	tp.paused = paused
	if tp.paused {
		tp.pauseMedia()
	} else {
		tp.playMedia(a.sound(modeTVBox))
	}
}

// tvApplyStart settles where a freshly opened VOD stream starts once dur is
// known: the saved position (again, if the player dropped the early seek),
// else past the intro, else from the top. It reports whether it ran.
func (a *app) tvApplyStart(tp *tvPlayer, dur time.Duration) bool {
	if !tp.startPending || dur <= 0 {
		return false
	}
	tp.startPending = false
	resume := tp.startAt
	if resume >= dur-time.Second { // finished last time: start over
		resume = 0
	}
	intro := tvSec(tp.skip.IntroSec)
	at := tp.at()
	if resume == 0 && tp.startAt > 0 {
		at = 0 // the early seek's position no longer counts
	}
	switch {
	case resume > 0:
		if at+3*time.Second < resume {
			tp.seekMedia(resume)
		}
	case intro > 0 && !tp.introDone && dur > intro+15*time.Second && at < intro:
		tp.introDone = true
		a.tvSeek(tp, intro)
		a.toast = "已跳过片头 " + tvClock(intro)
	case tp.startAt > 0: // the early seek went to a finished position
		a.tvSeek(tp, 0)
	}
	return true
}

// tvSelectStream switches to another quality of the resolved episode,
// keeping the position.
func (a *app) tvSelectStream(tp *tvPlayer, idx int) {
	if tp == nil || tp.res == nil || idx < 0 || idx >= len(tp.res.Streams) || idx == tp.streamIdx {
		return
	}
	pos := tp.currentPos()
	tp.streamIdx = idx
	tp.resetContainerTracks()
	a.tvOpenStream(tp, pos)
}

// tvSyncMKVTracks reads audio and embedded subtitle tracks from an active MKV
// playback stream and auto-enables a Chinese, forced, or default embedded
// subtitle when no external subtitle is active.
func (a *app) tvSyncMKVTracks(tp *tvPlayer) {
	prov := tp.trackProvider()
	if prov == nil {
		tp.audioTracks, tp.audioTrackNum, tp.embedSubs, tp.embedSubNum = nil, 0, nil, 0
		return
	}
	audio, activeAudio, subs := prov.MKVTracks()
	tp.audioTracks = audio
	tp.audioTrackNum = activeAudio
	tp.embedSubs = subs
	if tp.embedSubNum != 0 && !slices.ContainsFunc(subs, func(s media.SubtitleTrack) bool { return s.TrackNum == tp.embedSubNum }) {
		tp.embedSubNum = 0
	}
	if len(subs) > 0 && tp.subIdx < 0 && !tp.embedSubAuto {
		tp.embedSubAuto = true
		if pick := tvPickEmbeddedSubtitle(subs); pick != 0 {
			tp.embedSubNum = pick
		}
	}
}

// tvPickEmbeddedSubtitle prefers a Chinese embedded subtitle (default/forced
// first), else a forced or default track, else 0.
func tvPickEmbeddedSubtitle(subs []media.SubtitleTrack) uint64 {
	var zhDefault, zhFirst, forced, def uint64
	for _, s := range subs {
		l := strings.ToLower(s.Language + " " + s.Name + " " + s.Label)
		isZH := false
		for _, k := range []string{"zh", "chi", "zho", "chs", "cht", "中", "简", "繁"} {
			if strings.Contains(l, k) {
				isZH = true
				break
			}
		}
		if isZH {
			if zhFirst == 0 {
				zhFirst = s.TrackNum
			}
			if (s.Default || s.Forced) && zhDefault == 0 {
				zhDefault = s.TrackNum
			}
		}
		if s.Forced && forced == 0 {
			forced = s.TrackNum
		}
		if s.Default && def == 0 {
			def = s.TrackNum
		}
	}
	switch {
	case zhDefault != 0:
		return zhDefault
	case zhFirst != 0:
		return zhFirst
	case forced != 0:
		return forced
	case def != 0:
		return def
	default:
		return 0
	}
}

// tvSelectAudioTrack switches the active MKV audio track by reopening the
// current stream with AudioTrack set, preserving playback position and pause
// state.
func (a *app) tvSelectAudioTrack(tp *tvPlayer, trackNum uint64) {
	if tp == nil || trackNum == 0 || trackNum == tp.audioTrackNum {
		return
	}
	pos := tp.currentPos()
	wasPaused := tp.paused
	tp.wantAudioNum = trackNum
	a.tvOpenStreamCore(tp, pos, wasPaused)
}

func (a *app) tvSelectEmbeddedSubtitle(tp *tvPlayer, trackNum uint64) {
	if tp == nil {
		return
	}
	a.tvLoadSubtitle(tp, -1)
	tp.embedSubNum = trackNum
	tp.embedSubAuto = true
}

func (a *app) tvRetry(tp *tvPlayer) {
	if !tp.detailLoaded {
		a.tvLoadDetail(tp)
	} else {
		a.tvPlayEpisode(tp.routeIdx, max(0, tp.epIdx), tp.resume)
	}
}

func (a *app) tvToggleFavorite(tp *tvPlayer) {
	t := a.tv
	if t == nil || t.store == nil || tp == nil {
		return
	}
	on, err := t.store.ToggleFavorite(tvbox.FavoriteEntry{
		SiteKey:  tp.site.Key,
		SiteName: tp.site.Name,
		VodID:    tp.vod.ID,
		Title:    tp.title(),
		CoverURL: tp.vod.CoverURL,
		Remarks:  tp.vod.Remarks,
		AddedAt:  time.Now(),
	})
	if err != nil {
		a.toast = "收藏失败：" + err.Error()
		return
	}
	tp.favorite = on
	a.toast = onOff(on, "已加入收藏", "已取消收藏")
}

// --- Subtitles ---

// tvPickSubtitle prefers a Chinese track, else the first.
func tvPickSubtitle(subs []tvbox.SubtitleTrack) int {
	for i, s := range subs {
		l := strings.ToLower(s.Lang + " " + s.Name)
		for _, k := range []string{"zh", "chi", "chs", "cht", "中", "简", "繁"} {
			if strings.Contains(l, k) {
				return i
			}
		}
	}
	return 0
}

func (a *app) tvLoadSubtitle(tp *tvPlayer, idx int) {
	t := a.tv
	tp.subGen++
	tp.cues, tp.subLoading = nil, false
	tp.cueIndex = tvbox.SubtitleIndex{}
	tp.embedSubNum = 0
	if t == nil || t.svc == nil || tp.res == nil || idx < 0 || idx >= len(tp.res.Subs) {
		tp.subIdx = -1
		return
	}
	tp.subIdx, tp.subLoading, tp.embedSubAuto = idx, true, true
	gen, svc, track, hdrs := tp.subGen, t.svc, tp.res.Subs[idx], tp.res.Headers
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), tvRequestTimeout)
		cues, err := svc.FetchSubtitle(ctx, track, hdrs)
		index := tvbox.IndexSubtitles(cues)
		cancel()
		a.post(func() {
			if a.tv != t || tp.subGen != gen {
				return
			}
			tp.subLoading = false
			if err != nil {
				a.toast = "字幕加载失败：" + err.Error()
				return
			}
			tp.cues, tp.cueIndex = cues, index
		})
	}()
}

func tvSubtitleLabel(s tvbox.SubtitleTrack, idx int) string {
	return tvFirst(s.Name, s.Lang, fmt.Sprintf("字幕 %d", idx+1))
}

var tvBreakDots = strings.NewReplacer(".", ".\u200b", "_", "_\u200b")

// tvSubChoice is subtitle i in the menu, named name, the nth of that name:
// its language and source, and under them the release it was made for,
// which tells one language's tracks apart. tvbox names an online track
// "语言 · release · source".
func tvSubChoice(c *ui.Context, i int, name string, nth int, on bool) ui.Element {
	parts := strings.Split(name, " · ")
	title, release := name, ""
	switch {
	case len(parts) >= 3:
		title, release = parts[0]+" · "+parts[len(parts)-1], strings.Join(parts[1:len(parts)-1], " · ")
	case len(parts) == 2:
		title, release = parts[0], parts[1]
	}
	if nth > 1 {
		title = fmt.Sprintf("%s (%d)", title, nth)
		name = fmt.Sprintf("%s (%d)", name, nth)
	}
	b := ui.ButtonBase(c.Key(fmt.Sprint("tv-sub:", i))).Role(ui.RoleMenuItemRadio).Checked(on).Label(tl(name)).
		Column().Gap(2).Padding(6, 10).Radius(7).FocusRing(false)
	if b.Hovered() || b.FocusVisible() {
		b.Background(vid.press)
	}
	return b.Children(func() {
		ui.Text(c, tl(title)).FontSize(13).FontWeight(onOff(on, 700, 500)).TextColor(onOff(on, vid.accent, vid.text)).SingleLine()
		if release != "" { // a release name breaks at its dots, having no spaces
			ui.Text(c, tl(tvBreakDots.Replace(release))).FontSize(11.5).TextColor(vid.text.Alpha(0.55)).TextAlign(ui.Center).MaxLines(2)
		}
	})
}

// --- Tick ---

func (a *app) tvTick(tp *tvPlayer, at, dur time.Duration) {
	t := a.tv
	if t == nil || tp.pl.vp == nil {
		return
	}
	if tp.seeking {
		if tp.isSeeking() {
			return
		}
		tp.seeking = false
		tp.lastAt = at
		return
	}
	if a.tvApplyStart(tp, dur) {
		return
	}
	if tp.paused || tp.finished {
		return
	}
	skipOutro := tp.skip.inOutro(at, dur) && tp.epIdx+1 < tvbox.MainCount(tp.episodes())
	if skipOutro || tp.ended(at, dur) {
		if skipOutro {
			a.toast = "已跳过片尾，播放下一集"
		}
		a.tvFinish(tp)
		return
	}
	tp.lastAt, tp.resume = at, at
	a.tvCheckpoint(false)
}

// tvFinish ends the episode playing: the next one plays, or it stops at the
// end. Playback reaching the end calls it, and so does a seek that runs into
// the end (#739).
func (a *app) tvFinish(tp *tvPlayer) {
	t := a.tv
	tp.finished = true
	a.tvCheckpoint(true)
	if tp.epIdx+1 < tvbox.MainCount(tp.episodes()) {
		gen := tp.loadGen
		a.post(func() {
			if a.tv != t || t.player != tp || tp.loadGen != gen || !tp.finished {
				return
			}
			if next := tp.epIdx + 1; next < tvbox.MainCount(tp.episodes()) {
				a.tvPlayEpisode(tp.routeIdx, next, 0)
			} else {
				tp.paused = true
				tp.pauseMedia()
			}
		})
	} else {
		tp.paused = true
		tp.pauseMedia()
	}
}

// --- Views ---

func (a *app) tvPlayerView(c *ui.Context, t *tvApp) {
	tp := t.player
	if tp == nil {
		return
	}
	winW, _ := a.roomSize(c)
	if !tp.drawerInit {
		tp.drawerOpen = tp.drawerFull.start(a.theater, winW >= rrPlayerDrawerDefaultMinW)
		tp.drawerInit = true
	}
	tp.drawerFull.follow(a.theater, &tp.drawerOpen)
	if a.theater {
		ui.Row(c.Key("tv-player-row")).Grow(1).AlignItems(ui.Stretch).Children(func() {
			a.tvStage(c, t, tp)
			if tp.drawerOpen {
				a.theaterSide(c, "tv-theater-drawer", sideW(winW), func() { a.tvDrawer(c, t, tp, sideW(winW)) })
			}
		})
		return
	}
	inset := rrPageInset(winW)
	ui.Row(c.Key("tv-player-row")).Grow(1).MinHeight(0).Padding(6, inset, 16, inset).Gap(18).AlignItems(ui.Stretch).Children(func() {
		ui.Column(c.Key("tv-watch-main")).Grow(1).MinWidth(0).MinHeight(0).Gap(12).AlignItems(ui.Stretch).Children(func() {
			a.tvStage(c, t, tp)
			a.tvWatchHeader(c, tp)
		})
		if tp.drawerOpen {
			a.tvDrawer(c, t, tp, sideW(winW))
		}
	})
}

func (a *app) tvWatchHeader(c *ui.Context, tp *tvPlayer) {
	ui.Row(c.Key("tv-watch-head")).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Gap(4).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			ui.Text(c, tl(tp.title())).FontSize(17).FontWeight(700).TextColor(pal.strong).SingleLine()
			ep, _ := tp.episode()
			route, _ := tp.route()
			meta := tvJoin(tp.site.Name, route.Flag, ep.Name, tp.vod.Year, tp.vod.Area)
			ui.Text(c, tl(meta)).FontSize(12.5).TextColor(pal.muted).SingleLine()
		})
		fav := ui.ButtonBase(c.Key("tv-fav")).Height(32).PaddingX(12).Gap(6).Radius(16).AlignItems(ui.Center).
			FocusRing(false).Label(tl(onOff(tp.favorite, "取消收藏", "收藏")))
		fav.Background(onOff(fav.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, onOff(tp.favorite, pal.accent.Alpha(0.5), pal.pillBorder)).Children(func() {
			ui.Icon(c, onOff(tp.favorite, iconHeartFill, iconHeart)).Size(14, 14).TextColor(onOff(tp.favorite, pal.accent, pal.text))
			ui.Text(c, tl(onOff(tp.favorite, "已收藏", "收藏"))).FontSize(12.5).FontWeight(500).TextColor(pal.text).SingleLine()
		})
		if fav.Clicked() {
			a.tvToggleFavorite(tp)
		}
		if !tp.drawerOpen && iconButton(c.Key("tv-drawer-open"), iconLayers, 16, pal.muted, "展开侧栏").Clicked() {
			tp.drawerOpen = true
		}
	})
}

func (a *app) tvStage(c *ui.Context, t *tvApp, tp *tvPlayer) {
	if tp.pl.vp != nil && !tp.finished && !tp.loading && tp.errMsg == "" {
		if err := tp.pl.vp.Err(); err != nil && !errors.Is(err, io.EOF) {
			pos := tp.currentPos()
			if pos <= 0 {
				pos = max(tp.lastAt, tp.startAt)
			}
			a.tvTryTranscode(tp, pos)
		}
	}
	radius := onOff(a.theater && !tp.drawerOpen, float32(0), 10)
	box := ui.Box(c.Key("tv-stage")).Grow(1).MinHeight(240).Clip().Radius(radius).Background(ui.RGB(0, 0, 0))
	if nativePlayer(tp.pl.vp) {
		box.Background(ui.Color{})
	}
	box.Children(func() {
		picture := ui.Box(c.Key("tv-picture")).Absolute().Top(0).Left(0).Right(0).Bottom(0).HandleInput(a.videoInput(a.tvTogglePlay))
		bounds := box.Bounds()
		px, py, over := box.PointerPosition()
		overBar := over && bounds.H > 0 && py >= bounds.H-96
		pinned := tp.paused || tp.dragging || tp.errMsg != "" || tp.detailErr != "" ||
			tp.menuOpen() || overBar || tp.hud.overlayHovered
		if (a.theater || a.fullScreen()) && a.indicator.fresh {
			tp.hud.activeAt = c.Now()
		}
		wantControls, hideIn := tp.hud.want(c.Now(), px, py, over, pinned)
		a.clearStage = true
		if hideIn > 0 {
			c.After(hideIn)
		}
		alpha := box.AnimateTo("tv-controls-alpha", onOff(wantControls, float32(1), 0), ui.Animation{Duration: 200 * time.Millisecond})
		if !wantControls {
			box.Cursor(ui.CursorNone)
			picture.Cursor(ui.CursorNone)
		}
		picture.Children(func() {
			if tp.pl.vp != nil {
				a.mainVideo.video(c, tp.pl.vp, false, ui.Element{}, radius).Fill().Fit(ui.Contain)
			}
			if !videoPictureReady(tp.pl.vp) && t.img != nil && tp.vod.CoverURL != "" {
				ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Background(ui.RGB(0, 0, 0)).PassThrough().Children(func() {
					if bmp := t.img.get(tp.vod.CoverURL); bmp != nil {
						ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Contain).Opacity(0.5).PassThrough()
					}
				})
			}
			if tp.paused && tp.pl.vp != nil && tp.errMsg == "" {
				ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().PassThrough().Children(func() {
					ui.Icon(c, iconPlay).Size(60, 60).TextColor(white).Opacity(0.85)
				})
			}
		})

		at, dur := tp.at(), tp.duration()
		a.tvTick(tp, at, dur)
		if tp.pl.vp != nil && !tp.paused {
			c.After(250 * time.Millisecond)
		}

		a.tvDanmakuLayer(c, tp, bounds, overBar || !wantControls) // a hidden cursor holds none (#889)
		subBottom := onOff(wantControls, float32(76), 28)
		a.tvSubtitleOverlay(c, tp, at, subBottom, bounds.H)
		a.tvStageStatus(c, tp)
		a.boostBadge(c)
		a.stageIndicator(c)

		if a.theater && !a.fullScreen() {
			ui.Box(c.Key("tv-theater-drag")).Absolute().Top(0).Left(0).Right(0).Height(theaterDragH).DragWindow()
		}
		tp.hud.overlayHovered = a.tvStageTop(c, tp, alpha, wantControls)
		a.tvControls(c, tp, at, dur, bounds.W, alpha, wantControls)
		if !(a.theater || a.fullScreen()) && !a.clear && tp.pl.vp != nil {
			a.miniProgress(c, "tv-mini-progress", tp.at, dur, !tp.paused, alpha, pal.accent)
		}
	})
}

// tvSubtitleOverlay draws the external or container-embedded subtitle cue at at.
func (a *app) tvSubtitleOverlay(c *ui.Context, tp *tvPlayer, at time.Duration, bottom, stageH float32) {
	if a.clear {
		return
	}
	text := tp.activeSubtitle(at)
	if text == "" {
		return
	}
	ui.Row(c.Key("tv-subtitle-layer")).Absolute().Left(48).Right(48).Bottom(bottom).
		Justify(ui.Center).AlignItems(ui.End).PassThrough().ZIndex(6).Children(func() {
		size := a.subtitleFont(stageH)
		ui.Box(c.Key("tv-subtitle-pill")).MaxWidth(size*44).Padding(size*0.36, size*0.82).Radius(10).
			Background(ui.RGBA(0, 0, 0, 0.62)).PassThrough().Children(func() {
			ui.Text(c, tl(text)).FontSize(size).FontWeight(600).TextColor(white).MaxLines(3).TextAlign(ui.Center).PassThrough()
		})
	})
}

// tvStageTop is the stage's top strip: title in 网页全屏.
func (a *app) tvStageTop(c *ui.Context, tp *tvPlayer, alpha float32, active bool) bool {
	showTitle := !a.clear && a.enlarged() && (alpha > 0.01 || active)
	if !showTitle {
		return false
	}
	hovered := false
	padL, padR := a.windowButtonsInset(c, 16)
	if showTitle {
		padR = stageClock(c, padR, alpha)
	}
	// The column takes no pointer, which goes to tv-theater-drag under it
	// past its rows; the title row moves the window itself (#31).
	col := ui.Column(c.Key("tv-stage-top")).Absolute().Top(0).Left(0).Right(0).Padding(12, padR, 12, padL).Gap(8).ZIndex(12).PassThrough()
	col.Children(func() {
		if showTitle {
			row := ui.Row(c.Key("tv-stage-title")).Gap(10).AlignItems(ui.Center).Opacity(alpha)
			if !active {
				row.PassThrough()
			} else if a.theater && !a.fullScreen() {
				row.DragWindow()
			}
			row.Children(func() {
				if a.theater {
					back := iconButton(c.Key("tv-theater-back"), iconBack, 18, white, "退出网页全屏")
					hovered = hovered || back.Hovered()
					if back.Clicked() {
						a.setFullScreen(false)
					}
				}
				ui.Text(c, tl(tp.title())).FontSize(15).FontWeight(700).TextColor(white).SingleLine().Shrink(1).MinWidth(0)
				if ep, ok := tp.episode(); ok {
					ui.Row(c).Height(24).PaddingX(9).Radius(12).AlignItems(ui.Center).Background(ui.RGBA(255, 255, 255, 0.16)).Children(func() {
						ui.Text(c, tl(ep.Name)).FontSize(12).FontWeight(600).TextColor(white).SingleLine().MaxWidth(240)
					})
				}
			})
		}
	})
	return hovered
}

func (a *app) tvStageStatus(c *ui.Context, tp *tvPlayer) {
	errMsg := tp.errMsg
	var codecInfo hg.ErrorInfo
	if errMsg == "" && tp.pl.vp != nil && tp.pl.vp.Err() != nil && !errors.Is(tp.pl.vp.Err(), io.EOF) {
		errMsg = "播放失败：" + tp.pl.vp.Err().Error()
		if codecInfo = hg.ClassifyError(tp.pl.vp.Err()); codecInfo.CanInstallCodec {
			msg := "Windows 缺少这个视频的解码器，多半是 HEVC(H.265)。点「一键安装」装上微软官方免费的 HEVC 视频扩展，装好会自动重新播放"
			if codecInfo.CodecUnlicensed {
				msg = codecInfo.Message
			}
			errMsg = a.hevcFixMessage(msg, codecInfo.Code)
		}
	}
	if errMsg == "" && tp.detailErr != "" {
		errMsg = tp.detailErr
	}
	shown := errMsg
	if shown != "" && tp.pl.vp != nil && tp.pl.vp.Err() != nil { // the cause, which the HEVC offer's words replace
		shown = tp.pl.vp.Err().Error()
	}
	tp.pl.logShown("tvbox", tp.vod.Title, shown)
	if errMsg != "" {
		ui.Column(c.Key("tv-player-err")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Padding(24).Gap(14).
			Background(ui.RGBA(0, 0, 0, 0.7)).ZIndex(14).Children(func() {
			ui.Text(c, tl(errMsg)).FontSize(13.5).TextColor(white).MaxLines(4).TextAlign(ui.Center).MaxWidth(520)
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				if codecInfo.CanInstallCodec {
					a.hevcFixButtons(c, "tv", codecInfo, func() { a.tvRetry(tp) })
				}
				if ui.Button(c.Key("tv-err-retry"), tl("重试")).Clicked() {
					a.tvRetry(tp)
				}
				if tp.detailLoaded && len(tp.detail.Routes) > 1 && ui.Button(c.Key("tv-err-route"), tl("换线路")).Clicked() {
					tp.drawerOpen, tp.drawerTab = true, tvDrawerEpisodes
				}
				if len(tp.altSources) > 1 && ui.Button(c.Key("tv-err-alt"), tl("换片源")).Clicked() {
					tp.drawerOpen, tp.drawerTab = true, tvDrawerEpisodes
				}
			})
		})
		return
	}
	if tp.seekWait.spinning(c, tp.pl.vp != nil && !tp.paused && !tp.finished, tp.currentPos()) {
		seekSpinner(c, "tv-seek-wait")
	}
	if tp.loading || tp.detailLoading {
		ui.Column(c.Key("tv-player-loading")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().PassThrough().ZIndex(13).Children(func() {
			ui.Row(c).Padding(10, 16).Radius(10).Background(ui.RGBA(0, 0, 0, 0.62)).PassThrough().Children(func() {
				ui.Text(c, tl(tvFirst(tp.status, "正在载入影片详情…"))).FontSize(13).TextColor(white).PassThrough()
			})
		})
	}
}

const (
	tvBarDrawer = iota
	tvBarNav
	tvBarStream
	tvBarAudio
	tvBarSub
	tvBarSpeed
	tvBarDanmaku
	tvBarSkip
	tvBarRotate
)

const tvBarBase = 20 + 32 + 110 + 32 + 32 + 32 + 5*4 + 8

func (a *app) tvControls(c *ui.Context, tp *tvPlayer, at, dur time.Duration, w, alpha float32, active bool) {
	if alpha <= 0.01 && !active {
		return
	}
	multi := len(tp.episodes()) > 1
	streams := tp.res != nil && len(tp.res.Streams) > 1
	hasMultiAudio := len(tp.audioTracks) >= 2
	winW, _ := a.roomSize(c)
	fit := a.fitFor(c, tp.pl.vp, w, tvBarBase, sidePanel(&tp.drawerOpen, sideW(winW)))
	show := fitBar(w-fit.width(), tvBarBase, []float32{
		tvBarDrawer:  61,
		tvBarNav:     onOff(multi, float32(70), 0),
		tvBarStream:  onOff(streams, float32(82), 0),
		tvBarAudio:   onOff(hasMultiAudio, float32(64), 0),
		tvBarSub:     64,
		tvBarSpeed:   49,
		tvBarDanmaku: 52,
		tvBarSkip:    dramaSkipWidth(),
		tvBarRotate:  onOff(a.canShowRotateButton(), float32(rotationButtonSize+4), 0),
	})
	col := ui.Column(c.Key("tv-controls")).Absolute().Left(0).Right(0).Bottom(0).
		Opacity(alpha).Translate(0, (1-alpha)*8).Gradient(ui.RGBA(0, 0, 0, 0), ui.RGBA(0, 0, 0, 0.65), 180)
	if !active {
		col.PassThrough()
	}
	col.Children(func() {
		a.tvProgress(c, tp, at, dur)
		ui.Row(c).Height(44).PaddingX(10).Gap(4).AlignItems(ui.Center).Children(func() {
			icon, label := onOff(tp.paused, iconPlay, iconPause), onOff(tp.paused, "播放", "暂停")
			if iconButton(c.Key("tv-toggle"), icon, 16, white, label).Clicked() {
				a.tvTogglePlay()
			}
			if multi && show[tvBarNav] {
				n := tvbox.MainCount(tp.episodes())
				prev := iconButton(c.Key("tv-prev-ep"), iconBack, 15, onOff(tp.epIdx > 0 && tp.epIdx <= n, white, vid.faint), "上一集")
				if tp.epIdx <= 0 || tp.epIdx > n {
					prev.Disabled(true)
				} else if prev.Clicked() {
					a.tvStepEpisode(-1)
				}
				next := iconButton(c.Key("tv-next-ep"), iconNext, 15, onOff(tp.epIdx+1 < n, white, vid.faint), "下一集")
				if tp.epIdx+1 >= n {
					next.Disabled(true)
				} else if next.Clicked() {
					a.tvStepEpisode(1)
				}
			}
			shown := at
			if tp.dragging {
				shown = time.Duration(float64(dur) * float64(tp.dragAt))
			}
			playerClock(c, biliClock(shown), biliClock(dur)).Margin(0, 6, 0, 4)
			ui.Box(c).Grow(1)
			if streams && show[tvBarStream] {
				a.tvStreamMenu(c, tp)
			}
			if hasMultiAudio && show[tvBarAudio] {
				a.tvAudioMenu(c, tp)
			}
			a.tvDanmakuMenu(c, tp, show[tvBarDanmaku])
			if show[tvBarSub] {
				a.tvSubMenu(c, tp)
			}
			if show[tvBarSpeed] {
				a.tvSpeedMenu(c, tp)
			}
			a.dramaSkipMenu(c, show[tvBarSkip], "tv-skip", &tp.skip, at, dur, 0, func() { a.tvCloseMenus(tp) })
			a.tvVolumeButton(c, tp)
			a.fitButton(c, "tv-fit", fit)
			if iconButton(c.Key("tv-theater"), onOff(a.theater && !a.fullScreen(), iconUnfill, iconFillWindow), 16, white, onOff(a.theater && !a.fullScreen(), "退出网页全屏", "网页全屏")).Clicked() {
				a.toggleTheater()
			}
			full := a.videoFull()
			if show[tvBarRotate] {
				a.rotateVideoButton(c)
			}
			if iconButton(c.Key("tv-full"), onOff(full, iconShrink, iconExpand), 16, white, onOff(full, "退出全屏", "全屏")).Clicked() {
				a.toggleFullScreen()
			}
			if show[tvBarDrawer] && chip(c.Key("tv-drawer-toggle"), onOff(tp.drawerOpen, "收起栏", "展开栏"), tp.drawerOpen).Label(tl("切换侧栏")).Clicked() {
				tp.drawerOpen = !tp.drawerOpen
			}
		})
	})
}

func (a *app) tvProgress(c *ui.Context, tp *tvPlayer, at, dur time.Duration) {
	playerProgressBar(c, playerProgressConfig{
		key:      "tv-progress",
		at:       at,
		dur:      dur,
		ready:    tp.pl.vp != nil,
		paused:   tp.paused,
		dragging: &tp.dragging,
		dragAt:   &tp.dragAt,
		liveAt:   tp.at,
		onSeek:   func(t time.Duration) { a.tvSeek(tp, t) },
		onHover: func(w, pointer float32, hoverAt time.Duration) {
			seekTip(c, nil, nil, w, pointer, hoverAt, biliClock(hoverAt)) // TVBox sources give no preview frames
		},
	})
}

func (tp *tvPlayer) menuOpen() bool {
	return tp.dm.open || tp.speedOpen || tp.volumeOpen || tp.streamOpen || tp.audioMenuOpen || tp.subMenuOpen || tp.skip.open
}

func (a *app) tvCloseMenus(tp *tvPlayer) {
	tp.speedOpen, tp.volumeOpen, tp.streamOpen, tp.audioMenuOpen, tp.subMenuOpen = false, false, false, false, false
	tp.skip.open, tp.dm.open = false, false
}

// streamLabels is tp's definitions and which plays; none where it has one or fewer.
func (tp *tvPlayer) streamLabels() (labels []string, cur int) {
	if tp.res == nil || len(tp.res.Streams) <= 1 {
		return nil, 0
	}
	for i, s := range tp.res.Streams {
		labels = append(labels, tvFirst(s.Label, fmt.Sprintf("画质 %d", i+1)))
	}
	cur = tp.streamIdx
	if cur < 0 || cur >= len(labels) {
		cur = 0
	}
	return labels, cur
}

// tvPickStream plays definition i of tp, as streamLabels lists them.
func (a *app) tvPickStream(tp *tvPlayer, i int) {
	a.tvSelectStream(tp, i)
}

// tvStreamMenu picks a quality of the episode.
func (a *app) tvStreamMenu(c *ui.Context, tp *tvPlayer) {
	labels, cur := tp.streamLabels()
	if len(labels) == 0 {
		return
	}
	btn := chip(c.Key("tv-stream"), labels[cur], true)
	btn.Label(tl("画质：" + labels[cur]))
	if btn.Clicked() {
		open := !tp.streamOpen
		a.tvCloseMenus(tp)
		tp.streamOpen = open
	}
	barMenu(c, "tv-stream-menu", btn, &tp.streamOpen, 150, func() {
		for i, l := range labels {
			if choice(c, l, i == cur).Clicked() {
				tp.streamOpen = false
				a.tvPickStream(tp, i)
			}
		}
	})
}

func (a *app) tvAudioMenu(c *ui.Context, tp *tvPlayer) {
	if len(tp.audioTracks) < 2 {
		return
	}
	curLabel := ""
	for _, tr := range tp.audioTracks {
		if tr.TrackNum == tp.audioTrackNum {
			curLabel = tr.Label
			break
		}
	}
	btn := chip(c.Key("tv-audio"), "音轨", tp.audioTrackNum != 0)
	if curLabel != "" {
		btn.Label(tl("音轨：" + curLabel))
	} else {
		btn.Label(tl("音轨"))
	}
	if btn.Clicked() {
		open := !tp.audioMenuOpen
		a.tvCloseMenus(tp)
		tp.audioMenuOpen = open
	}
	barMenu(c, "tv-audio-menu", btn, &tp.audioMenuOpen, 240, func() {
		seen := make(map[string]int, len(tp.audioTracks))
		for i, tr := range tp.audioTracks {
			label := tvFirst(tr.Label, fmt.Sprintf("音轨 %d", i+1))
			seen[label]++
			if seen[label] > 1 {
				label = fmt.Sprintf("%s (%d)", label, seen[label])
			}
			on := tr.TrackNum == tp.audioTrackNum
			if choice(c.Key(fmt.Sprintf("tv-audio:%d", tr.TrackNum)), label, on).Clicked() && !on {
				tp.audioMenuOpen = false
				a.tvSelectAudioTrack(tp, tr.TrackNum)
			}
		}
	})
}

func tvEmbedSubChoice(c *ui.Context, trackNum uint64, title string, nth int, on bool) ui.Element {
	if nth > 1 {
		title = fmt.Sprintf("%s (%d)", title, nth)
	}
	b := ui.ButtonBase(c.Key(fmt.Sprintf("tv-sub-embed:%d", trackNum))).Role(ui.RoleMenuItemRadio).Checked(on).
		Label(tl("内嵌 · "+title)).Row().Gap(6).Padding(6, 10).Radius(7).AlignItems(ui.Center).Justify(ui.Center).FocusRing(false)
	if b.Hovered() || b.FocusVisible() {
		b.Background(vid.press)
	}
	return b.Children(func() {
		ui.Row(c).Height(18).PaddingX(5).Radius(4).AlignItems(ui.Center).
			Background(onOff(on, vid.accent.Alpha(0.22), ui.RGBA(255, 255, 255, 0.12))).Children(func() {
			ui.Text(c, tl("内嵌")).FontSize(10.5).FontWeight(700).TextColor(onOff(on, vid.accent, vid.text.Alpha(0.75))).SingleLine()
		})
		ui.Text(c, tl(title)).FontSize(13).FontWeight(onOff(on, 700, 500)).TextColor(onOff(on, vid.accent, vid.text)).SingleLine().Shrink(1).MinWidth(0)
	})
}

func (a *app) tvSubMenu(c *ui.Context, tp *tvPlayer) {
	subOn := tp.subIdx >= 0 || tp.embedSubNum != 0
	label := onOff(subOn, "字幕", "字幕关")
	btn := chip(c.Key("tv-sub"), label, subOn)
	btn.Label(tl("字幕：" + label))
	if btn.Clicked() {
		open := !tp.subMenuOpen
		a.tvCloseMenus(tp)
		tp.subMenuOpen = open
	}
	barMenu(c, "tv-sub-menu", btn, &tp.subMenuOpen, 300, func() {
		if choice(c, "关闭字幕", !subOn).Clicked() {
			tp.subMenuOpen = false
			a.tvLoadSubtitle(tp, -1)
			tp.embedSubNum = 0
			tp.embedSubAuto = true
		}
		var subs []tvbox.SubtitleTrack
		if tp.res != nil {
			subs = tp.res.Subs
		}
		ui.Scroll(c.Key("tv-sub-list")).MaxHeight(360).Shrink(0).Gap(1).Children(func() {
			embedLabels := make(map[string]int, len(tp.embedSubs))
			for i, s := range tp.embedSubs {
				title := tvFirst(s.Label, fmt.Sprintf("字幕 %d", i+1))
				n := embedLabels[title] + 1
				embedLabels[title] = n
				on := tp.embedSubNum == s.TrackNum
				if tvEmbedSubChoice(c, s.TrackNum, title, n, on).Clicked() {
					tp.subMenuOpen = false
					if tp.embedSubNum != s.TrackNum {
						a.tvSelectEmbeddedSubtitle(tp, s.TrackNum)
					}
				}
			}
			labels := make(map[string]int, len(subs))
			for i, s := range subs {
				label := tvSubtitleLabel(s, i)
				n := labels[label] + 1
				labels[label] = n
				if tvSubChoice(c, i, label, n, tp.embedSubNum == 0 && i == tp.subIdx).Clicked() {
					tp.subMenuOpen = false
					if i != tp.subIdx || tp.embedSubNum != 0 {
						a.tvLoadSubtitle(tp, i)
					}
				}
			}
		})
		a.subtitleSizeRow(c, "tv-sub-size")
	})
}

func (a *app) tvSpeedMenu(c *ui.Context, tp *tvPlayer) {
	playerSpeedMenu(c, playerSpeedConfig{
		key:      "tv-speed",
		menuKey:  "tv-speed-menu",
		current:  a.speedOf(modeTVBox),
		options:  rrPlayerSpeeds,
		open:     &tp.speedOpen,
		onOpen:   func() { a.tvCloseMenus(tp) },
		onSelect: func(sp float64) { a.setSpeed(modeTVBox, sp) },
	})
}

func (a *app) tvVolumeButton(c *ui.Context, tp *tvPlayer) {
	playerVolumeButton(c, playerVolumeConfig{
		key:         "tv-volume",
		menuKey:     "tv-volume-menu",
		sliderKey:   "tv-volume-slider",
		muteKey:     "tv-mute",
		volume:      a.volume,
		muted:       a.muted,
		open:        &tp.volumeOpen,
		onOpen:      func() { a.tvCloseMenus(tp) },
		onNudge:     a.nudgeVolume,
		onSetVolume: a.setVolume,
	})
}

// --- Right drawer ---

func (a *app) tvDrawer(c *ui.Context, t *tvApp, tp *tvPlayer, width float32) {
	ui.Column(c.Key("tv-drawer")).Width(width).MinHeight(0).Radius(12).Clip().
		Background(pal.raised).Border(1, pal.cardBorder).Children(func() {
		ui.Row(c.Key("tv-drawer-head")).Padding(12, 12, 12, 16).Gap(10).AlignItems(ui.Center).Children(func() {
			if tp.vod.CoverURL != "" {
				ui.Box(c).Size(44, 62).Radius(6).Clip().Background(pal.well).Shrink(0).Children(func() {
					if t.img != nil {
						if bmp := t.img.getSized(tp.vod.CoverURL, thumbEdge); bmp != nil {
							ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
						}
					}
				})
			}
			ui.Column(c).Gap(3).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, tl(tp.title())).FontSize(14).FontWeight(700).TextColor(pal.strong).SingleLine()
				ui.Text(c, tl(tp.sourceLabel())).FontSize(12).TextColor(pal.muted).SingleLine()
			})
			if iconButton(c.Key("tv-drawer-close"), iconClose, 14, pal.muted, "收起侧栏").Clicked() {
				tp.drawerOpen = false
			}
		})
		ui.Box(c).FillWidth().Height(1).Background(pal.hairline)
		ui.Row(c.Key("tv-drawer-tabs")).Height(42).PaddingX(14).Gap(16).AlignItems(ui.Center).Children(func() {
			epLbl := "选集"
			if count := len(tvbox.IssueStarts(tp.episodes())); count > 0 {
				epLbl = fmt.Sprintf("选期 %d", count)
			} else if n := len(tp.episodes()); n > 0 {
				epLbl = fmt.Sprintf("选集 %d", n)
			}
			if a.rrUnderlineTab(c, "tv-dtab:ep", epLbl, tp.drawerTab == tvDrawerEpisodes) {
				tp.drawerTab = tvDrawerEpisodes
			}
			if a.rrUnderlineTab(c, "tv-dtab:detail", "详情", tp.drawerTab == tvDrawerDetail) {
				tp.drawerTab = tvDrawerDetail
			}
		})
		ui.Box(c).FillWidth().Height(1).Background(pal.hairline)
		if tp.drawerTab == tvDrawerDetail {
			a.tvDetailBody(c, t, tp)
		} else {
			a.tvEpisodesBody(c, tp)
		}
	})
}

// tvAltSources is the 片源 row: the same title elsewhere, one click away.
func (a *app) tvAltSources(c *ui.Context, tp *tvPlayer) {
	if len(tp.altSources) < 2 {
		return
	}
	siteCounts := make(map[string]int, len(tp.altSources))
	for _, v := range tp.altSources {
		siteCounts[v.SiteKey]++
	}
	siteSeen := make(map[string]int, len(tp.altSources))
	ui.Column(c.Key("tv-alts")).Padding(10, 14, 2, 14).Gap(6).Children(func() {
		ui.Text(c, tl(fmt.Sprintf("片源 (%d)", len(tp.altSources)))).FontSize(11.5).FontWeight(600).TextColor(pal.faint)
		ui.Row(c.Key("tv-alts-wrap")).Wrap().Gap(6).Children(func() {
			for i, v := range tp.altSources {
				label := tvFirst(v.SiteName, v.SiteKey)
				if siteCounts[v.SiteKey] > 1 {
					siteSeen[v.SiteKey]++
					suffix := strings.TrimSpace(v.Remarks)
					if suffix == "" || len([]rune(suffix)) > 8 {
						suffix = fmt.Sprintf("%d", siteSeen[v.SiteKey])
					}
					label += " · " + suffix
				}
				if a.rrPill(c, fmt.Sprintf("tv-alt:%d", i), label, i == tp.altIdx) {
					a.tvSwitchAltSource(tp, i)
				}
			}
		})
	})
}

// tvEpisodesBody scrolls 片源, 线路 and 选集 as one column, so a long
// 片源 list in a short window pushes 线路 and the episodes down instead of
// squeezing them out of sight (#826).
func (a *app) tvEpisodesBody(c *ui.Context, tp *tvPlayer) {
	if starts := tvbox.IssueStarts(tp.episodes()); len(starts) > 0 {
		ui.Scroll(c.Key("tv-issue-scroll")).Grow(1).Children(func() {
			a.tvIssuePicker(c, tp, starts)
			a.tvAltSources(c, tp)
			if len(tp.detail.Routes) > 1 {
				a.tvRouteButtons(c, tp)
			}
		})
		return
	}
	ui.Scroll(c.Key("tv-ep-scroll")).Grow(1).MinHeight(0).TrackScroll(&tp.epScroll).Padding(0, 0, 12, 0).Children(func() {
		a.tvAltSources(c, tp)
		if len(tp.detail.Routes) > 1 {
			a.tvRouteButtons(c, tp)
		}
		a.tvEpisodeGrid(c, tp)
	})

}

func (a *app) tvRouteButtons(c *ui.Context, tp *tvPlayer) {
	ui.Column(c.Key("tv-routes")).Padding(10, 14, 6, 14).Gap(6).Children(func() {
		ui.Text(c, tl("线路")).FontSize(11.5).FontWeight(600).TextColor(pal.faint)
		ui.Row(c.Key("tv-routes-wrap")).Wrap().Gap(6).Children(func() {
			grouped := len(tp.episodes()) > 0 && tp.episodes()[0].Issue > 0
			if grouped && a.rrPill(c, "tv-route-auto", "自动选源", !tp.manualRoute) {
				tp.manualRoute = false
				if idx := tvbox.RouteForEpisode(tp.detail.Routes, 0, tp.epIdx); idx >= 0 && idx != tp.routeIdx {
					a.tvPlayEpisode(idx, tp.epIdx, tp.currentPos())
				}
			}
			for i, r := range tp.detail.Routes {
				if i != tp.routeIdx && tp.epIdx >= 0 && (r.Unified || tvbox.IsBuiltinDongpianSite(tp.site)) && !r.ListedFor(tp.epIdx, tp.res) {
					continue
				}
				if len(r.Episodes) == 0 {
					continue
				}
				label := tvFirst(r.Flag, fmt.Sprintf("线路 %d", i+1))
				if !r.Unified {
					label = fmt.Sprintf("%s · %d", label, len(r.Episodes))
				}
				if a.rrPill(c, fmt.Sprintf("tv-route:%d", i), label, i == tp.routeIdx) {
					if grouped {
						tp.manualRoute = true
					}
					if i == tp.routeIdx {
						continue
					}
					ep := min(max(0, tp.epIdx), max(0, len(r.Episodes)-1))
					if r.Origin != nil && !r.Unified && tp.epIdx >= 0 {
						ep = tvbox.MatchEpisode(tp.episodes(), tp.epIdx, r.Episodes)
					}
					if ep < 0 {
						a.toast = "这条线路没有当前集"
						continue
					}
					a.tvPlayEpisode(i, ep, tp.currentPos())
					tp.epScroll = ui.ScrollState{}
				}
			}
		})
	})
}

func (a *app) tvEpisodeGrid(c *ui.Context, tp *tvPlayer) {
	eps := tp.episodes()
	if len(eps) == 0 {
		ui.Column(c.Key("tv-ep-empty")).Grow(1).Center().Padding(20).Children(func() {
			switch {
			case tp.detailLoading:
				ui.Text(c, tl("正在载入选集…")).FontSize(12.5).TextColor(pal.faint)
			case tp.detailErr != "":
				a.rrErrorBanner(c, "tv-ep", tp.detailErr, func() { a.tvLoadDetail(tp) })
			default:
				ui.Text(c, tl("暂无选集")).FontSize(12.5).TextColor(pal.faint)
			}
		})
		return
	}
	grouped := len(eps) > tvEpisodeGroupMin
	nGroups := 1
	if grouped {
		nGroups = (len(eps) + tvEpisodeGroupSize - 1) / tvEpisodeGroupSize
		tp.epGroup = min(max(0, tp.epGroup), nGroups-1)
		ui.Row(c.Key("tv-ep-groups")).Wrap().Padding(4, 14, 6, 14).Gap(6).Children(func() {
			for g := range nGroups {
				from, to := g*tvEpisodeGroupSize+1, min((g+1)*tvEpisodeGroupSize, len(eps))
				if a.rrPill(c, fmt.Sprintf("tv-epg:%d", g), fmt.Sprintf("%d-%d", from, to), g == tp.epGroup) {
					tp.epGroup = g
					tp.epScroll = ui.ScrollState{}
				}
			}
		})
	}
	start, end := 0, len(eps)
	if grouped {
		start = tp.epGroup * tvEpisodeGroupSize
		end = min(start+tvEpisodeGroupSize, len(eps))
	}
	slice := eps[start:end]
	labels := tvEpisodeLabels(eps)
	sliceLabels := labels[start:end]
	cols := tvEpisodeCols(sliceLabels)
	rows := (len(slice) + cols - 1) / cols
	ui.Column(c.Key("tv-ep-grid")).PaddingTop(4).Children(func() {
		for row := range rows {
			ui.Row(c.Key(fmt.Sprintf("tv-ep-row:%d", row))).Padding(4, 14).Gap(8).AlignItems(ui.Center).Children(func() {
				for j := range cols {
					idx := start + row*cols + j
					if idx >= end {
						ui.Box(c).Grow(1).Basis(0)
						continue
					}
					active := idx == tp.epIdx
					label := labels[idx]
					btn := ui.ButtonBase(c.Key(fmt.Sprintf("tv-ep:%d", idx))).Height(34).PaddingX(6).Radius(8).Grow(1).Basis(0).MinWidth(0).
						Center().FocusRing(false).Label(tl(label))
					switch {
					case active:
						btn.Background(pal.accent.Alpha(0.16)).Border(1, pal.accent.Alpha(0.5))
					case btn.Hovered():
						btn.Background(pal.pillHoverBg).Border(1, pal.cardBorder)
					default:
						btn.Background(pal.pillBg).Border(1, pal.cardBorder)
					}
					btn.Children(func() {
						ui.Text(c, tl(label)).FontSize(12.5).FontWeight(onOff(active, 700, 500)).
							TextColor(onOff(active, pal.accent, pal.text)).SingleLine()
					})
					if btn.Clicked() && !active {
						a.tvPlayEpisode(tp.routeIdx, idx, 0)
					}
				}
			})
		}
	})
}

var (
	tvEpSizePrefixRe = regexp.MustCompile(`^\s*[\[【]\s*\d+(?:\.\d+)?\s*(?:TB|GB|MB|KB|T|G|M|K)\s*[\]】]\s*`)
	tvEpTrailTagRe   = regexp.MustCompile(`\s*【[^】]*】\s*$`)
	tvEpExtRe        = regexp.MustCompile(`(?i)\.(?:mp4|mkv|avi|ts|mov|flv|wmv|rmvb|webm|m4v|iso|mp3|zip)$`)
	tvEpCopySuffixRe = regexp.MustCompile(`\s*[(（]\d+[)）]\s*$`)
	tvEpTechNoiseRe  = regexp.MustCompile(`(?i)(?:^|[.\s_\-])(?:2160p|1080p|720p|480p|4k|8k|uhd|hdr\d*|dv|dolby|web-?dl|webrip|bluray|bdrip|remux|hevc|h\.?26[45]|x26[45]|aac|ac3|eac3|dts|ddp[\d.]*|atmos|flac|10bit|60fps|hq)(?:$|[.\s_\-])`)
	tvEpSeasonEpRe   = regexp.MustCompile(`(?i)(?:^|[.\s_\-\[(])S(\d{1,2})E(\d{1,4})(?:$|[.\s_\-\])])`)
	tvEpShortEpRe    = regexp.MustCompile(`(?i)^(?:EP?|第)\s*(\d{1,4})(?:\s*集)?(?:$|[.\s_\-])`)
	tvEpLeadNumRe    = regexp.MustCompile(`^(\d{1,4})(?:$|[.\s_\-])`)
)

// tvEpisodeLabels builds concise episode button labels: strips netdisk size
// prefixes ("[247.2MB]"), trailing source tags ("【W-无上神帝】"), file
// extensions, and release-filename tech noise, extracts clean episode numbers
// (e.g. "S01E505" -> "E505"), strips shared show-title prefixes, and
// disambiguates duplicate episode labels while preserving real episode titles.
func tvEpisodeLabels(eps []tvbox.Episode) []string {
	out := make([]string, len(eps))
	for i, e := range eps {
		raw := tvFirst(strings.TrimSpace(e.Name), fmt.Sprintf("第%d集", i+1))
		out[i] = tvCleanEpisodeRaw(raw)
	}

	// If almost all episodes are release filenames with SxxEyy, extract clean
	// Eyy (single season) or SxxEyy (multi-season) labels.
	if len(out) >= 2 {
		seasons := map[string]bool{}
		seNums := make([][2]string, len(out))
		seHits := 0
		for i, s := range out {
			if m := tvEpSeasonEpRe.FindStringSubmatch(s); m != nil && tvEpTechNoiseRe.MatchString(s) {
				seasons[m[1]] = true
				seNums[i] = [2]string{m[1], m[2]}
				seHits++
			}
		}
		if seHits > 0 && seHits*2 >= len(out) {
			multiSeason := len(seasons) > 1
			for i, se := range seNums {
				if se[1] == "" {
					continue
				}
				if multiSeason {
					out[i] = "S" + se[0] + "E" + se[1]
				} else {
					out[i] = "E" + se[1]
				}
			}
			return tvDisambiguateLabels(out)
		}
	}

	// Strip tech-tag suffixes on release-style names like "01-4K" / "E01-2160p".
	for i, s := range out {
		if tvEpTechNoiseRe.MatchString(s) {
			if m := tvEpShortEpRe.FindStringSubmatch(s); m != nil {
				out[i] = "E" + m[1]
				continue
			}
			if m := tvEpLeadNumRe.FindStringSubmatch(s); m != nil {
				out[i] = m[1]
				continue
			}
		}
	}

	// Strip shared show-title prefix (e.g. "星空下的仁医(粤)01" -> "01").
	if len(out) >= 2 {
		prefix := []rune(out[0])
		for _, s := range out[1:] {
			r := []rune(s)
			n := min(len(prefix), len(r))
			k := 0
			for k < n && prefix[k] == r[k] {
				k++
			}
			prefix = prefix[:k]
			if len(prefix) == 0 {
				break
			}
		}
		for len(prefix) > 0 {
			last := prefix[len(prefix)-1]
			if (last >= '0' && last <= '9') || last == '第' || last == 'E' || last == 'e' {
				prefix = prefix[:len(prefix)-1]
				continue
			}
			break
		}
		if len(prefix) >= 3 {
			pstr := string(prefix)
			trimmed := make([]string, len(out))
			ok := true
			for i, s := range out {
				rest := strings.TrimLeft(strings.TrimPrefix(s, pstr), " -_·:：/.")
				if rest == "" {
					ok = false
					break
				}
				trimmed[i] = rest
			}
			if ok {
				out = trimmed
			}
		}
	}

	return tvDisambiguateLabels(out)
}

func tvCleanEpisodeRaw(raw string) string {
	s := strings.TrimSpace(raw)
	s = tvEpSizePrefixRe.ReplaceAllString(s, "")
	s = tvEpTrailTagRe.ReplaceAllString(s, "")
	s = strings.TrimSpace(s)
	hadExt := tvEpExtRe.MatchString(s)
	s = tvEpExtRe.ReplaceAllString(s, "")
	if hadExt {
		s = tvEpCopySuffixRe.ReplaceAllString(s, "")
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return raw
	}
	return s
}

func tvDisambiguateLabels(labels []string) []string {
	totals := make(map[string]int, len(labels))
	for _, s := range labels {
		totals[s]++
	}
	seen := make(map[string]int, len(labels))
	for i, s := range labels {
		if totals[s] <= 1 {
			continue
		}
		seen[s]++
		if seen[s] > 1 {
			labels[i] = fmt.Sprintf("%s·%d", s, seen[s])
		}
	}
	return labels
}

func tvEpisodeCols(labels []string) int {
	maxLen := 0
	for _, s := range labels {
		if n := len([]rune(s)); n > maxLen {
			maxLen = n
		}
	}
	switch {
	case maxLen <= 5:
		return 5
	case maxLen <= 10:
		return 3
	case maxLen <= 18:
		return 2
	default:
		return 1
	}
}

func tvShortEpisodeNames(eps []tvbox.Episode) bool {
	for _, e := range eps {
		if len([]rune(e.Name)) > 5 {
			return false
		}
	}
	return true
}

func (a *app) tvDetailBody(c *ui.Context, t *tvApp, tp *tvPlayer) {
	v := tp.vod
	ui.Scroll(c.Key("tv-detail-scroll")).Grow(1).TrackScroll(&tp.detailScroll).Padding(14, 16, 20, 16).Gap(12).Children(func() {
		ui.Row(c).Gap(14).AlignItems(ui.Start).Children(func() {
			ui.Box(c).Width(104).AspectRatio(2.0 / 3.0).Radius(8).Clip().Background(pal.well).Shrink(0).Children(func() {
				if t.img != nil && v.CoverURL != "" {
					if bmp := t.img.getSized(v.CoverURL, coverEdge); bmp != nil {
						ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
					}
				}
			})
			ui.Column(c).Gap(8).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, tl(tp.title())).FontSize(16).FontWeight(700).TextColor(pal.strong).MaxLines(3)
				ui.Row(c).Wrap().Gap(6).Children(func() {
					for _, tag := range []string{v.Year, v.Area, v.TypeName, v.Lang, v.Remarks} {
						if s := strings.TrimSpace(tag); s != "" {
							tvTag(c, s, pal.muted)
						}
					}
					if rrHasScore(v.Score) {
						tvTag(c, "★ "+v.Score, ui.Hex("#f5b82e"))
					}
				})
			})
		})
		tvDetailLine(c, "导演", v.Director)
		tvDetailLine(c, "主演", v.Actor)
		if s := strings.TrimSpace(v.Content); s != "" {
			ui.Text(c, tl("简介")).FontSize(12).FontWeight(600).TextColor(pal.faint)
			ui.Text(c, tl(s)).FontSize(13).LineHeight(1.55).TextColor(pal.text)
		}
		ui.Box(c).FillWidth().Height(1).Background(pal.hairline)
		info := tp.sourceLabel()
		if tp.res != nil {
			info = tvJoin(info, tp.res.Format, onOff(tp.res.Parse, "解析线路", ""), onOff(len(tp.res.Headers) > 0, "带请求头", ""))
		}
		tvDetailLine(c, "来源", info)
	})
}

func tvDetailLine(c *ui.Context, k, v string) {
	v = strings.TrimSpace(v)
	if v == "" {
		return
	}
	ui.Row(c).Gap(10).AlignItems(ui.Start).Children(func() {
		ui.Text(c, tl(k)).FontSize(12).FontWeight(600).TextColor(pal.faint).Width(34).Shrink(0)
		ui.Text(c, tl(v)).FontSize(12.5).TextColor(pal.text).MaxLines(4).Grow(1).Shrink(1).MinWidth(0)
	})
}

func tvTag(c *ui.Context, s string, color ui.Color) {
	ui.Row(c).Height(22).PaddingX(8).Radius(6).AlignItems(ui.Center).Background(pal.pillBg).Border(1, pal.pillBorder).Children(func() {
		ui.Text(c, tl(s)).FontSize(11.5).FontWeight(500).TextColor(color).SingleLine().MaxWidth(260)
	})
}

// tvPrimaryButton is a filled accent button.
func tvPrimaryButton(c *ui.Context, key, label string, h float32) bool {
	b := ui.ButtonBase(c.Key(key)).Height(h).PaddingX(14).Radius(h / 2).Center().FocusRing(false).Label(tl(label))
	b.Background(onOff(b.Hovered(), pal.accent.Alpha(0.86), pal.accent)).Children(func() {
		ui.Text(c, tl(label)).FontSize(12.5).FontWeight(600).TextColor(white).SingleLine()
	})
	return b.Clicked()
}
