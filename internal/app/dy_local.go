package app

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// localFileServer serves downloaded files to AVFoundation on macOS over
// 127.0.0.1, as the proxy takes them: it remuxes the .mkv, .webm and .flv
// AVPlayer cannot open, from http alone. Each path is reachable at a token
// made of it and a secret of this run. Elsewhere the players open a path.
type localFileServer struct {
	once   sync.Once
	addr   string
	secret [32]byte
	mu     sync.Mutex
	paths  map[string]string // by token
}

func (f *localFileServer) playURL(path string) string {
	if runtime.GOOS != "darwin" {
		return path
	}
	f.once.Do(f.start)
	if f.addr == "" {
		return (&url.URL{Scheme: "file", Path: path}).String()
	}
	sum := sha256.Sum256(append(f.secret[:], path...))
	token := hex.EncodeToString(sum[:16])
	f.mu.Lock()
	f.paths[token] = path
	f.mu.Unlock()
	return "http://" + f.addr + "/" + token + "/" + url.PathEscape(filepath.Base(path))
}

func (f *localFileServer) start() {
	if _, err := rand.Read(f.secret[:]); err != nil {
		log.Printf("local: %v", err)
		return
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Printf("local: %v", err)
		return
	}
	f.paths, f.addr = map[string]string{}, ln.Addr().String()
	go func() { _ = http.Serve(ln, f) }()
}

func (f *localFileServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	token, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	f.mu.Lock()
	path, ok := f.paths[token]
	f.mu.Unlock()
	if !ok || r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)
		return
	}
	file, err := os.Open(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	http.ServeContent(w, r, filepath.Base(path), info.ModTime(), file)
}
