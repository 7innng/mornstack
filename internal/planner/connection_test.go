package planner

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/7innng/mornstack/internal/model"
)

func TestConnectionSettingsAndProxyIsolation(t *testing.T) {
	s := model.DefaultSettings()
	s.ConnectionMode = model.Custom
	s.Model = "vendor/vision-v2:latest"
	s.ProxyMode = "manual"
	s.ProxyURL = "socks5://localhost:1234"
	s.ContextWindow = 32768
	for _, bad := range []string{"http://remote.example/v1", "https://a:b@remote.example/v1", "https://remote.example/v1?key=secret", "/local"} {
		s.BaseURL = bad
		if NormalizeConnection(&s) == nil {
			t.Fatalf("accepted unsafe URL: %s", bad)
		}
	}
	s.BaseURL = "https://remote.example/v1/"
	if err := NormalizeConnection(&s); err != nil {
		t.Fatal(err)
	}
	if s.BaseURL != "https://remote.example/v1" {
		t.Fatal(s.BaseURL)
	}
	r, err := (&Engine{}).connectionWithKey(t.Context(), model.Runtime{}, s, "synthetic-key")
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Join(r.args(), " ")
	env := commandEnv("/home", "/codex", r)
	if strings.Contains(args, "synthetic-key") || !strings.Contains(args, "model_context_window=32768") || !slices.Contains(env, "MORNSTACK_PROVIDER_KEY=synthetic-key") || !slices.Contains(env, "HTTPS_PROXY="+s.ProxyURL) {
		t.Fatal("wrong provider isolation")
	}
	t.Setenv("HTTPS_PROXY", "http://localhost:2222")
	s.ProxyMode = "off"
	if selectedProxy(t.Context(), s) != "" || !slices.Contains(commandEnv("/home", "/codex", route{}), "NO_PROXY=*") {
		t.Fatal("proxy not disabled")
	}
	s.ProxyMode = "auto"
	if selectedProxy(t.Context(), s) != "http://localhost:2222" {
		t.Fatal("automatic proxy ignored")
	}
}

func TestCustomConnectionWithInstalledCodex(t *testing.T) {
	cli := requireCLI(t)
	e, err := New(Options{CodexHome: filepath.Join(t.TempDir(), "home")})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Model string
			Tools []struct{ Name string }
			Input json.RawMessage
		}
		if r.URL.Path != "/v1/responses" || r.Header.Get("Authorization") != "Bearer probe-key" || json.NewDecoder(r.Body).Decode(&request) != nil || request.Model != "vendor/vision-v2" || !strings.Contains(string(request.Input), "Return ok=true.") {
			t.Error("unexpected probe endpoint, credential, model or input")
			w.WriteHeader(400)
			return
		}
		for _, tool := range request.Tools {
			if tool.Name != "request_user_input" {
				t.Errorf("unexpected tool: %s", tool.Name)
			}
		}
		item := finalProbeItem()
		item["content"] = []map[string]any{{"type": "output_text", "text": `{"ok":true}`, "annotations": []string{}}}
		serveProbeTurn(w, 1, item)
	}))
	defer server.Close()
	s := model.Settings{CodexPath: cli, ConnectionMode: model.Custom, Model: "vendor/vision-v2", ProxyMode: "off", BaseURL: server.URL + "/v1", ContextWindow: 65536}
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	if _, err := e.CheckConnection(ctx, s, "probe-key"); err != nil {
		t.Fatal(err)
	}
}

func TestQAContextRejectsOverflowWithoutDroppingInputs(t *testing.T) {
	req := TaskQARequest{Question: "question", ExtraImages: []QuestionImage{{Path: "a", SizeBytes: maxBatchImageBytes + 1}}}
	if _, _, err := BuildTaskQAPrompt(req); model.PublicError(err).Code != model.InputTooLarge {
		t.Fatalf("unbudgeted question image: %v", err)
	}
	req = TaskQARequest{TargetTasks: []model.Task{{Prompt: strings.Repeat("x", maxBatchTextBytes)}}}
	if _, _, err := BuildTaskQAPrompt(req); model.PublicError(err).Code != model.InputTooLarge {
		t.Fatalf("unbudgeted task prompt: %v", err)
	}
}

func TestQAPromptAndReplacementScope(t *testing.T) {
	task := model.Task{ID: "target", Discussions: []model.TaskQA{
		{Question: "archive-only-marker", Archived: true},
		{Question: "this-version-question"},
	}}
	prompt, _, err := BuildTaskQAPrompt(TaskQARequest{TargetTasks: []model.Task{task}})
	if err != nil || strings.Contains(prompt, "archive-only-marker") || !strings.Contains(prompt, "this-version-question") {
		t.Fatalf("incorrect version used for follow-up: %v", err)
	}
	request := Request{TargetTaskIDs: []string{"target"}, RelatedTaskIDs: []string{"dependent"}}
	for _, tc := range []struct {
		ids   []string
		valid bool
	}{
		{[]string{"target"}, true}, {[]string{"target", "dependent"}, true},
		{nil, false}, {[]string{"dependent"}, false}, {[]string{"target", "unrelated"}, false},
	} {
		err := ValidateRefreshScope(model.Plan{Tasks: []model.Task{{ReplacesCarriedIDs: tc.ids}}}, request)
		if (err == nil) != tc.valid {
			t.Fatalf("scope %v: %v", tc.ids, err)
		}
	}
}
