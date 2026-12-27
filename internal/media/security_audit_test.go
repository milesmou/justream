package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestMP4BoxParsersRejectHugeCountsWithoutOOM(t *testing.T) {
	// 12-byte stsz with uniform != 0 and count = 0xFFFFFFFF
	stsz := make([]byte, 12)
	binary.BigEndian.PutUint32(stsz[4:8], 16)
	binary.BigEndian.PutUint32(stsz[8:12], 0xFFFFFFFF)
	if _, err := parseStsz(stsz); err == nil {
		t.Fatal("parseStsz accepted 0xFFFFFFFF uniform sample count")
	}

	// 12-byte stsz with uniform == 0 and count = 100000 (truncated)
	stszVar := make([]byte, 12)
	binary.BigEndian.PutUint32(stszVar[8:12], 100000)
	if _, err := parseStsz(stszVar); err == nil {
		t.Fatal("parseStsz accepted truncated variable sample count")
	}

	// 8-byte senc with count = 0xFFFFFFFF
	senc := make([]byte, 8)
	binary.BigEndian.PutUint32(senc[4:8], 0xFFFFFFFF)
	if _, err := parseSenc(senc, trackEncInfo{perSampleIVSize: 8}); err == nil {
		t.Fatal("parseSenc accepted 0xFFFFFFFF sample count")
	}

	// 9-byte saiz with defaultSize != 0 and count = 0xFFFFFFFF
	saiz := make([]byte, 9)
	saiz[4] = 8
	binary.BigEndian.PutUint32(saiz[5:9], 0xFFFFFFFF)
	if _, err := parseSaiz(saiz); err == nil {
		t.Fatal("parseSaiz accepted 0xFFFFFFFF sample count")
	}
}

func TestConfigureDolbyAudioNonZeroSubstreamDoesNotDivideByZero(t *testing.T) {
	// Minimal E-AC-3 syncframe: syncword 0x0B77, strmtyp=0 (bits 0..1 of byte 2), substreamid=1 (bits 2..4 of byte 2 = 0x08),
	// frmsiz=7 (16 bytes), fscod=0 (48kHz), numblkscod=3 (6 blocks), bsid=16 (bits 0..4 of byte 5 = 0x80).
	frame := make([]byte, 16)
	frame[0] = 0x0B
	frame[1] = 0x77
	frame[2] = 0x08 // strmtyp=0, substreamid=1, frmsiz high=0
	frame[3] = 0x07 // frmsiz=7 => 16 bytes
	frame[4] = 0x30 // fscod=0 (48kHz), numblkscod=3
	frame[5] = 0x80 // bsid=16 (E-AC-3)
	tr := &mkvTrack{}
	configureDolbyAudio(tr, frame) // Must not panic.
}

func TestVODHybridReaderValidatesContentRangeAndEncoding(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bad-offset":
			w.Header().Set("Content-Range", "bytes 0-9/100")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write([]byte("0123456789"))
		case "/encoded":
			w.Header().Set("Content-Encoding", "gzip")
			w.Header().Set("Content-Range", "bytes 10-19/100")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write([]byte("0123456789"))
		case "/short-206":
			// CDN returns fewer bytes than requested; reader should advance cleanly.
			if r.Header.Get("Range") == "bytes=10-19" {
				w.Header().Set("Content-Range", "bytes 10-14/100")
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write([]byte("abcde"))
				return
			}
			w.Header().Set("Content-Range", "bytes 15-19/100")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write([]byte("fghij"))
		}
	}))
	defer srv.Close()

	makeReader := func(path string) *vodHybridReader {
		pool := newVODCachePool(1<<20, 1<<20, 64<<10)
		cache := pool.newRoute(100)
		req, _ := http.NewRequest(http.MethodGet, srv.URL+path, nil)
		return &vodHybridReader{
			ctx:    t.Context(),
			req:    req,
			client: srv.Client(),
			cache:  cache,
			pos:    10,
			end:    19,
		}
	}

	// Zero-length read must not fail with EOF.
	r0 := makeReader("/short-206")
	defer r0.Close()
	if n, err := r0.Read(nil); n != 0 || err != nil {
		t.Fatalf("zero-len Read = (%d, %v), want (0, nil)", n, err)
	}
	got, err := io.ReadAll(r0)
	if err != nil || string(got) != "abcdefghij" {
		t.Fatalf("short-206 read = (%q, %v), want %q", got, err, "abcdefghij")
	}

	rBad := makeReader("/bad-offset")
	defer rBad.Close()
	if _, err := io.ReadAll(rBad); err == nil {
		t.Fatal("expected mismatched Content-Range offset to fail")
	}

	rEnc := makeReader("/encoded")
	defer rEnc.Close()
	if _, err := io.ReadAll(rEnc); err == nil {
		t.Fatal("expected Content-Encoding on 206 to fail")
	}
}

func TestNodeTableInflightNeverUnderflowsAfterCapacityEviction(t *testing.T) {
	tbl := &nodeTable{m: map[string]*accelNode{}}
	hosts := []string{"active.example.com"}
	tbl.pick(hosts, -1, false)
	for i := range maxAccelNodes + 10 {
		h := "idle-" + string(rune('a'+i%26)) + "-" + string(rune('0'+i/26)) + ".example.com"
		tbl.mu.Lock()
		_ = tbl.node(h)
		tbl.mu.Unlock()
	}
	tbl.finish("active.example.com", 1024, 10*time.Millisecond, nil, false)
	tbl.release("active.example.com") // Extra release must clamp at 0.
	tbl.mu.Lock()
	defer tbl.mu.Unlock()
	if nd := tbl.m["active.example.com"]; nd == nil || nd.inflight < 0 {
		t.Fatalf("inflight underflowed: %+v", nd)
	}
}

func TestMP4SampleOffsetMatchesBuildProgressiveSamples(t *testing.T) {
	sizes := []uint32{10, 20, 30, 40, 50, 60}
	chunks := []uint64{100, 500, 900}
	stsc := []stscEntry{
		{firstChunk: 1, samplesPerChunk: 2},
		{firstChunk: 3, samplesPerChunk: 2},
	}
	want, _ := buildProgressiveSamples(sizes, chunks, stsc)
	for i, s := range want {
		got, ok := mp4SampleOffset(sizes, chunks, stsc, i)
		if !ok || got != s.offset {
			t.Fatalf("sample %d: got (%d, %v), want %d", i, got, ok, s.offset)
		}
	}
}

func TestParseMPDBlocksPrivateBaseURLFromPublicManifest(t *testing.T) {
	mpd := `<?xml version="1.0" encoding="utf-8"?>
<MPD mediaPresentationDuration="PT10S">
  <Period>
    <AdaptationSet mimeType="video/mp4" codecs="avc1.64001f">
      <Representation id="1" bandwidth="1000000" width="1280" height="720">
        <BaseURL>http://127.0.0.1:9999/internal.m4s</BaseURL>
        <SegmentBase indexRange="100-200">
          <Initialization range="0-99"/>
        </SegmentBase>
      </Representation>
    </AdaptationSet>
  </Period>
</MPD>`
	pub, _ := url.Parse("https://cdn.example.com/manifest.mpd")
	if _, err := parseMPD([]byte(mpd), pub); err == nil {
		t.Fatal("parseMPD allowed loopback BaseURL from public manifest")
	}
}

func TestTSReaderCapsPESBuffer(t *testing.T) {
	d := &tsReader{vPID: 0x100, vPES: make([]byte, maxTSPESBytes)}
	pkt := make([]byte, tsPacketSize)
	pkt[0] = 0x47
	pkt[1] = 0x01 // pusi=0, pid=0x100
	pkt[2] = 0x00
	pkt[3] = 0x10 // payload only
	d.r = bytes.NewReader(pkt)
	if err := d.readPacket(); err != nil {
		t.Fatalf("readPacket: %v", err)
	}
	if len(d.vPES) != 0 {
		t.Fatalf("expected oversized vPES to reset, got len=%d", len(d.vPES))
	}
}

func TestFetchBlocksRedirectFromPublicToLoopback(t *testing.T) {
	var seenErr error
	// Verify CheckRedirect logic directly via a fake RoundTripper that returns a 302 from public host to 127.0.0.1.
	client := &http.Client{
		Transport: auditRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Hostname() == "public.example.com" {
				return &http.Response{
					StatusCode: http.StatusFound,
					Header:     http.Header{"Location": {"http://127.0.0.1:12345/secret"}},
					Body:       io.NopCloser(strings.NewReader("")),
					Request:    r,
				}, nil
			}
			return nil, errors.New("should not have dialed loopback")
		}),
	}
	req, _ := http.NewRequest(http.MethodGet, "https://public.example.com/live.m3u8", nil)
	req.Header.Set("Authorization", "Bearer secret")
	resp, err := fetch(client, req)
	if resp != nil {
		resp.Body.Close()
	}
	seenErr = err
	if seenErr == nil || !strings.Contains(seenErr.Error(), "private host") {
		t.Fatalf("expected redirect to loopback to be blocked, got err=%v", seenErr)
	}
}

type auditRoundTripFunc func(*http.Request) (*http.Response, error)

func (f auditRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
