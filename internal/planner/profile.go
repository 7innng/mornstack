package planner

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/7innng/mornstack/internal/model"
)

const permissionName = "mornstack-planning"
const magpieKeyEnv = "MORNSTACK_MAGPIE_KEY"

const customProvider = "mornstack_custom"

type route struct {
	contextWindow int
	id            string
	baseURL       string
	model         string
	key           string
	codexHome     string
	credStore     string
	proxy         string
}

func defaultCredStore() string {
	if runtime.GOOS == "windows" {
		return "auto"
	}
	return "keyring"
}

// profileArgs isolates execution permissions from the user's Codex config.
func profileArgs(project, scratch, credStore, platform string, noTools bool) []string {
	if credStore == "" {
		credStore = defaultCredStore()
	}
	rootRules := []string{
		`"."="read"`, `"**/.env"="deny"`, `"**/.env.*"="deny"`,
		`"**/.git"="deny"`, `"**/.codex"="deny"`, `"**/.ssh"="deny"`,
		`"**/.aws"="deny"`, `"**/*.pem"="deny"`, `"**/*.key"="deny"`,
	}
	fsRules := `{":minimal"="read",` + strconv.Quote(project) + `={` + strings.Join(rootRules, ",") + `}}`
	policy := "permissions." + permissionName
	args := []string{
		"--ignore-user-config",
		"-c", "default_permissions=" + strconv.Quote(permissionName),
		"-c", policy + ".filesystem=" + fsRules,
		"-c", policy + ".network.enabled=false",
		"-c", "approval_policy=\"never\"",
		"-c", "allow_login_shell=false",
		"-c", "web_search=\"disabled\"",
		"-c", "mcp_servers={}",
		"-c", "project_doc_max_bytes=0",
		"-c", "project_root_markers=[]",
		"-c", "projects." + strconv.Quote(project) + ".trust_level=\"untrusted\"",
		"-c", "history.persistence=\"none\"",
		"-c", "sqlite_home=" + strconv.Quote(scratch),
		"-c", "log_dir=" + strconv.Quote(scratch),
		"-c", "analytics.enabled=false",
		"-c", "feedback.enabled=false",
		"-c", "cli_auth_credentials_store=" + strconv.Quote(credStore),
	}
	if platform == "windows" {
		if !noTools {
			// --ignore-user-config also ignores the user's Windows backend selection.
			args = append(args, "-c", `windows.sandbox="mxc"`)
		}
		args = append(args, "-c", "shell_environment_policy.ignore_default_excludes=false")
	} else {
		args = append(args, "-c", `shell_environment_policy.inherit="none"`,
			"-c", `shell_environment_policy.set.PATH="/usr/bin:/bin:/usr/sbin:/sbin"`)
	}
	if noTools {
		args = append(args, "--disable", "shell_tool", "--disable", "unified_exec", "-c", "skills.include_instructions=false")
	}
	for _, feature := range []string{
		"hooks", "plugins", "apps", "multi_agent", "multi_agent_v2", "goals", "memories",
		"image_generation", "view_image", "browser_use", "in_app_browser", "shell_snapshot",
	} {
		args = append(args, "--disable", feature)
	}
	return args
}

func projectSandboxError() *model.Error {
	if runtime.GOOS == "windows" {
		return model.NewError(model.SandboxUnsupported, "无法验证 Codex 的 MXC 只读沙箱。请检查 Windows 和 Codex 版本，或在设置中使用 API 直连。")
	}
	return model.NewError(model.SandboxUnsupported, "无法验证项目只读保护，请更新 Codex CLI 后重试。")
}

func (r route) args() []string {
	if r.id == "" {
		args := []string{"-c", `model_provider="openai"`}
		if r.model != "" {
			args = append(args, "-m", r.model)
		}
		return args
	}
	prefix := "model_providers." + r.id
	args := []string{
		"-m", r.model,
		"-c", "model_provider=" + strconv.Quote(r.id),
		"-c", prefix + ".name=" + strconv.Quote(r.id),
		"-c", prefix + ".base_url=" + strconv.Quote(r.baseURL),
		"-c", prefix + ".wire_api=\"responses\"",
		"-c", prefix + ".requires_openai_auth=false",
	}
	if r.contextWindow > 0 {
		args = append(args, "-c", "model_context_window="+strconv.Itoa(r.contextWindow))
	}
	if r.key != "" {
		args = append(args, "-c", prefix+".env_key="+strconv.Quote(r.keyEnv()))
	}
	return args
}

func (r route) keyEnv() string {
	if r.id == customProvider {
		return "MORNSTACK_PROVIDER_KEY"
	}
	return magpieKeyEnv
}

func commandEnv(userHome, codexHome string, r route) []string {
	var env []string
	if runtime.GOOS == "windows" {
		for _, key := range []string{
			"SYSTEMDRIVE", "SYSTEMROOT", "WINDIR", "COMSPEC", "PATHEXT",
			"APPDATA", "LOCALAPPDATA", "TEMP", "TMP",
			"PROGRAMFILES", "PROGRAMFILES(X86)", "COMMONPROGRAMFILES",
			"OS", "NUMBER_OF_PROCESSORS", "PROCESSOR_ARCHITECTURE", "PATH",
		} {
			if val := os.Getenv(key); val != "" {
				env = append(env, key+"="+val)
			}
		}
		env = append(env,
			"USERPROFILE="+userHome,
			"HOME="+userHome,
			"CODEX_HOME="+codexHome,
			"RUST_LOG=off",
		)
	} else {
		env = []string{
			"HOME=" + userHome,
			"CODEX_HOME=" + codexHome,
			"PATH=/usr/bin:/bin:/usr/sbin:/sbin",
			"LANG=en_US.UTF-8",
			"RUST_LOG=off",
		}
	}
	if r.key != "" {
		env = append(env, r.keyEnv()+"="+r.key)
	}
	if r.proxy != "" && (r.id == "" || r.id == customProvider) {
		env = append(env, "HTTPS_PROXY="+r.proxy, "HTTP_PROXY="+r.proxy, "NO_PROXY=127.0.0.1,localhost,::1")
	} else {
		env = append(env, "NO_PROXY=*")
	}
	return env
}

func canonicalDir(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

func privateDir(path string) error {
	return os.MkdirAll(path, 0700)
}

// Codex still reads CODEX_HOME/AGENTS.md with --ignore-user-config. Routing
// reuses the established sign-in without forwarding those unrelated files.
func shieldRoutingInstructions(home, cli string, args []string) (string, []string, error) {
	if runtime.GOOS == "windows" {
		return cli, args, nil
	}
	if runtime.GOOS != "darwin" {
		return "", nil, model.NewError(model.SandboxUnsupported, "Automatic routing requires the macOS instruction isolation policy.")
	}
	var paths []string
	for _, name := range []string{"AGENTS.md", "AGENTS.override.md"} {
		path := filepath.Join(home, name)
		paths = append(paths, path)
		resolved, err := filepath.EvalSymlinks(path)
		if err == nil && !slices.Contains(paths, resolved) {
			paths = append(paths, resolved)
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", nil, model.NewError(model.SandboxUnsupported, "Could not isolate local Codex instructions for routing.")
		}
	}
	var policy strings.Builder
	policy.WriteString("(version 1)(allow default)(deny file-read*")
	for _, path := range paths {
		policy.WriteString(" (literal " + strconv.Quote(path) + ")")
	}
	policy.WriteString(")")
	return "/usr/bin/sandbox-exec", append([]string{"-p", policy.String(), cli}, args...), nil
}
