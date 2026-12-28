package tvbox

import (
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
)

// SyncedSubsDir holds, under a profile dir, legacy local-file subscriptions.
const SyncedSubsDir = "synced-subs"

// isSyncedSub reports whether src names a file under SyncedSubsDir.
func isSyncedSub(src string) bool {
	clean := path.Clean(src)
	return clean == src && path.Dir(clean) == SyncedSubsDir
}

// localSourcePath is the file a non-http source names: a synced subscription
// under profileDir, or a local path / file:// URL. UNC and network paths are
// refused.
func localSourcePath(profileDir, src string) (string, error) {
	if isSyncedSub(src) && profileDir != "" {
		return filepath.Join(profileDir, filepath.FromSlash(src)), nil
	}
	if isUNCPath(src) {
		return "", fmt.Errorf("tvbox: refusing to open UNC/network path %q", src)
	}
	p := localPath(src)
	if isUNCPath(p) {
		return "", fmt.Errorf("tvbox: refusing to open UNC/network path %q", src)
	}
	return p, nil
}

func readLocalSource(p string, limit int64) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, fmt.Errorf("tvbox: open %s: %w", p, err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("tvbox: %s exceeds %d bytes", p, limit)
	}
	return data, nil
}
