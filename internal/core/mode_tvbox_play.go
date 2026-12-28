package core

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"douyin/internal/media"
	"douyin/internal/tvbox"
)

// --- detail ---

func (t *tvboxMode) Detail(ctx context.Context, q DetailQuery) (Detail, error) {
	siteKey, vodID, err := splitTVBoxID(q.ID, q.SiteKey)
	if err != nil {
		return Detail{}, err
	}
	if strings.HasPrefix(siteKey, tvboxSearchPrefix) {
		v, err := t.find(ctx, vodID)
		if err != nil {
			return Detail{}, err
		}
		siteKey, vodID = v.SiteKey, v.ID
	}
	site, err := t.site(ctx, siteKey)
	if err != nil {
		return Detail{}, err
	}
	d, err := t.vodDetail(ctx, site, vodID)
	if err != nil {
		return Detail{}, err
	}
	v := d.Vod
	v.SiteKey, v.SiteName = site.Key, tvFirst(v.SiteName, site.Name)
	out := Detail{
		Card: t.vodCard(v), Description: v.Content, Tags: tvboxSplit(v.TypeName), Year: v.Year, Area: v.Area,
		Actors: tvboxSplit(v.Actor), Related: []MediaCard{},
		CanCollect: true, Collected: t.store.IsFavorite(site.Key, vodID),
	}
	ri, ei, pos := tvbox.PickDefaultRoute(d.Routes, ""), 0, 0
	if h, ok := t.store.LookupHistory(site.Key, vodID); ok {
		ri = tvbox.PickDefaultRoute(d.Routes, h.RouteFlag)
		if idx := tvbox.HistoryIndex(d.Routes[ri], h); idx >= 0 && idx < len(d.Routes[ri].Episodes) {
			ei, pos = idx, int(h.Position.Seconds())
		}
	}
	if len(d.Routes) > 0 && d.Routes[0].Unified {
		ri = tvbox.RouteForEpisode(d.Routes, ri, ei)
		if ri < 0 {
			return Detail{}, tvboxErr(tvbox.ErrNoPlayableURL)
		}
		out.Routes = tvboxRoutes(d.Routes[ri : ri+1])
		out.Routes[0].ID = "route-" + strconv.Itoa(ri)
		ri = 0
	} else {
		out.Routes = tvboxRoutes(d.Routes)
	}
	if ri < len(out.Routes) {
		out.ResumeRouteID, out.ResumeEpisodeIndex, out.ResumePositionSec = out.Routes[ri].ID, ei, pos
		out.Card.TotalEpisodes = len(out.Routes[ri].Episodes)
		if n := len(tvbox.IssueStarts(d.Routes[0].Episodes)); n > 0 {
			out.Card.TotalEpisodes = n
			out.Routes[ri].ID = "auto"
			out.ResumeRouteID = "auto"
		}
	}
	return out, nil
}

// vodDetail is site's detail of vodID, kept a while: play asks for it again.
func (t *tvboxMode) vodDetail(ctx context.Context, site tvbox.Site, vodID string) (*tvbox.VodDetail, error) {
	key := tvboxID(site.Key, vodID)
	t.mu.Lock()
	c, ok := t.details[key]
	sources := t.collections[key]
	cfg := t.cfg
	t.mu.Unlock()
	allowAds := t.e.settings.Get().AllowAdSources
	if ok && c.allowAds == allowAds && time.Since(c.at) < tvboxCacheTTL {
		return c.d, nil
	}
	ctx, cancel := context.WithTimeout(ctx, tvboxRequestTimeout)
	defer cancel()
	var d *tvbox.VodDetail
	var err error
	if len(sources) > 0 {
		d, err = tvbox.MergedDetail(ctx, t.svc.Detail, sources)
	} else {
		d, err = t.svc.Detail(ctx, site, vodID)
		if err == nil && (site.Type == tvbox.SiteCMSJSON || site.Type == tvbox.SiteCMSXML) {
			tvbox.FilterVariety(d)
		}
		if err == nil && cfg != nil && tvbox.IsBuiltinDongpianSite(site) {
			d = tvbox.CompleteDongpianDetail(ctx, t.svc, site, vodID, d, t.searchSites(cfg))
		}
	}
	if err == nil && d == nil {
		err = tvbox.ErrNoPlayableURL
	}
	if err != nil {
		return nil, tvboxErr(err)
	}
	tvbox.OrganizeIssues(d)
	if len(d.Routes) == 0 || len(d.Routes[tvbox.PickDefaultRoute(d.Routes, "")].Episodes) == 0 {
		return nil, ErrUnsupported("这部影片没有可播放的剧集")
	}
	t.mu.Lock()
	if len(t.details) >= tvboxDetailCache {
		var oldest string
		for k, v := range t.details {
			if oldest == "" || v.at.Before(t.details[oldest].at) {
				oldest = k
			}
		}
		delete(t.details, oldest)
	}
	t.details[key] = tvboxDetail{d: d, at: time.Now(), allowAds: allowAds}
	t.mu.Unlock()
	return d, nil
}

// find is the title on the subscription's sites: the first hit named so,
// else the first hit. Douban's cards open this way.
func (t *tvboxMode) find(ctx context.Context, title string) (tvbox.Vod, error) {
	cfg, err := t.config(ctx)
	if err != nil {
		return tvbox.Vod{}, err
	}
	if cfg == nil {
		return tvbox.Vod{}, errTVBoxNoSource()
	}
	ctx, cancel := context.WithTimeout(ctx, tvboxSearchTimeout)
	defer cancel()
	want := tvboxNorm(title)
	var best tvbox.Vod
	exact := false
	t.svc.SearchSites(ctx, t.searchSites(cfg), title, func(h tvbox.SearchHit) {
		for _, v := range h.Items {
			if exact || v.SearchOnly() || v.Action != "" || v.Folder {
				continue
			}
			v.SiteKey = tvFirst(v.SiteKey, h.SiteKey)
			if tvboxNorm(v.Title) == want {
				best, exact = v, true
				cancel() // found: the other sites need not finish
			} else if best.ID == "" {
				best = v
			}
		}
	})
	if best.ID == "" {
		if cfg.Diag.SkippedType3 > 0 && len(t.searchSites(cfg)) == 0 {
			return tvbox.Vod{}, ErrUnsupported(tvboxUnsupportedT3)
		}
		return tvbox.Vod{}, errNotFound("片源里没有找到「" + title + "」")
	}
	return best, nil
}

func tvboxNorm(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), ""))
}

func tvboxSplit(s string) []string {
	out := strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == '，' || r == '/' || r == '、' || r == ' ' || r == '|'
	})
	if out == nil {
		return []string{}
	}
	return out
}

func tvboxRoutes(routes []tvbox.PlayRoute) []Route {
	out := make([]Route, 0, len(routes))
	for i, r := range routes {
		rt := Route{ID: "route-" + strconv.Itoa(i), Name: tvFirst(r.Flag, fmt.Sprintf("线路 %d", i+1)), Episodes: make([]Episode, 0, len(r.Episodes))}
		for j, ep := range r.Episodes {
			e := Episode{Index: j, ID: strconv.Itoa(j), Title: tvFirst(ep.Name, fmt.Sprintf("第%d集", j+1)), Extra: map[string]any{}}
			if ep.Edition != "" {
				e.Extra["tvIssue"], e.Extra["tvCut"], e.Extra["tvEdition"] = ep.Issue, ep.Cut, ep.Edition
				e.Title = ep.Edition
				if ep.Issue > 0 {
					e.Title = fmt.Sprintf("第%d期 · %s", ep.Issue, ep.Edition)
				}
			}
			rt.Episodes = append(rt.Episodes, e)
		}
		out = append(out, rt)
	}
	return out
}

// --- play ---

func (t *tvboxMode) Play(ctx context.Context, scope *PlayScope, req PlayRequest) (PlaySession, error) {
	siteKey, vodID, err := splitTVBoxID(req.ID, "")
	if err != nil {
		return PlaySession{}, err
	}
	if strings.HasPrefix(siteKey, tvboxSearchPrefix) {
		v, err := t.find(ctx, vodID)
		if err != nil {
			return PlaySession{}, err
		}
		siteKey, vodID = v.SiteKey, v.ID
	}
	site, err := t.site(ctx, siteKey)
	if err != nil {
		return PlaySession{}, err
	}
	d, err := t.vodDetail(ctx, site, vodID)
	if err != nil {
		return PlaySession{}, err
	}
	hist, seen := t.store.LookupHistory(site.Key, vodID)
	ri := tvboxRouteIndex(d.Routes, req.RouteID, hist.RouteFlag)
	if req.RouteID == "auto" {
		ri = 0
	}
	ei := req.EpisodeIndex
	if src, ok := strings.CutPrefix(req.EpisodeID, "from:route-"); ok {
		from, parseErr := strconv.Atoi(src)
		if parseErr != nil || from < 0 || from >= len(d.Routes) {
			return PlaySession{}, errBadRequest("原线路不可用")
		}
		if d.Routes[ri].Origin != nil && !d.Routes[ri].Unified && from != ri {
			ei = tvbox.MatchEpisode(d.Routes[from].Episodes, ei, d.Routes[ri].Episodes)
			if ei < 0 {
				return PlaySession{}, errBadRequest("这条线路没有匹配到当前集")
			}
		}
	} else if n, err := strconv.Atoi(req.EpisodeID); err == nil {
		ei = n
	}
	if ei < 0 || ei >= len(d.Routes[ri].Episodes) {
		return PlaySession{}, errBadRequest("这条线路没有第 " + strconv.Itoa(ei+1) + " 集")
	}
	if d.Routes[ri].Unified {
		ri = tvbox.RouteForEpisode(d.Routes, ri, ei)
		if ri < 0 {
			return PlaySession{}, tvboxErr(tvbox.ErrNoPlayableURL)
		}
	}
	res, ri, ei, err := t.resolve(ctx, site, d.Routes, ri, ei)
	if err != nil {
		return PlaySession{}, err
	}
	if res.Message != "" {
		t.e.events.Emit(EvToast, map[string]string{"message": res.Message, "level": "info"})
	}
	route := d.Routes[ri]
	ep := route.Episodes[ei]
	src, qualities := tvboxStream(res, req.Quality)
	opts := media.StreamOptions{Headers: res.Headers, Client: t.svc.MediaClient(), FilterAds: t.store.LoadState().AdsFiltered()}
	u, err := scope.Stream(ctx, src, opts, true)
	if err != nil {
		return PlaySession{}, t.streamErr(src, err)
	}
	v := d.Vod
	s := PlaySession{
		ID: tvboxID(site.Key, vodID), Title: v.Title, Subtitle: tvJoin(ep.Name, route.Flag), Author: site.Name,
		Cover: t.e.ImageURL(ModeTVBox, v.CoverURL), AspectRatio: 16.0 / 9, StreamURL: u, StreamType: tvboxStreamType(u),
		Headers: map[string]string{}, Qualities: qualities, Episodes: tvboxRoutes([]tvbox.PlayRoute{route})[0].Episodes,
		CurrentEpisodeIndex: ei, Subtitles: t.subtitles(scope, res), Danmaku: DanmakuInfo{Mode: "vod"},
		Actions: PlayActions{CanCollect: true, Collected: t.store.IsFavorite(site.Key, vodID)},
	}
	actualSite, _ := route.EpisodeSource(site, ei)
	if actualSite.Type != tvbox.SiteBuiltin {
		tvbox.CheckEpisodeMenu(ctx, t.svc, d.Routes, ei, res)
	}
	for i, r := range d.Routes {
		if i != ri && !r.ListedFor(ei, res) {
			continue
		}
		s.Routes = append(s.Routes, RouteRef{ID: "route-" + strconv.Itoa(i), Name: tvFirst(r.Flag, fmt.Sprintf("线路 %d", i+1)), Active: i == ri})
	}
	if seen && tvbox.HistoryIndex(route, hist) == ei && (hist.Duration == 0 || hist.Position < hist.Duration-15*time.Second) {
		s.ResumePositionSec = int(hist.Position.Seconds())
	}
	rule := t.store.GetSkipRule(site.Key, vodID)
	s.SkipIntroSec, s.SkipOutroSec = rule.IntroSec, rule.OutroSec
	t.remember(scope, tvboxSession{siteName: site.Name, flag: route.Flag, epName: ep.Name, title: v.Title, cover: v.CoverURL})
	return s, nil
}

func loopbackPort(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "http" {
		return "", false
	}
	h := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if h != "localhost" {
		ip := net.ParseIP(h)
		if ip == nil || !ip.IsLoopback() {
			return "", false
		}
	}
	if p := u.Port(); p != "" {
		return p, true
	}
	return "80", true
}

// streamErr is why src, the stream a site handed out, did not open.
func (t *tvboxMode) streamErr(src string, err error) error {
	port, loopback := loopbackPort(src)
	if !loopback {
		return ErrUpstream(fmt.Errorf("视频流打不开：%w", err))
	}
	return ErrUnsupported("这条线路依赖本机 127.0.0.1:" + port + " 代理，当前不支持，请换一条线路")
}

// tvboxRouteIndex is the route asked for (route-N, or its flag), else the
// one last watched, else the best direct one.
func tvboxRouteIndex(routes []tvbox.PlayRoute, id, lastFlag string) int {
	if n, ok := strings.CutPrefix(id, "route-"); ok {
		if i, err := strconv.Atoi(n); err == nil && i >= 0 && i < len(routes) && len(routes[i].Episodes) > 0 {
			return i
		}
	}
	if id != "" {
		lastFlag = id
	}
	return tvbox.PickDefaultRoute(routes, lastFlag)
}

// resolve asks site for episode ei of route ri. A route whose address needs
// a web parse gives way, as on the desktop, to one with direct addresses.
func (t *tvboxMode) resolve(ctx context.Context, site tvbox.Site, routes []tvbox.PlayRoute, ri, ei int) (*tvbox.PlayResult, int, int, error) {
	res, err := t.play(ctx, site, routes[ri], ei)
	if err != nil && routes[ri].Origin == nil {
		return nil, ri, ei, err
	}
	if err == nil && res.URL != "" && (!res.Parse || tvbox.IsDirectMediaURL(res.URL)) {
		return res, ri, ei, nil
	}
	for i, r := range routes {
		if i == ri {
			continue
		}
		idx := ei
		if r.Unified && !r.HasEpisode(idx) {
			continue
		}
		if r.Origin != nil && !r.Unified {
			idx = tvbox.MatchEpisode(routes[ri].Episodes, ei, r.Episodes)
		}
		if idx >= 0 && len(r.Episodes) > idx && (r.Origin != nil || tvbox.IsDirectMediaURL(r.Episodes[idx].URL)) {
			if alt, err := t.play(ctx, site, r, idx); err == nil && alt.URL != "" && (!alt.Parse || tvbox.IsDirectMediaURL(alt.URL)) {
				return alt, i, idx, nil
			}
		}
	}
	if err != nil {
		return nil, ri, ei, err
	}
	if res.URL == "" {
		return nil, ri, ei, tvboxErr(tvbox.ErrNoPlayableURL)
	}
	return nil, ri, ei, tvboxErr(tvbox.ErrNeedWebSniff)
}

func (t *tvboxMode) play(ctx context.Context, site tvbox.Site, route tvbox.PlayRoute, ei int) (*tvbox.PlayResult, error) {
	site, flag := route.EpisodeSource(site, ei)
	ctx, cancel := context.WithTimeout(ctx, tvboxRequestTimeout)
	defer cancel()
	res, err := t.svc.Play(ctx, site, flag, route.Episodes[ei].URL)
	if err == nil && res == nil {
		err = tvbox.ErrNoPlayableURL
	}
	if err != nil {
		return nil, tvboxErr(err)
	}
	return res, nil
}

// tvboxStream is the address to open, the quality picked by its index in
// res.Streams, and the qualities to pick from.
func tvboxStream(res *tvbox.PlayResult, quality string) (string, []Quality) {
	pick := 0
	if n, err := strconv.Atoi(quality); err == nil && n >= 0 && n < len(res.Streams) && res.Streams[n].URL != "" {
		pick = n
	}
	qs := make([]Quality, 0, len(res.Streams))
	for i, st := range res.Streams {
		qs = append(qs, Quality{ID: strconv.Itoa(i), Label: tvFirst(st.Label, fmt.Sprintf("画质 %d", i+1)), Active: i == pick})
	}
	if pick < len(res.Streams) && res.Streams[pick].URL != "" {
		return res.Streams[pick].URL, qs
	}
	return res.URL, qs
}

// tvboxStreamType is what the proxy serves, which its address's extension
// tells.
func tvboxStreamType(proxied string) string {
	p := proxied
	if u, err := url.Parse(proxied); err == nil {
		p = u.Path
	}
	switch strings.ToLower(path.Ext(p)) {
	case ".m3u8":
		return "hls"
	case ".mpd":
		return "dash"
	}
	return "progressive"
}

// subtitles registers res's external tracks as WebVTT, whatever their
// format (the client parses SRT, VTT and ASS into cues).
func (t *tvboxMode) subtitles(scope *PlayScope, res *tvbox.PlayResult) []Subtitle {
	out := make([]Subtitle, 0, len(res.Subs))
	for i, track := range res.Subs {
		headers := res.Headers
		fetch := func(ctx context.Context) (string, error) {
			cues, err := t.svc.FetchSubtitle(ctx, track, headers)
			if err != nil {
				return "", ErrUpstream(err)
			}
			return tvboxVTT(cues), nil
		}
		out = append(out, Subtitle{
			ID: strconv.Itoa(i), Label: tvFirst(track.Name, track.Lang, fmt.Sprintf("字幕 %d", i+1)), Lang: track.Lang,
			URL: scope.Subtitle("vtt", fetch), Format: "vtt",
		})
	}
	return out
}

func tvboxVTT(cues []tvbox.SubtitleCue) string {
	var b strings.Builder
	b.WriteString("WEBVTT\n\n")
	for _, c := range cues {
		fmt.Fprintf(&b, "%s --> %s\n%s\n\n", tvboxVTTTime(c.Start), tvboxVTTTime(c.End), c.Text)
	}
	return b.String()
}

func tvboxVTTTime(d time.Duration) string {
	ms := d.Milliseconds()
	return fmt.Sprintf("%02d:%02d:%02d.%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

// SetSkip keeps the intro and outro to skip in a film's episodes.
func (t *tvboxMode) SetSkip(in TVSkipRule) error {
	siteKey, vodID, err := splitTVBoxID(in.ID, "")
	if err != nil {
		return err
	}
	_, err = t.store.SetSkipRule(siteKey, vodID, tvbox.SkipRule{IntroSec: in.IntroSec, OutroSec: in.OutroSec})
	return err
}

func (t *tvboxMode) remember(scope *PlayScope, s tvboxSession) {
	t.mu.Lock()
	t.sessions[scope.id] = s
	t.mu.Unlock()
	scope.OnRelease(func() {
		t.mu.Lock()
		delete(t.sessions, scope.id)
		t.mu.Unlock()
	})
}

// Report keeps the TV's progress in MyTV's own history, which the desktop
// resumes from too.
func (t *tvboxMode) Report(_ context.Context, r ProgressReport) error {
	siteKey, vodID, err := splitTVBoxID(r.ID, "")
	if err != nil || strings.HasPrefix(siteKey, tvboxSearchPrefix) {
		return nil
	}
	t.mu.Lock()
	s, streamed := t.sessions[r.SessionID]
	t.mu.Unlock()
	if !streamed { // a download plays no line: the one last streamed stays
		h, _ := t.store.LookupHistory(siteKey, vodID)
		s.flag, s.epName = h.RouteFlag, r.Card.Subtitle
	}
	return t.store.SaveHistory(tvbox.HistoryEntry{
		SiteKey: siteKey, SiteName: tvFirst(s.siteName, r.Card.Author), VodID: vodID,
		Title: tvFirst(s.title, r.Card.Title), CoverURL: tvFirst(s.cover, rawCover(r.Card.Cover)),
		RouteFlag: s.flag, EpisodeIdx: r.EpisodeIndex, EpisodeName: s.epName,
		Position: time.Duration(r.PositionSec) * time.Second, Duration: time.Duration(r.DurationSec) * time.Second,
		UpdatedAt: time.Now(),
	})
}

// Interact keeps favorites (collect) in MyTV's store.
func (t *tvboxMode) Interact(ctx context.Context, in Interaction) (PlayActions, error) {
	if in.Action != "collect" {
		return PlayActions{}, ErrUnsupported("MyTV 只能收藏")
	}
	siteKey, vodID, err := splitTVBoxID(in.ID, "")
	if err != nil {
		return PlayActions{}, err
	}
	if t.store.IsFavorite(siteKey, vodID) != in.On {
		e := tvbox.FavoriteEntry{SiteKey: siteKey, VodID: vodID, Title: vodID}
		t.mu.Lock()
		if c, ok := t.details[tvboxID(siteKey, vodID)]; ok {
			e.Title, e.CoverURL, e.Remarks, e.SiteName = c.d.Vod.Title, c.d.Vod.CoverURL, c.d.Vod.Remarks, c.d.Vod.SiteName
		}
		t.mu.Unlock()
		if _, err := t.store.ToggleFavorite(e); err != nil {
			return PlayActions{}, err
		}
	}
	return PlayActions{CanCollect: true, Collected: in.On}, nil
}
