package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"douyin/internal/tvbox"
)

func TestAuditBuiltinSourcesWithRemoteList(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/list.json":
			fmt.Fprintf(w, `{"schemaVersion":1,"sites":[{"key":"ok","name":"可用源","api":"%s/ok"},{"key":"bad","name":"失效源","api":"%s/bad"}]}`, srv.URL, srv.URL)
		case "/ok":
			fmt.Fprint(w, `{"list":[{"vod_id":"1","vod_name":"测试影片","vod_remarks":"澳门赌场 首存优惠"}]}`)
		default:
			http.Error(w, "down", http.StatusInternalServerError)
		}
	}))
	defer srv.Close()
	t.Setenv(tvbox.BuiltinCineFlowSourcesEnv, srv.URL+"/list.json")

	rep, err := audit(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if rep.Total != 2 || rep.Available != 1 || rep.Failed != 1 || rep.SuspectedAds != 1 {
		t.Fatalf("audit summary = %+v", rep)
	}
	dir := t.TempDir()
	if err := writeReports(dir, rep); err != nil {
		t.Fatal(err)
	}
	md, err := os.ReadFile(filepath.Join(dir, "builtin-sources.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"可用源", "失效源", "疑似广告", "1/2"} {
		if !strings.Contains(string(md), text) {
			t.Fatalf("markdown report missing %q:\n%s", text, md)
		}
	}
}
