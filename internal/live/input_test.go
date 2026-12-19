package live

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func makeHTTPResp(status int, headers map[string]string, body string) *http.Response {
	hdr := make(http.Header)
	for k, v := range headers {
		hdr.Set(k, v)
	}
	return &http.Response{
		StatusCode: status,
		Header:     hdr,
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestRemovedPlatformIsNotALiveSource(t *testing.T) {
	if IsValidPlatform("douyin") {
		t.Fatal("retired provider still registered")
	}
	for _, raw := range []string{"douyin:123", "https://live.douyin.com/123", "https://v.douyin.com/abc/"} {
		got := ParseInput(raw, "")
		if got.NeedsShortResolve || IsLivePlatform(got.Platform) {
			t.Errorf("unexpected live route for %s: %+v", raw, got)
		}
	}
}

func TestParseInputPrefixedAndShareTitles(t *testing.T) {
	cases := []struct {
		name     string
		raw      string
		fallback Platform
		wantOK   bool
		wantPlat Platform
		wantRoom string
		wantURL  string
		wantName string
	}{
		{
			name:     "hy colon prefix",
			raw:      "hy:660000",
			wantOK:   true,
			wantPlat: PlatformHuya,
			wantRoom: "660000",
			wantURL:  "https://www.huya.com/660000",
		},
		{
			name:     "huya chinese space prefix",
			raw:      "虎牙 660000",
			wantOK:   true,
			wantPlat: PlatformHuya,
			wantRoom: "660000",
			wantURL:  "https://www.huya.com/660000",
		},
		{
			name:     "douyu compact numeric prefix",
			raw:      "斗鱼9999",
			wantOK:   true,
			wantPlat: PlatformDouyu,
			wantRoom: "9999",
			wantURL:  "https://www.douyu.com/9999",
		},
		{
			name:     "douyu fullword colon prefix",
			raw:      "斗鱼房间号：728",
			wantOK:   true,
			wantPlat: PlatformDouyu,
			wantRoom: "728",
			wantURL:  "https://www.douyu.com/728",
		},
		{
			name:     "bili bl prefix",
			raw:      "bl:123",
			wantOK:   true,
			wantPlat: PlatformBili,
			wantRoom: "123",
			wantURL:  "https://live.bilibili.com/123",
		},
		{
			name:     "huya vanity slug url with share title",
			raw:      "【DANK1NG的虎牙直播间】快来看 https://www.huya.com/dank1ng，精彩不断！",
			wantOK:   true,
			wantPlat: PlatformHuya,
			wantRoom: "dank1ng",
			wantURL:  "https://www.huya.com/dank1ng",
			wantName: "DANK1NG",
		},
		{
			name:     "bare domain huya url",
			raw:      "m.huya.com/660000",
			wantOK:   true,
			wantPlat: PlatformHuya,
			wantRoom: "660000",
			wantURL:  "https://www.huya.com/660000",
		},
		{
			name:     "douyu topic with rid query",
			raw:      "https://www.douyu.com/topic/s14?rid=288016",
			wantOK:   true,
			wantPlat: PlatformDouyu,
			wantRoom: "288016",
			wantURL:  "https://www.douyu.com/288016",
		},
		{
			name:     "douyu room share path",
			raw:      "https://www.douyu.com/room/share/728",
			wantOK:   true,
			wantPlat: PlatformDouyu,
			wantRoom: "728",
			wantURL:  "https://www.douyu.com/728",
		},
		{
			name:     "bilibili blanc path",
			raw:      "https://live.bilibili.com/blanc/6?liteVersion=true",
			wantOK:   true,
			wantPlat: PlatformBili,
			wantRoom: "6",
			wantURL:  "https://live.bilibili.com/6",
		},
		{
			name:     "bilibili video falls back to web",
			raw:      "https://www.bilibili.com/video/BV1xx411c7mD",
			wantOK:   true,
			wantPlat: PlatformWeb,
			wantRoom: "www.bilibili.com/video/BV1xx411c7mD",
			wantURL:  "https://www.bilibili.com/video/BV1xx411c7mD",
			wantName: "B站视频",
		},
		{
			name:     "bare room id with fallback",
			raw:      "660000",
			fallback: PlatformHuya,
			wantOK:   true,
			wantPlat: PlatformHuya,
			wantRoom: "660000",
			wantURL:  "https://www.huya.com/660000",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseInput(tc.raw, tc.fallback)
			if got.OK != tc.wantOK {
				t.Fatalf("OK = %v, want %v (reason=%q)", got.OK, tc.wantOK, got.Reason)
			}
			if got.Platform != tc.wantPlat {
				t.Fatalf("Platform = %q, want %q", got.Platform, tc.wantPlat)
			}
			if got.RoomID != tc.wantRoom {
				t.Fatalf("RoomID = %q, want %q", got.RoomID, tc.wantRoom)
			}
			if tc.wantURL != "" && got.URL != tc.wantURL {
				t.Fatalf("URL = %q, want %q", got.URL, tc.wantURL)
			}
			if tc.wantName != "" && got.SuggestedName != tc.wantName {
				t.Fatalf("SuggestedName = %q, want %q", got.SuggestedName, tc.wantName)
			}
		})
	}
}

func TestParseInputShortAndNeedsPlatformFlags(t *testing.T) {
	bare := ParseInput("660000", "")
	if bare.OK || !bare.NeedsPlatform || bare.RoomID != "660000" {
		t.Fatalf("unexpected bare room parse: %+v", bare)
	}

	douyuTopic := ParseInput("https://www.douyu.com/topic/lpl2026", "")
	if douyuTopic.OK || !douyuTopic.NeedsShortResolve || douyuTopic.PlatformHint != PlatformDouyu {
		t.Fatalf("unexpected douyu topic parse: %+v", douyuTopic)
	}
}

func TestResolveInputDouyuHTMLFallback(t *testing.T) {
	client2 := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			switch req.URL.String() {
			case "https://c.douyu.com/s/xyz":
				return makeHTTPResp(http.StatusFound, map[string]string{
					"Location": "https://www.douyu.com/topic/worlds",
				}, ""), nil
			case "https://www.douyu.com/topic/worlds":
				return makeHTTPResp(http.StatusOK, nil, `<script>var $ROOM = {}; $ROOM.room_id = 288016;</script>`), nil
			default:
				t.Fatalf("unexpected url: %s", req.URL.String())
				return nil, nil
			}
		}),
	}
	got2, err := ResolveInput(context.Background(), client2, "https://c.douyu.com/s/xyz", "")
	if err != nil {
		t.Fatalf("ResolveInput 2 error: %v", err)
	}
	if !got2.OK || got2.Platform != PlatformDouyu || got2.RoomID != "288016" {
		t.Fatalf("unexpected got2: %+v", got2)
	}

	_, err = ResolveInput(context.Background(), client2, "288016", "")
	if !errors.Is(err, ErrNeedsPlatform) {
		t.Fatalf("expected ErrNeedsPlatform, got %v", err)
	}
}

func TestResolveInputEightHopCap(t *testing.T) {
	hops := 0
	client := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			hops++
			return makeHTTPResp(http.StatusFound, map[string]string{
				"Location": "https://b23.tv/loop",
			}, ""), nil
		}),
	}
	_, _ = ResolveInput(context.Background(), client, "https://b23.tv/start", "")
	if hops != maxShortLinkHops {
		t.Fatalf("hops = %d, want %d", hops, maxShortLinkHops)
	}
}

func TestParseInputStreamerKeywordsAreNotBareRoomIDs(t *testing.T) {
	for _, kw := range []string{"ishowspeed", "IShowSpeed", "faker", "uzi", "LOL"} {
		for _, fb := range []Platform{"", PlatformBili, PlatformHuya} {
			got := ParseInput(kw, fb)
			if got.OK || got.NeedsPlatform {
				t.Fatalf("ParseInput(%q, %q) = %+v, want plain search keyword (OK=false, NeedsPlatform=false)", kw, fb, got)
			}
		}
	}
	num := ParseInput("660000", "")
	if num.OK || !num.NeedsPlatform || num.RoomID != "660000" {
		t.Fatalf("ParseInput(660000) = %+v, want numeric bare room NeedsPlatform=true", num)
	}
	cmd := ParseInput("hy:dank1ng", "")
	if !cmd.OK || cmd.Platform != PlatformHuya || cmd.RoomID != "dank1ng" {
		t.Fatalf("ParseInput(hy:dank1ng) = %+v, want Huya dank1ng", cmd)
	}
}

func TestParseInputTwitch(t *testing.T) {
	cases := []struct {
		raw      string
		wantPlat Platform
		wantRoom string
	}{
		{"https://www.twitch.tv/Shroud", PlatformTwitch, "shroud"},
		{"twitch.tv/xqc/videos", PlatformTwitch, "xqc"},
		{"https://m.twitch.tv/pokimane", PlatformTwitch, "pokimane"},
		{"https://www.twitch.tv/popout/kai_cenat/chat?popout=", PlatformTwitch, "kai_cenat"},
		{"https://player.twitch.tv/?channel=Esl_CSGO&parent=x", PlatformTwitch, "esl_csgo"},
		{"快来看 https://www.twitch.tv/lirik 直播", PlatformTwitch, "lirik"},
		{"twitch:Shroud", PlatformTwitch, "shroud"},
		{"tw summit1g", PlatformTwitch, "summit1g"},
		// Site pages and clips are no channel: they stay web pages.
		{"https://www.twitch.tv/directory/category/just-chatting", PlatformWeb, ""},
		{"https://www.twitch.tv/videos/2345678901", PlatformWeb, ""},
		{"https://clips.twitch.tv/FunnyClipSlug", PlatformWeb, ""},
		{"https://www.twitch.tv/", PlatformWeb, ""},
	}
	for _, tc := range cases {
		p := ParseInput(tc.raw, "")
		if !p.OK || p.Platform != tc.wantPlat {
			t.Errorf("ParseInput(%q) = %+v, want %s", tc.raw, p, tc.wantPlat)
			continue
		}
		if tc.wantPlat == PlatformTwitch && (p.RoomID != tc.wantRoom || p.URL != "https://www.twitch.tv/"+tc.wantRoom) {
			t.Errorf("ParseInput(%q) room %q url %q, want %q", tc.raw, p.RoomID, p.URL, tc.wantRoom)
		}
	}
	if !IsDirectLinkOrCommand("twitch:shroud") || !IsLivePlatform(PlatformTwitch) {
		t.Error("twitch: commands and the platform are live")
	}
	// A plain name stays a keyword: search finds the channel (its exact login first).
	if p := ParseInput("shroud", ""); p.OK {
		t.Errorf("plain keyword parsed as %+v", p)
	}
}
