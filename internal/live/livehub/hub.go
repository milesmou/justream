package livehub

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"douyin/internal/bili"
	"douyin/internal/live"
	"douyin/internal/live/douyu"
	"douyin/internal/live/huya"
	"douyin/internal/netproxy"
)

type BiliBatchChecker interface {
	LiveRoomStatusesBatch(ctx context.Context, roomIDs []int64) (map[int64]bili.LiveRoomBaseInfo, error)
}

type BiliSuperChatFetcher interface {
	LiveSuperChats(ctx context.Context, roomID int64) ([]bili.LiveEvent, error)
}

type Config struct {
	HTTPClient            *http.Client
	FollowsPath           string
	HuyaCookies           func() string
	DouyuCookies          func() string
	DouyuCookiesUpdated   func([]*http.Cookie)
	DouyuCookiesUpdatedAt func() time.Time
	Bili                  bili.Service
}

type Hub struct {
	httpClient  *http.Client
	follows     *live.FollowStore
	huya        *huya.Provider
	huyaCookies func() string
	douyu       *douyu.Client
	bili        bili.Service

	providers map[live.Platform]live.Provider

}

func New(cfg Config) (*Hub, error) {
	hc := cfg.HTTPClient
	if hc == nil {
		hc = netproxy.SharedClient(10 * time.Second)
	}
	var follows *live.FollowStore
	if strings.TrimSpace(cfg.FollowsPath) != "" {
		var err error
		follows, err = live.NewFollowStore(cfg.FollowsPath)
		if err != nil {
			return nil, err
		}
	}
	hyProv := huya.NewProvider(hc, cfg.HuyaCookies)
	dyuCli := douyu.NewClient(hc, cfg.DouyuCookies)
	dyuCli.OnCookiesUpdated = cfg.DouyuCookiesUpdated
	dyuCli.CookieUpdatedAt = cfg.DouyuCookiesUpdatedAt

	h := &Hub{
		httpClient:  hc,
		follows:     follows,
		huya:        hyProv,
		huyaCookies: cfg.HuyaCookies,
		douyu:       dyuCli,
		bili:        cfg.Bili,
	}
	h.providers = map[live.Platform]live.Provider{
		live.PlatformHuya:   hyProv,
		live.PlatformDouyu:  &douyuProvider{c: dyuCli},
		live.PlatformBili:   &biliProvider{h: h},
	}
	return h, nil
}

func (h *Hub) Follows() *live.FollowStore {
	return h.follows
}

func (h *Hub) Huya() *huya.Provider {
	return h.huya
}

func (h *Hub) Douyu() *douyu.Client {
	return h.douyu
}

func (h *Hub) Provider(p live.Platform) (live.Provider, bool) {
	pr, ok := h.providers[p]
	return pr, ok
}

func (h *Hub) ResolveInput(ctx context.Context, raw string, fallback live.Platform) (live.ParsedInput, error) {
	return live.ResolveInput(ctx, h.httpClient, raw, fallback)
}

func (h *Hub) CheckStatus(ctx context.Context, platform live.Platform, roomID string) (live.RoomStatus, error) {
	pr, ok := h.providers[platform]
	if !ok {
		return live.RoomStatus{}, fmt.Errorf("livehub: unsupported platform %q", platform)
	}
	return pr.CheckStatus(ctx, roomID)
}

// MergeCookies merges valid Set-Cookie updates into a persisted []live.Cookie
// list without clobbering unrelated cookies or overwriting valid values with
// empty/expired ones.
func MergeCookies(existing []live.Cookie, incoming []*http.Cookie, defaultDomain string, now time.Time) ([]live.Cookie, bool) {
	out := slices.Clone(existing)
	idxByName := make(map[string]int, len(out))
	for i, ck := range out {
		if name := strings.TrimSpace(ck.Name); name != "" {
			if _, exists := idxByName[name]; !exists {
				idxByName[name] = i
			}
		}
	}
	changed := false
	for _, ck := range incoming {
		if ck == nil {
			continue
		}
		name := strings.TrimSpace(ck.Name)
		val := strings.Trim(strings.TrimSpace(ck.Value), `"`)
		if name == "" || val == "" || strings.EqualFold(val, "deleted") || ck.MaxAge < 0 {
			continue
		}
		if !ck.Expires.IsZero() && !ck.Expires.After(now) {
			continue
		}
		var expUnix int64
		if !ck.Expires.IsZero() {
			expUnix = ck.Expires.Unix()
		} else if ck.MaxAge > 0 {
			expUnix = now.Add(time.Duration(ck.MaxAge) * time.Second).Unix()
		}
		dom := strings.TrimSpace(ck.Domain)
		if dom == "" {
			dom = defaultDomain
		}
		cpath := strings.TrimSpace(ck.Path)
		if cpath == "" {
			cpath = "/"
		}
		if idx, exists := idxByName[name]; exists {
			prev := out[idx]
			if prev.Value != val || (expUnix > 0 && expUnix > prev.Expires) {
				prev.Value = val
				if strings.TrimSpace(ck.Domain) != "" {
					prev.Domain = dom
				}
				if strings.TrimSpace(ck.Path) != "" {
					prev.Path = cpath
				}
				if expUnix > 0 {
					prev.Expires = expUnix
				}
				prev.Secure = prev.Secure || ck.Secure
				prev.HTTPOnly = prev.HTTPOnly || ck.HttpOnly
				out[idx] = prev
				changed = true
			}
			continue
		}
		idxByName[name] = len(out)
		out = append(out, live.Cookie{
			Name: name, Value: val, Domain: dom, Path: cpath,
			Expires: expUnix, Secure: ck.Secure, HTTPOnly: ck.HttpOnly,
		})
		changed = true
	}
	return out, changed
}

func (h *Hub) ResolveStream(ctx context.Context, req live.StreamRequest) (live.StreamPlan, error) {
	pr, ok := h.providers[req.Platform]
	if !ok {
		return live.StreamPlan{}, fmt.Errorf("livehub: unsupported platform %q", req.Platform)
	}
	return pr.ResolveStream(ctx, req)
}

func (h *Hub) ConnectDanmaku(ctx context.Context, platform live.Platform, roomID string, onMsg func(live.DanmakuMsg)) error {
	pr, ok := h.providers[platform]
	if !ok {
		return fmt.Errorf("livehub: unsupported platform %q", platform)
	}
	return pr.ConnectDanmaku(ctx, roomID, onMsg)
}

// CanSendDanmaku reports whether SendDanmaku can post to platform's rooms now:
// Bilibili, Huya and Douyu while signed in. Twitch only receives.
func (h *Hub) CanSendDanmaku(platform live.Platform) bool {
	switch platform {
	case live.PlatformBili:
		return h.bili != nil && h.bili.LoggedIn()
	case live.PlatformHuya:
		return h.huya.CanChat()
	case live.PlatformDouyu:
		return h.douyu.CanChat()
	}
	return false
}

// SendDanmaku posts text to roomID and returns the message as the room will
// show it. A non-empty ID is the one the room's own push carries for it;
// without one, only the push can show the message once.
func (h *Hub) SendDanmaku(ctx context.Context, platform live.Platform, roomID, text string) (live.DanmakuMsg, error) {
	roomID, text = strings.TrimSpace(roomID), strings.TrimSpace(text)
	switch platform {
	case live.PlatformHuya:
		return h.huya.SendChat(ctx, roomID, text)
	case live.PlatformDouyu:
		sent, err := h.douyu.SendChat(ctx, roomID, text)
		if err != nil {
			return live.DanmakuMsg{}, err
		}
		return live.DanmakuMsg{Platform: platform, User: sent.User, Text: sent.Text, At: sent.At}, nil
	case live.PlatformBili:
		if h.bili == nil {
			break
		}
		if !h.bili.LoggedIn() {
			return live.DanmakuMsg{}, live.ErrChatSignedOut
		}
		rid, err := strconv.ParseInt(roomID, 10, 64)
		if err != nil || rid <= 0 {
			return live.DanmakuMsg{}, errors.New("livehub: invalid Bilibili room ID")
		}
		info, err := h.bili.LiveRoomInfo(ctx, rid)
		if err == nil && info.RoomID > 0 {
			rid = info.RoomID
		}
		if err := h.bili.SendLiveDanmaku(ctx, rid, text); err != nil {
			return live.DanmakuMsg{}, err
		}
		return live.DanmakuMsg{Platform: platform, Text: text, At: time.Now()}, nil
	}
	return live.DanmakuMsg{}, fmt.Errorf("livehub: sending danmaku is not supported on %s", platform)
}

// CheckStatuses polls live status for channels in parallel: Bilibili numeric rooms
// batch through LiveRoomStatusesBatch (30 rooms/request), while remaining rooms run
// across a 6-worker concurrent pool. Returned map is keyed by Channel.ID (or
// "platform:roomId" when Channel.ID is empty).
func (h *Hub) CheckStatuses(ctx context.Context, channels []live.Channel) map[string]live.RoomStatus {
	out := make(map[string]live.RoomStatus, len(channels))
	if len(channels) == 0 {
		return out
	}

	var mu sync.Mutex
	keyOf := func(ch live.Channel) string {
		if ch.ID != "" {
			return ch.ID
		}
		return string(ch.Platform) + ":" + strings.TrimSpace(ch.RoomID)
	}

	var remaining []live.Channel
	var biliChans []live.Channel
	var biliIDs []int64
	for _, ch := range channels {
		if !live.IsLivePlatform(ch.Platform) {
			continue
		}
		if ch.Platform == live.PlatformBili && h.bili != nil {
			if rid, err := strconv.ParseInt(strings.TrimSpace(ch.RoomID), 10, 64); err == nil && rid > 0 {
				biliChans = append(biliChans, ch)
				biliIDs = append(biliIDs, rid)
				continue
			}
		}
		remaining = append(remaining, ch)
	}

	var wg sync.WaitGroup
	if len(biliIDs) > 0 {
		if batcher, ok := h.bili.(BiliBatchChecker); ok {
			wg.Add(1)
			go func() {
				defer wg.Done()
				batch, err := batcher.LiveRoomStatusesBatch(ctx, biliIDs)
				var missed []live.Channel
				now := time.Now()
				mu.Lock()
				for _, ch := range biliChans {
					rid, _ := strconv.ParseInt(strings.TrimSpace(ch.RoomID), 10, 64)
					if err == nil {
						if info, hit := batch[rid]; hit {
							area := info.AreaName
							if area == "" {
								area = info.ParentAreaName
							}
							out[keyOf(ch)] = live.RoomStatus{
								Platform:   live.PlatformBili,
								RoomID:     ch.RoomID,
								RealRoomID: strconv.FormatInt(info.RoomID, 10),
								Title:      info.Title,
								Anchor:     info.UName,
								Category:   area,
								Cover:      info.Cover,
								State:      mapBiliLiveState(info.LiveStatus),
								CheckedAt:  now,
							}
							continue
						}
					}
					missed = append(missed, ch)
				}
				mu.Unlock()
				for _, ch := range missed {
					st, err := h.CheckStatus(ctx, ch.Platform, ch.RoomID)
					if err == nil {
						mu.Lock()
						out[keyOf(ch)] = st
						mu.Unlock()
					}
				}
			}()
		} else {
			remaining = append(remaining, biliChans...)
		}
	}

	if len(remaining) > 0 {
		const workers = 6
		jobs := make(chan live.Channel, len(remaining))
		for _, ch := range remaining {
			jobs <- ch
		}
		close(jobs)
		n := min(workers, len(remaining))
		for range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for ch := range jobs {
					if ctx.Err() != nil {
						return
					}
					st, err := h.CheckStatus(ctx, ch.Platform, ch.RoomID)
					if err != nil {
						st = live.RoomStatus{
							Platform:  ch.Platform,
							RoomID:    ch.RoomID,
							State:     live.StateUnknown,
							CheckedAt: time.Now(),
						}
					}
					mu.Lock()
					out[keyOf(ch)] = st
					mu.Unlock()
				}
			}()
		}
	}

	wg.Wait()
	return out
}

type douyuProvider struct {
	c *douyu.Client
}

func (p *douyuProvider) Platform() live.Platform { return live.PlatformDouyu }

func (p *douyuProvider) CheckStatus(ctx context.Context, roomID string) (live.RoomStatus, error) {
	st, err := p.c.CheckStatus(ctx, roomID)
	if err != nil {
		return live.RoomStatus{}, err
	}
	return live.RoomStatus{
		Platform:   live.PlatformDouyu,
		RoomID:     st.RoomID,
		RealRoomID: st.RealRoomID,
		Title:      st.Title,
		Anchor:     st.Anchor,
		Category:   st.Category,
		Cover:      st.Cover,
		Avatar:     st.Avatar,
		State:      mapStateString(st.State),
		CheckedAt:  st.CheckedAt,
	}, nil
}

func (p *douyuProvider) ResolveStream(ctx context.Context, req live.StreamRequest) (live.StreamPlan, error) {
	res, err := p.c.ResolveStream(ctx, douyu.StreamOptions{
		RoomID:      req.RoomID,
		QualityID:   req.QualityID,
		LineID:      req.LineID,
		AutoHighest: req.AutoHighest,
	})
	if err != nil {
		if errors.Is(err, douyu.ErrRoomOffline) {
			return live.StreamPlan{
				Platform:   live.PlatformDouyu,
				RoomID:     req.RoomID,
				RealRoomID: res.RealRoomID,
				Title:      res.Title,
				Anchor:     res.Anchor,
				Category:   res.Category,
				State:      live.StateOffline,
			}, nil
		}
		return live.StreamPlan{}, err
	}
	qs := make([]live.Quality, 0, len(res.Qualities))
	for _, q := range res.Qualities {
		qs = append(qs, live.Quality{
			ID:      q.ID,
			Label:   q.Label,
			Bitrate: q.Rate,
			Active:  q.Active,
		})
	}
	ls := make([]live.Line, 0, len(res.Lines))
	for _, l := range res.Lines {
		u := l.URL
		if u == "" && l.Active {
			u = res.FlvURL
		}
		ls = append(ls, live.Line{
			ID:       l.ID,
			Label:    l.Label,
			URL:      u,
			Protocol: "flv",
			Codec:    "h264",
			Headers:  res.Headers,
			Active:   l.Active,
		})
	}
	return live.StreamPlan{
		Platform:   live.PlatformDouyu,
		RoomID:     req.RoomID,
		RealRoomID: res.RealRoomID,
		Title:      res.Title,
		Anchor:     res.Anchor,
		Category:   res.Category,
		State:      mapStateString(res.State),
		FlvURL:     res.FlvURL,
		Referer:    res.Referer,
		Headers:    res.Headers,
		Qualities:  qs,
		Lines:      ls,
	}, nil
}

func (p *douyuProvider) ConnectDanmaku(ctx context.Context, roomID string, onMsg func(live.DanmakuMsg)) error {
	return p.c.ConnectDanmaku(ctx, roomID, func(m douyu.DanmakuMsg) {
		onMsg(live.DanmakuMsg{
			ID:          m.ID,
			Platform:    live.PlatformDouyu,
			User:        m.User,
			Text:        m.Text,
			Color:       m.Color,
			SuperChat:   m.SuperChat,
			Price:       int(m.PriceCNY),
			PriceCNY:    m.PriceCNY,
			DurationSec: m.DurationSec,
			ExpiresAt:   m.ExpiresAt,
			At:          m.At,
		})
	})
}

type biliProvider struct {
	h *Hub
}

func (p *biliProvider) Platform() live.Platform { return live.PlatformBili }

func (p *biliProvider) CheckStatus(ctx context.Context, roomID string) (live.RoomStatus, error) {
	if p.h.bili == nil {
		return live.RoomStatus{}, errors.New("livehub: Bilibili service not configured")
	}
	rid, err := strconv.ParseInt(strings.TrimSpace(roomID), 10, 64)
	if err != nil || rid <= 0 {
		return live.RoomStatus{}, errors.New("livehub: invalid Bilibili room ID")
	}
	rm, err := p.h.bili.LiveRoomInfo(ctx, rid)
	if err != nil {
		return live.RoomStatus{}, err
	}
	area := rm.AreaName
	if area == "" {
		area = rm.ParentAreaName
	}
	return live.RoomStatus{
		Platform:   live.PlatformBili,
		RoomID:     roomID,
		RealRoomID: strconv.FormatInt(rm.RoomID, 10),
		Title:      rm.Title,
		Anchor:     rm.UName,
		Category:   area,
		Cover:      rm.Cover,
		Avatar:     rm.Face,
		State:      mapBiliLiveState(rm.LiveStatus),
		CheckedAt:  time.Now(),
	}, nil
}

func (p *biliProvider) ResolveStream(ctx context.Context, req live.StreamRequest) (live.StreamPlan, error) {
	if p.h.bili == nil {
		return live.StreamPlan{}, errors.New("livehub: Bilibili service not configured")
	}
	rid, err := strconv.ParseInt(strings.TrimSpace(req.RoomID), 10, 64)
	if err != nil || rid <= 0 {
		return live.StreamPlan{}, errors.New("livehub: invalid Bilibili room ID")
	}
	qn := 0
	if req.QualityID != "" {
		if parsed, perr := strconv.Atoi(req.QualityID); perr == nil && parsed > 0 {
			qn = parsed
		}
	} else if !req.AutoHighest {
		qn = 400
	}
	pb, err := p.h.bili.LivePlayURL(ctx, rid, qn)
	if err != nil {
		return live.StreamPlan{}, err
	}
	state := mapBiliLiveState(pb.LiveStatus)
	realStr := strconv.FormatInt(pb.RoomID, 10)
	referer := "https://live.bilibili.com/" + realStr
	headers := map[string]string{"Referer": referer, "User-Agent": live.DesktopUA}
	for k, v := range pb.MediaHeaders {
		headers[k] = v
	}
	if state != live.StateLive || len(pb.URLs) == 0 {
		return live.StreamPlan{
			Platform:   live.PlatformBili,
			RoomID:     req.RoomID,
			RealRoomID: realStr,
			Title:      pb.Title,
			Anchor:     pb.UName,
			Category:   pb.AreaName,
			State:      state,
			Referer:    referer,
			Headers:    headers,
		}, nil
	}

	qs := make([]live.Quality, 0, len(pb.AcceptQualities))
	for _, aq := range pb.AcceptQualities {
		qs = append(qs, live.Quality{
			ID:     strconv.Itoa(aq.QN),
			Label:  aq.Label,
			Active: aq.QN == pb.Quality,
		})
	}

	lines := make([]live.Line, 0, len(pb.URLs))
	activeIdx := 0
	for i, u := range pb.URLs {
		id := fmt.Sprintf("line-%d", i+1)
		if req.LineID == id {
			activeIdx = i
		}
		f := pb.Formats[u]
		proto, name := "hls", "HLS"
		switch f.Format {
		case "flv":
			proto, name = "flv", "FLV"
		case "fmp4":
			name = "HLS-fMP4"
		case "ts":
			name = "HLS-TS"
		case "":
			if path, _, _ := strings.Cut(u, "?"); strings.HasSuffix(strings.ToLower(path), ".flv") {
				proto, name = "flv", "FLV"
			}
		}
		if f.Codec != "" {
			name += " " + strings.ToUpper(f.Codec)
		}
		lines = append(lines, live.Line{
			ID:       id,
			Label:    fmt.Sprintf("%d · %s", i+1, name),
			URL:      u,
			Protocol: proto,
			Headers:  headers,
		})
	}
	lines[activeIdx].Active = true
	var flvURL, hlsURL string
	for _, line := range lines {
		if line.Protocol == "flv" && (flvURL == "" || line.Active) {
			flvURL = line.URL
		}
		if line.Protocol == "hls" && (hlsURL == "" || line.Active) {
			hlsURL = line.URL
		}
	}
	return live.StreamPlan{
		Platform:   live.PlatformBili,
		RoomID:     req.RoomID,
		RealRoomID: realStr,
		Title:      pb.Title,
		Anchor:     pb.UName,
		Category:   pb.AreaName,
		State:      live.StateLive,
		FlvURL:     flvURL,
		HlsURL:     hlsURL,
		Referer:    referer,
		Headers:    headers,
		Qualities:  qs,
		Lines:      lines,
	}, nil
}

func (p *biliProvider) ConnectDanmaku(ctx context.Context, roomID string, onMsg func(live.DanmakuMsg)) error {
	if p.h.bili == nil {
		return errors.New("livehub: Bilibili service not configured")
	}
	rid, err := strconv.ParseInt(strings.TrimSpace(roomID), 10, 64)
	if err != nil || rid <= 0 {
		return errors.New("livehub: invalid Bilibili room ID")
	}
	if info, err := p.h.bili.LiveRoomInfo(ctx, rid); err == nil && info.RoomID > 0 {
		rid = info.RoomID
	}
	var emitMu sync.Mutex
	emit := func(m live.DanmakuMsg) {
		if onMsg == nil {
			return
		}
		emitMu.Lock()
		defer emitMu.Unlock()
		if ctx.Err() != nil {
			return
		}
		onMsg(m)
	}
	emitBiliSC := func(ev bili.LiveEvent, backfill bool) {
		priceCNY := live.NormalizeSuperChatPrice(ev.PriceCNY)
		priceInt := int(priceCNY)
		txt := ev.Text
		if priceCNY > 0 {
			txt = fmt.Sprintf("[SC %s] %s", live.FormatSuperChatPrice(priceCNY), txt)
		} else {
			txt = "[SC] " + txt
		}
		at := ev.StartAt
		if at.IsZero() {
			at = time.Now()
		}
		emit(live.DanmakuMsg{
			ID:                ev.ID,
			Platform:          live.PlatformBili,
			User:              ev.User,
			Text:              txt,
			Color:             0xfbbf24,
			SuperChat:         true,
			SuperChatBackfill: backfill,
			Price:             priceInt,
			PriceCNY:          priceCNY,
			DurationSec:       ev.DurationSec,
			ExpiresAt:         ev.ExpiresAt,
			HeaderColor:       ev.HeaderColor,
			At:                at,
		})
	}
	stop, err := p.h.bili.LiveConnect(ctx, rid, func(ev bili.LiveEvent) {
		switch ev.Kind {
		case bili.LiveEventDanmaku:
			if strings.TrimSpace(ev.Text) == "" {
				return
			}
			emit(live.DanmakuMsg{
				Platform: live.PlatformBili,
				User:     ev.User,
				Text:     ev.Text,
				Color:    ev.Color,
				At:       time.Now(),
			})
		case bili.LiveEventSuperChat:
			emitBiliSC(ev, false)
		case bili.LiveEventSuperChatDelete:
			for _, delID := range ev.DeletedIDs {
				if strings.TrimSpace(delID) == "" {
					continue
				}
				emit(live.DanmakuMsg{
					ID:              delID,
					Platform:        live.PlatformBili,
					SuperChat:       true,
					SuperChatDelete: true,
					At:              time.Now(),
				})
			}
		}
	})
	if err != nil {
		live.NotifyDanmakuStatus(ctx, false, err)
		return err
	}
	live.NotifyDanmakuStatus(ctx, true, nil)
	var backfillWG sync.WaitGroup
	if fetcher, ok := p.h.bili.(BiliSuperChatFetcher); ok && onMsg != nil {
		backfillWG.Add(1)
		go func() {
			defer backfillWG.Done()
			fctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			items, ferr := fetcher.LiveSuperChats(fctx, rid)
			if ferr != nil || ctx.Err() != nil {
				return
			}
			for _, ev := range items {
				if ctx.Err() != nil {
					return
				}
				emitBiliSC(ev, true)
			}
		}()
	}
	<-ctx.Done()
	if stop != nil {
		stop()
	}
	backfillWG.Wait()
	return ctx.Err()
}

func mapBiliLiveState(status int) live.LiveState {
	switch status {
	case 1:
		return live.StateLive
	case 2:
		return live.StateReplay
	default:
		return live.StateOffline
	}
}

func mapStateString(s string) live.LiveState {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "live":
		return live.StateLive
	case "replay":
		return live.StateReplay
	case "offline":
		return live.StateOffline
	default:
		return live.StateUnknown
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
