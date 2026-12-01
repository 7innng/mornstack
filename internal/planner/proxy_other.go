//go:build !windows

package planner

import (
	"context"
	"os/exec"
	"runtime"
	"time"
)

func detectOSLocalProxy(ctx context.Context) string {
	if runtime.GOOS != "darwin" {
		return ""
	}
	check, cancel := context.WithTimeout(ctx, 400*time.Millisecond)
	defer cancel()
	data, err := exec.CommandContext(check, "/usr/sbin/scutil", "--proxy").Output()
	if err != nil {
		return ""
	}
	return systemProxy(string(data))
}
