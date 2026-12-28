package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"douyin/internal/settingscompat"
)

// A settings backup (#189) is settings.json in an envelope that says what it
// is, so 导入设置 refuses any other file and a newer format.
// JuStream on Windows, macOS and Linux writes and reads the same one.
const (
	settingsBackupFormat  = "mydouyin-settings"
	settingsBackupVersion = 1
)

type backupFile struct {
	Format     string          `json:"format"`
	Version    int             `json:"version"`
	ExportedAt time.Time       `json:"exportedAt"`
	Platform   string          `json:"platform"` // GOOS/GOARCH of the computer it came from
	AppVersion string          `json:"appVersion"`
	Settings   json.RawMessage `json:"settings"`
}

// keepLocal puts into s from's fields that belong to one computer: secrets,
// the mode it is in, and what fits only its network and GPU. A backup takes
// them from the zero settings, so it carries none of them; a restore takes
// them from this computer's, so it changes none of them.
func (s *settings) keepLocal(from settings) {
	s.Mode = from.Mode
	s.HGSignerToken = from.HGSignerToken
	s.HGSourceReader = from.HGSourceReader
	s.HGOneEngine = from.HGOneEngine
	s.DownloadDir = from.DownloadDir
}

// settingsBackupJSON is the settings as they are now, as a backup.
func (a *app) settingsBackupJSON(now time.Time) ([]byte, error) {
	s := a.current()
	s.keepLocal(settings{})
	raw, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(backupFile{
		Format:     settingsBackupFormat,
		Version:    settingsBackupVersion,
		ExportedAt: now,
		Platform:   runtime.GOOS + "/" + runtime.GOARCH,
		AppVersion: appVersion(),
		Settings:   raw,
	}, "", "  ")
}

// parseSettingsBackup reads a backup: its settings over the defaults, so a
// setting newer than the backup starts as on a first launch.
func parseSettingsBackup(b []byte) (backupFile, settings, error) {
	var bk backupFile
	if err := json.Unmarshal(b, &bk); err != nil || bk.Format != settingsBackupFormat || bk.Version < 1 {
		return bk, settings{}, errors.New("这不是 JuStream 的设置备份")
	}
	if bk.Version > settingsBackupVersion {
		return bk, settings{}, errors.New("备份来自更新版本的 JuStream，请先更新再恢复")
	}
	s := defaultSettings
	clean, err := settingscompat.Clean(bk.Settings)
	if err != nil || json.Unmarshal(clean, &s) != nil {
		return bk, settings{}, errors.New("备份里的设置读不出来，文件可能损坏了")
	}
	return bk, s, nil
}

// restoreSettings replaces the settings with backup b's, but for this
// computer's own (keepLocal), and puts them in place.
func (a *app) restoreSettings(b []byte) (backupFile, error) {
	bk, s, err := parseSettingsBackup(b)
	if err != nil {
		return bk, err
	}
	if a.settingsFile == "" {
		return bk, errors.New("找不到设置文件夹")
	}
	s.keepLocal(a.current())
	// A write queued for the settings before must not land over the restored.
	if err := a.flushSettings(); err != nil {
		return bk, err
	}
	if err := writeSettings(a.settingsFile, &s); err != nil {
		return bk, err
	}
	a.loadSettings(a.settingsFile)
	return bk, nil
}

func localFileExists(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// backupState holds the local export/import action in progress.
type backupState struct {
	busy string // the key of the action running; "" for none
}

func restoredNote(bk backupFile) string {
	return fmt.Sprintf("（备份于 %s，来自 %s）", bk.ExportedAt.Local().Format("2006-01-02 15:04"), bk.Platform)
}

var backupFilters = []mygo.FileFilter{{Name: "JuStream 设置备份", Extensions: []string{"json"}}}

func (a *app) exportSettings() {
	now := time.Now()
	data, err := a.settingsBackupJSON(now)
	if err != nil {
		a.backup.busy, a.toast = "", "导出失败："+err.Error()
		return
	}
	win := a.win
	go func() {
		dest, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      win,
			Title:       tl("导出设置"),
			DefaultPath: "JuStream-设置备份-" + now.Format("20060102-1504") + ".json",
			Filters:     backupFilters,
		})
		if err == nil && dest != "" {
			err = os.WriteFile(dest, data, 0o644)
		}
		a.post(func() {
			a.backup.busy = ""
			switch {
			case err != nil:
				a.toast = "导出失败：" + err.Error()
			case dest != "":
				a.toast = "已导出设置"
			}
		})
	}()
}

func (a *app) importSettings() {
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: tl("导入设置"), Filters: backupFilters})
		var data []byte
		if err == nil && len(paths) > 0 {
			data, err = os.ReadFile(paths[0])
		}
		a.post(func() {
			a.backup.busy = ""
			if err == nil && data != nil {
				var bk backupFile
				if bk, err = a.restoreSettings(data); err == nil {
					a.toast = "已导入设置" + restoredNote(bk)
				}
			}
			if err != nil {
				a.toast = "导入失败：" + err.Error()
			}
		})
	}()
}

// backupInlineRows renders the local settings export/import row in 设置 → 关于.
func (a *app) backupInlineRows(c *ui.Context, row func(string, string, func())) {
	b := &a.backup
	button := func(key, label, doing string, run func()) {
		btn := ui.Button(c.Key(key), tl(onOff(b.busy == key, doing, label)))
		if b.busy != "" {
			btn.Disabled(true)
		} else if btn.Clicked() {
			b.busy = key
			run()
		}
	}
	row("本地设置文件", "跨平台导出或导入配置（不含登录信息与密钥）", func() {
		ui.Row(c).Gap(8).Children(func() {
			button("export", "导出", "导出中…", a.exportSettings)
			button("import", "导入", "导入中…", a.importSettings)
		})
	})
}
