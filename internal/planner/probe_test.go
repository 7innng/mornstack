package planner

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"

	"testing"
	"time"

	"github.com/7innng/mornstack/internal/model"
)

func TestCodexPermissionBoundary(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip("macOS or Windows Codex sandbox required")
	}
	cli, err := exec.LookPath("codex")
	if err != nil {
		t.Skip("Codex CLI is not on PATH")
	}
	cli, err = filepath.EvalSymlinks(cli)
	if err != nil {
		t.Fatal(err)
	}
	engine, err := New(Options{CodexHome: filepath.Join(t.TempDir(), "codex-home")})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if err := engine.probeProjectSandbox(ctx, cli); err != nil {
		t.Fatal(err)
	}
}

func TestRealCodexAcceptance(t *testing.T) {
	mode := os.Getenv("MORNSTACK_REAL_CODEX_TEST")
	if mode == "" {
		t.Skip("set MORNSTACK_REAL_CODEX_TEST to direct, magpie, or 1")
	}
	if mode != "direct" && mode != "magpie" && mode != "1" {
		t.Fatal("MORNSTACK_REAL_CODEX_TEST must be direct, magpie, or 1")
	}
	home := os.Getenv("MORNSTACK_REAL_CODEX_HOME")
	if home == "" {
		if mode != "magpie" {
			t.Fatal("set MORNSTACK_REAL_CODEX_HOME to Mornstack's signed-in Codex home")
		}
		home = filepath.Join(t.TempDir(), "codex-home")
	}
	engine, err := New(Options{CodexHome: home})
	if err != nil {
		t.Fatal(err)
	}
	for _, connection := range []model.ConnectionMode{model.Direct, model.Magpie} {
		if mode != "1" && mode != string(connection) {
			continue
		}
		t.Run(string(connection), func(t *testing.T) {
			settings := model.DefaultSettings()
			settings.CodexPath = os.Getenv("MORNSTACK_REAL_CODEX_BIN")
			settings.ConnectionMode, settings.ConsentGranted = connection, true
			if connection == model.Magpie {
				settings.Model = os.Getenv("MORNSTACK_REAL_MAGPIE_MODEL")
				if settings.Model == "" {
					t.Fatal("set MORNSTACK_REAL_MAGPIE_MODEL to an exact GPT catalog ID")
				}
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
			defer cancel()
			if _, err := engine.TestConnection(ctx, settings, nil); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestWindowsPermissionProfile(t *testing.T) {
	project := `E:\vs2022 project\control_module`
	scratch := `C:\Users\Developer\AppData\Local\Temp\mornstack`
	projectArgs := profileArgs(project, scratch, "auto", "windows", false)
	for _, arg := range []string{
		"--ignore-user-config",
		`windows.sandbox="mxc"`,
		`default_permissions="mornstack-planning"`,
		"permissions.mornstack-planning.network.enabled=false",
		`approval_policy="never"`,
	} {
		if !slices.Contains(projectArgs, arg) {
			t.Errorf("missing %q in Windows profile", arg)
		}
	}
	const filesystem = `permissions.mornstack-planning.filesystem={":minimal"="read","E:\\vs2022 project\\control_module"={"."="read","**/.env"="deny","**/.env.*"="deny","**/.git"="deny","**/.codex"="deny","**/.ssh"="deny","**/.aws"="deny","**/*.pem"="deny","**/*.key"="deny"}}`
	if !slices.Contains(projectArgs, filesystem) || slices.Contains(projectArgs, "--sandbox") {
		t.Fatal("Windows project reads must use only the named, scoped permission profile")
	}

	toolFreeArgs := profileArgs(scratch, scratch, "auto", "windows", true)
	for _, arg := range []string{"shell_tool", "unified_exec"} {
		if !slices.Contains(toolFreeArgs, arg) {
			t.Errorf("missing tool restriction %q", arg)
		}
	}
	if slices.Contains(toolFreeArgs, `windows.sandbox="mxc"`) {
		t.Fatal("tool-free requests do not require an MXC backend")
	}
}
