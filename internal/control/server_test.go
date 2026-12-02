package control_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/7innng/mornstack/internal/control"
	"github.com/7innng/mornstack/internal/ctl"
	"github.com/7innng/mornstack/internal/model"
	"github.com/7innng/mornstack/internal/planner"
	"github.com/7innng/mornstack/internal/service"
	"github.com/7innng/mornstack/skills"
)

type stubPlanner struct{}

func (stubPlanner) DetectCodex(context.Context, string) (model.Runtime, error) {
	return model.Runtime{Path: "/bin/codex", Version: "1.0", Source: "path"}, nil
}
func (stubPlanner) DetectMagpie(context.Context) (model.Gateway, error) {
	return model.Gateway{}, nil
}
func (stubPlanner) StartLogin(context.Context, model.Settings, func(model.LoginStatus)) (model.LoginStatus, error) {
	return model.LoginStatus{State: "signedIn"}, nil
}
func (stubPlanner) TestConnection(context.Context, model.Settings, planner.Report) (model.Runtime, error) {
	return model.Runtime{Path: "/bin/codex", Version: "1.0", Source: "path"}, nil
}
func (stubPlanner) Run(_ context.Context, _ model.Settings, req planner.Request, _ planner.Report) (model.Plan, model.Usage, error) {
	tasks := make([]model.Task, 0, len(req.Todos))
	disps := make([]model.Disposition, 0, len(req.Todos))
	for i, td := range req.Todos {
		tid := "t" + string(rune('a'+i))
		imgIDs := make([]string, 0, len(td.Images))
		for _, im := range td.Images {
			imgIDs = append(imgIDs, im.ID)
		}
		tasks = append(tasks, model.Task{
			ID: tid, Title: td.Text, Prompt: "Execute: " + td.Text,
			SourceIDs: []string{td.ID}, ImageIDs: imgIDs, DependencyIDs: []string{}, Evidence: []model.Evidence{},
		})
		disps = append(disps, model.Disposition{TodoID: td.ID, TaskIDs: []string{tid}, QuestionIDs: []string{}})
	}
	return model.Plan{
		ProjectSummary: "Control test plan",
		Tasks:          tasks,
		Questions:      []model.Question{},
		Dispositions:   disps,
	}, model.Usage{}, nil
}

func testPNG() string {
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 40, G: 120, B: 220, A: 255})
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestControlServerCLIAndSkillPRModeEndToEnd(t *testing.T) {
	dataDir := t.TempDir()
	repoDir := filepath.Join(t.TempDir(), "my-repo")
	subDir := filepath.Join(repoDir, "src", "module")
	if err := os.MkdirAll(subDir, 0755); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	planUpdatedCount := 0
	doneCh := make(chan model.Completion, 4)

	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.Local)
	svc, err := service.New(service.Options{
		DataDir: dataDir,
		Planner: stubPlanner{},
		Now: func() time.Time {
			mu.Lock()
			defer mu.Unlock()
			return now
		},
		Emit: func(topic string, payload any) {
			if topic == service.PlanCompleted {
				if comp, ok := payload.(model.Completion); ok {
					doneCh <- comp
				}
			}
			if topic == service.PlanUpdated {
				mu.Lock()
				planUpdatedCount++
				mu.Unlock()
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })

	if _, err := svc.UpdateSettings(model.SettingsInput{
		Settings:            model.Settings{ConnectionMode: model.Direct, ConsentGranted: true, NightlyTime: "23:00"},
		ConfirmDataTransfer: true,
	}); err != nil {
		t.Fatal(err)
	}

	proj, err := svc.CreateProject(model.ProjectInput{Name: "ControlApp", Path: repoDir})
	if err != nil {
		t.Fatal(err)
	}
	today := now.Format(model.DateLayout)
	for _, entry := range []struct {
		text string
		img  bool
	}{
		{"任务 A：初始化配置", false},
		{"任务 B：导出按五阶段汇总", true},
		{"任务 C：补充单测", false},
	} {
		mu.Lock()
		now = now.Add(time.Minute)
		mu.Unlock()
		in := model.AddTodoInput{ProjectID: proj.ID, TargetDate: today, Text: entry.text}
		if entry.img {
			in.Images = []model.ImageInput{{Base64: testPNG()}}
		}
		if _, err := svc.AddTodo(in); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.RunBatchPlan(t.Context(), proj.ID, today); err != nil {
		t.Fatal(err)
	}
	select {
	case <-doneCh:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for plan")
	}

	srv, err := control.Start(svc)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	// 1. Unauthorized request must be rejected.
	resp, err := http.Get(srv.URL() + "/v1/projects")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", resp.StatusCode)
	}

	// 2. Authorized client matches subdirectory cwd, lists stable numbers, and reads original sources + screenshots.
	client, err := control.Connect(srv.ControlFile())
	if err != nil {
		t.Fatal(err)
	}
	projs, err := client.Projects(t.Context(), subDir)
	if err != nil || projs.MatchedProject == nil || projs.MatchedProject.ID != proj.ID {
		t.Fatalf("expected subdirectory cwd match: %+v %v", projs, err)
	}
	detail, err := client.GetTaskByNumber(t.Context(), "", subDir, 2)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Task.Number != 2 || len(detail.Sources) != 1 || !strings.Contains(detail.Sources[0].Text, "五阶段汇总") {
		t.Fatalf("unexpected task #2 detail: %+v", detail)
	}
	if len(detail.Sources[0].Images) != 1 || detail.Sources[0].Images[0].Path == "" {
		t.Fatalf("expected local screenshot file path on source todo: %+v", detail.Sources[0].Images)
	}
	if _, err := os.Stat(detail.Sources[0].Images[0].Path); err != nil {
		t.Fatalf("screenshot path does not exist: %v", err)
	}

	// 3. Complete #1 normally (PR mode off) -> numbers stay 1, 2, 3 and PlanUpdated emitted.
	markTrue := true
	comp1, err := client.CompleteTask(t.Context(), control.CompleteTaskRequest{
		Cwd: subDir, Number: 1, Done: &markTrue, Note: "已完成初始化",
	})
	if err != nil || !comp1.Task.Done || comp1.Task.Number != 1 || comp1.Task.CompletionNote != "已完成初始化" {
		t.Fatalf("complete #1 failed: %+v %v", comp1, err)
	}
	listed, err := client.ListTasks(t.Context(), "", subDir, "today", "all")
	if err != nil || len(listed.Tasks) != 3 {
		t.Fatalf("list after done: %+v %v", listed, err)
	}
	// Card order moved #1 to the bottom, but #2 and #3 kept their exact numbers!
	if listed.Tasks[0].Number != 2 || listed.Tasks[1].Number != 3 || listed.Tasks[2].Number != 1 {
		t.Fatalf("expected stable numbers [2, 3, 1] after completing #1, got [%d, %d, %d]",
			listed.Tasks[0].Number, listed.Tasks[1].Number, listed.Tasks[2].Number)
	}

	// 4. Enable PR mode -> completing #2 without PR or note MUST be rejected with pr_required.
	updatedProj, err := client.SetPRMode(t.Context(), control.SetPRModeRequest{Cwd: subDir, Enabled: true})
	if err != nil || !updatedProj.PRMode {
		t.Fatalf("enable PR mode failed: %+v %v", updatedProj, err)
	}
	if _, err := client.CompleteTask(t.Context(), control.CompleteTaskRequest{
		Cwd: subDir, Number: 2, Done: &markTrue, Note: "只有说明没有PR",
	}); model.PublicError(err).Code != model.PRRequired {
		t.Fatalf("expected pr_required without PR number, got %v", err)
	}
	if _, err := client.CompleteTask(t.Context(), control.CompleteTaskRequest{
		Cwd: subDir, Number: 2, Done: &markTrue, PRNumber: "#128",
	}); model.PublicError(err).Code != model.PRRequired {
		t.Fatalf("expected pr_required without completion note, got %v", err)
	}

	// Completing #2 with PR URL + note succeeds and normalizes #128 + preserves PRURL.
	comp2, err := client.CompleteTask(t.Context(), control.CompleteTaskRequest{
		Cwd:      subDir,
		Number:   2,
		Done:     &markTrue,
		PRNumber: "https://github.com/7innng/mornstack/pull/128",
		Note:     "已改为五阶段汇总并补充测试",
	})
	if err != nil {
		t.Fatalf("complete #2 with PR failed: %v", err)
	}
	if comp2.Task.PRNumber != "#128" || comp2.Task.PRURL != "https://github.com/7innng/mornstack/pull/128" || comp2.Task.CompletionNote != "已改为五阶段汇总并补充测试" {
		t.Fatalf("unexpected PR metadata: %+v", comp2.Task)
	}

	// 5. Verify embedded Skill installation & CLI (`ctl.Run` + bundled Python script).
	skillDest := filepath.Join(t.TempDir(), "mornstack")
	if err := skills.InstallToDir(skillDest); err != nil {
		t.Fatalf("InstallToDir: %v", err)
	}
	scriptPath := filepath.Join(skillDest, "scripts", "mornstack.py")
	if _, err := os.Stat(filepath.Join(skillDest, "SKILL.md")); err != nil {
		t.Fatalf("SKILL.md missing after install: %v", err)
	}
	if _, err := os.Stat(scriptPath); err != nil {
		t.Fatalf("mornstack.py missing after install: %v", err)
	}

	var stdout, stderr bytes.Buffer
	code := ctl.Run(t.Context(), []string{"show", "#2", "--cwd", subDir, "--control-file", srv.ControlFile()}, &stdout, &stderr)
	if code != 0 || !strings.Contains(stdout.String(), "#2") || !strings.Contains(stdout.String(), "#128") {
		t.Fatalf("ctl show failed (%d): out=%q err=%q", code, stdout.String(), stderr.String())
	}

	if py, err := exec.LookPath("python3"); err == nil {
		cmd := exec.CommandContext(t.Context(), py, scriptPath, "done", "#3", "--cwd", subDir, "--control-file", srv.ControlFile(), "--pr", "129", "--note", "已通过全部单元测试")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("python skill script failed: %v\n%s", err, string(out))
		}
		if !strings.Contains(string(out), "#3") || !strings.Contains(string(out), "PR #129") {
			t.Fatalf("unexpected python script output: %s", string(out))
		}
	}

	mu.Lock()
	gotEvents := planUpdatedCount
	mu.Unlock()
	if gotEvents < 2 {
		t.Fatalf("expected live PlanUpdated events, got %d", gotEvents)
	}
}
