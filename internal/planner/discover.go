package planner

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/7innng/mornstack/internal/model"
)

const magpieURL = "http://127.0.0.1:3425"

type Options struct {
	CodexHome string
	// AllowLocalAuth lets direct runs automatically reuse an existing local
	// ~/.codex sign-in without requiring a second OAuth flow.
	AllowLocalAuth bool
	// MagpieKey supplies the optional, user-selected gateway credential. If
	// omitted, the launcher can supply it in MORNSTACK_MAGPIE_KEY.
	MagpieKey func(context.Context) (string, error)
}

type Engine struct {
	home           string
	userHome       string
	allowLocalAuth bool
	magpieKey      func(context.Context) (string, error)
	probeMu        sync.Mutex
	verified       map[string]verifiedRuntime
}

type verifiedRuntime struct {
	projectRead bool
	toolFree    bool
	runtime     model.Runtime
	file        os.FileInfo
}

func New(options Options) (*Engine, error) {
	if options.CodexHome == "" || !filepath.IsAbs(options.CodexHome) {
		return nil, model.NewError(model.InvalidInput, "Mornstack's Codex home must be an absolute path.")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	owned := filepath.Clean(options.CodexHome)
	sharedHomes := []string{filepath.Join(home, ".codex")}
	if env := os.Getenv("CODEX_HOME"); filepath.IsAbs(env) {
		sharedHomes = append(sharedHomes, env)
	}
	for _, shared := range sharedHomes {
		resolved, err := canonicalDir(shared)
		if owned == filepath.Clean(shared) || err == nil && owned == resolved {
			return nil, model.NewError(model.InvalidInput, "Choose a separate Mornstack Codex home.")
		}
	}
	if err := privateDir(owned); err != nil {
		return nil, err
	}
	owned, err = canonicalDir(owned)
	if err != nil {
		return nil, err
	}
	for _, shared := range sharedHomes {
		if resolved, err := canonicalDir(shared); err == nil && owned == resolved {
			return nil, model.NewError(model.InvalidInput, "Choose a separate Mornstack Codex home.")
		}
	}
	return &Engine{
		home: owned, userHome: home, allowLocalAuth: options.AllowLocalAuth, magpieKey: options.MagpieKey, verified: make(map[string]verifiedRuntime),
	}, nil
}

type candidate struct{ path, source string }

func (e *Engine) candidates(explicit string) []candidate {
	if explicit != "" {
		return []candidate{{explicit, "configured"}}
	}
	if runtime.GOOS == "windows" {
		return e.windowsCandidates()
	}
	var candidates []candidate
	if path, err := exec.LookPath("codex"); err == nil {
		candidates = append(candidates, candidate{path, "path"})
	}
	for _, root := range []string{"/opt/homebrew/bin", "/usr/local/bin", filepath.Join(e.userHome, ".local", "bin")} {
		candidates = append(candidates, candidate{filepath.Join(root, "codex"), "standard"})
	}
	apps := make([]string, 0)
	for _, root := range []string{"/Applications", filepath.Join(e.userHome, "Applications")} {
		for _, name := range []string{"ChatGPT.app", "Codex.app"} {
			apps = append(apps, filepath.Join(root, name))
			grouped, _ := filepath.Glob(filepath.Join(root, "*", name))
			apps = append(apps, grouped...)
		}
	}
	for _, app := range apps {
		resources := filepath.Join(app, "Contents", "Resources")
		for _, path := range []string{
			filepath.Join(resources, "codex-cli", "CodexCLI.app", "Contents", "MacOS", "codex"),
			filepath.Join(resources, "codex"),
		} {
			candidates = append(candidates, candidate{path, "app"})
		}
	}

	extensionRoot := filepath.Join(e.userHome, ".vscode", "extensions")
	obsolete := make(map[string]bool)
	if data, err := os.ReadFile(filepath.Join(extensionRoot, ".obsolete")); err == nil {
		_ = json.Unmarshal(data, &obsolete)
	}
	extensions, _ := filepath.Glob(filepath.Join(extensionRoot, "openai.chatgpt-*"))
	slices.SortFunc(extensions, func(a, b string) int { return compareExtensionVersion(b, a) })
	for _, extension := range extensions {
		if obsolete[filepath.Base(extension)] {
			continue
		}
		paths, _ := filepath.Glob(filepath.Join(extension, "bin", "*", "codex"))
		for _, path := range paths {
			candidates = append(candidates, candidate{path, "vscode"})
		}
	}
	return candidates
}

func (e *Engine) windowsCandidates() []candidate {
	var candidates []candidate
	if path, err := exec.LookPath("codex.exe"); err == nil {
		candidates = append(candidates, candidate{path, "path"})
	}
	// Prefer native codex.exe bundled by npm @openai/codex over the .cmd shim when available.
	if appData := os.Getenv("APPDATA"); appData != "" {
		npmModules := filepath.Join(appData, "npm", "node_modules", "@openai")
		for _, pattern := range []string{
			filepath.Join(npmModules, "codex", "vendor", "*", "codex", "codex.exe"),
			filepath.Join(npmModules, "codex-win32-*", "vendor", "*", "codex", "codex.exe"),
		} {
			paths, _ := filepath.Glob(pattern)
			for _, p := range paths {
				candidates = append(candidates, candidate{p, "standard"})
			}
		}
	}
	for _, path := range []string{
		filepath.Join(e.userHome, ".local", "bin", "codex.exe"),
		filepath.Join(e.userHome, ".cargo", "bin", "codex.exe"),
		filepath.Join(e.userHome, "scoop", "shims", "codex.exe"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Microsoft", "WinGet", "Links", "codex.exe"),
	} {
		if filepath.IsAbs(path) {
			candidates = append(candidates, candidate{path, "standard"})
		}
	}
	extensionRoot := filepath.Join(e.userHome, ".vscode", "extensions")
	obsolete := make(map[string]bool)
	if data, err := os.ReadFile(filepath.Join(extensionRoot, ".obsolete")); err == nil {
		_ = json.Unmarshal(data, &obsolete)
	}
	extensions, _ := filepath.Glob(filepath.Join(extensionRoot, "openai.chatgpt-*"))
	slices.SortFunc(extensions, func(a, b string) int { return compareExtensionVersion(b, a) })
	for _, extension := range extensions {
		if obsolete[filepath.Base(extension)] {
			continue
		}
		paths, _ := filepath.Glob(filepath.Join(extension, "bin", "*", "codex.exe"))
		for _, path := range paths {
			candidates = append(candidates, candidate{path, "vscode"})
		}
	}
	for _, name := range []string{"codex", "codex.cmd"} {
		if path, err := exec.LookPath(name); err == nil {
			candidates = append(candidates, candidate{path, "path"})
		}
	}
	if appData := os.Getenv("APPDATA"); appData != "" {
		candidates = append(candidates, candidate{filepath.Join(appData, "npm", "codex.cmd"), "standard"})
	}
	return candidates
}

func isExecutableFile(path string, info os.FileInfo) bool {
	if !info.Mode().IsRegular() {
		return false
	}
	if runtime.GOOS == "windows" {
		switch strings.ToLower(filepath.Ext(path)) {
		case ".exe", ".cmd", ".bat", ".com":
			return true
		default:
			return false
		}
	}
	return info.Mode().Perm()&0111 != 0
}

var numericVersion = regexp.MustCompile(`[0-9]+`)
var cliVersion = regexp.MustCompile(`^codex-cli ([^\s]+)`)

func compareExtensionVersion(a, b string) int {
	left := numericVersion.FindAllString(filepath.Base(a), -1)
	right := numericVersion.FindAllString(filepath.Base(b), -1)
	return slices.CompareFunc(left, right, func(x, y string) int {
		m, _ := strconv.Atoi(x)
		n, _ := strconv.Atoi(y)
		return m - n
	})
}

func (e *Engine) DetectCodex(ctx context.Context, explicit string) (model.Runtime, error) {
	return e.detectCodex(ctx, explicit, true)
}

func (e *Engine) detectToolFreeCodex(ctx context.Context, explicit string) (model.Runtime, error) {
	return e.detectCodex(ctx, explicit, false)
}

func (e *Engine) detectCodex(ctx context.Context, explicit string, projectRead bool) (model.Runtime, error) {
	if explicit != "" && !filepath.IsAbs(explicit) {
		return model.Runtime{}, model.NewError(model.InvalidInput, "Codex path must be absolute.")
	}
	e.probeMu.Lock()
	defer e.probeMu.Unlock()

	found := false
	var probeFailure error
	seen := make(map[string]bool)
	for _, candidate := range e.candidates(explicit) {
		if err := ctx.Err(); err != nil {
			return model.Runtime{}, contextError(err)
		}
		path, err := filepath.EvalSymlinks(candidate.path)
		if err != nil || !filepath.IsAbs(path) || seen[path] {
			continue
		}
		seen[path] = true
		info, err := os.Stat(path)
		if err != nil || !isExecutableFile(path, info) {
			continue
		}
		found = true
		verified := e.verified[path]
		if verified.file == nil || !os.SameFile(info, verified.file) ||
			info.ModTime() != verified.file.ModTime() || info.Size() != verified.file.Size() {
			runtime, err := e.identifyCLI(ctx, path)
			if err != nil {
				continue
			}
			verified = verifiedRuntime{runtime: runtime, file: info}
		}
		probe := e.probeRouting
		passed := &verified.toolFree
		if projectRead {
			probe = e.probeProjectSandbox
			passed = &verified.projectRead
		}
		if !*passed {
			probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			err := probe(probeCtx, path)
			if err != nil && probeFailure == nil {
				probeFailure = err
				if errors.Is(probeCtx.Err(), context.DeadlineExceeded) {
					probeFailure = context.DeadlineExceeded
				}
			}
			cancel()
			if err != nil {
				continue
			}
			*passed = true
		}
		e.verified[path] = verified
		result := verified.runtime
		result.Source = candidate.source
		return result, nil
	}
	if ctx.Err() != nil {
		return model.Runtime{}, contextError(ctx.Err())
	}
	if found {
		if projectRead {
			if runtime.GOOS == "windows" {
				return model.Runtime{}, windowsSandboxDiagnostic(probeFailure)
			}
			return model.Runtime{}, projectSandboxError()
		}
		return model.Runtime{}, model.NewError(model.SandboxUnsupported, "无法验证 Codex 的无工具运行环境，请更新 Codex 后重试。")
	}
	return model.Runtime{}, model.NewError(model.CodexNotFound, "Install Codex CLI or choose a Codex executable.")
}

func (e *Engine) identifyCLI(ctx context.Context, path string) (model.Runtime, error) {
	metaCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	version, err := e.smallCommand(metaCtx, path, "--version")
	matches := cliVersion.FindStringSubmatch(version)
	if err != nil || len(matches) != 2 {
		return model.Runtime{}, errors.New("could not identify Codex CLI")
	}
	help, err := e.smallCommand(metaCtx, path, "exec", "--help")
	if err != nil {
		return model.Runtime{}, err
	}
	for _, flag := range []string{"--ephemeral", "--ignore-user-config", "--output-schema", "--output-last-message", "--json", "--image", "--cd", "--skip-git-repo-check"} {
		if !strings.Contains(help, flag) {
			return model.Runtime{}, errors.New("required Codex option missing")
		}
	}
	return model.Runtime{Path: path, Version: matches[1]}, nil
}

func (e *Engine) smallCommand(ctx context.Context, path string, args ...string) (string, error) {
	cmd := process(ctx, path, args...)
	cmd.Dir = e.home
	cmd.Env = commandEnv(e.userHome, e.home, route{})
	buf := &boundedBuffer{limit: 64 << 10}
	cmd.Stdout, cmd.Stderr = buf, buf
	err := cmd.Run()
	return buf.String(), err
}

var gptID = regexp.MustCompile(`^gpt-[a-zA-Z0-9][a-zA-Z0-9._-]*$`)

func GPTModel(id string, gateway bool) bool {
	if gateway {
		provider, name, qualified := strings.Cut(id, "/")
		if qualified {
			if provider != "openai" && provider != "codex" {
				return false
			}
			id = name
		}
	}
	return len(id) <= 120 && gptID.MatchString(id)
}

func (e *Engine) key(ctx context.Context) (string, error) {
	if e.magpieKey != nil {
		key, err := e.magpieKey(ctx)
		if err != nil {
			return "", model.NewError(model.GatewayUnavailable, "The Magpie gateway key could not be loaded.")
		}
		return key, nil
	}
	return os.Getenv(magpieKeyEnv), nil
}

func (e *Engine) DetectMagpie(ctx context.Context) (model.Gateway, error) {
	key, err := e.key(ctx)
	if err != nil {
		return model.Gateway{}, err
	}
	return detectMagpie(ctx, magpieURL, key)
}

func detectMagpie(ctx context.Context, baseURL, key string) (model.Gateway, error) {
	transport := &http.Transport{DialContext: (&net.Dialer{Timeout: 2 * time.Second}).DialContext}
	defer transport.CloseIdleConnections()
	client := &http.Client{Timeout: 3 * time.Second, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	get := func(suffix string, data any) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+suffix, nil)
		if err != nil {
			return err
		}
		if key != "" && suffix == "/v1/models" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		res, err := client.Do(req)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return errors.New("bad gateway status")
		}
		return json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(data)
	}
	var hello struct{ Name, Version string }
	if err := get("/api/hello", &hello); err != nil || hello.Name != "magpie" {
		return model.Gateway{}, model.NewError(model.GatewayUnavailable, "Magpie was not identified on the local gateway.")
	}
	var models struct{ Data []struct{ ID string } }
	if err := get("/v1/models", &models); err != nil {
		return model.Gateway{}, model.NewError(model.GatewayUnavailable, "Could not read Magpie's model catalog with the configured key.")
	}
	ids := make([]string, 0, len(models.Data))
	for _, entry := range models.Data {
		if GPTModel(entry.ID, true) {
			ids = append(ids, entry.ID)
		}
	}
	slices.Sort(ids)
	return model.Gateway{BaseURL: baseURL + "/v1", Version: hello.Version, Models: slices.Compact(ids)}, nil
}
