package companiond

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"douyin/internal/davsync"
	"douyin/internal/netproxy"
)

const (
	webdavSettingsName    = "mydouyin-settings.json"
	webdavTVBoxStateName  = "mydouyin-tvbox-state.json"
	webdavLiveFollowsName = "mydouyin-live-follows.json"
	webdavTimeout         = 30 * time.Second
	webdavMaxFileBytes    = 8 << 20
)

var errWebDAVNoBackup = errors.New("云端还没有备份，请先在一台设备上点击「上传到云端」")

// WebDAVConfig is persisted in <dataDir>/Douyin/webdav.json using the same
// schema as the desktop client.
type WebDAVConfig struct {
	URL        string `json:"url"`
	Dir        string `json:"dir,omitempty"`
	User       string `json:"user"`
	Password   string `json:"password"`
	Passphrase string `json:"passphrase,omitempty"`
}

// WebDAVConfigView is the public JSON view returned by GET/PUT /admin/api/webdav.
type WebDAVConfigView struct {
	URL         string `json:"url"`
	Dir         string `json:"dir"`
	User        string `json:"user"`
	PasswordSet bool   `json:"passwordSet"`
}

type webdavPatch struct {
	URL      *string `json:"url"`
	Dir      *string `json:"dir"`
	User     *string `json:"user"`
	Password *string `json:"password"`
}

func (s *Server) webdavConfigPath() string {
	return filepath.Join(s.douyinDir(), "webdav.json")
}

func (s *Server) loadWebDAVConfig() WebDAVConfig {
	var cfg WebDAVConfig
	if raw, err := os.ReadFile(s.webdavConfigPath()); err == nil {
		_ = json.Unmarshal(raw, &cfg)
	}
	return cfg
}

func (s *Server) saveWebDAVConfig(cfg WebDAVConfig) error {
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic0600(s.webdavConfigPath(), raw)
}

func webdavConfigView(cfg WebDAVConfig) WebDAVConfigView {
	return WebDAVConfigView{
		URL:         strings.TrimSpace(cfg.URL),
		Dir:         strings.TrimSpace(cfg.Dir),
		User:        strings.TrimSpace(cfg.User),
		PasswordSet: strings.TrimSpace(cfg.Password) != "",
	}
}

func applyWebDAVPatch(base WebDAVConfig, patch webdavPatch) (WebDAVConfig, error) {
	next := base
	if patch.URL != nil {
		next.URL = strings.TrimSpace(*patch.URL)
	}
	if patch.Dir != nil {
		next.Dir = strings.TrimSpace(*patch.Dir)
	}
	if patch.User != nil {
		next.User = strings.TrimSpace(*patch.User)
	}
	if patch.Password != nil {
		p := *patch.Password
		switch {
		case strings.TrimSpace(p) == clearSecretSentinel:
			next.Password = ""
		case p != "":
			next.Password = p
		}
	}
	if next.Dir != "" {
		if _, err := davsync.DirSegments(next.Dir); err != nil {
			return WebDAVConfig{}, errBadInput(err.Error())
		}
	}
	if next.URL != "" {
		u, err := url.Parse(next.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return WebDAVConfig{}, errBadInput("WebDAV 地址必须以 http:// 或 https:// 开头")
		}
	}
	return next, nil
}

func (s *Server) davClientFor(cfg WebDAVConfig) (davsync.Client, error) {
	raw := strings.TrimSpace(cfg.URL)
	if raw == "" {
		return davsync.Client{}, errBadInput("请先填写 WebDAV 地址")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return davsync.Client{}, errBadInput("WebDAV 地址必须以 http:// 或 https:// 开头")
	}
	if _, err := davsync.DirSegments(cfg.Dir); err != nil {
		return davsync.Client{}, errBadInput(err.Error())
	}
	hc := s.httpClient
	if hc == nil {
		hc = netproxy.SharedClient(0)
	}
	return davsync.Client{
		Config: davsync.Config{
			URL:      cfg.URL,
			Dir:      cfg.Dir,
			User:     cfg.User,
			Password: cfg.Password,
		},
		HTTP: hc,
	}, nil
}

func mapWebDAVErr(err error) error {
	if errors.Is(err, davsync.ErrNoBackup) {
		return &apiError{status: http.StatusNotFound, msg: errWebDAVNoBackup.Error()}
	}
	return err
}

func (s *Server) handleGetWebDAV(w http.ResponseWriter, _ *http.Request) {
	writeAdminJSON(w, http.StatusOK, webdavConfigView(s.loadWebDAVConfig()))
}

func (s *Server) handlePutWebDAV(w http.ResponseWriter, r *http.Request) {
	var patch webdavPatch
	if err := decodeAdminJSON(r, &patch); err != nil {
		writeAdminError(w, http.StatusBadRequest, "WebDAV 配置格式错误："+err.Error())
		return
	}
	next, err := applyWebDAVPatch(s.loadWebDAVConfig(), patch)
	if err != nil {
		writeAdminErr(w, err)
		return
	}
	if err := s.saveWebDAVConfig(next); err != nil {
		writeAdminError(w, http.StatusInternalServerError, "保存 WebDAV 配置失败："+err.Error())
		return
	}
	writeAdminJSON(w, http.StatusOK, webdavConfigView(next))
}

func (s *Server) resolveWebDAVForRequest(r *http.Request) (WebDAVConfig, error) {
	cfg := s.loadWebDAVConfig()
	var patch webdavPatch
	if err := decodeAdminJSONOptional(r, &patch); err != nil {
		return WebDAVConfig{}, errBadInput("请求格式错误：" + err.Error())
	}
	if patch.URL != nil || patch.Dir != nil || patch.User != nil || patch.Password != nil {
		var err error
		cfg, err = applyWebDAVPatch(cfg, patch)
		if err != nil {
			return WebDAVConfig{}, err
		}
	}
	return cfg, nil
}

func (s *Server) handleWebDAVTest(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.resolveWebDAVForRequest(r)
	if err != nil {
		writeAdminErr(w, err)
		return
	}
	client, err := s.davClientFor(cfg)
	if err != nil {
		writeAdminErr(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), webdavTimeout)
	defer cancel()
	if err := client.Check(ctx); err != nil {
		writeAdminErr(w, mapWebDAVErr(err))
		return
	}
	writeAdminJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": "WebDAV 连接正常",
	})
}

func (s *Server) handleWebDAVPush(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.resolveWebDAVForRequest(r)
	if err != nil {
		writeAdminErr(w, err)
		return
	}
	client, err := s.davClientFor(cfg)
	if err != nil {
		writeAdminErr(w, err)
		return
	}
	now := time.Now().UTC()
	settingsEnv, err := s.settingsEnvelopeJSON(now)
	if err != nil {
		writeAdminErr(w, err)
		return
	}
	tvState, err := s.tvboxStateBackupPayload()
	if err != nil {
		writeAdminErr(w, err)
		return
	}
	liveFollows, err := s.liveFollowsBackupPayload()
	if err != nil {
		writeAdminErr(w, err)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), webdavTimeout)
	defer cancel()
	dir, err := client.Collection(ctx, true)
	if err != nil {
		writeAdminErr(w, mapWebDAVErr(err))
		return
	}

	var uploaded []string
	putFile := func(name string, data []byte) error {
		if len(data) == 0 {
			return nil
		}
		if err := client.Put(ctx, dir.JoinPath(name), data); err != nil {
			return err
		}
		uploaded = append(uploaded, name)
		return nil
	}
	if err := putFile(webdavSettingsName, settingsEnv); err != nil {
		writeAdminErr(w, mapWebDAVErr(err))
		return
	}
	if err := putFile(webdavTVBoxStateName, tvState); err != nil {
		writeAdminErr(w, mapWebDAVErr(err))
		return
	}
	if err := putFile(webdavLiveFollowsName, liveFollows); err != nil {
		writeAdminErr(w, mapWebDAVErr(err))
		return
	}

	writeAdminJSON(w, http.StatusOK, map[string]any{
		"ok":    true,
		"files": uploaded,
	})
}

func (s *Server) handleWebDAVPull(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.resolveWebDAVForRequest(r)
	if err != nil {
		writeAdminErr(w, err)
		return
	}
	client, err := s.davClientFor(cfg)
	if err != nil {
		writeAdminErr(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), webdavTimeout)
	defer cancel()
	dir, err := client.Collection(ctx, false)
	if err != nil {
		writeAdminErr(w, mapWebDAVErr(err))
		return
	}

	settingsRaw, exists, err := client.GetOptional(ctx, dir.JoinPath(webdavSettingsName), 2<<20)
	if err != nil {
		writeAdminErr(w, mapWebDAVErr(err))
		return
	}
	if !exists {
		writeAdminError(w, http.StatusNotFound, errWebDAVNoBackup.Error())
		return
	}
	env, err := parseSettingsEnvelope(settingsRaw)
	if err != nil {
		writeAdminError(w, http.StatusBadRequest, err.Error())
		return
	}

	ar := BackupArchive{
		Format:     env.Format,
		Version:    env.Version,
		ExportedAt: env.ExportedAt,
		Platform:   env.Platform,
		AppVersion: env.AppVersion,
		Settings:   env.Settings,
	}

	if b, ok, err := client.GetOptional(ctx, dir.JoinPath(webdavTVBoxStateName), webdavMaxFileBytes); err != nil {
		writeAdminErr(w, mapWebDAVErr(err))
		return
	} else if ok {
		ar.TVBoxState = json.RawMessage(b)
	}
	if b, ok, err := client.GetOptional(ctx, dir.JoinPath(webdavLiveFollowsName), webdavMaxFileBytes); err != nil {
		writeAdminErr(w, mapWebDAVErr(err))
		return
	} else if ok {
		ar.LiveFollows = json.RawMessage(b)
	}

	restored, err := s.applyBackupArchive(ar)
	if err != nil {
		writeAdminErr(w, err)
		return
	}
	writeAdminJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"restored":   restored,
		"exportedAt": env.ExportedAt,
		"platform":   env.Platform,
	})
}
