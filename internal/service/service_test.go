package service

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/7innng/mornstack/internal/model"
	"github.com/7innng/mornstack/internal/planner"
)

type fakeEngine struct {
	run func(context.Context, planner.Request, planner.Report) (model.Plan, model.Usage, error)
}

func (f fakeEngine) Run(ctx context.Context, _ model.Settings, req planner.Request, report planner.Report) (model.Plan, model.Usage, error) {
	return f.run(ctx, req, report)
}
func (fakeEngine) DetectCodex(context.Context, string) (model.Runtime, error) {
	return model.Runtime{Path: "/fixture/codex", Version: "test"}, nil
}
func (fakeEngine) DetectMagpie(context.Context) (model.Gateway, error) {
	return model.Gateway{BaseURL: "http://127.0.0.1:3425/v1", Models: []string{"gpt-fixture"}}, nil
}
func (fakeEngine) StartLogin(_ context.Context, _ model.Settings, report func(model.LoginStatus)) (model.LoginStatus, error) {
	report(model.LoginStatus{State: "waitingForBrowser"})
	return model.LoginStatus{State: "signedIn"}, nil
}
func (fakeEngine) TestConnection(context.Context, model.Settings, planner.Report) (model.Runtime, error) {
	return model.Runtime{Path: "/fixture/codex", Version: "test"}, nil
}

type observedEvent struct {
	topic   string
	payload any
}

func terminal(t *testing.T, events <-chan observedEvent, runID string) observedEvent {
	t.Helper()
	timer := time.NewTimer(4 * time.Second)
	defer timer.Stop()
	for {
		select {
		case e := <-events:
			switch p := e.payload.(type) {
			case model.Completion:
				if runID == "" || runID == p.Run.ID {
					return e
				}
			case model.PlanRun:
				if runID == "" || runID == p.ID {
					return e
				}
			}
		case <-timer.C:
			t.Fatalf("did not observe terminal state for run %s", runID)
		}
	}
}

func enable(t *testing.T, s *Service, nightly bool) {
	t.Helper()
	settings, err := s.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.ConsentGranted, settings.NightlyEnabled = true, nightly
	if _, err := s.UpdateSettings(model.SettingsInput{Settings: settings, ConfirmDataTransfer: true}); err != nil {
		t.Fatal(err)
	}
}

func TestFacadePlansWholeBatchAndPreservesPreviousOnFailure(t *testing.T) {
	fixture, cleanup, err := planner.AcceptanceFixture()
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	events := make(chan observedEvent, 64)
	var attempts atomic.Int32
	engine := fakeEngine{run: func(_ context.Context, req planner.Request, report planner.Report) (model.Plan, model.Usage, error) {
		report("readingProject", model.Usage{})
		if attempts.Add(1) == 1 {
			return syntheticPlan(req)
		}
		return model.Plan{}, model.Usage{}, errors.New("raw tool output must never leave the runner")
	}}
	s, err := New(Options{
		DataDir: t.TempDir(), Planner: engine, SchedulerInterval: time.Hour,
		Emit: func(topic string, payload any) { events <- observedEvent{topic, payload} },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	project, err := s.CreateProject(model.ProjectInput{Name: "Fixture", Path: fixture.Project.Path})
	if err != nil {
		t.Fatal(err)
	}
	date := "2026-12-01"
	_, err = s.RunBatchPlan(t.Context(), project.ID, date)
	if model.PublicError(err).Code != model.ConsentRequired {
		t.Fatalf("expected consent gate, got %v", err)
	}
	enable(t, s, false)
	var items []model.TodoItem
	for i, source := range fixture.Todos {
		input := model.AddTodoInput{ProjectID: project.ID, TargetDate: date, Text: source.Text}
		for _, ref := range source.Images {
			path := fixture.ImagePaths[ref.ID]
			attachment := model.ImageInput{Path: path}
			if i == 1 {
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				attachment = model.ImageInput{Base64: "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)}
			}
			input.Images = append(input.Images, attachment)
		}
		item, err := s.AddTodo(input)
		if err != nil {
			t.Fatal(err)
		}
		items = append(items, item)
	}
	run, err := s.RunBatchPlan(t.Context(), project.ID, date)
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := s.RunBatchPlan(t.Context(), project.ID, date)
	if err != nil || duplicate.ID != run.ID || run.InputRevision != 3 {
		t.Fatalf("expected same run with revision 3: %+v %+v %v", run, duplicate, err)
	}
	completed := terminal(t, events, run.ID)
	if completed.topic != PlanCompleted {
		t.Fatalf("unexpected terminal event: %+v", completed)
	}
	batch := completed.payload.(model.Completion).Batch
	if len(batch.Plan.Tasks) != 3 || len(batch.ReadyTaskIDs) != 2 || !batch.Plan.Tasks[0].Blocked || len(batch.SourceImages) != 2 {
		t.Fatalf("wrong plan grouping or blocked queue: %+v", batch)
	}
	if task, err := s.SetTaskDone(batch.ReadyTaskIDs[0], true); err != nil || !task.Done || task.DoneOrder != 1 {
		t.Fatalf("cannot complete a ready task: %+v %v", task, err)
	}
	if _, err := s.SetTaskDone(batch.Plan.Tasks[0].ID, true); model.PublicError(err).Code != model.Conflict {
		t.Fatalf("blocked task entered completion path: %v", err)
	}
	if _, err := s.GetImage(items[0].Images[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteTodo(items[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetImage(items[0].Images[0].ID); err != nil {
		t.Fatalf("published plan should retain its screenshot: %v", err)
	}
	unchanged, err := s.RunBatchPlan(t.Context(), project.ID, date)
	if err != nil || unchanged.ID != run.ID {
		t.Fatalf("removing processed material requeued the plan: %+v %v", unchanged, err)
	}
	capture(t, s, project.ID, date, "new material")
	second, err := s.RunBatchPlan(t.Context(), project.ID, date)
	if err != nil {
		t.Fatal(err)
	}
	event := terminal(t, events, second.ID)
	failed := event.payload.(model.PlanRun)
	if failed.State != model.Failed || failed.Error.Code != model.Internal || strings.Contains(failed.Error.Message, "raw tool output") {
		t.Fatalf("unexpected failure event: %+v", failed)
	}
	latest, err := s.GetLatestBatch(project.ID, date)
	if err != nil || latest == nil || latest.RunID != run.ID || !latest.Plan.Tasks[1].Done || attempts.Load() != 2 {
		t.Fatalf("previous plan was not preserved: %+v %v", latest, err)
	}
}

func TestTaskDoneOrderPersistsAcrossReloadRecompleteAndBlockedRejection(t *testing.T) {
	fixture, cleanup, err := planner.AcceptanceFixture()
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()

	events := make(chan observedEvent, 64)
	var pass atomic.Int32
	engine := fakeEngine{run: func(_ context.Context, req planner.Request, _ planner.Report) (model.Plan, model.Usage, error) {
		n := pass.Add(1)
		if n == 1 {
			todoID := req.Todos[0].ID
			return model.Plan{
				ProjectSummary: "Completion order regression batch",
				Tasks: []model.Task{
					{ID: "t1", Title: "任务 1", Prompt: "p1", SourceIDs: []string{todoID}, ImageIDs: []string{}, DependencyIDs: []string{}, Evidence: []model.Evidence{}},
					{ID: "t2", Title: "任务 2", Prompt: "p2", SourceIDs: []string{todoID}, ImageIDs: []string{}, DependencyIDs: []string{}, Evidence: []model.Evidence{}},
					{ID: "t3", Title: "任务 3", Prompt: "p3", SourceIDs: []string{todoID}, ImageIDs: []string{}, DependencyIDs: []string{}, Evidence: []model.Evidence{}},
					{ID: "t4", Title: "任务 4", Prompt: "p4", SourceIDs: []string{todoID}, ImageIDs: []string{}, DependencyIDs: []string{}, Evidence: []model.Evidence{}},
					{ID: "blk", Title: "阻塞任务", Prompt: "pb", SourceIDs: []string{todoID}, ImageIDs: []string{}, DependencyIDs: []string{}, Evidence: []model.Evidence{}},
				},
				Questions: []model.Question{
					{ID: "q1", Question: "待澄清问题？", SourceIDs: []string{todoID}, BlockedTaskIDs: []string{"blk"}},
				},
				Dispositions: []model.Disposition{
					{TodoID: todoID, TaskIDs: []string{"t1", "t2", "t3", "t4", "blk"}, QuestionIDs: []string{"q1"}},
				},
			}, model.Usage{}, nil
		}
		// Incremental pass: adds one new task while existing completed tasks survive topo sort.
		todoID := req.Todos[0].ID
		return model.Plan{
			ProjectSummary: "Incremental pass preserves doneOrder",
			Tasks: []model.Task{
				{ID: "t5", Title: "增量新任务", Prompt: "p5", SourceIDs: []string{todoID}, ImageIDs: []string{}, DependencyIDs: []string{}, Evidence: []model.Evidence{}},
			},
			Questions: []model.Question{},
			Dispositions: []model.Disposition{
				{TodoID: todoID, TaskIDs: []string{"t5"}, QuestionIDs: []string{}},
			},
		}, model.Usage{}, nil
	}}

	s, err := New(Options{
		DataDir:           t.TempDir(),
		Planner:           engine,
		SchedulerInterval: time.Hour,
		Emit:              func(topic string, payload any) { events <- observedEvent{topic, payload} },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })

	project, err := s.CreateProject(model.ProjectInput{Name: "OrderProj", Path: fixture.Project.Path})
	if err != nil {
		t.Fatal(err)
	}
	enable(t, s, false)
	date := "2026-12-01"
	capture(t, s, project.ID, date, "batch seed")

	run1, err := s.RunBatchPlan(t.Context(), project.ID, date)
	if err != nil {
		t.Fatal(err)
	}
	if ev := terminal(t, events, run1.ID); ev.topic != PlanCompleted {
		t.Fatalf("expected PlanCompleted, got %+v", ev)
	}
	batch, err := s.GetLatestBatch(project.ID, date)
	if err != nil || batch == nil {
		t.Fatalf("load batch: %v", err)
	}
	idByTitle := make(map[string]string, len(batch.Plan.Tasks))
	for _, task := range batch.Plan.Tasks {
		idByTitle[task.Title] = task.ID
	}

	// Prepare two existing completed items first: t1 (order 1), t2 (order 2).
	t1, err := s.SetTaskDone(idByTitle["任务 1"], true)
	if err != nil || !t1.Done || t1.DoneOrder != 1 {
		t.Fatalf("t1 done = %+v, err = %v", t1, err)
	}
	t2, err := s.SetTaskDone(idByTitle["任务 2"], true)
	if err != nil || !t2.Done || t2.DoneOrder != 2 {
		t.Fatalf("t2 done = %+v, err = %v", t2, err)
	}

	// Complete remaining ready items out of original plan order: t4 then t3.
	t4, err := s.SetTaskDone(idByTitle["任务 4"], true)
	if err != nil || !t4.Done || t4.DoneOrder != 3 {
		t.Fatalf("t4 done = %+v, err = %v", t4, err)
	}
	t3, err := s.SetTaskDone(idByTitle["任务 3"], true)
	if err != nil || !t3.Done || t3.DoneOrder != 4 {
		t.Fatalf("t3 done = %+v, err = %v", t3, err)
	}

	// Duplicate save of an already-completed task preserves its existing doneOrder.
	t4Repeat, err := s.SetTaskDone(idByTitle["任务 4"], true)
	if err != nil || !t4Repeat.Done || t4Repeat.DoneOrder != 3 {
		t.Fatalf("repeat save altered doneOrder: %+v %v", t4Repeat, err)
	}

	// Blocked task is still rejected by backend.
	if _, err := s.SetTaskDone(idByTitle["阻塞任务"], true); model.PublicError(err).Code != model.Conflict {
		t.Fatalf("expected conflict for blocked task, got %v", err)
	}

	// Reload from SQLite and verify exact doneOrder values persist.
	reloaded, err := s.GetLatestBatch(project.ID, date)
	if err != nil || reloaded == nil {
		t.Fatalf("reload batch: %v", err)
	}
	orderByTitle := func(b *model.Batch) map[string]int {
		m := make(map[string]int, len(b.Plan.Tasks))
		for _, task := range b.Plan.Tasks {
			m[task.Title] = task.DoneOrder
		}
		return m
	}
	got := orderByTitle(reloaded)
	if got["任务 1"] != 1 || got["任务 2"] != 2 || got["任务 4"] != 3 || got["任务 3"] != 4 || got["阻塞任务"] != 0 {
		t.Fatalf("unexpected reloaded doneOrder map: %+v", got)
	}

	// Unchecking clears doneOrder; completing again moves it to the end (order 5).
	t1Undone, err := s.SetTaskDone(idByTitle["任务 1"], false)
	if err != nil || t1Undone.Done || t1Undone.DoneOrder != 0 {
		t.Fatalf("uncheck did not clear doneOrder: %+v %v", t1Undone, err)
	}
	t1Redone, err := s.SetTaskDone(idByTitle["任务 1"], true)
	if err != nil || !t1Redone.Done || t1Redone.DoneOrder != 5 {
		t.Fatalf("re-complete did not append to end: %+v %v", t1Redone, err)
	}

	// Incremental publish re-runs topo sort on plan.tasks without losing doneOrder.
	capture(t, s, project.ID, date, "incremental material")
	run2, err := s.RunBatchPlan(t.Context(), project.ID, date)
	if err != nil {
		t.Fatal(err)
	}
	if ev := terminal(t, events, run2.ID); ev.topic != PlanCompleted {
		t.Fatalf("expected incremental PlanCompleted, got %+v", ev)
	}
	afterInc, err := s.GetLatestBatch(project.ID, date)
	if err != nil || afterInc == nil {
		t.Fatalf("reload after incremental: %v", err)
	}
	gotInc := orderByTitle(afterInc)
	if gotInc["任务 2"] != 2 || gotInc["任务 4"] != 3 || gotInc["任务 3"] != 4 || gotInc["任务 1"] != 5 {
		t.Fatalf("incremental publish lost doneOrder: %+v", gotInc)
	}
}

func syntheticPlan(req planner.Request) (model.Plan, model.Usage, error) {
	prompt, images, err := planner.BuildPrompt(req)
	if err != nil {
		return model.Plan{}, model.Usage{}, err
	}
	if len(req.Todos) != 3 || len(images) != 2 ||
		!strings.Contains(prompt, `"imageNumber":1`) || !strings.Contains(prompt, `"imageNumber":2`) {
		return model.Plan{}, model.Usage{}, errors.New("mock did not receive the whole batch")
	}
	a, b, c := req.Todos[0].ID, req.Todos[1].ID, req.Todos[2].ID
	imagesForClear := []string{req.Todos[0].Images[0].ID, req.Todos[1].Images[0].ID}
	plan := model.Plan{ProjectSummary: "One filter component; export format unknown.",
		Tasks: []model.Task{
			{ID: "test", Title: "Test Clear", Prompt: "Add interaction tests.", SourceIDs: []string{c}, ImageIDs: []string{}, DependencyIDs: []string{"clear"}, Evidence: []model.Evidence{}},
			{ID: "export", Title: "Export", Prompt: "Implement the chosen export format.", SourceIDs: []string{c}, ImageIDs: []string{}, DependencyIDs: []string{}, Evidence: []model.Evidence{}},
			{ID: "clear", Title: "Clear and focus", Prompt: "Implement query reset and focus together.", SourceIDs: []string{a, b}, ImageIDs: imagesForClear, DependencyIDs: []string{}, Evidence: []model.Evidence{}},
		},
		Questions: []model.Question{{ID: "format", Question: "Which export format?", SourceIDs: []string{c}, BlockedTaskIDs: []string{"export"}}},
		Dispositions: []model.Disposition{
			{TodoID: a, TaskIDs: []string{"clear"}, QuestionIDs: []string{}},
			{TodoID: b, TaskIDs: []string{"clear"}, QuestionIDs: []string{}},
			{TodoID: c, TaskIDs: []string{"test", "export"}, QuestionIDs: []string{"format"}},
		},
	}
	return plan, model.Usage{InputTokens: 10, OutputTokens: 6}, nil
}

func TestNightlyRestartUsesOriginalDateAndSharesManualClaim(t *testing.T) {
	zone := time.FixedZone("UTC+8", 8*3600)
	var unix atomic.Int64
	setTime := func(day, hour int) { unix.Store(time.Date(2026, 12, day, hour, 0, 0, 0, zone).Unix()) }
	setTime(1, 22)
	now := func() time.Time { return time.Unix(unix.Load(), 0).In(zone) }
	events := make(chan observedEvent, 64)
	started := make(chan planner.Request, 8)
	dir := t.TempDir()
	projectPath := t.TempDir()
	engine := fakeEngine{run: func(ctx context.Context, req planner.Request, _ planner.Report) (model.Plan, model.Usage, error) {
		started <- req
		<-ctx.Done()
		return model.Plan{}, model.Usage{}, ctx.Err()
	}}
	options := Options{
		DataDir: dir, Planner: engine, Now: now, SchedulerInterval: time.Hour,
		Emit: func(topic string, payload any) { events <- observedEvent{topic, payload} },
	}
	s, err := New(options)
	if err != nil {
		t.Fatal(err)
	}
	project, err := s.CreateProject(model.ProjectInput{Name: "Fixture", Path: projectPath})
	if err != nil {
		t.Fatal(err)
	}
	enable(t, s, true)
	first, err := s.AddTodo(model.AddTodoInput{ProjectID: project.ID, DateChoice: model.Tomorrow, Text: "Synthetic task"})
	if err != nil || first.TargetDate != "2026-12-02" {
		t.Fatalf("capture lost date: %+v %v", first, err)
	}
	if _, err := s.AddTodo(model.AddTodoInput{ProjectID: project.ID, TargetDate: "2026-12-03", Text: "Must not run after midnight"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	setTime(2, 1)
	s, err = New(options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	select {
	case req := <-started:
		if req.TargetDate != first.TargetDate || len(req.Todos) != 1 || req.Todos[0].ID != first.ID {
			t.Fatalf("wrong catch-up snapshot: %+v", req)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("no catch-up after restart")
	}
	manual, err := s.RunBatchPlan(t.Context(), project.ID, first.TargetDate)
	if err != nil || manual.Trigger != model.Nightly {
		t.Fatalf("manual did not dedupe against nightly: %+v %v", manual, err)
	}
	if _, err := s.StartCodexLogin(t.Context()); model.PublicError(err).Code != model.Conflict {
		t.Fatalf("sign-in must not overlap an active planner: %v", err)
	}
	if _, err := s.TestPlannerConnection(t.Context()); model.PublicError(err).Code != model.Conflict {
		t.Fatalf("connection test must not overlap an active planner: %v", err)
	}
	if err := s.CancelRun(manual.ID); err != nil {
		t.Fatal(err)
	}
	if event := terminal(t, events, manual.ID); event.payload.(model.PlanRun).State != model.Cancelled {
		t.Fatalf("unexpected cancellation state: %+v", event)
	}
	if _, err := s.UpdateTodo(first.ID, model.UpdateTodoInput{Text: "edit after dispatch"}); err != nil {
		t.Fatal(err)
	}
	s.tick(t.Context())
	runs, err := s.ListRecentRuns(project.ID)
	if err != nil || len(runs) != 1 {
		t.Fatalf("a second nightly run was created for the same slot: %v %v", runs, err)
	}
}

func TestConsentIsScopedToConnection(t *testing.T) {
	s, err := New(Options{DataDir: t.TempDir(), Planner: fakeEngine{}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	settings, err := s.GetSettings()
	if err != nil || !settings.NightlyEnabled || !settings.AutoPlanTodayEnabled || settings.ConsentGranted || settings.NightlyTime != "23:00" || settings.ConnectionMode != model.Direct {
		t.Fatalf("wrong defaults: %+v %v", settings, err)
	}
	enable(t, s, false)
	settings, err = s.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.ConnectionMode, settings.Model = model.Magpie, "gpt-fixture"
	if _, err := s.UpdateSettings(model.SettingsInput{Settings: settings}); model.PublicError(err).Code != model.ConsentRequired {
		t.Fatalf("old consent transferred to new connection: %v", err)
	}
	if _, err := s.UpdateSettings(model.SettingsInput{Settings: settings, ConfirmDataTransfer: true}); err != nil {
		t.Fatal(err)
	}
}

func TestCustomDatabasePath(t *testing.T) {
	db := filepath.Join(t.TempDir(), "custom.db")
	s, err := New(Options{DatabasePath: db, Planner: fakeEngine{}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := os.Stat(db); err != nil {
		t.Fatal(err)
	}
}
