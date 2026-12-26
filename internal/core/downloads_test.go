package core

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"douyin/internal/bili"
	"douyin/internal/tvbox"
)

// streamBili is B站 whose every video plays streamURL.
type streamBili struct {
	fakeBili
	streamURL string
}

func (f *streamBili) PlayURL(_ context.Context, _ string, cid int64, _ int) (bili.Playback, error) {
	return bili.Playback{CID: cid, Quality: 80, URL: f.streamURL, Duration: 10 * time.Second}, nil
}

// startStreamCore starts a core whose B站 plays streamURL; stop stops it
// before the test ends.
func startStreamCore(t *testing.T, dataDir, streamURL string) (c *Core, stop func()) {
	t.Helper()
	swap(t, &newBiliService, func(bili.Config) tvBiliService { return &streamBili{streamURL: streamURL} })
	c, err := Start(dataDir, t.TempDir(), Config{})
	if err != nil {
		t.Fatal(err)
	}
	stop = sync.OnceFunc(c.Stop)
	t.Cleanup(stop)
	return c, stop
}

func listDownloads(t *testing.T, c *Core) []DownloadItem {
	t.Helper()
	var l DownloadList
	if code := call(t, c, "GET", "/api/v1/downloads", nil, &l); code != http.StatusOK {
		t.Fatalf("list HTTP %d", code)
	}
	return l.Items
}

func TestOpenDownloadsDropsRetiredSourcesButKeepsTheirFiles(t *testing.T) {
	data := t.TempDir()
	dir := filepath.Join(data, "downloads")
	if err := os.MkdirAll(filepath.Join(dir, "old-job"), 0o700); err != nil {
		t.Fatal(err)
	}
	oldFile := filepath.Join(dir, "old-job", "video.mp4")
	if err := os.WriteFile(oldFile, []byte("saved before retirement"), 0o600); err != nil {
		t.Fatal(err)
	}
	now := nowRFC3339()
	jobs := []*dlJob{
		{
			Item: DownloadItem{
				JobID: "old-job", Source: Mode("douyin"), ID: "old", Title: "旧下载",
				Status: DownloadCompleted, CreatedAt: now, UpdatedAt: now,
			},
			Req:  DownloadRequest{Source: Mode("douyin"), ID: "old"},
			File: "old-job/video.mp4",
		},
		{
			Item: DownloadItem{
				JobID: "kept-job", Source: ModeBili, ID: fakeBV, Title: "保留的下载",
				Status: DownloadCompleted, CreatedAt: now, UpdatedAt: now,
			},
			Req:  DownloadRequest{Source: ModeBili, ID: fakeBV},
			File: "kept.mp4",
		},
	}
	raw, err := json.Marshal(jobs)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "kept.mp4"), []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}

	c, err := Start(data, t.TempDir(), Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Stop)

	items := listDownloads(t, c)
	if len(items) != 1 || items[0].JobID != "kept-job" {
		t.Fatalf("downloads after reload = %+v", items)
	}
	resp, err := http.Get(c.env.apiBase + "/api/v1/downloads/old-job/file?token=" + url.QueryEscape(c.env.token))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("retired download playback HTTP %d, want 404", resp.StatusCode)
	}
	if got, err := os.ReadFile(oldFile); err != nil || string(got) != "saved before retirement" {
		t.Fatalf("retired download file = %q, %v; want it retained on disk", got, err)
	}
	raw, err = os.ReadFile(filepath.Join(dir, "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	var stored []*dlJob
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatal(err)
	}
	if len(stored) != 1 || stored[0].Item.JobID != "kept-job" {
		t.Fatalf("stored downloads after reload = %+v", stored)
	}
}

// waitOffline waits for job to reach a status other than queued or
// downloading.
func waitOffline(t *testing.T, c *Core, job string) DownloadItem {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		for _, it := range listDownloads(t, c) {
			if it.JobID == job && it.Status != DownloadQueued && it.Status != DownloadDownloading {
				return it
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("download %s did not finish", job)
	return DownloadItem{}
}

func addDownload(t *testing.T, c *Core) DownloadItem {
	t.Helper()
	var it DownloadItem
	req := DownloadRequest{Source: ModeBili, ID: fakeBV, Title: "首页视频", EpisodeIndex: 1}
	if code := call(t, c, "POST", "/api/v1/downloads", req, &it); code != http.StatusOK || it.JobID == "" {
		t.Fatalf("add HTTP %d %+v", code, it)
	}
	return it
}

func TestDownloadProgressiveFileAndDelete(t *testing.T) {
	cdn := fakeCDN(t)
	c, _ := startStreamCore(t, t.TempDir(), cdn.URL+"/ok/movie.mp4")

	it := waitOffline(t, c, addDownload(t, c).JobID)
	if it.Status != DownloadCompleted || it.StreamType != "progressive" || it.MediaType != "video" || it.Progress != 1 || !strings.HasSuffix(it.FilePath, ".mp4") {
		t.Fatalf("item = %+v", it)
	}
	if body := httpGet(t, it.FileURL); body != "FAKE-VIDEO:/ok/movie.mp4" {
		t.Fatalf("saved %q", body)
	}
	if again := addDownload(t, c); again.JobID != it.JobID {
		t.Fatalf("same item queued twice: %s and %s", it.JobID, again.JobID)
	}
	if code := call(t, c, "DELETE", "/api/v1/downloads/"+it.JobID, nil, nil); code != http.StatusOK {
		t.Fatalf("delete HTTP %d", code)
	}
	if _, err := os.Stat(it.FilePath); !os.IsNotExist(err) {
		t.Fatalf("file left after delete: %v", err)
	}
	if items := listDownloads(t, c); len(items) != 0 {
		t.Fatalf("list after delete = %+v", items)
	}
}

// hlsCDN serves the playlists of tests below and their segments, each
// segment's bytes its own name.
func hlsCDN(t *testing.T) *httptest.Server {
	t.Helper()
	pls := map[string]string{
		"/fmp4/index.m3u8": "#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-TARGETDURATION:4\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-MAP:URI=\"init.mp4\"\n#EXTINF:4,\nseg1.m4s\n#EXTINF:4,\nseg2.m4s\n#EXT-X-ENDLIST\n",
		"/ts/master.m3u8": "#EXTM3U\n#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"aud\",NAME=\"main\",DEFAULT=YES,URI=\"audio/index.m3u8\"\n" +
			"#EXT-X-STREAM-INF:BANDWIDTH=500000,AUDIO=\"aud\"\nlow/index.m3u8\n" +
			"#EXT-X-STREAM-INF:BANDWIDTH=2000000,AUDIO=\"aud\"\nhigh/index.m3u8\n",
		"/ts/high/index.m3u8":  "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXTINF:4,\nv1.ts\n#EXTINF:4,\nv2.ts\n#EXT-X-ENDLIST\n",
		"/ts/low/index.m3u8":   "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXTINF:4,\nlow.ts\n#EXT-X-ENDLIST\n",
		"/ts/audio/index.m3u8": "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXTINF:4,\na1.aac\n#EXT-X-ENDLIST\n",
		"/live/index.m3u8":     "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXTINF:4,\nl1.ts\n",
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if pl, ok := pls[r.URL.Path]; ok {
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			fmt.Fprint(w, pl)
			return
		}
		fmt.Fprint(w, strings.ToUpper(path.Base(r.URL.Path)))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestDownloadFMP4PlaylistBecomesOneFile(t *testing.T) {
	cdn := hlsCDN(t)
	c, _ := startStreamCore(t, t.TempDir(), cdn.URL+"/fmp4/index.m3u8")
	it := waitOffline(t, c, addDownload(t, c).JobID)
	if it.Status != DownloadCompleted || it.StreamType != "progressive" || !strings.Contains(it.FileURL, "/file?token=") {
		t.Fatalf("item = %+v", it)
	}
	if body := httpGet(t, it.FileURL); body != "INIT.MP4SEG1.M4SSEG2.M4S" {
		t.Fatalf("saved %q, want init then segments", body)
	}
}

func TestDownloadMasterPlaylistMirrorsBestVariantAndAudio(t *testing.T) {
	cdn := hlsCDN(t)
	c, _ := startStreamCore(t, t.TempDir(), cdn.URL+"/ts/master.m3u8")
	it := waitOffline(t, c, addDownload(t, c).JobID)
	if it.Status != DownloadCompleted || it.StreamType != "hls" || filepath.Base(it.FilePath) != "master.m3u8" || !strings.Contains(it.FileURL, "/hls/master.m3u8?token=") {
		t.Fatalf("item = %+v", it)
	}
	master := httpGet(t, it.FileURL)
	tok := "?token=" + url.QueryEscape(c.Info().Token)
	if !strings.Contains(master, "video.m3u8"+tok) || !strings.Contains(master, `URI="audio.m3u8`+tok+`"`) || strings.Contains(master, "low") {
		t.Fatalf("master = %q", master)
	}
	base, _ := url.Parse(it.FileURL)
	get := func(rel string) string {
		u, _ := base.Parse(rel)
		return httpGet(t, u.String())
	}
	video := get("video.m3u8" + tok)
	if !strings.Contains(video, "v_00001.ts"+tok) || !strings.Contains(video, "v_00002.ts"+tok) {
		t.Fatalf("video playlist = %q", video)
	}
	if seg := get("v_00002.ts" + tok); seg != "V2.TS" {
		t.Fatalf("segment = %q", seg)
	}
	if seg := get("a_00001.aac" + tok); seg != "A1.AAC" {
		t.Fatalf("audio segment = %q", seg)
	}
	resp, err := http.Get(strings.Replace(it.FileURL, "master.m3u8", "..%2F..%2Findex.json", 1))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		t.Fatalf("path traversal answered HTTP %d", resp.StatusCode)
	}
}

func TestDownloadLivePlaylistFails(t *testing.T) {
	cdn := hlsCDN(t)
	c, _ := startStreamCore(t, t.TempDir(), cdn.URL+"/live/index.m3u8")
	it := waitOffline(t, c, addDownload(t, c).JobID)
	if it.Status != DownloadFailed || it.Error != "直播不支持离线下载" {
		t.Fatalf("item = %+v", it)
	}
}

// A download running when the core stops is offered for a retry at the
// next start, whose token the finished one's URL carries.
func TestDownloadCancelRetryAndRestart(t *testing.T) {
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "8")
		fmt.Fprint(w, "SLOW")
		w.(http.Flusher).Flush()
		select {
		case <-release:
			fmt.Fprint(w, "DONE")
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(slow.Close)
	data := t.TempDir()
	c, stop := startStreamCore(t, data, slow.URL+"/movie.mp4")

	job := addDownload(t, c).JobID
	waitStatus := func(c *Core, want string) {
		t.Helper()
		for range 500 {
			for _, it := range listDownloads(t, c) {
				if it.JobID == job && it.Status == want {
					return
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("download never %s", want)
	}
	waitStatus(c, DownloadDownloading)
	var it DownloadItem
	if call(t, c, "POST", "/api/v1/downloads/"+job+"/cancel", nil, &it); it.Status != DownloadCanceled {
		t.Fatalf("cancel = %+v", it)
	}
	if call(t, c, "POST", "/api/v1/downloads/"+job+"/retry", nil, &it); it.Status != DownloadQueued {
		t.Fatalf("retry = %+v", it)
	}
	waitStatus(c, DownloadDownloading)
	stop()

	c2, _ := startStreamCore(t, data, slow.URL+"/movie.mp4")
	items := listDownloads(t, c2)
	if len(items) != 1 || items[0].Status != DownloadFailed || items[0].Error != downloadInterrupted {
		t.Fatalf("after restart = %+v", items)
	}
	close(release)
	call(t, c2, "POST", "/api/v1/downloads/"+job+"/retry", nil, &it)
	it = waitOffline(t, c2, job)
	if it.Status != DownloadCompleted || !strings.Contains(it.FileURL, url.QueryEscape(c2.Info().Token)) {
		t.Fatalf("retried = %+v", it)
	}
	if body := httpGet(t, it.FileURL); body != "SLOWDONE" {
		t.Fatalf("saved %q", body)
	}
}

// TestDownloadPlaysOnFromWhereItWasLeft: a finished MyTV download knows its
// drama's name and length, where it was left, and what to skip (#1542).
func TestDownloadPlaysOnFromWhereItWasLeft(t *testing.T) {
	cdn := fakeCDN(t)
	c := startCore(t, Config{})
	c.modes[ModeTVBox] = &lazyMode{a: &stubLiveAdapter{
		playFn: func(_ context.Context, _ *PlayScope, req PlayRequest) (PlaySession, error) {
			return PlaySession{StreamURL: cdn.URL + "/ok/movie.mp4", CurrentEpisodeIndex: req.EpisodeIndex, Episodes: make([]Episode, 3)}, nil
		},
	}}
	const id = "cms::42"
	add := func(ep int) string {
		t.Helper()
		var job DownloadItem
		call(t, c, "POST", "/api/v1/downloads", DownloadRequest{Source: ModeTVBox, ID: id, EpisodeIndex: ep}, &job)
		return waitOffline(t, c, job.JobID).JobID
	}
	first, second := add(0), add(1)
	item := func(job string) DownloadItem {
		t.Helper()
		for _, it := range listDownloads(t, c) {
			if it.JobID == job {
				return it
			}
		}
		t.Fatalf("no download %s", job)
		return DownloadItem{}
	}
	report := func(ep, pos int, finished bool) {
		t.Helper()
		p := ProgressReport{Source: ModeTVBox, ID: id, EpisodeIndex: ep, PositionSec: pos, DurationSec: 2700, Finished: finished, Card: MediaCard{Title: "剧名"}}
		if code := call(t, c, "POST", "/api/v1/play/progress", p, nil); code != http.StatusOK {
			t.Fatalf("progress HTTP %d", code)
		}
	}

	if it := item(first); it.TotalEpisodes != 3 || it.PositionSec != 0 || it.Watched {
		t.Fatalf("fresh = %+v", it)
	}
	report(0, 600, false)
	if it := item(first); it.PositionSec != 600 || it.DurationSec != 2700 || it.Watched || it.Title != "剧名" {
		t.Fatalf("left midway = %+v", it)
	}
	if it := item(second); it.PositionSec != 0 {
		t.Fatalf("the other episode = %+v", it)
	}
	report(0, 2698, false) // within the tail that counts as watched
	if it := item(first); it.PositionSec != 0 || !it.Watched {
		t.Fatalf("played through = %+v", it)
	}
	report(0, 0, false) // closed before it started
	report(0, 30, false)
	if it := item(first); it.PositionSec != 30 || !it.Watched {
		t.Fatalf("watched again = %+v", it)
	}

	c.modes[ModeTVBox] = &lazyMode{mode: ModeTVBox}
	rule := TVSkipRule{ID: id, IntroSec: 90, OutroSec: 60}
	if code := call(t, c, "POST", "/api/v1/tvbox/skip", rule, nil); code != http.StatusOK {
		t.Fatalf("skip HTTP %d", code)
	}
	for _, job := range []string{first, second} {
		if it := item(job); it.SkipIntroSec != 90 || it.SkipOutroSec != 60 {
			t.Fatalf("skip = %+v", it)
		}
	}
	a, err := c.modeLocked(ModeTVBox)
	if err != nil {
		t.Fatal(err)
	}
	if got := a.(*tvboxMode).store.GetSkipRule("cms", "42"); got.IntroSec != 90 || got.OutroSec != 60 {
		t.Fatalf("stored rule = %+v", got)
	}
}

// TestTVBoxOfflineReportKeepsTheLine: a downloaded episode played offline
// does not lose the line the film was last streamed on.
func TestTVBoxOfflineReportKeepsTheLine(t *testing.T) {
	c := startCore(t, Config{})
	a, err := c.modeLocked(ModeTVBox)
	if err != nil {
		t.Fatal(err)
	}
	m := a.(*tvboxMode)
	_ = m.store.SaveHistory(tvbox.HistoryEntry{SiteKey: "cms", VodID: "42", RouteFlag: "蓝光", EpisodeName: "第1集"})
	if err := m.Report(t.Context(), ProgressReport{ID: "cms::42", EpisodeIndex: 1, PositionSec: 60, Card: MediaCard{Subtitle: "第2集"}}); err != nil {
		t.Fatal(err)
	}
	if h, _ := m.store.LookupHistory("cms", "42"); h.RouteFlag != "蓝光" || h.EpisodeIdx != 1 || h.EpisodeName != "第2集" {
		t.Fatalf("history = %+v", h)
	}
}
