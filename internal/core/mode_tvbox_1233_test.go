package core

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// Multi-site search must clamp its budget inside the caller's deadline and
// return all completed hits from fast sites instead of letting slow/hanging
// sites trigger the outer searchTimeout and discard every hit (#1233).
func TestTVBoxMultiSiteSearchPreservesFastHitsBeforeDeadline1233(t *testing.T) {
	swap(t, &enableTVBoxBuiltinDefaults, false)
	releaseHung := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseHung) }) }
	defer release()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/hang1", "/hang2":
			select {
			case <-r.Context().Done():
			case <-releaseHung:
			}
			return
		case "/fast1":
			io.WriteString(w, `{"list":[{"vod_id":"v-fast1","vod_name":"三体甲"}],"page":1,"pagecount":1}`)
		case "/fast2":
			io.WriteString(w, `{"list":[{"vod_id":"v-fast2","vod_name":"三体乙"}],"page":1,"pagecount":1}`)
		case "/cms1":
			io.WriteString(w, `{"list":[{"vod_id":"cms-1","vod_name":"三体丙"}],"page":1,"pagecount":1}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer func() {
		release()
		srv.Close()
	}()

	lan := func(u string) string { return strings.Replace(u, "127.0.0.1", "localhost.", 1) }

	sub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"sites":[
			{"key":"hang1","name":"卡顿站1","type":1,"api":%q,"searchable":1},
			{"key":"fast1","name":"极速站1","type":1,"api":%q,"searchable":1},
			{"key":"hang2","name":"卡顿站2","type":1,"api":%q,"searchable":1},
			{"key":"fast2","name":"极速站2","type":1,"api":%q,"searchable":1},
			{"key":"cms1","name":"CMS快站","type":1,"api":%q,"searchable":1}
		]}`, lan(srv.URL)+"/hang1", lan(srv.URL)+"/fast1", lan(srv.URL)+"/hang2", lan(srv.URL)+"/fast2", lan(srv.URL)+"/cms1")
	}))
	defer sub.Close()

	c := startCore(t, Config{})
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
}
