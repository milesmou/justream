package tvbox

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestBuiltinCineFlowRemoteOverrideCachesAndFallsBack(t *testing.T) {
	t.Setenv(BuiltinCineFlowSourcesEnv, "")
	var hits atomic.Int32
	var body atomic.Value
	body.Store(`{"schemaVersion":1,"revision":1,"sites":[{"key":"remote","name":"远程源","api":"https://example.com/api"}]}`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		fmt.Fprint(w, body.Load().(string))
	}))
	defer srv.Close()

	dir := t.TempDir()
	t.Setenv(BuiltinCineFlowSourcesEnv, srv.URL)
	client := New(Config{ProfileDir: dir})
	cfg, err := client.LoadConfig(context.Background(), BuiltinCineFlowURL, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Sites) != 1 || cfg.Sites[0].Key != "remote" || cfg.Sites[0].Name != "远程源" || cfg.Sites[0].API != "https://example.com/api" {
		t.Fatalf("remote sites = %+v", cfg.Sites)
	}
	cache := filepath.Join(dir, builtinCineFlowOverrideFile)
	if _, err := os.Stat(cache); err != nil {
		t.Fatalf("override cache not written: %v", err)
	}

	body.Store(`{"schemaVersion":1,"sites":[{"key":"bad","name":"坏","api":"file:///tmp/x"}]}`)
	cfg, err = New(Config{ProfileDir: dir}).LoadConfig(context.Background(), BuiltinCineFlowURL, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Sites) != 1 || cfg.Sites[0].Key != "remote" {
		t.Fatalf("invalid remote list did not fall back to cache: %+v", cfg.Sites)
	}

	t.Setenv(BuiltinCineFlowSourcesEnv, "")
	before := hits.Load()
	cfg, err = New(Config{ProfileDir: t.TempDir()}).LoadConfig(context.Background(), BuiltinCineFlowURL, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Sites) != len(cineFlowSpecs) || hits.Load() != before {
		t.Fatalf("unset override hit network or changed embedded list: sites=%d hits=%d", len(cfg.Sites), hits.Load())
	}
}

func TestBuiltinCineFlowOverrideValidation(t *testing.T) {
	t.Parallel()
	tooMany := make([]string, builtinCineFlowMaxSites+1)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf(`{"key":"k%d","name":"n%d","api":"https://example.com/%d"}`, i, i, i)
	}
	tests := []struct {
		name string
		raw  string
	}{
		{"empty", ""},
		{"bad json", "{"},
		{"no sites", `{"schemaVersion":1,"sites":[]}`},
		{"bad schema", `{"schemaVersion":2,"sites":[{"key":"a","name":"A","api":"https://example.com"}]}`},
		{"bad scheme", `{"sites":[{"key":"a","name":"A","api":"file:///tmp/a"}]}`},
		{"missing name", `{"sites":[{"key":"a","api":"https://example.com"}]}`},
		{"duplicate", `{"sites":[{"key":"a","name":"A","api":"https://a"},{"key":"a","name":"B","api":"https://b"}]}`},
		{"too many", `{"sites":[` + strings.Join(tooMany, ",") + `]}`},
		{"too large", strings.Repeat(" ", builtinCineFlowMaxBytes+1)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseBuiltinCineFlowList([]byte(tc.raw)); err == nil {
				t.Fatal("invalid list was accepted")
			}
		})
	}
}

func TestSaveBuiltinCineFlowOverridePersistsAndAdvancesRevision(t *testing.T) {
	t.Setenv(BuiltinCineFlowSourcesEnv, "")
	dir := t.TempDir()
	first, err := SaveBuiltinCineFlowOverride(dir, BuiltinCineFlowList{
		Sites: []BuiltinCineFlowSite{
			{Key: "first", Name: "第一源", API: "https://first.example/api"},
			{Key: "second", Name: "第二源", API: "https://second.example/api"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if first.SchemaVersion != 1 || first.Revision != 1 || first.UpdatedAt == "" {
		t.Fatalf("first saved document = %+v", first)
	}
	cfg, err := New(Config{ProfileDir: dir}).LoadConfig(context.Background(), BuiltinCineFlowURL, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Sites) != 2 || cfg.Sites[0].Key != "first" || cfg.Sites[1].API != "https://second.example/api" {
		t.Fatalf("loaded override = %+v", cfg.Sites)
	}

	second, err := SaveBuiltinCineFlowOverride(dir, BuiltinCineFlowList{
		Sites: []BuiltinCineFlowSite{{Key: "only", Name: "唯一源", API: "https://only.example/api"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if second.Revision != 2 || len(second.Sites) != 1 {
		t.Fatalf("second saved document = %+v", second)
	}
	if _, err := SaveBuiltinCineFlowOverride(dir, BuiltinCineFlowList{
		Sites: []BuiltinCineFlowSite{
			{Key: "only", Name: "重复一", API: "https://duplicate-one.example/api"},
			{Key: "only", Name: "重复二", API: "https://duplicate-two.example/api"},
		},
	}); err == nil {
		t.Fatal("duplicate site validation was accepted")
	}
	cfg, err = New(Config{ProfileDir: dir}).LoadConfig(context.Background(), BuiltinCineFlowURL, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Sites) != 1 || cfg.Sites[0].Key != "only" {
		t.Fatalf("failed write changed existing override: %+v", cfg.Sites)
	}
}

func TestProbeAdMetadataHint(t *testing.T) {
	t.Parallel()
	home := &HomeResult{
		Items: []Vod{{ID: "1", Title: "普通影片", Content: "影片简介"}},
	}
	if hint := probeAdHint(home); hint != "" {
		t.Fatalf("ordinary metadata flagged as %q", hint)
	}
	home.Items = append(home.Items, Vod{ID: "2", Remarks: "澳门赌场 首存优惠"})
	if hint := probeAdHint(home); hint == "" {
		t.Fatal("gambling promotion was not flagged")
	}
}
