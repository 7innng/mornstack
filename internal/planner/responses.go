package planner

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/7innng/mornstack/internal/model"
)

const (
	maxAPITurns       = 24
	maxAPICalls       = 48
	maxAPIToolBytes   = 384 << 10
	maxAPIReplayBytes = 192 << 10
	maxAPIReplyBytes  = 12 << 20
)

type apiTool struct {
	Type        string          `json:"type"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Strict      bool            `json:"strict"`
	Parameters  json.RawMessage `json:"parameters"`
}

var projectTools = []apiTool{
	{
		Type: "function", Name: "list_files", Strict: true,
		Description: "List project-relative source files, recursively in the requested directory. Use dir='.' at the root and nextOffset to continue. Offset starts at 0.",
		Parameters:  json.RawMessage(`{"type":"object","properties":{"dir":{"type":"string"},"offset":{"type":"integer"}},"required":["dir","offset"],"additionalProperties":false}`),
	},
	{
		Type: "function", Name: "search_files", Strict: true,
		Description: "Find literal text in project source files. Returns relative paths, one-based line numbers and excerpts. Specify a directory or '.' for the project.",
		Parameters:  json.RawMessage(`{"type":"object","properties":{"dir":{"type":"string"},"query":{"type":"string"}},"required":["dir","query"],"additionalProperties":false}`),
	},
	{
		Type: "function", Name: "read_file", Strict: true,
		Description: "Read text from an indexed project-relative source path. startLine is one-based. Use nextLine to continue through long files.",
		Parameters:  json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"},"startLine":{"type":"integer"},"lineCount":{"type":"integer"}},"required":["path","startLine","lineCount"],"additionalProperties":false}`),
	},
}

type apiResponse struct {
	Status            string            `json:"status"`
	Output            []json.RawMessage `json:"output"`
	Error             *apiProblem       `json:"error"`
	IncompleteDetails struct {
		Reason string `json:"reason"`
	} `json:"incomplete_details"`
	Usage struct {
		InputTokens       int64 `json:"input_tokens"`
		OutputTokens      int64 `json:"output_tokens"`
		InputTokenDetails struct {
			CachedTokens int64 `json:"cached_tokens"`
		} `json:"input_tokens_details"`
	} `json:"usage"`
}

type apiProblem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type apiOutputItem struct {
	Type      string `json:"type"`
	Name      string `json:"name"`
	CallID    string `json:"call_id"`
	Arguments string `json:"arguments"`
	Content   []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
}

func apiRuntime() model.Runtime {
	return model.Runtime{Source: "api"}
}

func runProjectAPI(ctx context.Context, req structuredRequest, selected route, report StreamReport) ([]byte, model.Usage, error) {
	var repo *projectReader
	if !req.noTools {
		if report != nil {
			report(StreamUpdate{Stage: "readingProject", Detail: "正在建立项目只读索引", StepID: "api:index", StepKind: "list"})
		}
		var err error
		repo, err = openProjectReader(ctx, req.project)
		if err != nil {
			return nil, model.Usage{}, err
		}
		defer repo.root.Close()
	}
	input, err := apiPromptInput(req.prompt, req.images)
	if err != nil {
		return nil, model.Usage{}, err
	}

	client := newResponsesClient(selected.proxy)
	defer client.CloseIdleConnections()
	payload := map[string]any{
		"model": selected.model, "store": false, "stream": true,
		"include": []string{"reasoning.encrypted_content"},
		"text": map[string]any{"format": map[string]any{
			"type": "json_schema", "name": "mornstack_result", "strict": true, "schema": json.RawMessage(req.schema),
		}},
	}
	if repo != nil {
		payload["tools"] = projectTools
		payload["parallel_tool_calls"] = false
	}
	var usage model.Usage
	count, remaining, replay := 0, maxAPIToolBytes, 0
	seenCalls := make(map[string]bool)
	for turn := range maxAPITurns {
		if report != nil {
			report(StreamUpdate{Stage: "planning", Detail: "等待模型分析", StepID: "api:model", StepKind: "think", StepCount: count, FilesRead: observedFiles(repo), Usage: usage})
		}
		if repo != nil && (turn == maxAPITurns-1 || count >= maxAPICalls || remaining == 0) {
			delete(payload, "tools")
			delete(payload, "parallel_tool_calls")
		}
		payload["input"] = input
		response, err := postResponses(ctx, client, selected, payload)
		if err != nil {
			return nil, usage, err
		}
		usage.InputTokens += response.Usage.InputTokens
		usage.OutputTokens += response.Usage.OutputTokens
		usage.CachedInputTokens += response.Usage.InputTokenDetails.CachedTokens
		var text strings.Builder
		var calls []apiOutputItem
		for _, raw := range response.Output {
			var item apiOutputItem
			if json.Unmarshal(raw, &item) != nil {
				return nil, usage, invalid("服务返回了无效的分析结果。")
			}
			switch item.Type {
			case "function_call":
				calls = append(calls, item)
			case "message":
				for _, part := range item.Content {
					if part.Type == "refusal" {
						return nil, usage, model.NewError(model.RunFailed, "所选模型拒绝生成结果。")
					}
					if part.Type == "output_text" {
						text.WriteString(part.Text)
					}
				}
			case "reasoning":
			default:
				return nil, usage, invalid("服务返回了当前连接不支持的工具或内容。")
			}
		}
		if len(calls) == 0 {
			if req.requireProjectRead && observedFiles(repo) == 0 {
				return nil, usage, model.NewError(model.RunFailed, "模型未读取项目源码。请确认项目内有可读文本，并使用支持工具调用的模型。")
			}
			result := strings.TrimSpace(text.String())
			if result == "" || int64(len(result)) > req.limit {
				return nil, usage, invalid("服务返回的结果为空或超过大小限制。")
			}
			if report != nil {
				report(StreamUpdate{Stage: "validating", Detail: "正在校验分析结果", StepID: "api:result", StepKind: "stage", StepCount: count, FilesRead: observedFiles(repo), Usage: usage})
			}
			return []byte(result), usage, nil
		}
		if repo == nil || payload["tools"] == nil || len(calls) > maxAPICalls-count {
			return nil, usage, model.NewError(model.RunFailed, "模型请求了不可用的项目工具。")
		}
		for _, raw := range response.Output {
			replay += len(raw)
			if replay > maxAPIReplayBytes {
				return nil, usage, invalid("模型返回的工具请求超过大小限制。")
			}
			input = append(input, raw)
		}
		for _, call := range calls {
			if call.CallID == "" || len(call.CallID) > 256 || seenCalls[call.CallID] {
				return nil, usage, invalid("服务返回了无效的工具调用标识。")
			}
			seenCalls[call.CallID] = true
			const exhausted = `{"error":"Project evidence budget reached. Finish with available evidence; state what is unverified."}`
			result := exhausted
			if remaining > 0 {
				output, observed := callProjectTool(ctx, repo, call)
				if len(output) > remaining {
					remaining = 0
				} else {
					result = output
					remaining -= len(output)
					for _, path := range observed {
						repo.observed[path] = true
					}
				}
			}
			input = append(input, map[string]string{"type": "function_call_output", "call_id": call.CallID, "output": result})
			count++
			if report != nil {
				label := map[string]string{"list_files": "浏览项目目录", "search_files": "检索项目代码", "read_file": "读取项目文件"}[call.Name]
				report(StreamUpdate{Stage: "readingProject", Detail: label, StepID: fmt.Sprintf("api:tool:%d", count), StepKind: "read", StepDone: true, StepCount: count, FilesRead: observedFiles(repo), Usage: usage})
			}
		}
	}
	return nil, usage, model.NewError(model.RunFailed, "分析达到工具调用上限，请缩小任务范围后重试。")
}

func observedFiles(repo *projectReader) int {
	if repo == nil {
		return 0
	}
	return len(repo.observed)
}

func callProjectTool(ctx context.Context, repo *projectReader, call apiOutputItem) (string, []string) {
	const unavailable = `{"error":"Use an indexed project path and valid tool arguments. Protected or inaccessible files remain unavailable."}`
	if len(call.Arguments) > 2048 || ctx.Err() != nil {
		return unavailable, nil
	}
	args := []byte(call.Arguments)
	var value any
	var observed []string
	var err error
	switch call.Name {
	case "list_files":
		var req struct {
			Dir    string `json:"dir"`
			Offset int    `json:"offset"`
		}
		if decodeStructured(args, &req) != nil {
			return unavailable, nil
		}
		value, err = repo.list(req.Dir, req.Offset)
	case "search_files":
		var req struct {
			Dir   string `json:"dir"`
			Query string `json:"query"`
		}
		if decodeStructured(args, &req) != nil {
			return unavailable, nil
		}
		matches, limited, searchErr := repo.search(ctx, req.Dir, req.Query)
		value, err = map[string]any{"matches": matches, "limited": limited}, searchErr
		for _, match := range matches {
			observed = append(observed, match.Path)
		}
	case "read_file":
		var req struct {
			Path      string `json:"path"`
			StartLine int    `json:"startLine"`
			LineCount int    `json:"lineCount"`
		}
		if decodeStructured(args, &req) != nil {
			return unavailable, nil
		}
		excerpt, readErr := repo.read(req.Path, req.StartLine, req.LineCount)
		value, err = excerpt, readErr
		if strings.TrimSpace(excerpt.Lines) != "" {
			observed = append(observed, excerpt.Path)
		}
	default:
		return unavailable, nil
	}
	if err != nil {
		return unavailable, nil
	}
	payload, err := json.Marshal(value)
	if err != nil {
		return unavailable, nil
	}
	return string(payload), observed
}

func apiPromptInput(prompt string, images []string) ([]any, error) {
	content := []any{map[string]string{"type": "input_text", "text": prompt}}
	var total int64
	for _, image := range images {
		info, err := os.Stat(image)
		if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 {
			return nil, model.NewError(model.InvalidInput, "有截图无法读取。")
		}
		if info.Size() > maxBatchImageBytes-total {
			return nil, model.NewError(model.InputTooLarge, "截图总大小超过 40 MiB。")
		}
		file, err := os.Open(image)
		if err != nil {
			return nil, model.NewError(model.InvalidInput, "有截图无法读取。")
		}
		data, err := io.ReadAll(io.LimitReader(file, maxBatchImageBytes-total+1))
		file.Close()
		if err != nil || len(data) == 0 {
			return nil, model.NewError(model.InvalidInput, "有截图无法读取。")
		}
		total += int64(len(data))
		if total > maxBatchImageBytes {
			return nil, model.NewError(model.InputTooLarge, "截图总大小超过 40 MiB。")
		}
		mime := http.DetectContentType(data)
		if mime != "image/png" && mime != "image/jpeg" && mime != "image/gif" {
			return nil, model.NewError(model.InvalidInput, "截图格式不受支持："+filepath.Ext(image))
		}
		content = append(content, map[string]string{"type": "input_image", "detail": "auto", "image_url": "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)})
	}
	return []any{map[string]any{"role": "user", "content": content}}, nil
}

func newResponsesClient(proxy string) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	if proxy != "" {
		address, _ := url.Parse(proxy) // Validated with the selected connection.
		transport.Proxy = func(req *http.Request) (*url.URL, error) {
			host := req.URL.Hostname()
			if strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback() {
				return nil, nil
			}
			return address, nil
		}
	}
	return &http.Client{
		Transport: transport,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func postResponses(ctx context.Context, client *http.Client, selected route, payload map[string]any) (apiResponse, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return apiResponse{}, invalid("无法生成模型请求。")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, selected.baseURL+"/responses", bytes.NewReader(data))
	if err != nil {
		return apiResponse{}, model.NewError(model.InvalidInput, "服务地址不正确。")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream, application/json")
	if selected.key != "" {
		req.Header.Set("Authorization", "Bearer "+selected.key)
	}
	response, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return apiResponse{}, contextError(ctx.Err())
		}
		return apiResponse{}, model.NewError(model.GatewayUnavailable, "无法连接自定义 API，请检查地址、代理或证书。")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		var rejected struct {
			Error *apiProblem `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(response.Body, 16<<10)).Decode(&rejected)
		return apiResponse{}, responsesFailure(response.StatusCode, rejected.Error)
	}
	payloadReader := io.LimitReader(response.Body, maxAPIReplyBytes+1)
	var result apiResponse
	if strings.Contains(response.Header.Get("Content-Type"), "text/event-stream") {
		result, err = readResponsesStream(payloadReader)
	} else {
		err = json.NewDecoder(payloadReader).Decode(&result)
	}
	if ctx.Err() != nil {
		return apiResponse{}, contextError(ctx.Err())
	}
	if err != nil {
		return apiResponse{}, invalid("服务未返回完整的 Responses 结果。")
	}
	if result.Error != nil || result.Status == "failed" {
		return apiResponse{}, responsesFailure(0, result.Error)
	}
	if result.Status == "incomplete" {
		return apiResponse{}, model.NewError(model.RunFailed, "模型未完整生成分析结果，请缩小任务范围或更换模型。")
	}
	if result.Status != "completed" {
		return apiResponse{}, invalid("服务未返回已完成的 Responses 结果。")
	}
	return result, nil
}

func readResponsesStream(body io.Reader) (apiResponse, error) {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 64<<10), maxAPIReplyBytes)
	var data strings.Builder
	for scanner.Scan() {
		line := scanner.Text()
		if piece, ok := strings.CutPrefix(line, "data:"); ok {
			data.WriteString(strings.TrimPrefix(piece, " "))
			data.WriteByte('\n')
			continue
		}
		if line != "" || data.Len() == 0 {
			continue
		}
		var event struct {
			Type     string      `json:"type"`
			Response apiResponse `json:"response"`
			Code     string      `json:"code"`
			Message  string      `json:"message"`
		}
		if json.Unmarshal([]byte(data.String()), &event) == nil {
			switch event.Type {
			case "response.completed", "response.failed", "response.incomplete":
				return event.Response, nil
			case "error":
				return apiResponse{Status: "failed", Error: &apiProblem{Code: event.Code, Message: event.Message}}, nil
			}
		}
		data.Reset()
	}
	if scanner.Err() != nil {
		return apiResponse{}, scanner.Err()
	}
	return apiResponse{}, io.ErrUnexpectedEOF
}

func responsesFailure(status int, problem *apiProblem) error {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return model.NewError(model.InvalidInput, "API 鉴权失败，请检查 API Key 和服务地址。")
	case http.StatusTooManyRequests:
		return model.NewError(model.RateLimited, "API 请求受限，请检查额度或稍后重试。")
	case http.StatusNotFound:
		return model.NewError(model.ModelUnavailable, "服务或模型不存在，请检查 Base URL 和模型 ID。")
	}
	if problem != nil {
		switch inferFailure(problem.Code + " " + problem.Message) {
		case model.InputTooLarge:
			return model.NewError(model.InputTooLarge, "模型上下文不足，请缩小任务范围或更换模型。")
		case model.ModelUnavailable:
			return model.NewError(model.ModelUnavailable, "所选服务不支持此模型。")
		case model.RateLimited:
			return model.NewError(model.RateLimited, "API 请求受限，请检查额度或稍后重试。")
		}
	}
	return model.NewError(model.RunFailed, "API 请求失败，请确认服务和模型支持 Responses、工具调用及结构化输出。")
}
