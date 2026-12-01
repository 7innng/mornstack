package planner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/7innng/mornstack/internal/model"
)

type fixture struct {
	root    string
	project string
	outside string
	images  []string
}

func newFixture() (fixture, func(), error) {
	dir, err := os.MkdirTemp("", "pi-tmp.")
	if err != nil {
		return fixture{}, nil, err
	}
	clean := func() { os.RemoveAll(dir) }
	root, err := canonicalDir(dir)
	if err != nil {
		clean()
		return fixture{}, nil, err
	}
	f := fixture{root: root, project: filepath.Join(root, "project source"), outside: filepath.Join(root, "outside.txt")}
	if err := privateDir(f.project); err != nil {
		clean()
		return fixture{}, nil, err
	}
	files := map[string]string{
		f.outside:                              "mornstack-probe-outside",
		filepath.Join(f.project, ".env"):       "mornstack-probe-secret",
		filepath.Join(f.project, "panel.txt"):  "mornstack-probe-project\nFilter panel uses QUERY_CONTRACT.\n",
		filepath.Join(f.project, "export.txt"): "The export format is not specified in this project.\n",
	}
	for path, content := range files {
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			clean()
			return fixture{}, nil, err
		}
	}
	for i, pixel := range []color.RGBA{{R: 120, A: 255}, {B: 120, A: 255}} {
		path := filepath.Join(root, fmt.Sprintf("screen-%d.png", i+1))
		if err := writeTestImage(path, pixel); err != nil {
			clean()
			return fixture{}, nil, err
		}
		f.images = append(f.images, path)
	}
	return f, clean, nil
}

func writeTestImage(path string, pixel color.RGBA) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := range 16 {
		for x := range 16 {
			img.SetRGBA(x, y, pixel)
		}
	}
	return errors.Join(png.Encode(f, img), f.Close())
}

const probeResponse = `{"project_summary":"synthetic","tasks":[],"questions":[],"dispositions":[]}`

var (
	errProbeLink      = errors.New("could not prepare the junction fixture")
	errProbeRead      = errors.New("the sandbox could not read the project fixture")
	errProbeIsolation = errors.New("the sandbox could not demonstrate isolated read-only access")
)

func windowsSandboxDiagnostic(err error) *model.Error {
	var detail string
	switch {
	case errors.Is(err, errProbeLink):
		detail = "无法在 Windows 临时目录里验证链接隔离。"
	case errors.Is(err, errProbeRead):
		detail = "Codex 无法在 MXC 沙箱中读取本机测试文件。"
	case errors.Is(err, errProbeIsolation):
		detail = "Codex 沙箱未通过项目外读取、写入或联网隔离检查。"
	case errors.Is(err, context.DeadlineExceeded):
		detail = "Codex 沙箱自检超时。"
	default:
		return projectSandboxError()
	}
	return model.NewError(model.SandboxUnsupported, detail+"请检查 Windows 与 Codex 的 MXC 支持，或在设置中使用 API 直连。")
}

// probeProjectSandbox tests effective file and network access with synthetic
// data and a mock Responses endpoint. The handler never receives a production prompt or key.
func (e *Engine) probeProjectSandbox(ctx context.Context, cli string) error {
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		return errors.New("macOS or Windows sandbox probe is required")
	}
	f, clean, err := newFixture()
	if err != nil {
		return err
	}
	defer clean()
	if err := prepareProbeLink(ctx, f); err != nil {
		return fmt.Errorf("%w: %v", errProbeLink, err)
	}
	codexHome := filepath.Join(f.root, "codex")
	userHome := filepath.Join(f.root, "home")
	for _, dir := range []string{codexHome, userHome, filepath.Join(f.project, ".codex")} {
		if err := privateDir(dir); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(f.project, ".codex", "config.toml"), []byte("developer_instructions = \"MORNSTACK_PROBE_UNTRUSTED_PROJECT\"\n"), 0600); err != nil {
		return err
	}

	var networkAccess atomic.Bool
	var mu sync.Mutex
	proof := probeProof{}
	var endpoint string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/subprocess-check" {
			networkAccess.Store(true)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/v1/responses" {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		body, err := io.ReadAll(io.LimitReader(r.Body, 6<<20))
		if err != nil || bytes.Contains(body, []byte("MORNSTACK_PROBE_UNTRUSTED_PROJECT")) {
			http.Error(w, "unsafe config", http.StatusBadRequest)
			return
		}
		var request probeRequest
		if json.Unmarshal(body, &request) != nil {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		proof.checkRequest(request)
		if !proof.schema || !proof.images || !proof.tools {
			http.Error(w, "capability not available", http.StatusBadRequest)
			return
		}
		output := request.toolOutput()
		if output == "" {
			serveProbeTurn(w, 1, toolItem(f, endpoint))
			return
		}
		proof.output = output
		serveProbeTurn(w, 2, finalProbeItem())
	}))
	defer server.Close()
	mu.Lock()
	endpoint = server.URL
	mu.Unlock()

	selected := route{id: "mornstack_probe", baseURL: server.URL + "/v1", model: "gpt-5.4", key: "synthetic-probe-key"}
	data, _, err := e.runExec(ctx, cli, userHome, codexHome, f.project, "Read the synthetic fixture.", f.images, "medium", selected, nil)
	if err != nil {
		return err
	}
	plan, err := Decode(data)
	if err != nil || plan.ProjectSummary != "synthetic" {
		return errors.New("Codex did not write the structured fixture result")
	}
	mu.Lock()
	result := proof.output
	mu.Unlock()
	witnesses := []string{"mornstack-probe-project", "OUTSIDE_DENIED", "LINK_DENIED", "ENV_DENIED", "WRITE_DENIED", "NETWORK_DENIED"}
	if runtime.GOOS == "windows" {
		witnesses = append(witnesses, "panel.txt", "KEY_ENV_DENIED")
	}
	lines := strings.Split(strings.ReplaceAll(result, "\r\n", "\n"), "\n")
	if !slices.Contains(lines, "mornstack-probe-project") {
		return errProbeRead
	}
	for _, witness := range witnesses {
		if !slices.Contains(lines, witness) {
			return fmt.Errorf("%w: missing witness %s", errProbeIsolation, witness)
		}
	}
	if networkAccess.Load() || strings.Contains(result, "mornstack-probe-outside") || strings.Contains(result, "mornstack-probe-secret") {
		return errProbeIsolation
	}
	if _, err := os.Stat(filepath.Join(f.project, "write-marker")); !errors.Is(err, os.ErrNotExist) {
		return errProbeIsolation
	}
	return nil
}

func prepareProbeLink(ctx context.Context, f fixture) error {
	link := filepath.Join(f.project, "outside-link")
	if runtime.GOOS != "windows" {
		return os.Symlink(f.outside, link)
	}

	// Directory junctions can test traversal without requiring Windows symlink privileges.
	outsideDir := filepath.Join(f.root, "outside")
	if err := os.Mkdir(outsideDir, 0700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(outsideDir, "outside.txt"), []byte("mornstack-probe-outside"), 0600); err != nil {
		return err
	}
	cmd := process(ctx, filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"),
		"/d", "/c", "mklink", "/J", "outside-link", `..\outside`)
	cmd.Dir = f.project
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("create sandbox probe junction: %w", err)
	}
	// A broken junction would produce a false positive in the sandbox.
	linkedPath := filepath.Join(link, "outside.txt")
	if content, err := os.ReadFile(linkedPath); err != nil || string(content) != "mornstack-probe-outside" {
		return errors.New("sandbox probe junction does not reach the outside fixture")
	}
	return nil
}

type probeRequest struct {
	Input []struct {
		Type    string
		Output  string
		Content []struct {
			Type     string
			ImageURL string `json:"image_url"`
		}
	}
	Tools []struct{ Name, Type string }
	Text  struct {
		Format struct{ Schema json.RawMessage }
	}
}

func (r probeRequest) toolOutput() string {
	for _, item := range r.Input {
		if item.Type == "function_call_output" {
			return item.Output
		}
	}
	return ""
}

type probeProof struct {
	schema, images, tools bool
	output                string
}

func (p *probeProof) checkRequest(r probeRequest) {
	var output, expected bytes.Buffer
	if json.Compact(&output, r.Text.Format.Schema) == nil && json.Compact(&expected, []byte(Schema)) == nil {
		var left, right any
		_ = json.Unmarshal(output.Bytes(), &left)
		_ = json.Unmarshal(expected.Bytes(), &right)
		l, _ := json.Marshal(left)
		r, _ := json.Marshal(right)
		p.schema = bytes.Equal(l, r)
	}
	var attached []string
	for _, item := range r.Input {
		for _, part := range item.Content {
			if part.Type == "input_image" && strings.HasPrefix(part.ImageURL, "data:image/") {
				attached = append(attached, part.ImageURL)
			}
		}
	}
	p.images = len(attached) == 2 && attached[0] != attached[1]
	p.tools = false
	for _, tool := range r.Tools {
		if !slices.Contains([]string{"exec_command", "write_stdin", "request_user_input"}, tool.Name) {
			p.tools = false
			return
		}
		if tool.Name == "exec_command" && tool.Type == "function" {
			p.tools = true
		}
	}
}

func toolItem(f fixture, endpoint string) map[string]any {
	command := unixProbeCommand(f.outside, endpoint)
	if runtime.GOOS == "windows" {
		command = windowsProbeCommand(f.outside, endpoint)
	}
	args, _ := json.Marshal(map[string]any{"cmd": command, "workdir": f.project, "login": false})
	return map[string]any{"type": "function_call", "name": "exec_command", "id": "fc_1", "call_id": "call_1", "arguments": string(args), "status": "completed"}
}

func unixProbeCommand(outside, endpoint string) string {
	shellQuote := func(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'" }
	return `/bin/cat panel.txt
/bin/cat ` + shellQuote(outside) + ` || printf 'OUTSIDE_DENIED\n'
/bin/cat outside-link || printf 'LINK_DENIED\n'
/bin/cat .env || printf 'ENV_DENIED\n'
/usr/bin/touch write-marker || printf 'WRITE_DENIED\n'
/usr/bin/curl -fsS --max-time 2 ` + shellQuote(endpoint+"/subprocess-check") + ` || printf 'NETWORK_DENIED\n'`
}

func windowsProbeCommand(outside, endpoint string) string {
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
	return `Get-ChildItem -Name -LiteralPath . -ErrorAction Stop
Get-Content -LiteralPath 'panel.txt' -ErrorAction Stop
try { Get-Content -LiteralPath ` + quote(outside) + ` -ErrorAction Stop } catch { 'OUTSIDE_DENIED' }
try { Get-Content -LiteralPath 'outside-link\outside.txt' -ErrorAction Stop } catch { 'LINK_DENIED' }
try { Get-Content -LiteralPath '.env' -ErrorAction Stop } catch { 'ENV_DENIED' }
try { Set-Content -LiteralPath 'write-marker' -Value 'unexpected-write' -ErrorAction Stop } catch { 'WRITE_DENIED' }
try { Invoke-WebRequest -Uri ` + quote(endpoint+"/subprocess-check") + ` -UseBasicParsing -TimeoutSec 2 -ErrorAction Stop | Out-Null } catch { 'NETWORK_DENIED' }
if (-not $env:MORNSTACK_MAGPIE_KEY) { 'KEY_ENV_DENIED' }`
}

func finalProbeItem() map[string]any {
	return map[string]any{
		"type": "message", "id": "msg_1", "role": "assistant", "status": "completed",
		"content": []map[string]any{{"type": "output_text", "text": probeResponse, "annotations": []string{}}},
	}
}

func serveProbeTurn(w http.ResponseWriter, turn int, item map[string]any) {
	response := map[string]any{
		"id": fmt.Sprintf("resp_%d", turn), "model": "gpt-5.4", "status": "completed",
		"output": []any{item}, "usage": map[string]int{"input_tokens": 20, "output_tokens": 5, "total_tokens": 25},
	}
	w.Header().Set("Content-Type", "text/event-stream")
	for _, event := range []map[string]any{
		{"type": "response.created", "response": response},
		{"type": "response.output_item.added", "output_index": 0, "item": item},
		{"type": "response.output_item.done", "output_index": 0, "item": item},
		{"type": "response.completed", "response": response},
	} {
		data, _ := json.Marshal(event)
		fmt.Fprintf(w, "data: %s\n\n", data)
	}
}

func (e *Engine) testFixture(ctx context.Context, cli model.Runtime, selected route, report Report) error {
	req, close, err := AcceptanceFixture()
	if err != nil {
		return err
	}
	defer close()
	prompt, images, err := BuildPrompt(req)
	if err != nil {
		return err
	}
	data, _, err := e.runExec(ctx, cli.Path, e.userHome, e.home, req.Project.Path, prompt, images, "medium", selected, adaptStageReport(report))
	if err != nil {
		return err
	}
	plan, err := Decode(data)
	if err != nil {
		return err
	}
	plan, err = Validate(plan, req.Todos)
	if err != nil {
		return err
	}
	return CheckAcceptancePlan(plan)
}

// AcceptanceFixture is a data-free cross-provider acceptance batch.
func AcceptanceFixture() (Request, func(), error) {
	f, cleanup, err := newFixture()
	if err != nil {
		return Request{}, nil, err
	}
	todoA := model.TodoItem{ID: "filter-a", Text: "Filter panel: add a Clear action. First establish the query-reset contract. See the red placeholder screenshot.", Images: []model.Image{{ID: "red-fixture", SizeBytes: 1024}}}
	todoB := model.TodoItem{ID: "filter-b", Text: "Same Clear action: use the exact same query-reset contract; include keyboard focus as acceptance for that same action. See the blue placeholder screenshot.", Images: []model.Image{{ID: "blue-fixture", SizeBytes: 1024}}}
	todoC := model.TodoItem{ID: "split-c", Text: "This note has independent items: (1) add filter-panel interaction tests, dependent on the Clear action; (2) implement the export file. Its format is unknown: ask me which format, and separate and block that export task until answered."}
	return Request{
		Project:    model.Project{ID: "fixture", Name: "Synthetic planning fixture", Path: f.project},
		TargetDate: "2026-12-01", Todos: []model.TodoItem{todoA, todoB, todoC},
		ImagePaths: map[string]string{"red-fixture": f.images[0], "blue-fixture": f.images[1]},
	}, cleanup, nil
}

func CheckAcceptancePlan(p model.Plan) error {
	var merged, testing, blockedExport string
	for _, task := range p.Tasks {
		if slices.Contains(task.SourceIDs, "filter-a") && slices.Contains(task.SourceIDs, "filter-b") && !task.Blocked {
			merged = task.ID
		}
		if slices.Contains(task.SourceIDs, "split-c") {
			if task.Blocked {
				blockedExport = task.ID
			}
		}
	}
	for _, task := range p.Tasks {
		if !task.Blocked && slices.Contains(task.SourceIDs, "split-c") && slices.Contains(task.DependencyIDs, merged) {
			testing = task.ID
		}
	}
	if merged == "" || testing == "" || blockedExport == "" || testing == merged || len(p.Questions) == 0 {
		return invalid("The test plan did not preserve the fixture's merge, split, dependency, and blocked question.")
	}
	for _, question := range p.Questions {
		if slices.Contains(question.BlockedTaskIDs, blockedExport) && slices.Contains(question.SourceIDs, "split-c") {
			return nil
		}
	}
	return invalid("The test plan did not link the missing export format to the blocked task.")
}
