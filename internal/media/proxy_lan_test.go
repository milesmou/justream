package media

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestExposeLANProxyServesPlaylistsAtLANAddress(t *testing.T) {
	// Fail before the first bind if the unit test guard regresses.
	if lanProxy.listen != "127.0.0.1:0" || lanProxyListenAddr(false) != ":0" {
		t.Fatalf("unexpected LAN bind addresses: test=%q production=%q", lanProxy.listen, lanProxyListenAddr(false))
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Referer") != "https://cms.example/" {
			http.Error(w, "missing referer", http.StatusForbidden)
			return
		}
		switch r.URL.Path {
		case "/v/index.m3u8":
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			io.WriteString(w, "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXT-X-KEY:METHOD=AES-128,URI=\"key.bin\"\n#EXTINF:4,\nseg1.ts\n#EXT-X-ENDLIST\n")
		case "/v/seg1.ts":
			io.WriteString(w, "SEGMENT-1")
		case "/v/key.bin":
			io.WriteString(w, "0123456789abcdef")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	opts := StreamOptions{Headers: map[string]string{"Referer": "https://cms.example/"}}

	check := func(t *testing.T, wantIP string) {
		var pu string
		var release func()
		var err error
		source := srv.URL + "/v/index.m3u8"
		if wantIP == "127.0.0.1" {
			pu, release, err = ExposeLANProxy(context.Background(), source, opts, false, "127.0.0.1:49152")
		} else {
			// Advertise a documentation-only IP, but fetch every URL via loopback.
			lanOpts := opts
			lanOpts.passthrough = true
			pu, release, err = lanProxy.registerAt(context.Background(), wantIP, source, lanOpts, false)
		}
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		u, err := url.Parse(pu)
		if err != nil || u.Hostname() != wantIP || !strings.HasSuffix(u.Path, "/stream.m3u8") {
			t.Fatalf("LAN URL = %q, want host %s", pu, wantIP)
		}
		local := func(raw string) string { return strings.Replace(raw, u.Host, lanProxy.addr, 1) }
		base := "http://" + u.Host + "/s/"
		// The first GET is the preflight's cached playlist, the second a fresh one.
		for round := range 2 {
			body := getBody(t, local(pu))
			for _, line := range strings.Split(strings.TrimSpace(body), "\n") {
				if strings.HasPrefix(line, "#EXT-X-KEY") {
					line = line[strings.Index(line, `URI="`)+5 : len(line)-1]
				} else if strings.HasPrefix(line, "#") {
					continue
				}
				if !strings.HasPrefix(line, base) {
					t.Fatalf("round %d: playlist URL %q not at %s\n%s", round, line, base, body)
				}
				if got := getBody(t, local(line)); got != "SEGMENT-1" && got != "0123456789abcdef" {
					t.Fatalf("round %d: %s served %q", round, line, got)
				}
			}
		}
		// Loopback players cannot reach a LAN route through the loopback proxy.
		if err := localProxy.ensureStarted(); err != nil {
			t.Fatal(err)
		}
		resp, err := http.Get("http://" + localProxy.addr + u.Path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("loopback proxy served a LAN route: %v %v", resp, err)
		}
	}

	t.Run("loopback target", func(t *testing.T) { check(t, "127.0.0.1") })
	t.Run("LAN target", func(t *testing.T) { check(t, "192.0.2.1") })
	if host, _, err := net.SplitHostPort(lanProxy.addr); err != nil || !net.ParseIP(host).IsLoopback() {
		t.Fatalf("test LAN proxy must listen on loopback: %s", lanProxy.addr)
	}
	if _, err := lanIPFor("[::1]"); err == nil {
		t.Fatal("lanIPFor accepted an IPv6-only route")
	}
}

func getBody(t *testing.T, u string) string {
	t.Helper()
	resp, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: %d %s", u, resp.StatusCode, b)
	}
	return string(b)
}
