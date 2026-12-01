//go:build windows

package planner

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

func process(ctx context.Context, path string, args ...string) *exec.Cmd {
	var cmd *exec.Cmd
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".cmd" || ext == ".bat" {
		shell := os.Getenv("COMSPEC")
		if shell == "" {
			shell = "cmd.exe"
		}
		wrapped := make([]string, 0, len(args)+3)
		wrapped = append(wrapped, "/d", "/c", path)
		wrapped = append(wrapped, args...)
		cmd = exec.CommandContext(ctx, shell, wrapped...)
	} else {
		cmd = exec.CommandContext(ctx, path, args...)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd
}
