package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
)

type subtitleCue struct {
	Start time.Duration
	End   time.Duration
	Text  string
}

var subSizes = []struct {
	label string
	scale float32
}{{"小", 0.8}, {"标准", 1}, {"大", 1.25}, {"特大", 1.5}}

func (a *app) subtitleScale() float32 {
	for _, s := range subSizes {
		if s.scale == a.subSize {
			return s.scale
		}
	}
	return 1
}

func (a *app) subtitleFont(h float32) float32 {
	return max(15, h*0.032) * a.subtitleScale()
}

func (a *app) subtitleSizeRow(c *ui.Context, key string) {
	ui.Box(c).FillWidth().Height(1).Margin(3, 0, 3, 0).Background(ui.RGBA(255, 255, 255, 0.12))
	ui.Row(c.Key(key)).Gap(3).Justify(ui.Center).Role(ui.RoleRadioGroup).Label(tl("字幕大小")).Children(func() {
		cur := a.subtitleScale()
		for _, s := range subSizes {
			on := s.scale == cur
			b := ui.ButtonBase(c.Key(key + ":" + s.label)).Role(ui.RoleRadio).Checked(on).Label(tl("字幕大小：" + s.label)).
				Height(26).PaddingX(8).Radius(6).Center().FocusRing(false)
			if on || b.Hovered() || b.FocusVisible() {
				b.Background(vid.press)
			}
			b.Children(func() {
				ui.Text(c, tl(s.label)).FontSize(12).FontWeight(onOff(on, 700, 500)).TextColor(onOff(on, vid.accent, vid.text)).SingleLine()
			})
			if b.Clicked() {
				a.subSize = s.scale
			}
		}
	})
}

func preferredSubtitleTrack(tracks []dy.SubtitleTrack, lang string) int {
	lang = strings.ToLower(strings.TrimSpace(lang))
	if lang == "" {
		lang = "zh-hans"
	}
	for i, track := range tracks {
		if strings.EqualFold(strings.TrimSpace(track.Lang), lang) {
			return i
		}
	}
	for i, track := range tracks {
		if track.Original {
			return i
		}
	}
	if len(tracks) > 0 {
		return 0
	}
	return -1
}

func activeSubtitle(cues []subtitleCue, at time.Duration) string {
	var text string
	for _, cue := range cues {
		if at < cue.Start {
			break
		}
		if at < cue.End {
			text = cue.Text
		}
	}
	return text
}

func (a *app) ensureSubtitle(s *slot) {
	if s == nil {
		return
	}
	sc := a.localSidecars(s)
	if sc == nil {
		return
	}
	if s.v.Subtitles == nil {
		s.v.Subtitles = sc.tracks
	}
	if a.subtitlesOff || !a.nativeSubs(s) {
		return
	}
	if s.subTrack < 0 || s.subTrack >= len(s.v.Subtitles) || (s.subLoadedURL == "" && !s.subPicked) {
		s.subTrack = preferredSubtitleTrack(s.v.Subtitles, a.subtitleLang)
		s.subPicked = true
	}
	if s.subTrack < 0 || s.subTrack >= len(s.v.Subtitles) {
		return
	}
	track := s.v.Subtitles[s.subTrack]
	if track.URL == "" || s.subLoadedURL == track.URL || s.subLoading {
		return
	}
	s.subLoading = true
	targetURL := track.URL
	go func() {
		cues := sc.cuesOf(targetURL)
		a.post(func() {
			s.subLoading = false
			s.subLoadedURL = targetURL
			s.subRawCues = cues
		})
	}()
}

func (a *app) nativeSubs(s *slot) bool {
	return s != nil && s.v.Live == nil && len(s.v.Subtitles) > 0 && isLocalVideo(s.v)
}

func (a *app) activeSubtitleCues(s *slot) []subtitleCue {
	if s == nil {
		return nil
	}
	return s.subRawCues
}

func (a *app) subtitleOverlay(c *ui.Context, s *slot, at time.Duration, bottomInset, stageH float32) {
	cues := a.activeSubtitleCues(s)
	if !a.nativeSubs(s) || a.subtitlesOff || a.clear || a.listen || len(cues) == 0 {
		return
	}
	text := activeSubtitle(cues, at)
	if text == "" {
		return
	}
	ui.Row(c.Key("subtitle-layer")).Absolute().Left(84).Right(84).Bottom(bottomInset).
		Justify(ui.Center).AlignItems(ui.End).PassThrough().ZIndex(6).Children(func() {
		size := a.subtitleFont(stageH)
		ui.Box(c.Key("subtitle-pill")).MaxWidth(size*42).Padding(size*0.38, size*0.85).Radius(10).
			Background(ui.RGBA(0, 0, 0, 0.62)).PassThrough().Children(func() {
			ui.Text(c, tl(text)).FontSize(size).FontWeight(600).TextColor(white).MaxLines(3).PassThrough()
		})
	})
}

func (a *app) subtitleMenu(c *ui.Context, s *slot) {
	if s == nil || s.v.IsAlbum() {
		return
	}
	hasSubs := a.nativeSubs(s)
	label := "字幕"
	active := false
	switch {
	case hasSubs && a.subtitlesOff:
		label = "字幕关"
	case hasSubs:
		active = true
	}
	b := chip(c.Key("subtitle"), label, active)
	b.Label(tl("字幕：" + label)).Tooltip(tl("字幕：" + label))
	if b.Clicked() {
		a.subtitleOpen = !a.subtitleOpen
	}
	barMenu(c, "subtitle-menu", b, &a.subtitleOpen, 184, func() {
		offActive := !hasSubs || a.subtitlesOff
		if choice(c, "关闭字幕", offActive).Clicked() {
			a.subtitleOpen = false
			if hasSubs {
				a.subtitlesOff = true
			}
		}
		if hasSubs {
			for i, tr := range s.v.Subtitles {
				selected := !a.subtitlesOff && i == s.subTrack
				if choice(c, tr.Label, selected).Clicked() {
					a.subtitleOpen = false
					a.subtitlesOff = false
					a.subtitleLang = tr.Lang
					s.subTrack = i
					s.subPicked = true
					if s.subLoadedURL != tr.URL {
						s.subLoadedURL = ""
						s.subRawCues = nil
						a.ensureSubtitle(s)
					}
				}
			}
		}
		a.subtitleSizeRow(c, "subtitle-size")
	})
}
