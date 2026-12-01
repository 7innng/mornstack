//go:build unix

package planner

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestCancelKillsCommandProcessGroup(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	cmd := process(ctx, "/bin/sh", "-c", `/bin/sleep 30 & echo "$!" > "$1"; wait`, "fixture", pidFile)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	var child int
	deadline := time.Now().Add(3 * time.Second)
	for child == 0 && time.Now().Before(deadline) {
		if data, err := os.ReadFile(pidFile); err == nil {
			child, _ = strconv.Atoi(strings.TrimSpace(string(data)))
		}
		if child == 0 {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if child == 0 {
		t.Fatal("fixture command did not spawn a child process")
	}
	cancel()
	if err := cmd.Wait(); err == nil {
		t.Fatal("expected the parent to be canceled")
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if errors.Is(syscall.Kill(child, 0), syscall.ESRCH) {
			return
		}
		// A killed grandchild may remain a zombie until its adoptive parent reaps it.
		state, err := exec.Command("/bin/ps", "-o", "state=", "-p", strconv.Itoa(child)).Output()
		if err == nil && strings.HasPrefix(strings.TrimSpace(string(state)), "Z") {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the child process survived cancellation")
}
