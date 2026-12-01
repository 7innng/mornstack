package service

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/7innng/mornstack/internal/model"
	"github.com/7innng/mornstack/internal/planner"
)

type streamProgressEngine struct {
	fakeEngine
	runWithProgress func(context.Context, planner.Request, planner.StreamReport) (model.Plan, model.Usage, error)
}

func (e streamProgressEngine) RunWithProgress(ctx context.Context, _ model.Settings, req planner.Request, report planner.StreamReport) (model.Plan, model.Usage, error) {
	return e.runWithProgress(ctx, req, report)
}

func TestPlanningStreamsDetailedStepsAndQueueActivity(t *testing.T) {
	fixture, cleanup, err := planner.AcceptanceFixture()
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()

	var mu sync.Mutex
	var progressEvents []model.Progress
	var queueEvents []model.QueueSnapshot
	doneCh := make(chan struct{}, 1)

	engine := streamProgressEngine{
		runWithProgress: func(_ context.Context, req planner.Request, report planner.StreamReport) (model.Plan, model.Usage, error) {
			report(planner.StreamUpdate{
				Stage:     "readingProject",
				Detail:    "检索「运费」 · web/src",
				StepID:    "cmd_1",
				StepKind:  "search",
				StepDone:  false,
				StepCount: 1,
				FilesRead: 0,
			})
			report(planner.StreamUpdate{
				Stage:     "readingProject",
				Detail:    "查看 ProcurementDocumentSheet.tsx (L700-780)",
				StepID:    "cmd_2",
				StepKind:  "read",
				StepDone:  false,
				StepCount: 2,
				FilesRead: 1,
			})
			report(planner.StreamUpdate{
				Stage:     "thinking",
				Detail:    "核对询价单含税含运费合计口径",
				StepID:    "rsn_1",
				StepKind:  "think",
				StepDone:  true,
				StepCount: 3,
				FilesRead: 1,
			})
			report(planner.StreamUpdate{
				Stage:     "generating",
				Detail:    "正在输出结构化任务与执行 Prompt",
				StepID:    "msg_1",
				StepKind:  "generate",
				StepDone:  false,
				StepCount: 3,
				FilesRead: 1,
			})
			return model.Plan{
				ProjectSummary: "测试项目摘要",
				Questions:      []model.Question{},
				Tasks: []model.Task{
					{
						ID:            "t1",
						Title:         "补充询价单运费合计",
						Prompt:        "在 ProcurementDocumentSheet.tsx 中补充含税含运费定标合计。",
						SourceIDs:     []string{req.Todos[0].ID},
						ImageIDs:      []string{},
						DependencyIDs: []string{},
						Evidence:      []model.Evidence{{Path: "web/src/components/ProcurementDocumentSheet.tsx", Line: 734, Note: "询价单摘要"}},
					},
				},
				Dispositions: []model.Disposition{
					{TodoID: req.Todos[0].ID, TaskIDs: []string{"t1"}, QuestionIDs: []string{}},
				},
			}, model.Usage{InputTokens: 1200, OutputTokens: 320}, nil
		},
	}

	s, err := New(Options{
		DataDir:           t.TempDir(),
		Planner:           engine,
		SchedulerInterval: time.Hour,
		Emit: func(topic string, payload any) {
			mu.Lock()
			defer mu.Unlock()
			switch topic {
			case PlanProgress:
				if p, ok := payload.(model.Progress); ok {
					progressEvents = append(progressEvents, p)
				}
			case QueueUpdated:
				if q, ok := payload.(model.QueueSnapshot); ok {
					queueEvents = append(queueEvents, q)
				}
			case PlanCompleted:
				select {
				case doneCh <- struct{}{}:
				default:
				}
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })

	project, err := s.CreateProject(model.ProjectInput{Name: "Fixture", Path: fixture.Project.Path})
	if err != nil {
		t.Fatal(err)
	}
	enable(t, s, false)
	date := "2026-12-01"
	if _, err := s.AddTodo(model.AddTodoInput{
		ProjectID:  project.ID,
		TargetDate: date,
		Text:       "检查询价单运费合计展示",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RunBatchPlan(t.Context(), project.ID, date); err != nil {
		t.Fatal(err)
	}

	select {
	case <-doneCh:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for plan completion")
	}

	mu.Lock()
	defer mu.Unlock()

	var sawGenerating bool
	var sawAutoCompletedPrior bool
	for _, p := range progressEvents {
		if p.Stage == "generating" && p.StepCount == 3 && p.FilesRead == 1 {
			sawGenerating = true
		}
		for _, step := range p.Steps {
			if step.ID == "cmd_1" && step.Done {
				sawAutoCompletedPrior = true
			}
		}
	}
	if !sawGenerating {
		t.Fatalf("expected generating progress event with stepCount=3 filesRead=1, got %+v", progressEvents)
	}
	if !sawAutoCompletedPrior {
		t.Fatalf("expected cmd_1 to be auto-marked done when cmd_2 started, got %+v", progressEvents)
	}

	var sawQueueDetail bool
	for _, q := range queueEvents {
		if q.Active != nil && q.Active.Detail == "查看 ProcurementDocumentSheet.tsx (L700-780)" && q.Active.StepCount == 2 {
			sawQueueDetail = true
			break
		}
	}
	if !sawQueueDetail {
		t.Fatalf("expected queue:updated active item to carry live detail and stepCount, got %+v", queueEvents)
	}
}
