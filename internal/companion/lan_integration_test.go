//go:build lanintegration

package companion

import (
	"net/http"
	"net/netip"
	"os"
	"testing"
	"time"
)

// Only contact the explicitly supplied companion. Never discover peers or open a listener.
func TestLANCompanionPing(t *testing.T) {
	target := os.Getenv("JUSTREAM_COMPANION_ADDR")
	if testing.Short() || target == "" {
		t.Skip("requires an explicit companion IP:port and non-short tests")
	}
	addr, err := netip.ParseAddrPort(target)
	if err != nil || !addr.Addr().IsPrivate() || addr.Port() == 0 {
		t.Fatal("expected private companion IP:port")
	}
	client := &http.Client{
		Transport:     &http.Transport{DisableKeepAlives: true},
		Timeout:       3 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Get("http://" + addr.String() + "/companion/v1/ping")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unpaired ping status %d, want 401", resp.StatusCode)
	}
}
