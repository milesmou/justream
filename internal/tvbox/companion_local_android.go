//go:build android

package tvbox

import (
	"context"
	"errors"
)

// companionLocal is empty on Android: Android uses either an external paired
// companion over HTTP or its own native DEX spider bridge, never a local JVM.
type companionLocal struct{}

func (m *companion) initLocal() {}

func (m *companion) waitInstallingLocked(context.Context) (bool, error) { return false, nil }

func (m *companion) stopLocal() error {
	m.mu.Lock()
	m.extHealthy = false
	m.setStoppedLocked("")
	m.mu.Unlock()
	return nil
}

func (m *companion) resetLocalBaseLocked() string   { return "" }
func (m *companion) runningLocalBaseLocked() string { return "" }
func (m *companion) detectLocalLocked(*CompanionStatus) {}

func (m *companion) acquireLocalLocked(context.Context) (string, func(), bool, error) {
	m.mu.Unlock()
	return "", func() {}, false, ErrUnsupportedType3
}

func (m *companion) holdForMedia(string) func() { return nil }
func (m *companion) nativeIssue() string        { return "" }

func (c *Client) explainShell(rep spiderReply) string { return string(rep.Detail) }

// CompanionDownloadURL is desktop-only.
func (c *Client) CompanionDownloadURL(context.Context) (string, error) {
	return "", errors.New("tvbox: 安卓端不支持本地 JVM 引擎安装")
}

// CompanionLatestVersion is desktop-only.
func (c *Client) CompanionLatestVersion(context.Context) (string, error) {
	return "", errors.New("tvbox: 安卓端不支持本地 JVM 引擎检查")
}

// InstallCompanion is desktop-only.
func (c *Client) InstallCompanion(context.Context, string, func(done, total int64)) (CompanionStatus, error) {
	return c.CompanionStatus(), errors.New("tvbox: 安卓端不支持本地 JVM 引擎安装")
}
