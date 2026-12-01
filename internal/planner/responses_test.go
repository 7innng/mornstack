package planner

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/7innng/mornstack/internal/model"
)

func TestAPIWorkflowsDoNotUseCodex(t *testing.T) {
	engine := &Engine{} // No CLI home, discovery cache, or installed CLI path.
	acceptance, cleanup, err := AcceptanceFixture()
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			probeRequest
			Model string `json:"model"`
			Store bool   `json:"store"`
		}
		if r.Method != http.MethodPost || r.URL.Path != "/v1/responses" || json.NewDecoder(r.Body).Decode(&req) != nil || req.Model != "vendor/gpt-test" || req.Store {
			t.Error("wrong Responses route or unsupported request")
			w.WriteHeader(400)
			return
		}
		rawSchema := string(req.Text.Format.Schema)
		result, shots := "", 0
		routeOnly := strings.Contains(rawSchema, `"decision"`)
		checkOnly := strings.Contains(rawSchema, `"value"`)
		switch {
		case routeOnly:
			result, shots = routingProbeJSON, 1
		case checkOnly:
			result = `{"value":"mornstack-probe-project"}`
			if r.Header.Get("Authorization") != "Bearer synthetic-key" {
				t.Error("connection check did not use draft key")
			}
		case strings.Contains(rawSchema, `"suggestedAdjustment"`):
			result = `{"answer":"使用 QUERY_CONTRACT。","suggestedAdjustment":"","evidence":[{"path":"panel.txt","line":2,"note":"定义查询契约"}]}`
		case strings.Contains(rawSchema, `"project_summary"`):
			result, shots = acceptanceJSON, 2
		case strings.Contains(rawSchema, `"uiKeywords"`):
			result = `{"summary":"筛选页面","techStack":[],"modules":[{"name":"筛选","area":"panel.txt","keywords":[]}],"uiKeywords":[]}`
		default:
			t.Error("unrecognized response schema")
			w.WriteHeader(400)
			return
		}
		var count int
		for _, item := range req.Input {
			for _, part := range item.Content {
				if part.Type == "input_image" && strings.HasPrefix(part.ImageURL, "data:image/png;base64,") {
					count++
				}
			}
		}
		if count != shots {
			t.Errorf("received %d screenshots, want %d", count, shots)
		}
		var names []string
		for _, tool := range req.Tools {
			names = append(names, tool.Name)
		}
		if routeOnly {
			if len(names) != 0 {
				t.Error("automatic routing had access to project tools")
			}
		} else if !slices.Equal(names, []string{"list_files", "search_files", "read_file"}) {
			t.Errorf("unexpected tools: %v", names)
		}
		if !routeOnly && req.toolOutput() == "" {
			args := `{"path":"panel.txt","startLine":1,"lineCount":2}`
			call := map[string]any{"type": "function_call", "name": "read_file", "call_id": "read-panel", "arguments": args, "status": "completed"}
			serveProbeTurn(w, 1, call)
			return
		}
		if !routeOnly && !strings.Contains(req.toolOutput(), "mornstack-probe-project") {
			t.Error("model did not receive content from the scoped read")
		}
		item := finalProbeItem()
		item["content"] = []map[string]any{{"type": "output_text", "text": result}}
		if routeOnly {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "completed", "output": []any{item}})
		} else {
			serveProbeTurn(w, 2, item)
		}
	}))
	defer server.Close()
	settings := model.Settings{
		ConnectionMode: model.API, Model: "vendor/gpt-test", BaseURL: server.URL + "/v1",
		CodexPath: filepath.Join(t.TempDir(), "missing-codex"), ProxyMode: "off", ConsentGranted: true,
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	rt, err := engine.CheckConnection(ctx, settings, "synthetic-key")
	if err != nil || rt.Source != "api" || rt.Path != "" {
		t.Fatalf("connection: %+v %v", rt, err)
	}
	profile, err := engine.ProfileProject(ctx, settings, acceptance.Project)
	if err != nil || len(profile.Modules) != 1 || profile.Modules[0].Area != "panel.txt" {
		t.Fatalf("profile: %+v %v", profile, err)
	}
	plan, _, err := engine.Run(ctx, settings, acceptance, nil)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	plan, err = Validate(plan, acceptance.Todos)
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckAcceptancePlan(plan); err != nil {
		t.Fatal(err)
	}
	answer, err := engine.AskTask(ctx, settings, TaskQARequest{Project: acceptance.Project, Question: "查询约定？", TargetTasks: []model.Task{plan.Tasks[1]}})
	if err != nil || len(answer.Evidence) != 1 || answer.Evidence[0].Line != 2 {
		t.Fatalf("answer: %+v %v", answer, err)
	}
	todo := acceptance.Todos[0]
	decision, err := engine.RouteTodo(ctx, settings, RoutingRequest{Todo: todo, ImagePaths: acceptance.ImagePaths})
	if err != nil || decision.Decision != "needs_confirmation" {
		t.Fatalf("route: %+v %v", decision, err)
	}
	settings.ConsentGranted = false
	if _, err := engine.ProfileProject(ctx, settings, acceptance.Project); model.PublicError(err).Code != model.ConsentRequired {
		t.Fatalf("source was read without consent: %v", err)
	}
}

func TestAPIReaderBlocksProtectedFilesAndAliases(t *testing.T) {
	base, err := canonicalDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(base, "测试 project")
	if err := os.MkdirAll(filepath.Join(project, "src"), 0700); err != nil {
		t.Fatal(err)
	}
	for path, data := range map[string]string{
		filepath.Join(project, "src", "电机.cpp"):          "int main() {\r\n  return 0;\r\n}\r\n",
		filepath.Join(project, ".env"):                   "PRIVATE VALUE",
		filepath.Join(project, "src", "credential.json"): "PRIVATE VALUE",
		filepath.Join(project, "src", "renamed.cpp"):     "before rename",
		filepath.Join(base, "outside.txt"):               "PRIVATE VALUE",
	} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	linked := filepath.Join(project, "src", "hardlink.cpp")
	if err := os.Link(filepath.Join(project, ".env"), linked); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		f := fixture{root: base, project: project}
		if err := prepareProbeLink(t.Context(), f); err != nil {
			t.Fatal(err)
		}
	} else {
		if err := os.Symlink(base, filepath.Join(project, "outside-link")); err != nil {
			t.Fatal(err)
		}
	}
	project, err = canonicalDir(project)
	if err != nil {
		t.Fatal(err)
	}
	repo, err := openProjectReader(t.Context(), project)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.root.Close()
	result, _ := repo.list(".", 0)
	for _, value := range result.Paths {
		if strings.Contains(value, "outside") || strings.Contains(value, ".env") || strings.Contains(value, "credential") {
			t.Fatalf("catalog exposed %q", value)
		}
	}
	for _, value := range []string{".env", "src/credential.json", "src/hardlink.cpp", "../outside.txt", "outside-link/outside.txt",
		filepath.Join(base, "outside.txt"), "D:/outside.txt", `src\电机.cpp`, "src/电机.cpp:stream"} {
		if result, err := repo.read(value, 1, 5); err == nil {
			t.Fatalf("unexpected read of %q: %v", value, result)
		}
	}
	matches, _, err := repo.search(t.Context(), ".", "private value")
	if err != nil || len(matches) != 0 {
		t.Fatalf("search returned a protected result: %+v (%v)", matches, err)
	}
	excerpt, err := repo.read("src/电机.cpp", 2, 1)
	if err != nil || excerpt.StartLine != 2 || excerpt.NextLine != 3 || excerpt.Lines != "  return 0;\n" {
		t.Fatalf("bad source excerpt: %+v %v", excerpt, err)
	}
	matches, _, err = repo.search(t.Context(), "src", "RETURN 0")
	if err != nil || len(matches) != 1 || matches[0].Path != "src/电机.cpp" || matches[0].Line != 2 {
		t.Fatalf("bad text search: %+v %v", matches, err)
	}
	replaced := filepath.Join(project, "src", "renamed.cpp")
	if err := os.Remove(replaced); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(base, "outside.txt"), replaced); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.read("src/renamed.cpp", 1, 1); err == nil {
		t.Fatal("read a protected link substituted after indexing")
	}
	for _, call := range []apiOutputItem{
		{Name: "exec_command", Arguments: `{"cmd":"echo unauthorized"}`},
		{Name: "read_file", Arguments: `{"path":"src/电机.cpp","startLine":2,"lineCount":1,"extra":true}`},
	} {
		output, _ := callProjectTool(t.Context(), repo, call)
		if !strings.Contains(output, `"error"`) {
			t.Fatalf("accepted unsupported tool or arguments: %v", output)
		}
	}
}

func TestAPIRejectsRedirectAndIncompleteStream(t *testing.T) {
	var crossEndpoint atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		crossEndpoint.Store(true)
	}))
	defer other.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	client := newResponsesClient("")
	defer client.CloseIdleConnections()
	_, err := postResponses(t.Context(), client, route{baseURL: server.URL, key: "should-not-leave"}, map[string]any{})
	if err == nil || crossEndpoint.Load() {
		t.Fatalf("redirect was followed or accepted: %v", err)
	}
	_, err = readResponsesStream(strings.NewReader(fmt.Sprintf("data: %s\n\n", `{"type":"response.output_text.delta","delta":"partial"}`)))
	if err == nil {
		t.Fatal("accepted unfinished stream")
	}
}
