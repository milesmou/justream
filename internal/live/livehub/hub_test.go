package livehub

import (
	"net/http"
	"testing"
	"time"

	"douyin/internal/live"
)

func TestMergeCookiesUpdatesAppendsAndIgnoresInvalid(t *testing.T) {
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	existing := []live.Cookie{
		{Name: "acf_auth", Value: "old-token", Domain: ".douyu.com", Path: "/", Expires: now.Add(time.Hour).Unix()},
		{Name: "dy_did", Value: "device-1", Domain: ".douyu.com", Path: "/"},
	}

	incoming := []*http.Cookie{
		nil,
		{Name: "", Value: "ignored"},
		{Name: "acf_auth", Value: "deleted"},
		{Name: "acf_auth", Value: "expired-val", Expires: now.Add(-time.Minute)},
		{Name: "acf_auth", Value: "neg-maxage", MaxAge: -1},
		{Name: "acf_auth", Value: "new-token", MaxAge: 7200, Secure: true, HttpOnly: true},
		{Name: "acf_ltkid", Value: `"quoted-id"`, Expires: now.Add(24 * time.Hour)},
	}

	merged, changed := MergeCookies(existing, incoming, ".douyu.com", now)
	if !changed {
		t.Fatal("expected changed=true")
	}
	if existing[0].Value != "old-token" {
		t.Fatal("MergeCookies mutated input slice")
	}
	if len(merged) != 3 {
		t.Fatalf("len(merged) = %d, want 3", len(merged))
	}
	if merged[0].Value != "new-token" || !merged[0].Secure || !merged[0].HTTPOnly || merged[0].Expires != now.Add(7200*time.Second).Unix() {
		t.Fatalf("merged[0] = %+v", merged[0])
	}
	if merged[1].Name != "dy_did" || merged[1].Value != "device-1" {
		t.Fatalf("merged[1] = %+v", merged[1])
	}
	if merged[2].Name != "acf_ltkid" || merged[2].Value != "quoted-id" || merged[2].Domain != ".douyu.com" || merged[2].Path != "/" {
		t.Fatalf("merged[2] = %+v", merged[2])
	}

	// Re-applying identical values without extending expiry reports changed=false.
	again, changedAgain := MergeCookies(merged, []*http.Cookie{
		{Name: "acf_auth", Value: "new-token", Expires: now.Add(time.Hour)},
	}, ".douyu.com", now)
	if changedAgain {
		t.Fatalf("expected changed=false on unchanged cookie, got %+v", again)
	}
}
