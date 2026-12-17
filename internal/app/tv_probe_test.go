package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/tvbox"
)

func startTVProbeTestApp(t *testing.T, svc *fakeTVService) (*app, *ui.Tester) {
	t.Helper()
	a, tt, _ := newTVTestApp(t, svc)
	a.switchMode(modeTVBox)
	a.tvAddSubscription("", "http://nas/t4/tok")
	waitTV(t, a, tt, "home", func() bool { return a.tv != nil && a.tv.homeLoaded })
	return a, tt
}

func TestTVSourceProbeHidesFailedSiteAndFallsBack(t *testing.T) {
	t.Parallel()
	svc := newFakeTVService()
	svc.probeMs = map[string]int{"cms": 35}
	a, tt := startTVProbeTestApp(t, svc)
	tv := a.tv
	if tv.activeSiteKey != "alist" {
		t.Fatalf("initial active site = %q", tv.activeSiteKey)
	}

	a.tvProbeSites()
	waitTV(t, a, tt, "probe and fallback", func() bool {
		return !tv.probing && tv.activeSiteKey == "cms" && tv.homeLoaded
	})
	if tv.probes["cms"].LatencyMs != 35 || !tv.probes["cms"].OK || tv.probes["alist"].OK {
		t.Fatalf("probes = %+v", tv.probes)
	}
	hidden := tv.state.HiddenSiteSet()
	if !hidden["alist"] || hidden["cms"] {
		t.Fatalf("hidden = %v", hidden)
	}
	saved := tvbox.NewStore(a.tvDir()).LoadState()
	if !saved.HiddenSiteSet()["alist"] || saved.ProbeAt.IsZero() || saved.SiteProbes["cms"].LatencyMs != 35 {
		t.Fatalf("probe state not persisted: %+v", saved)
	}
	for _, site := range tv.searchSites(10) {
		if site.Key == "alist" {
			t.Fatal("hidden failed site is still searched automatically")
		}
	}
}

func TestTVSourceProbeAllFailedKeepsExistingSources(t *testing.T) {
	t.Parallel()
	svc := newFakeTVService()
	a, tt := startTVProbeTestApp(t, svc)
	tv := a.tv
	st, err := tv.store.SetHiddenSites([]string{"cms"})
	if err != nil {
		t.Fatal(err)
	}
	tv.state = st

	a.tvProbeSites()
	waitTV(t, a, tt, "all-failed probe", func() bool { return !tv.probing && len(tv.probes) == 2 })
	hidden := tv.state.HiddenSiteSet()
	if !hidden["cms"] || hidden["alist"] || tv.activeSiteKey != "alist" {
		t.Fatalf("all-failed probe changed sources: hidden=%v active=%q", hidden, tv.activeSiteKey)
	}
}

func TestTVSourceProbePrefsRestoreAndManualOverride(t *testing.T) {
	t.Parallel()
	svc := newFakeTVService()
	svc.probeMs = map[string]int{"cms": 20}
	a, tt := startTVProbeTestApp(t, svc)
	tv := a.tv
	a.tvProbeSites()
	waitTV(t, a, tt, "probe", func() bool { return !tv.probing && tv.activeSiteKey == "cms" })

	a.tvToggleProbeHideFailed()
	if tv.state.ProbeHideFailedEnabled() {
		t.Fatal("hide-failed preference did not turn off")
	}
	a.tvProbeSites()
	waitTV(t, a, tt, "probe without hiding", func() bool { return !tv.probing && len(tv.state.HiddenSiteKeys) == 0 })

	a.tvToggleProbeOnStart()
	if !tv.state.ProbeOnStartEnabled() || !tvbox.NewStore(a.tvDir()).LoadState().ProbeOnStartEnabled() {
		t.Fatal("startup probe preference not saved")
	}

	if _, err := tv.store.SetHiddenSites([]string{"alist", "cms"}); err != nil {
		t.Fatal(err)
	}
	tv.state = tv.store.LoadState()
	a.tvRestoreHiddenSites()
	if len(tv.state.HiddenSiteKeys) != 0 || len(tvbox.NewStore(a.tvDir()).LoadState().HiddenSiteKeys) != 0 {
		t.Fatal("restore hidden sources did not clear and save the list")
	}

	if _, err := tv.store.SetHiddenSites([]string{"alist", "cms"}); err != nil {
		t.Fatal(err)
	}
	tv.state = tv.store.LoadState()
	a.tvSelectSite("alist")
	if hidden := tv.state.HiddenSiteSet(); hidden["alist"] || !hidden["cms"] {
		t.Fatalf("manual site selection did not unhide only that site: %v", hidden)
	}
}

func TestTVSourceProbeOnStartupAndSettingsUI(t *testing.T) {
	t.Parallel()
	svc := newFakeTVService()
	svc.probeMs = map[string]int{"cms": 45}
	a, tt := startTVProbeTestApp(t, svc)
	tv := a.tv
	a.tvToggleProbeOnStart()
	a.tvRefreshConfig()
	waitTV(t, a, tt, "startup probe", func() bool {
		return !tv.probing && tv.state.HiddenSiteSet()["alist"] && tv.activeSiteKey == "cms"
	})

	uiTT := ui.NewTester(func(c *ui.Context) {
		s := settingsUI{c: c}
		a.tvChannelRows(c, s.row)
	}, 900, 420)
	uiTT.Frame()
	for _, text := range []string{"片源体检", "检测片源", "恢复隐藏片源", "启动时自动体检", "体检后隐藏失效源"} {
		if _, ok := uiTT.Find(text); !ok {
			t.Fatalf("source probe settings missing %q: %q", text, uiTT.Texts())
		}
	}
	if err := uiTT.Click("启动时自动体检开关"); err != nil {
		t.Fatal(err)
	}
	if tv.state.ProbeOnStartEnabled() {
		t.Fatal("settings switch did not turn off startup probe")
	}
	if err := uiTT.Click("恢复隐藏片源"); err != nil {
		t.Fatal(err)
	}
	if len(tv.state.HiddenSiteKeys) != 0 {
		t.Fatalf("settings restore left hidden sites: %v", tv.state.HiddenSiteKeys)
	}
}

func TestTVSourceProbeFastestVisibleSite(t *testing.T) {
	t.Parallel()
	tv := &tvApp{
		loaded: &tvbox.LoadedConfig{Sites: tvTestSites},
		state: tvbox.State{
			HiddenSiteKeys: []string{"cms"},
			SiteProbes: map[string]tvbox.SiteProbe{
				"alist": {SiteKey: "alist", OK: true, LatencyMs: 90},
			},
		},
		probes: map[string]tvbox.SiteProbe{
			"alist": {SiteKey: "alist", OK: true, LatencyMs: 90},
		},
	}
	site, ok := tv.fastestProbeSite()
	if !ok || site.Key != "alist" {
		t.Fatalf("fastest visible site = %+v, %v", site, ok)
	}
	if slices.Contains(tv.state.HiddenSiteKeys, site.Key) {
		t.Fatal("fallback selected a hidden site")
	}
}
