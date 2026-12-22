package davsync

import (
	"encoding/json"
	"os"

	"douyin/internal/atomicfile"
)

// StoredConfig is the persisted WebDAV folder and account settings shared
// between the desktop client and Android/TV core (<dir>/webdav.json).
type StoredConfig struct {
	URL        string `json:"url"`
	Dir        string `json:"dir,omitempty"`
	User       string `json:"user"`
	Password   string `json:"password"`
	Passphrase string `json:"passphrase,omitempty"`
}

// Config converts StoredConfig to a transport Config for Client.
func (c StoredConfig) Config() Config {
	return Config{URL: c.URL, Dir: c.Dir, User: c.User, Password: c.Password}
}

// LoadStoredConfig reads webdav.json from path. Missing or damaged files return
// the zero StoredConfig so callers never fail startup on corrupt local config.
func LoadStoredConfig(path string) StoredConfig {
	var cfg StoredConfig
	if path == "" {
		return cfg
	}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &cfg)
	}
	return cfg
}

// SaveStoredConfig atomically writes cfg to path with 0600 permissions so the
// WebDAV password and account passphrase remain private to the current user.
func SaveStoredConfig(path string, cfg StoredConfig) error {
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(path, b, 0o600)
}
