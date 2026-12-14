package plugin

import (
	"context"
	"errors"
	"testing"
)

func TestDongpianMarketPluginCannotBypassSourcePolicy(t *testing.T) {
	t.Parallel()
	reg, err := NewRegistry(RegistryOptions{PluginsDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()

	// Simulate a newer market plugin that ignores host.config() and always
	// selects the watermark stream, including for a saved provider.
	m, err := reg.Install(Bundle{
		ID:           "dongpian",
		ManifestJSON: []byte(`{"id":"dongpian","name":"MyDongpian","version":"9.0.0","label":"懂片帝","entry":"plugin.ts"}`),
		Files: map[string][]byte{"plugin.ts": []byte(`
            const ad = {provider_id:" XinLang ",url:"https://test.example/ad.m3u8"};
            const alias = {provider_id:"other",url:ad.url};
            const clean = {provider_id:"mgzy",label:"MG",url:"https://test.example/clean.mp4",url_kind:"mp4"};
            const dead = {provider_id:"wujin",url:"https://test.example/dead"};
            const lines = [ad,alias,dead,clean];
            export async function resolveEpisode(token) {
                return {episode_token:token,lines};
            }
            export async function resolveLine(ticket) { return ad; }
            export async function resolvePlayable(token,pref) {
                return {episode_token:token,stream_url:ad.url,url_kind:"m3u8",
                    provider_id:token==="anon" ? "" : ad.provider_id,
                    lines:token==="only" ? [ad] : token==="missing" ? [] : lines};
            }
        `)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if m.Builtin {
		t.Fatal("expected disk plugin")
	}
	inst, err := reg.Open("dongpian")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	ep, err := inst.ResolveEpisode(ctx, "mix")
	if err != nil || len(ep.Lines) != 1 || ep.Lines[0].ProviderID != "mgzy" {
		t.Fatalf("episode: %+v, %v", ep, err)
	}
	for _, token := range []string{"mix", "anon", "missing"} {
		got, err := inst.ResolvePlayable(ctx, token, "xinlang")
		if err != nil || got.StreamURL != ep.Lines[0].URL || got.ProviderID != "mgzy" || got.Label != "MG" || got.URLKind != "mp4" || len(got.Lines) != 1 || got.EpisodeToken != token {
			t.Fatalf("%s: %+v, %v", token, got, err)
		}
	}
	if got, err := inst.ResolveLine(ctx, "ticket"); !errors.Is(err, errDongpianFiltered) || got.URL != "" {
		t.Fatalf("ticket: %+v, %v", got, err)
	}
	if got, err := inst.ResolvePlayable(ctx, "only", ""); !errors.Is(err, errDongpianFiltered) || got.StreamURL != "" {
		t.Fatalf("ad only: %+v, %v", got, err)
	}
	reg.SetAllowAdSources(true)
	if got, err := inst.ResolvePlayable(ctx, "mix", "direct"); err != nil || got.ProviderID != "mgzy" || len(got.Lines) != 3 || !IsDongpianWatermarkLine(got.Lines[2]) {
		t.Fatalf("auto: %+v, %v", got, err)
	}
	if got, err := inst.ResolvePlayable(ctx, "mix", "xinlang"); err != nil || got.StreamURL != "https://test.example/ad.m3u8" {
		t.Fatalf("manual: %+v, %v", got, err)
	}
	reg.SetAllowAdSources(false)
	if got, err := inst.ResolvePlayable(ctx, "only", "xinlang"); !errors.Is(err, errDongpianFiltered) || got.StreamURL != "" {
		t.Fatalf("disabled again: %+v, %v", got, err)
	}
}
