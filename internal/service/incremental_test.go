package service

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/7innng/mornstack/internal/model"
	"github.com/7innng/mornstack/internal/planner"
)

func TestIncrementalPlanningKeepsLocalBatchState(t *testing.T) {
	const date = "2026-12-01"
	var attempts atomic.Int32
	requests := make(chan planner.Request, 3)
	engine := fakeEngine{run: func(_ context.Context, req planner.Request, _ planner.Report) (model.Plan, model.Usage, error) {
		requests <- req
		result := model.Plan{ProjectSummary: "Report", Questions: []model.Question{}, Tasks: []model.Task{}, Dispositions: []model.Disposition{}}
		for i, item := range req.Todos {
			taskID := string(rune('a' + i))
			task := model.Task{ID: taskID, Title: item.Text, Prompt: "Implement " + item.Text,
				SourceIDs: []string{item.ID}, ImageIDs: []string{}, DependencyIDs: []string{}, Evidence: []model.Evidence{}}
			disposition := model.Disposition{TodoID: item.ID, TaskIDs: []string{taskID}, QuestionIDs: []string{}}
			if item.Text == "Export" {
				result.Questions = append(result.Questions, model.Question{
					ID: "format", Question: "导出格式？", SourceIDs: []string{item.ID}, BlockedTaskIDs: []string{taskID},
				})
				disposition.QuestionIDs = []string{"format"}
			}
			if item.Text == "Supplement export" {
				for _, old := range req.CarriedTasks {
					if old.Title == "Export" {
						task.ReplacesCarriedIDs = []string{old.ID}
					}
				}
			}
			result.Tasks = append(result.Tasks, task)
			result.Dispositions = append(result.Dispositions, disposition)
		}
		attempts.Add(1)
		return result, model.Usage{}, nil
	}}
	s, events := inboxService(t, engine, func() time.Time {
		return time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	})
	enable(t, s, false)
	project := project(t, s, "Report")
	capture(t, s, project.ID, date, "Export")
	dropped := capture(t, s, project.ID, date, "Drop")
	capture(t, s, project.ID, date, "Done")
	plan := func() model.Batch {
		t.Helper()
		run, err := s.RunBatchPlan(t.Context(), project.ID, date)
		if err != nil {
			t.Fatal(err)
		}
		event := terminal(t, events, run.ID)
		result, ok := event.payload.(model.Completion)
		if !ok {
			t.Fatalf("expected successful plan, got %+v", event)
		}
		return result.Batch
	}
	initial := plan()
	<-requests
	var dropID, doneID, exportID string
	for _, task := range initial.Plan.Tasks {
		switch task.Title {
		case "Drop":
			dropID = task.ID
		case "Done":
			doneID = task.ID
		case "Export":
			exportID = task.ID
		}
	}
	if _, err := s.AnswerQuestion(initial.Plan.Questions[0].ID, model.AnswerQuestionInput{Answer: "CSV",
		Images: []model.ImageInput{{Base64: testColorPNG(4, 50, 180)}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeleteTask(dropID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteTodo(dropped.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetTaskDone(doneID, true); err != nil {
		t.Fatal(err)
	}
	unchanged, err := s.GetLatestBatch(project.ID, date)
	if err != nil || unchanged.CurrentInputRevision != unchanged.InputRevision || attempts.Load() != 1 {
		t.Fatalf("local edits dirtied the plan: %+v %v", unchanged, err)
	}
	newTodo := capture(t, s, project.ID, date, "New task")
	next := plan()
	send := <-requests
	if len(send.Todos) != 1 || send.Todos[0].ID != newTodo.ID || len(send.ImagePaths) != 0 {
		t.Fatalf("normal increment resent old material or images: %+v", send)
	}
	hasExisting := func(id string, test func(model.Task) bool) bool {
		return slices.ContainsFunc(next.Plan.Tasks, func(task model.Task) bool { return task.ID == id && test(task) })
	}
	if len(next.Plan.Tasks) != 3 || !hasExisting(doneID, func(t model.Task) bool { return t.Done }) ||
		!hasExisting(exportID, func(t model.Task) bool {
			return !t.Blocked && strings.Contains(t.Prompt, "答：CSV") && len(t.ImageIDs) == 1
		}) {
		t.Fatalf("frozen local state drifted: %+v", next.Plan)
	}

	item, err := s.UpdateTodo(newTodo.ID, model.UpdateTodoInput{Text: "Supplement export"})
	if err != nil {
		t.Fatal(err)
	}
	updated := plan()
	if req := <-requests; len(req.Todos) != 1 || req.Todos[0].ID != item.ID {
		t.Fatalf("edited material was not treated as an increment: %+v", req.Todos)
	}
	if !slices.ContainsFunc(updated.Plan.Tasks, func(task model.Task) bool {
		return task.Title == "Supplement export" && !strings.Contains(task.Prompt, "答：CSV") && len(task.ImageIDs) == 0
	}) || len(updated.Plan.Questions) != 0 || slices.ContainsFunc(updated.Plan.Tasks, func(task model.Task) bool { return task.ID == dropID || task.ID == exportID }) {
		t.Fatalf("regenerated task inherited prior-version state: %+v", updated.Plan)
	}
}

func TestOrphanAnswerOnlyGeneratesOnManualRequest(t *testing.T) {
	const date = "2026-12-01"
	var attempts atomic.Int32
	received := make(chan planner.Request, 2)
	engine := fakeEngine{run: func(_ context.Context, req planner.Request, _ planner.Report) (model.Plan, model.Usage, error) {
		received <- req
		if attempts.Add(1) == 1 {
			todoID := req.Todos[0].ID
			return model.Plan{
				ProjectSummary: "Missing requirement", Tasks: []model.Task{},
				Questions:    []model.Question{{ID: "question", Question: "格式？", SourceIDs: []string{todoID}, BlockedTaskIDs: []string{}}},
				Dispositions: []model.Disposition{{TodoID: todoID, TaskIDs: []string{}, QuestionIDs: []string{"question"}}},
			}, model.Usage{}, nil
		}
		return jobPlan(req), model.Usage{}, nil
	}}
	s, events := inboxService(t, engine, func() time.Time {
		return time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	})
	enable(t, s, false)
	p := project(t, s, "Export")
	source := capture(t, s, p.ID, date, "Add exports")
	first, err := s.RunBatchPlan(t.Context(), p.ID, date)
	if err != nil {
		t.Fatal(err)
	}
	old := terminal(t, events, first.ID).payload.(model.Completion).Batch
	<-received
	before, err := s.GetQueueSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	q := old.Plan.Questions[0]
	answered, err := s.AnswerQuestion(q.ID, model.AnswerQuestionInput{Answer: "CSV",
		Images: []model.ImageInput{{Base64: testColorPNG(220, 20, 2)}}})
	if err != nil || answered.CurrentInputRevision != old.InputRevision || attempts.Load() != 1 {
		t.Fatalf("saving an orphan answer started or dirtied a plan: %+v %v", answered, err)
	}
	after, err := s.GetQueueSnapshot()
	if err != nil || len(before.Items) != len(after.Items) {
		t.Fatalf("saving an orphan answer changed the automatic queue: %+v %v", after, err)
	}
	generate, err := s.RunBatchPlan(t.Context(), p.ID, date)
	if err != nil || generate.ID == first.ID {
		t.Fatalf("explicit generation did not claim a run: %+v %v", generate, err)
	}
	batch := terminal(t, events, generate.ID).payload.(model.Completion).Batch
	request := <-received
	task := batch.Plan.Tasks[0]
	if len(request.Todos) != 1 || !strings.Contains(request.Todos[0].Text, "答：CSV") ||
		len(batch.Plan.Questions) != 0 || len(task.ImageIDs) != 1 || !slices.Contains(task.SourceIDs, source.ID) {
		t.Fatalf("generated task did not consume the answered question and screenshot: %+v", batch)
	}
}

func TestLocalNameRoutingAndTodayCapturePathsShareDelay(t *testing.T) {
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	var offset atomic.Int64
	now := func() time.Time { return base.Add(time.Duration(offset.Load()) * time.Second) }
	var routes atomic.Int32
	published := make(chan planner.Request, 2)
	engine := inboxPlanner{
		fakeEngine: fakeEngine{run: func(_ context.Context, req planner.Request, _ planner.Report) (model.Plan, model.Usage, error) {
			published <- req
			return jobPlan(req), model.Usage{}, nil
		}},
		route: func(_ context.Context, _ planner.RoutingRequest) (model.RouteDecision, error) {
			routes.Add(1)
			return manualChoice("No unique project"), nil
		},
	}
	s, events := inboxService(t, engine, now)
	p := project(t, s, "Alpha")
	project(t, s, "Beta")
	if _, err := s.UpdateProjectHints(p.ID, model.ProjectHintsInput{Aliases: []string{"内部后台"}}); err != nil {
		t.Fatal(err)
	}
	enable(t, s, false)
	today := base.Format(model.DateLayout)
	tomorrow := base.AddDate(0, 0, 1).Format(model.DateLayout)
	one := capture(t, s, p.ID, today, "selected manually")
	offset.Store(5)
	alias := capture(t, s, "", today, "请修内部后台的导出")
	if alias.AssignmentStatus != model.AutoAssigned || alias.ProjectID != p.ID {
		t.Fatalf("unique alias did not route locally: %+v", alias)
	}
	offset.Store(10)
	ambiguous := capture(t, s, "", today, "Alpha and Beta")
	if got := routed(t, events, ambiguous.ID); got.AssignmentStatus != model.NeedsConfirmation || routes.Load() != 1 {
		t.Fatalf("ambiguous names did not go to the model: %+v", got)
	}
	if _, err := s.AssignTodoProject(ambiguous.ID, p.ID, ""); err != nil {
		t.Fatal(err)
	}
	offset.Store(15)
	moving := capture(t, s, p.ID, tomorrow, "move me to today")
	if _, err := s.MoveTodoDate(moving.ID, model.MoveTodoInput{TargetDate: today}); err != nil {
		t.Fatal(err)
	}
	offset.Store(20)
	if _, err := s.UpdateTodo(one.ID, model.UpdateTodoInput{Text: "edited today"}); err != nil {
		t.Fatal(err)
	}
	offset.Store(59)
	entries, err := s.store.ListTodayDispatches(t.Context())
	if err != nil || len(entries) != 1 || entries[0].Due != base.Add(60*time.Second).UnixNano() {
		t.Fatalf("paths did not share one delay: %+v %v", entries, err)
	}
	offset.Store(60)
	s.signalWork()
	completion := awaitEvent(t, events, PlanCompleted, func(value model.Completion) bool { return value.Run.ProjectID == p.ID })
	if request := <-published; len(request.Todos) != 4 || request.TargetDate != today || completion.Run.Trigger != model.AutoToday {
		t.Fatalf("unexpected delayed plan: %+v", request)
	}
}
