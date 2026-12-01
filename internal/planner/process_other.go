//go:build !unix && !windows

package planner

import (
	"context"
	"os/exec"
)

func process(ctx context.Context, path string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, path, args...)
}
