package tvbox

import (
	"testing"
)

func TestDropRetiredFamilySubscription(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	want := State{
		ActiveSubID: "family",
		Subscriptions: []Subscription{
			{ID: "family", Name: "家庭影视源", URL: "http://127.0.0.1:5049/config.json"},
			{ID: "keep", Name: "我的订阅", URL: "https://example.com/config.json"},
		},
		Libraries: []RemoteLibrary{{ID: "lib", Name: "本地网盘", Kind: RemoteWebDAV, BaseURL: "https://dav.example.com"}},
	}
	if err := store.SaveState(want); err != nil {
		t.Fatal(err)
	}

	got, changed, err := store.DropRetiredSubscriptions()
	if err != nil || !changed {
		t.Fatalf("DropRetiredSubscriptions() = (%+v, %v, %v), want changed", got, changed, err)
	}
	if len(got.Subscriptions) != 1 || got.Subscriptions[0].ID != "keep" ||
		got.ActiveSubID != "keep" || len(got.Libraries) != 1 || got.Libraries[0].ID != "lib" {
		t.Fatalf("cleaned state = %+v", got)
	}
	if again, changed, err := store.DropRetiredSubscriptions(); err != nil || changed || len(again.Subscriptions) != 1 {
		t.Fatalf("second DropRetiredSubscriptions() = (%+v, %v, %v), want unchanged", again, changed, err)
	}
	reloaded := NewStore(dir).LoadState()
	if len(reloaded.Subscriptions) != 1 || reloaded.Subscriptions[0].ID != "keep" || reloaded.ActiveSubID != "keep" {
		t.Fatalf("persisted state = %+v", reloaded)
	}
}

func TestRemoveRetiredFamilySubscriptionKeepsOtherSources(t *testing.T) {
	st := State{
		ActiveSubID: "same-url",
		Subscriptions: []Subscription{
			{ID: "same-name", Name: "家庭影视源", URL: "https://custom.example/config.json"},
			{ID: "same-url", Name: "我的家庭源", URL: "http://localhost:5049/config.json/"},
			{ID: "relocated", Name: "家庭影视源", URL: "http://127.0.0.1:61190/config.json"},
			{ID: "ok", Name: "正常", URL: "https://ok.example/config.json"},
		},
	}
	got, changed := RemoveRetiredSubscriptions(st)
	if !changed || len(got.Subscriptions) != 3 ||
		got.Subscriptions[0].ID != "same-name" || got.Subscriptions[1].ID != "relocated" || got.Subscriptions[2].ID != "ok" ||
		got.ActiveSubID != "same-name" {
		t.Fatalf("RemoveRetiredSubscriptions() = (%+v, %v)", got, changed)
	}
}

func TestEnsureDefaultSiteMigratesLegacyCineFlowDefault(t *testing.T) {
	store := NewStore(t.TempDir())
	if err := store.SaveState(State{
		ActiveSubID:   "builtin",
		ActiveSiteKey: BuiltinDongpianKey,
		Subscriptions: []Subscription{{ID: "builtin", Name: BuiltinCineFlowName, URL: BuiltinCineFlowURL}},
	}); err != nil {
		t.Fatal(err)
	}
	if got := store.EnsureDefaultSite(); got.ActiveSiteKey != "" || got.SiteDefaultVersion != currentSiteDefaultVersion {
		t.Fatalf("migrated state = %+v", got)
	}
	if err := store.SaveState(State{
		ActiveSubID:        "builtin",
		ActiveSiteKey:      BuiltinDongpianKey,
		Subscriptions:      []Subscription{{ID: "builtin", Name: BuiltinCineFlowName, URL: BuiltinCineFlowURL}},
		SiteDefaultVersion: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if got := store.EnsureDefaultSite(); got.ActiveSiteKey != "" || got.SiteDefaultVersion != currentSiteDefaultVersion {
		t.Fatalf("version 1 migrated state = %+v", got)
	}
	if err := store.SaveState(State{
		ActiveSubID:        "builtin",
		ActiveSiteKey:      BuiltinDongpianKey,
		Subscriptions:      []Subscription{{ID: "builtin", Name: BuiltinCineFlowName, URL: BuiltinCineFlowURL}},
		SiteDefaultVersion: currentSiteDefaultVersion,
	}); err != nil {
		t.Fatal(err)
	}
	if got := store.EnsureDefaultSite(); got.ActiveSiteKey != BuiltinDongpianKey {
		t.Fatalf("explicit choice changed: %+v", got)
	}
}
