package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Multi-site search must clamp its budget inside the caller's deadline and
// return all completed hits from fast sites instead of letting slow/hanging
// sites trigger the outer searchTimeout and discard every hit (#1233).
func TestTVBoxMultiSiteSearchPreservesFastHitsBeforeDeadline1233(t *testing.T) {
	releaseHung := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseHung) }) }
	defer release()

	var healthCalls atomic.Int32
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/engine/health" {
			healthCalls.Add(1)
			io.WriteString(w, `{"status":"ok"}`)
			return
		}
		var req struct {
			SiteKey string `json:"siteKey"`
			Method  string `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Method != "searchContent" {
			io.WriteString(w, `{"code":0,"data":{"list":[]}}`)
			return
		}
		if strings.HasPrefix(req.SiteKey, "hang") {
			select {
			case <-r.Context().Done():
			case <-releaseHung:
			}
			return
		}
		title := "三体"
		switch req.SiteKey {
		case "fast1":
			title = "三体甲"
		case "fast2":
			title = "三体乙"
		}
		fmt.Fprintf(w, `{"code":0,"data":{"list":[{"vod_id":"v-%s","vod_name":%q}]}}`, req.SiteKey, title)
	}))
	defer func() {
		release()
		engine.Close()
	}()

	cms := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"list":[{"vod_id":"cms-1","vod_name":"三体丙"}],"page":1,"pagecount":1}`)
	}))
	defer cms.Close()

	lan := func(u string) string { return strings.Replace(u, "127.0.0.1", "localhost.", 1) }

	sub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"spider":"./fm.jar","sites":[
			{"key":"hang1","name":"卡顿站1","type":3,"api":"csp_Hang1","searchable":1},
			{"key":"fast1","name":"极速站1","type":3,"api":"csp_Fast1","searchable":1},
			{"key":"hang2","name":"卡顿站2","type":3,"api":"csp_Hang2","searchable":1},
			{"key":"fast2","name":"极速站2","type":3,"api":"csp_Fast2","searchable":1},
			{"key":"cms1","name":"CMS快站","type":1,"api":%q,"searchable":1}
		]}`, lan(cms.URL)+"/api.php/provide/vod/")
	}))
	defer sub.Close()

	c := startCore(t, Config{})
	if c.env.settings.Get().TVBoxLocalT3 {
		t.Fatal("expected TVBoxLocalT3=false by default")
	}
	a, err := c.mode(ModeTVBox)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.(*tvboxMode).SetExternalEngine(lan(engine.URL) + "/engine"); err != nil {
		t.Fatal(err)
	}
	var added struct{ Error Error }
	if st := call(t, c, "POST", "/api/v1/tvbox/sources", TVSourceInput{Kind: "sub", URL: lan(sub.URL)}, &added); st != http.StatusOK {
		t.Fatalf("add sub: HTTP %d %+v", st, added.Error)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	sec := c.searchMode(ctx, ModeTVBox, "三体", "")
	if sec.Error != "" {
		t.Fatalf("expected completed hits without timeout error, got error=%q code=%q", sec.Error, sec.ErrorCode)
	}
	gotIDs := make([]string, 0, len(sec.Items))
	authors := map[string]string{}
	for _, it := range sec.Items {
		gotIDs = append(gotIDs, it.ID)
		authors[it.ID] = it.Author
	}
	for _, want := range []struct{ id, author string }{
		{"fast1::v-fast1", "极速站1"},
		{"fast2::v-fast2", "极速站2"},
		{"cms1::cms-1", "CMS快站"},
	} {
		if authors[want.id] != want.author {
			t.Errorf("missing or wrong hit %s (author=%q, want %q); got items=%v", want.id, authors[want.id], want.author, gotIDs)
		}
	}
	if n := healthCalls.Load(); n != 1 {
		t.Errorf("expected /health probe coalesced to 1 call across concurrent spider sites, got %d", n)
	}
}
