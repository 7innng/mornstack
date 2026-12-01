package planner

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/7innng/mornstack/internal/credentials"
	"github.com/7innng/mornstack/internal/model"
)

const maxResultBytes = 4 << 20

type Report func(stage string, usage model.Usage)

func (e *Engine) Run(ctx context.Context, settings model.Settings, req Request, report Report) (model.Plan, model.Usage, error) {
	return e.RunWithProgress(ctx, settings, req, adaptStageReport(report))
}

func (e *Engine) RunWithProgress(ctx context.Context, settings model.Settings, req Request, report StreamReport) (model.Plan, model.Usage, error) {
	if !settings.ConsentGranted {
		return model.Plan{}, model.Usage{}, model.NewError(model.ConsentRequired, "Confirm what data is sent before planning.")
	}
	prompt, images, err := buildPlanPrompt(req, settings.ConnectionMode == model.API)
	if err != nil {
		return model.Plan{}, model.Usage{}, err
	}
	project, err := canonicalDir(req.Project.Path)
	if err != nil || project != req.Project.Path {
		return model.Plan{}, model.Usage{}, model.NewError(model.InvalidInput, "The selected project folder is no longer available at its saved path.")
	}
	if report != nil {
		detail := "正在检查 Codex 运行环境与鉴权状态"
		if settings.ConnectionMode == model.API {
			detail = "正在准备 API 连接"
		}
		report(StreamUpdate{
			Stage:    "checkingRuntime",
			Detail:   detail,
			StepID:   "stage:runtime",
			StepKind: "stage",
			StepDone: false,
		})
	}
	data, usage, err := e.executeStructured(ctx, settings, structuredRequest{
		project: project, prompt: prompt, images: images, schema: Schema, limit: maxResultBytes, reasoningEffort: "high",
	}, report)
	if err != nil {
		return model.Plan{}, usage, err
	}
	plan, err := Decode(data)
	return plan, usage, err
}

func (e *Engine) connection(ctx context.Context, runtime model.Runtime, settings model.Settings) (route, error) {
	return e.connectionWithKey(ctx, runtime, settings, "")
}

func (e *Engine) connectionWithKey(ctx context.Context, runtime model.Runtime, settings model.Settings, draftKey string) (route, error) {
	switch settings.ConnectionMode {
	case model.Custom, model.API:
		if err := NormalizeConnection(&settings); err != nil {
			return route{}, err
		}
		key := draftKey
		if key == "" && settings.HasAPIKey {
			var err error
			key, err = credentials.Load(settings.BaseURL)
			if err != nil {
				return route{}, err
			}
		}
		return route{id: customProvider, baseURL: settings.BaseURL, model: settings.Model, key: key, proxy: selectedProxy(ctx, settings), contextWindow: settings.ContextWindow}, nil
	case model.Direct:
		if settings.Model != "" && !GPTModel(settings.Model, false) {
			return route{}, model.NewError(model.ModelUnavailable, "Choose a GPT model for the direct connection.")
		}
		authHome, credStore, _, ok, err := e.resolveDirectAuth(ctx, runtime.Path)
		if err != nil {
			return route{}, err
		}
		if !ok {
			return route{}, model.NewError(model.LoginRequired, "Sign in to ChatGPT from Mornstack before planning.")
		}
		return route{model: settings.Model, codexHome: authHome, credStore: credStore, proxy: selectedProxy(ctx, settings)}, nil
	case model.Magpie:
		if !GPTModel(settings.Model, true) {
			return route{}, model.NewError(model.ModelUnavailable, "Choose a specific OpenAI GPT model in Magpie.")
		}
		key, err := e.key(ctx)
		if err != nil {
			return route{}, err
		}
		server, err := detectMagpie(ctx, magpieURL, key)
		if err != nil {
			return route{}, err
		}
		if !slices.Contains(server.Models, settings.Model) {
			return route{}, model.NewError(model.ModelUnavailable, "The selected GPT model is not in Magpie's catalog.")
		}
		return route{id: "mornstack_magpie", baseURL: server.BaseURL, model: settings.Model, key: key}, nil
	default:
		return route{}, model.NewError(model.InvalidInput, "Unknown planning connection.")
	}
}

func (e *Engine) executeStructured(ctx context.Context, settings model.Settings, req structuredRequest, report StreamReport) ([]byte, model.Usage, error) {
	if settings.ConnectionMode == model.API {
		selected, err := e.connection(ctx, model.Runtime{}, settings)
		if err != nil {
			return nil, model.Usage{}, err
		}
		return runProjectAPI(ctx, req, selected, report)
	}
	detect := e.DetectCodex
	if req.noTools {
		detect = e.detectToolFreeCodex
	}
	rt, err := detect(ctx, settings.CodexPath)
	if err != nil {
		return nil, model.Usage{}, err
	}
	selected, err := e.connection(ctx, rt, settings)
	if err != nil {
		return nil, model.Usage{}, err
	}
	return e.runStructured(ctx, rt.Path, e.userHome, e.home, req, selected, report)
}

func (e *Engine) runExec(ctx context.Context, cli, userHome, codexHome, project, prompt string, images []string, reasoningEffort string, selected route, report StreamReport) ([]byte, model.Usage, error) {
	return e.runStructured(ctx, cli, userHome, codexHome, structuredRequest{
		project: project, prompt: prompt, images: images, schema: Schema, limit: maxResultBytes, reasoningEffort: reasoningEffort,
	}, selected, report)
}

type structuredRequest struct {
	project            string
	prompt             string
	images             []string
	schema             string
	limit              int64
	noTools            bool
	requireProjectRead bool
	reasoningEffort    string
}

func (e *Engine) runStructured(ctx context.Context, cli, userHome, codexHome string, req structuredRequest, selected route, report StreamReport) ([]byte, model.Usage, error) {
	scratch, err := os.MkdirTemp("", "pi-tmp.")
	if err != nil {
		return nil, model.Usage{}, err
	}
	defer os.RemoveAll(scratch)
	scratch, err = canonicalDir(scratch)
	if err != nil {
		return nil, model.Usage{}, err
	}
	if selected.id != "" {
		// Custom gateways never share the direct connection's credential store.
		codexHome = filepath.Join(scratch, "provider-home")
		if err := privateDir(codexHome); err != nil {
			return nil, model.Usage{}, err
		}
	} else if selected.codexHome != "" {
		codexHome = selected.codexHome
	}
	schemaPath := filepath.Join(scratch, "schema.json")
	resultPath := filepath.Join(scratch, "result.json")
	if err := os.WriteFile(schemaPath, []byte(req.schema), 0600); err != nil {
		return nil, model.Usage{}, err
	}
	args := []string{"-a", "never", "exec", "-C", req.project, "--skip-git-repo-check", "--ephemeral", "--json",
		"--output-schema", schemaPath, "-o", resultPath}
	args = append(args, profileArgs(req.project, scratch, selected.credStore, runtime.GOOS, req.noTools)...)
	args = append(args, selected.args()...)
	if req.reasoningEffort != "" && selected.id != customProvider {
		args = append(args, "-c", "model_reasoning_effort="+strconv.Quote(req.reasoningEffort))
	}
	for i, image := range req.images {
		if strings.Contains(image, ",") {
			path, err := stageImage(scratch, image, i)
			if err != nil {
				return nil, model.Usage{}, err
			}
			image = path
		}
		args = append(args, "-i", image)
	}
	args = append(args, "-")
	if req.noTools {
		cli, args, err = shieldRoutingInstructions(codexHome, cli, args)
		if err != nil {
			return nil, model.Usage{}, err
		}
	}
	cmd := process(ctx, cli, args...)
	cmd.Dir = scratch
	cmd.Env = commandEnv(userHome, codexHome, selected)
	cmd.Stdin = strings.NewReader(req.prompt)
	stderr := &boundedBuffer{limit: 24 << 10}
	stream := &planStream{projectRoot: req.project, report: report, requireProjectRead: req.requireProjectRead}
	cmd.Stdout, cmd.Stderr = &stream.lines, stderr
	stream.lines.handle = stream.onLine
	if report != nil {
		report(StreamUpdate{
			Stage:    "starting",
			Detail:   "正在启动 Codex 只读分析沙箱",
			StepID:   "stage:start",
			StepKind: "stage",
			StepDone: false,
		})
	}
	runErr := cmd.Run()
	stream.lines.flush()
	if ctx.Err() != nil {
		return nil, stream.usage, contextError(ctx.Err())
	}
	if runErr != nil || stream.hardFailure || !stream.finished {
		failure := classifyFailure(stream.failureCode, stderr.String())
		if selected.id == customProvider && failure.Code == model.LoginRequired {
			return nil, stream.usage, model.NewError(model.InvalidInput, "服务商拒绝了凭据，请检查 API Key 和 Base URL。")
		}
		if selected.id == customProvider && failure.Code == model.RunFailed {
			return nil, stream.usage, model.NewError(model.RunFailed, "自定义模型未完成请求，请检查 Base URL、模型 ID 与 Responses 流式及结构化输出支持。")
		}
		return nil, stream.usage, failure
	}
	if err := stream.projectReadFailure(); err != nil {
		return nil, stream.usage, err
	}
	data, err := readResultLimit(resultPath, req.limit)
	return data, stream.usage, err
}

func stageImage(dir, source string, index int) (string, error) {
	file, err := os.Open(source)
	if err != nil {
		return "", err
	}
	defer file.Close()
	target := filepath.Join(dir, "image-"+strconv.Itoa(index)+filepath.Ext(source))
	staged, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	_, copyErr := io.Copy(staged, file)
	return target, errors.Join(copyErr, staged.Close())
}

func readResultLimit(path string, limit int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, invalid("Codex did not produce a plan.")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || len(data) == 0 || int64(len(data)) > limit {
		return nil, invalid("Codex produced an empty or oversized plan.")
	}
	return data, nil
}

func contextError(err error) *model.Error {
	if errors.Is(err, context.DeadlineExceeded) {
		return model.NewError(model.TimedOut, "Codex did not finish within the time limit.")
	}
	return model.NewError(model.Canceled, "The operation was canceled.")
}

func classifyFailure(code model.Code, stderr string) *model.Error {
	if code == "" {
		code = inferFailure(stderr)
	}
	switch code {
	case model.InputTooLarge:
		return model.NewError(code, "模型上下文不足，请缩小任务范围或选择更大窗口的模型。")
	case model.RateLimited:
		return model.NewError(code, "The selected connection is rate limited or out of quota.")
	case model.LoginRequired:
		return model.NewError(code, "Sign in to Codex from Mornstack and try again.")
	case model.ModelUnavailable:
		return model.NewError(code, "The selected model is not available on this connection.")
	case model.SandboxUnsupported:
		return projectSandboxError()
	default:
		return model.NewError(model.RunFailed, "Codex stopped before completing the plan.")
	}
}

func inferFailure(message string) model.Code {
	text := strings.ToLower(message)
	switch {
	case strings.Contains(text, "context_length_exceeded"), strings.Contains(text, "context window exceeded"), strings.Contains(text, "maximum context length"):
		return model.InputTooLarge
	case strings.Contains(text, "429"), strings.Contains(text, "rate limit"), strings.Contains(text, "usage limit"), strings.Contains(text, "quota"):
		return model.RateLimited
	case strings.Contains(text, "401"), strings.Contains(text, "not logged in"), strings.Contains(text, "token expired"):
		return model.LoginRequired
	case strings.Contains(text, "model_not_found"), strings.Contains(text, "model is not supported"), strings.Contains(text, "unknown model"):
		return model.ModelUnavailable
	case strings.Contains(text, "default_permissions"), strings.Contains(text, "permission profile"), strings.Contains(text, "sandbox policy"), strings.Contains(text, "windows sandbox"), strings.Contains(text, "mxc sandbox"):
		return model.SandboxUnsupported
	default:
		return ""
	}
}

// Stdout is a progress stream, not a plan or an application log. Oversized
// events (usually tool output) are dropped without buffering their contents.
type lineStream struct {
	buf      []byte
	dropping bool
	handle   func([]byte)
}

func (s *lineStream) Write(p []byte) (int, error) {
	const maxLine = 96 << 10
	n := len(p)
	for len(p) > 0 {
		part, remaining, newline := bytes.Cut(p, []byte{'\n'})
		if !s.dropping && len(s.buf)+len(part) <= maxLine {
			s.buf = append(s.buf, part...)
		} else {
			s.dropping = true
			s.buf = s.buf[:0]
		}
		if newline {
			s.flush()
		}
		p = remaining
	}
	return n, nil
}

func (s *lineStream) flush() {
	if !s.dropping && len(s.buf) > 0 {
		s.handle(s.buf)
	}
	s.buf = s.buf[:0]
	s.dropping = false
}

type boundedBuffer struct {
	bytes.Buffer
	limit int
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if space := b.limit - b.Len(); space > 0 {
		b.Buffer.Write(p[:min(n, space)])
	}
	return n, nil
}

func (e *Engine) loginStatus(ctx context.Context, cli string) error {
	statusCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	result, err := e.smallCommand(statusCtx, cli, "login", "-c", "cli_auth_credentials_store="+strconv.Quote(defaultCredStore()), "status")
	if statusCtx.Err() != nil {
		return contextError(statusCtx.Err())
	}
	if err != nil || !strings.Contains(result, "Logged in using ChatGPT") {
		return model.NewError(model.LoginRequired, "Sign in to ChatGPT from Mornstack before planning.")
	}
	return nil
}

var loginURL = regexp.MustCompile(`https://auth\.openai\.com/[^\s\x1b<>"']+`)

func (e *Engine) StartLogin(ctx context.Context, settings model.Settings, report func(model.LoginStatus)) (model.LoginStatus, error) {
	runtime, err := e.detectToolFreeCodex(ctx, settings.CodexPath)
	if err != nil {
		return model.LoginStatus{}, err
	}
	if _, _, _, ok, err := e.resolveDirectAuth(ctx, runtime.Path); err == nil && ok {
		return model.LoginStatus{State: "signedIn"}, nil
	}
	cmd := process(ctx, runtime.Path, "login", "-c", "cli_auth_credentials_store="+strconv.Quote(defaultCredStore()))
	cmd.Dir = e.home
	cmd.Env = commandEnv(e.userHome, e.home, route{proxy: selectedProxy(ctx, settings)})
	lines := &lineStream{handle: func(line []byte) {
		candidate := loginURL.Find(line)
		parsed, err := url.Parse(string(candidate))
		if err == nil && parsed.Host == "auth.openai.com" && parsed.Path == "/oauth/authorize" && report != nil {
			report(model.LoginStatus{State: "waitingForBrowser", URL: parsed.String()})
		}
	}}
	cmd.Stdout, cmd.Stderr = lines, lines
	err = cmd.Run()
	lines.flush()
	if ctx.Err() != nil {
		return model.LoginStatus{}, contextError(ctx.Err())
	}
	if err != nil {
		return model.LoginStatus{}, model.NewError(model.LoginRequired, "Codex sign-in did not complete.")
	}
	if err := e.loginStatus(ctx, runtime.Path); err != nil {
		return model.LoginStatus{}, err
	}
	return model.LoginStatus{State: "signedIn"}, nil
}

func (e *Engine) TestConnection(ctx context.Context, settings model.Settings, report Report) (model.Runtime, error) {
	if !settings.ConsentGranted {
		return model.Runtime{}, model.NewError(model.ConsentRequired, "Confirm what data is sent before testing the connection.")
	}
	if settings.ConnectionMode == model.API {
		req, cleanup, err := AcceptanceFixture()
		if err != nil {
			return model.Runtime{}, err
		}
		defer cleanup()
		plan, _, err := e.Run(ctx, settings, req, report)
		if err != nil {
			return model.Runtime{}, err
		}
		plan, err = Validate(plan, req.Todos)
		if err != nil {
			return model.Runtime{}, err
		}
		if err := CheckAcceptancePlan(plan); err != nil {
			return model.Runtime{}, err
		}
		return apiRuntime(), nil
	}
	runtime, err := e.DetectCodex(ctx, settings.CodexPath)
	if err != nil {
		return model.Runtime{}, err
	}
	selected, err := e.connection(ctx, runtime, settings)
	if err != nil {
		return model.Runtime{}, err
	}
	if err := e.testFixture(ctx, runtime, selected, report); err != nil {
		return model.Runtime{}, err
	}
	return runtime, nil
}
