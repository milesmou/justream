package companiond

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"douyin/internal/settingscompat"
)

const (
	clearSecretSentinel = "__clear__"
)

// SettingsView is the JSON payload returned by GET and PUT /admin/api/settings.
type SettingsView struct {
	ServerName   string   `json:"serverName"`
	DanmakuBlock []string `json:"danmakuBlock"`
}

// SettingsPatch is the JSON request body accepted by PUT /admin/api/settings.
type SettingsPatch struct {
	ServerName   *string   `json:"serverName"`
	DanmakuBlock *[]string `json:"danmakuBlock"`
}

type settingsState struct {
	ServerName   string
	DanmakuBlock []string
}

type settingsStore struct {
	path        string
	defaultName string
	mu          sync.RWMutex
	cur         settingsState
	extra       map[string]json.RawMessage
}

func openSettingsStore(path, defaultServerName string) (*settingsStore, error) {
	st := &settingsStore{
		path:        path,
		defaultName: strings.TrimSpace(defaultServerName),
		cur: settingsState{
			ServerName:   strings.TrimSpace(defaultServerName),
			DanmakuBlock: []string{},
		},
		extra: map[string]json.RawMessage{},
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return st, nil
		}
		return nil, err
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return st, nil
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(raw, &all); err != nil {
		return st, nil
	}
	var disk struct {
		ServerName   string   `json:"serverName"`
		DanmakuBlock []string `json:"danmakuBlock"`
	}
	_ = json.Unmarshal(raw, &disk)

	if v := strings.TrimSpace(disk.ServerName); v != "" {
		st.cur.ServerName = v
	}
	st.cur.DanmakuBlock = cleanStringList(disk.DanmakuBlock)
	delete(all, "serverName")
	delete(all, "proxyUrl")
	delete(all, "tiktokRegion")
	delete(all, "danmakuBlock")
	settingscompat.RemoveRetired(all)
	st.extra = all
	return st, nil
}

func cleanStringList(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]struct{}, len(in))
	for _, s := range in {
		v := strings.TrimSpace(s)
		if v == "" {
			continue
		}
		if _, dup := seen[v]; dup {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

func (st *settingsStore) View() SettingsView {
	st.mu.RLock()
	defer st.mu.RUnlock()
	return stateToView(st.cur)
}

func (st *settingsStore) ServerName() string {
	st.mu.RLock()
	defer st.mu.RUnlock()
	return st.cur.ServerName
}

func stateToView(s settingsState) SettingsView {
	blocks := append([]string{}, s.DanmakuBlock...)
	if blocks == nil {
		blocks = []string{}
	}
	return SettingsView{
		ServerName:   s.ServerName,
		DanmakuBlock: blocks,
	}
}

func (st *settingsStore) Apply(patch SettingsPatch) (SettingsView, error) {
	st.mu.Lock()
	defer st.mu.Unlock()

	next := st.cur
	next.DanmakuBlock = append([]string{}, st.cur.DanmakuBlock...)

	if patch.ServerName != nil {
		name := strings.TrimSpace(*patch.ServerName)
		if name == "" {
			name = st.defaultName
		}
		next.ServerName = name
	}
	if patch.DanmakuBlock != nil {
		next.DanmakuBlock = cleanStringList(*patch.DanmakuBlock)
	}

	if err := st.writeLocked(next); err != nil {
		return SettingsView{}, err
	}
	st.cur = next
	return stateToView(next), nil
}

func (st *settingsStore) writeLocked(s settingsState) error {
	if st.path == "" {
		return nil
	}
	doc := make(map[string]any, len(st.extra)+6)
	for k, v := range st.extra {
		doc[k] = v
	}
	blocks := s.DanmakuBlock
	if blocks == nil {
		blocks = []string{}
	}
	doc["serverName"] = s.ServerName
	doc["danmakuBlock"] = blocks
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic0600(st.path, raw)
}

var machineLocalSettingsKeys = []string{
	"adminToken",
	"adminAddr",
	"companionPort",
	"companionBind",
	"bindAddr",
	"proxyUrl",
	"companion",
	"mode",
	"downloadDir",
	"hgSignerToken",
	"hgSourceReader",
}

// ExportBackupSettings serializes settings.json while stripping machine-local
// network/token/path keys so backups stay portable across hosts.
func (st *settingsStore) ExportBackupSettings() (json.RawMessage, error) {
	st.mu.RLock()
	defer st.mu.RUnlock()

	doc := make(map[string]any, len(st.extra)+6)
	for k, v := range st.extra {
		doc[k] = v
	}
	blocks := st.cur.DanmakuBlock
	if blocks == nil {
		blocks = []string{}
	}
	doc["serverName"] = st.cur.ServerName
	doc["danmakuBlock"] = blocks
	for _, k := range machineLocalSettingsKeys {
		delete(doc, k)
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(raw), nil
}

// MergeBackupSettings safely merges incoming backup settings while preserving
// machine-local bind addresses, admin tokens and existing secrets.
func (st *settingsStore) MergeBackupSettings(raw json.RawMessage) error {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(raw, &all); err != nil {
		return errBadInput("备份中的 settings 格式无效：" + err.Error())
	}
	for _, k := range machineLocalSettingsKeys {
		delete(all, k)
	}

	var incoming struct {
		ServerName   string   `json:"serverName"`
		DanmakuBlock []string `json:"danmakuBlock"`
	}
	_ = json.Unmarshal(raw, &incoming)

	st.mu.Lock()
	defer st.mu.Unlock()

	next := st.cur
	next.DanmakuBlock = cleanStringList(append(append([]string{}, st.cur.DanmakuBlock...), incoming.DanmakuBlock...))
	if v := strings.TrimSpace(incoming.ServerName); v != "" {
		next.ServerName = v
	}

	delete(all, "serverName")
	delete(all, "tiktokRegion")
	delete(all, "danmakuBlock")
	settingscompat.RemoveRetired(all)

	nextExtra := make(map[string]json.RawMessage, len(st.extra)+len(all))
	for k, v := range st.extra {
		nextExtra[k] = v
	}
	for k, v := range all {
		nextExtra[k] = v
	}
	prevExtra := st.extra
	st.extra = nextExtra
	if err := st.writeLocked(next); err != nil {
		st.extra = prevExtra
		return err
	}
	st.cur = next
	return nil
}

func writeAtomic0600(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmp)
		}
	}()
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
