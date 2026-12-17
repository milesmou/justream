//go:build windows

package media

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

// Opening a loopback HTTP stream through Source Reader passes direct proxy
// settings and invokes createLoopbackProxyLocator (#258).
func TestLoopbackSourceReaderInvokesDirectProxyLocator(t *testing.T) {
	path, err := filepath.Abs("../../testdata/silent.mp4")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, path)
	}))
	defer srv.Close()

	before := loopbackProxyLocatorCalls.Load()
	f, err := Open(srv.URL + "/silent.mp4")
	if err != nil {
		t.Fatalf("Open loopback MP4: %v", err)
	}
	defer f.Close()
	if f.W <= 0 || f.H <= 0 {
		t.Fatalf("unexpected dimensions %dx%d", f.W, f.H)
	}
	if got := loopbackProxyLocatorCalls.Load() - before; got == 0 {
		t.Fatalf("loopbackProxyLocatorCalls did not increment on loopback Open")
	}
}
