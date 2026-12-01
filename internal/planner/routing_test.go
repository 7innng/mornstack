package planner

import (
	"context"
	"encoding/json"
	"fmt"

	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"

	"strings"
	"testing"
	"time"

	"github.com/7innng/mornstack/internal/model"
)

func requireCLI(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("requires the macOS Codex CLI")
	}
	cli, err := exec.LookPath("codex")
	if err != nil {
		t.Skip("Codex CLI is not on PATH")
	}
	return cli
}

func TestToolFreeRoutingWithMockResponses(t *testing.T) {
	cli := requireCLI(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	if err := (&Engine{}).probeRouting(ctx, cli); err != nil {
		t.Fatal(err)
	}
}

func TestRoutingDoesNotReadGlobalInstructions(t *testing.T) {
	_ = requireCLI(t)
	home := t.TempDir()
	file := filepath.Join(home, "AGENTS.md")
	if err := os.WriteFile(file, []byte("synthetic global instructions"), 0600); err != nil {
		t.Fatal(err)
	}
	home, err := canonicalDir(home)
	if err != nil {
		t.Fatal(err)
	}
	path, args, err := shieldRoutingInstructions(home, "/bin/cat", []string{filepath.Join(home, "AGENTS.md")})
	if err != nil {
		t.Fatal(err)
	}
	data, err := exec.CommandContext(t.Context(), path, args...).CombinedOutput()
	if err == nil || strings.Contains(string(data), "synthetic global instructions") {
		t.Fatalf("global instructions were not isolated: %v", err)
	}
}

const profileFixtureJSON = `{
  "summary":"设计编辑器",
  "techStack":["Go","React"],
  "modules":[
    {"name":"文档中心","area":"panel.txt","keywords":[" 审批 ","审批","","草稿","下载","导出","编辑","预览","打开","关闭","归档","提交","打印"]},
    {"name":"导出","area":"export.txt","keywords":null},
    {"name":"未知页面","area":"","keywords":[]}
  ],
  "uiKeywords":["我的文档","Approval Center"]
}`

func TestProfileSchemaWithMockResponsesAndPlanInjection(t *testing.T) {
	cli := requireCLI(t)
	f, cleanup, err := newFixture()
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input probeRequest
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil || !strings.Contains(string(input.Text.Format.Schema), `"uiKeywords"`) {
			t.Error("profile schema missing")
			http.Error(w, "bad schema", http.StatusBadRequest)
			return
		}
		if input.toolOutput() == "" {
			call := toolItem(f, "")
			args, err := json.Marshal(map[string]any{"cmd": "cat panel.txt", "workdir": f.project, "login": false})
			if err != nil {
				t.Error(err)
				http.Error(w, "bad tool arguments", http.StatusInternalServerError)
				return
			}
			call["arguments"] = string(args)
			serveProbeTurn(w, 1, call)
			return
		}
		if !strings.Contains(input.toolOutput(), "mornstack-probe-project") {
			t.Error("project file was not read")
		}
		item := finalProbeItem()
		item["content"] = []map[string]any{{"type": "output_text", "text": profileFixtureJSON, "annotations": []string{}}}
		serveProbeTurn(w, 2, item)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	engine, err := New(Options{CodexHome: filepath.Join(t.TempDir(), "home")})
	if err != nil {
		t.Fatal(err)
	}
	settings := model.Settings{
		ConsentGranted: true, CodexPath: cli, ConnectionMode: model.Custom,
		Model: "gpt-5.4", ProxyMode: "off", BaseURL: server.URL + "/v1",
	}
	profile, err := engine.ProfileProject(ctx, settings, model.Project{Name: "Docs", Path: f.project})
	if err != nil {
		t.Fatal(err)
	}
	if len(profile.Modules) != 2 || profile.Modules[0].Area != "panel.txt" || len(profile.Modules[0].Keywords) != 10 ||
		profile.Modules[0].Keywords[0] != "审批" || profile.Modules[1].Area != "export.txt" || profile.Modules[1].Keywords == nil {
		t.Fatalf("expected a usable profile with cleaned modules, got %+v", profile.Modules)
	}
	request := Request{Project: model.Project{Name: "Docs"}, Profile: &model.ProjectProfile{
		Status: model.ProfileReady, ProfileContent: profile,
	}}
	prompt, _, err := BuildPrompt(request)
	if err != nil || !strings.Contains(prompt, "我的文档") || !strings.Contains(prompt, "projectProfile") {
		t.Fatalf("ready profile was not injected: %v", err)
	}
	request.Profile.Status = model.ProfileFailed
	prompt, _, err = BuildPrompt(request)
	if err != nil || strings.Contains(prompt, "我的文档") {
		t.Fatalf("failed profile was injected: %v", err)
	}
}

func TestStructuredValidationAndConfidenceGate(t *testing.T) {
	profiles := []model.RoutingProfile{{ProjectID: "a", ProjectName: "Alpha"}, {ProjectID: "b", ProjectName: "Beta"}}
	for _, tc := range []struct {
		raw      string
		decision string
	}{
		{`{"decision":"assign","projectId":"a","confidence":0.78,"reason":"Exact UI label","candidates":[]}`, "assign"},
		{`{"decision":"assign","projectId":"a","confidence":0.77,"reason":"Generic label","candidates":[]}`, "needs_confirmation"},
		{`{"decision":"assign","projectId":"unknown","confidence":0.99,"reason":"Guess","candidates":[]}`, "needs_confirmation"},
	} {
		result, err := decodeRoute([]byte(tc.raw), profiles)
		if err != nil || result.Decision != tc.decision {
			t.Fatalf("decode = %+v %v, want %s", result, err, tc.decision)
		}
	}
	if _, err := decodeRoute([]byte(`{"decision":"needs_confirmation","projectId":"","reason":"No confidence","candidates":[]}`), profiles); err == nil {
		t.Fatal("missing confidence was accepted")
	}
	oversized := model.ProfileContent{Summary: strings.Repeat("A", 513), TechStack: []string{}, UIKeywords: []string{}, Modules: []model.ProfileModule{}}
	if err := ValidateProfile(oversized); err == nil {
		t.Fatal("oversized profile was accepted")
	}
}

func TestDecodeProfileCompactsSummaryAndOptionalLists(t *testing.T) {
	raw, err := json.Marshal(model.ProfileContent{
		Summary:    strings.Repeat("这是一份来自项目代码的摘要。", 24),
		TechStack:  nil,
		Modules:    nil,
		UIKeywords: []string{" 打开 ", "", "打开", strings.Repeat("字", 41), "保存"},
	})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := decodeProfile(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(profile.Summary) > 512 || !strings.HasSuffix(profile.Summary, "…") {
		t.Fatalf("summary was not compacted to valid UTF-8: %q", profile.Summary)
	}
	if profile.TechStack == nil || profile.Modules == nil || strings.Join(profile.UIKeywords, ",") != "打开,保存" {
		t.Fatalf("optional lists were not normalized: %+v", profile)
	}
}

func TestDecodeProfilePreservesModuleLocationsWithinByteBudget(t *testing.T) {
	rawProfile := model.ProfileContent{
		Summary: "工业控制模块", TechStack: []string{"C++"}, UIKeywords: []string{"电机控制", "运行状态"},
	}
	for i := range 24 {
		path := fmt.Sprintf("src/业务模块/设备控制/页面_%02d/电机配置窗口.cpp", i)
		keywords := make([]string, 10)
		for j := range keywords {
			keywords[j] = fmt.Sprintf("%02d %s", j, strings.Repeat("驱动器参数", 6))
		}
		rawProfile.Modules = append(rawProfile.Modules, model.ProfileModule{
			Name: fmt.Sprintf("配置窗口 %02d", i), Area: path, Keywords: keywords,
		})
	}
	raw, err := json.Marshal(rawProfile)
	if err != nil || len(raw) <= MaxProfileBytes {
		t.Fatalf("expected an oversized fixture: %v (%d bytes)", err, len(raw))
	}
	profile, err := decodeProfile(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateProfile(profile); err != nil {
		t.Fatal(err)
	}
	if len(profile.Modules) != len(rawProfile.Modules) || !slices.Equal(profile.UIKeywords, rawProfile.UIKeywords) {
		t.Fatal("output exceeded its capacity before preserving the module locations and UI labels")
	}
	for i, module := range profile.Modules {
		if module.Area != rawProfile.Modules[i].Area || !slices.Equal(module.Keywords, rawProfile.Modules[i].Keywords[:len(module.Keywords)]) {
			t.Fatalf("module %d contains a clipped path or label: %+v", i, module)
		}
	}
}

func TestDecodeProfileRejectsMissingEssentialContent(t *testing.T) {
	for _, raw := range []string{
		`{"summary":"","techStack":["Go"],"modules":[],"uiKeywords":[]}`,
		`{"summary":"控制模块","techStack":[],"modules":[{"name":"页面","area":"","keywords":[]}],"uiKeywords":[]}`,
	} {
		if _, err := decodeProfile([]byte(raw)); model.PublicError(err).Code != model.InvalidPlan {
			t.Fatalf("accepted incomplete profile %s: %v", raw, err)
		}
	}
}
