//go:build windows

package planner

import (
	"context"

	"golang.org/x/sys/windows/registry"
)

func detectOSLocalProxy(_ context.Context) string {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()

	enabled, _, err := k.GetIntegerValue("ProxyEnable")
	if err != nil || enabled != 1 {
		return ""
	}
	raw, _, err := k.GetStringValue("ProxyServer")
	if err != nil || raw == "" {
		return ""
	}
	return parseWindowsProxyServer(raw)
}
