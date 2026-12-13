package media

import (
	"fmt"
	"strings"

	"golang.org/x/sys/windows/registry"
)

type internetProxySettings struct {
	enabled                       uint64
	server, override, pac, detect string
}

func readInternetProxySettings() (internetProxySettings, error) {
	var s internetProxySettings
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
	if err != nil {
		return s, err
	}
	defer k.Close()
	s.enabled, _, _ = k.GetIntegerValue("ProxyEnable")
	s.server, _, _ = k.GetStringValue("ProxyServer")
	s.override, _, _ = k.GetStringValue("ProxyOverride")
	s.pac, _, _ = k.GetStringValue("AutoConfigURL")
	s.detect = "unknown"
	if c, err := registry.OpenKey(k, `Connections`, registry.QUERY_VALUE); err == nil {
		if b, _, err := c.GetBinaryValue("DefaultConnectionSettings"); err == nil && len(b) > 8 {
			s.detect = onOff(b[8]&0x08 != 0)
		}
		c.Close()
	}
	return s, nil
}

// Keep hosts and PAC URLs out of diagnostics shared in public issues (#193, #258).
func systemProxyShape() string {
	s, err := readInternetProxySettings()
	if err != nil {
		return "unreadable: " + err.Error()
	}
	manual := "off"
	if s.enabled != 0 && strings.TrimSpace(s.server) != "" {
		manual = "on(" + proxyWhere(s.server) + ")"
	}
	return fmt.Sprintf("manual=%s bypass127=%s pac=%s autodetect=%s", manual, onOff(bypassesLoopback(s.override)), onOff(strings.TrimSpace(s.pac) != ""), s.detect)
}
