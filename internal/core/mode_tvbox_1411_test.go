package core

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// #1411: placeholder ids like msearch:###title###cover name a search rather
// than a film, and sites that return a different vod_id in detail must keep
// the searchable id on the Detail card.
func TestTVBoxSearchPlaceholderAndUnstableIDs1411(t *testing.T) {
	swap(t, &enableTVBoxBuiltinDefaults, false)
	const placeholder = "msearch:###三体###https://img.example/p.jpg"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		q := r.URL.Query()
		switch r.URL.Path {
		case "/broken":
			w.WriteHeader(http.StatusInternalServerError)
			io.WriteString(w, `{"code":500,"error":"站点暂不可用"}`)
		case "/wall":
			if q.Get("wd") != "" {
				fmt.Fprintf(w, `{"list":[{"vod_id":%q,"vod_name":"三体"}]}`, placeholder)
				return
			}
			fmt.Fprintf(w, `{"class":[{"type_id":"1","type_name":"热播"}],"list":[{"vod_id":%q,"vod_name":"三体"}]}`, placeholder)
		case "/pan":
			if q.Get("ids") == "https://pan.example/s/9" {
				io.WriteString(w, `{"list":[{"vod_id":"9","vod_name":"三体","vod_play_from":"直链","vod_play_url":"第1集$https://example.com/1.m3u8"}]}`)
				return
			}
			if q.Get("wd") != "" {
				io.WriteString(w, `{"list":[{"vod_id":"https://pan.example/s/9","vod_name":"三体","vod_year":"2023"}]}`)
				return
			}
			io.WriteString(w, `{"class":[{"type_id":"1","type_name":"热播"}],"list":[]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	lan := func(u string) string { return strings.Replace(u, "127.0.0.1", "localhost.", 1) }
	sub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"sites":[
			{"key":"wall","name":"片单","type":4,"api":%q,"searchable":1},
			{"key":"broken","name":"坏站","type":4,"api":%q,"searchable":1},
			{"key":"pan","name":"盘她","type":4,"api":%q,"searchable":1}
		]}`, lan(srv.URL)+"/wall", lan(srv.URL)+"/broken", lan(srv.URL)+"/pan")
	}))
	defer sub.Close()
	c := startCore(t, Config{})
	var added struct{ Error Error }
	if st := call(t, c, "POST", "/api/v1/tvbox/sources", TVSourceInput{Kind: "sub", URL: lan(sub.URL)}, &added); st != http.StatusOK {
		t.Fatalf("add sub: HTTP %d %+v", st, added.Error)
	}

	// The failing site and the wall's placeholder leave the real hit, which
	// names its site on every client.
	sec := c.searchMode(t.Context(), ModeTVBox, "三体", "")
	if sec.Error != "" || len(sec.Items) != 1 || sec.Items[0].ID != "pan::https://pan.example/s/9" || sec.Items[0].Subtitle != "盘她 · 2023" {
		t.Fatalf("search = %+v, error %q", sec.Items, sec.Error)
	}

	// A wall's poster opens the film on a site that has it.
	a, err := c.mode(ModeTVBox)
	if err != nil {
		t.Fatal(err)
	}
	page, err := a.Feed(t.Context(), FeedQuery{Channel: "library"})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("library = %+v, %v", page.Items, err)
	}
	d, err := a.Detail(t.Context(), DetailQuery{ID: page.Items[0].ID})
	if err != nil {
		t.Fatalf("detail of %s: %v", page.Items[0].ID, err)
	}
	if d.Card.ID != "pan::https://pan.example/s/9" {
		t.Errorf("detail has id %s, which the site will not open again", d.Card.ID)
	}
}
