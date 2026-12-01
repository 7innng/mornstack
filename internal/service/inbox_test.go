package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/7innng/mornstack/internal/model"
	"github.com/7innng/mornstack/internal/planner"
)

type inboxPlanner struct {
	fakeEngine
	route   func(context.Context, planner.RoutingRequest) (model.RouteDecision, error)
	profile func(context.Context, model.Project) (model.ProfileContent, error)
}

func (p inboxPlanner) RouteTodo(ctx context.Context, _ model.Settings, req planner.RoutingRequest) (model.RouteDecision, error) {
	if p.route == nil {
		return model.RouteDecision{}, errors.New("test routing is not configured")
	}
	return p.route(ctx, req)
}

func (p inboxPlanner) ProfileProject(ctx context.Context, _ model.Settings, project model.Project) (model.ProfileContent, error) {
	if p.profile == nil {
		return fixtureProfile(), nil
	}
	return p.profile(ctx, project)
}

func fixtureProfile() model.ProfileContent {
	return model.ProfileContent{Summary: "文档系统", TechStack: []string{"Go"}, Modules: []model.ProfileModule{},
		UIKeywords: []string{"待我审批", "Documents"}}
}

func awaitEvent[T any](t *testing.T, events <-chan observedEvent, topic string, match func(T) bool) T {
	t.Helper()
	selectCtx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	for {
		select {
		case e := <-events:
			if e.topic != topic {
				continue
			}
			if value, ok := e.payload.(T); ok && match(value) {
				return value
			}
		case <-selectCtx.Done():
			t.Fatalf("missing %s event", topic)
		}
	}
}

func inboxService(t *testing.T, engine Planner, now func() time.Time) (*Service, chan observedEvent) {
	t.Helper()
	events := make(chan observedEvent, 128)
	s, err := New(Options{DataDir: t.TempDir(), Planner: engine, Now: now, SchedulerInterval: time.Hour,
		Emit: func(topic string, payload any) { events <- observedEvent{topic, payload} }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, events
}

func project(t *testing.T, s *Service, name string) model.Project {
	t.Helper()
	p, err := s.CreateProject(model.ProjectInput{Name: name, Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func capture(t *testing.T, s *Service, project, date, text string, images ...model.ImageInput) model.TodoItem {
	t.Helper()
	todo, err := s.AddTodo(model.AddTodoInput{ProjectID: project, TargetDate: date, Text: text, Images: images})
	if err != nil {
		t.Fatal(err)
	}
	return todo
}

func routed(t *testing.T, events <-chan observedEvent, id string) model.TodoItem {
	t.Helper()
	return awaitEvent(t, events, TodoRouted, func(item model.TodoItem) bool {
		return item.ID == id && (item.AssignmentStatus == model.AutoAssigned || item.AssignmentStatus == model.NeedsConfirmation)
	})
}

func TestInboxRoutesZeroOneAndMultipleProjects(t *testing.T) {
	var calls atomic.Int32
	engine := inboxPlanner{route: func(_ context.Context, req planner.RoutingRequest) (model.RouteDecision, error) {
		calls.Add(1)
		if len(req.Profiles) != 2 {
			t.Errorf("expected both project contexts: %v", req.Profiles)
			return model.RouteDecision{}, errors.New("incorrect catalog")
		}
		if req.Todo.Text == "offline" {
			return model.RouteDecision{}, model.NewError(model.GatewayUnavailable, "Synthetic offline gateway.")
		}
		p := req.Profiles[0]
		confidence := 0.91
		if req.Todo.Text == "uncertain" {
			confidence = 0.6
		}
		return model.RouteDecision{Decision: "assign", ProjectID: p.ProjectID, Confidence: confidence, Reason: "UI labels",
			Candidates: []model.RouteCandidate{{ProjectID: p.ProjectID, Confidence: confidence, Reason: "Similar label"}}}, nil
	}}
	s, events := inboxService(t, engine, nil)
	date := "2026-12-01"

	noProject := capture(t, s, "", date, "no project")
	if noProject.AssignmentStatus != model.NeedsConfirmation {
		t.Fatalf("no-project route must be decided locally: %+v", noProject)
	}
	if got := routed(t, events, noProject.ID); got.AssignmentStatus != model.NeedsConfirmation || got.ProjectID != "" {
		t.Fatalf("no project should remain in the inbox: %+v", got)
	}

	p := project(t, s, "Alpha")
	single := capture(t, s, "", date, "single")
	if got := routed(t, events, single.ID); got.AssignmentStatus != model.AutoAssigned || got.ProjectID != p.ID ||
		len(got.RouteCandidates) != 1 || got.RouteCandidates[0].Confidence != 1 {
		t.Fatalf("single project should be assigned locally: %+v", got)
	}
	q := project(t, s, "Beta")
	noConsent := capture(t, s, "", date, "unauthorized")
	if got := routed(t, events, noConsent.ID); got.AssignmentStatus != model.NeedsConfirmation || calls.Load() != 0 {
		t.Fatalf("routing used a model without consent: %+v (%d calls)", got, calls.Load())
	}
	enable(t, s, false)
	high := capture(t, s, "", date, "certain")
	if got := routed(t, events, high.ID); got.ProjectID != p.ID || got.AssignmentStatus != model.AutoAssigned {
		t.Fatalf("high confidence did not auto-assign: %+v", got)
	}
	low := capture(t, s, "", date, "uncertain")
	if got := routed(t, events, low.ID); got.ProjectID != "" || got.AssignmentStatus != model.NeedsConfirmation ||
		len(got.RouteCandidates) != 1 || got.RouteCandidates[0].ProjectName != p.Name {
		t.Fatalf("ambiguous capture should retain its candidates: %+v", got)
	}
	offline := capture(t, s, "", date, "offline")
	if got := routed(t, events, offline.ID); got.ProjectID != "" || got.AssignmentStatus != model.NeedsConfirmation ||
		got.Text != "offline" || got.RouteReason == "" {
		t.Fatalf("connection failure lost or assigned the capture: %+v", got)
	}
	assigned, err := s.AssignTodoProject(high.ID, q.ID, "后台")
	if err != nil || assigned.ProjectID != q.ID || assigned.AssignmentStatus != model.AssignmentManual {
		t.Fatalf("manual correction did not apply: %+v %v", assigned, err)
	}
	profile, err := s.GetProjectProfile(q.ID)
	if err != nil || !slices.Contains(profile.Aliases, "后台") {
		t.Fatalf("correction did not save alias: %+v %v", profile, err)
	}
	for _, want := range []struct {
		id       string
		revision int64
	}{{p.ID, 3}, {q.ID, 1}} {
		snapshot, _, err := s.store.Claim(t.Context(), model.PlanRun{ID: id(), ProjectID: want.id, TargetDate: date, Trigger: model.Manual})
		if err != nil || snapshot.Run.InputRevision != want.revision {
			t.Fatalf("revision after moving projects = %d, want %d: %v", snapshot.Run.InputRevision, want.revision, err)
		}
	}
	all, err := s.ListTodosByDate(date, "")
	if err != nil || len(all) != 6 {
		t.Fatalf("unified inbox lost captures: %+v %v", all, err)
	}
	pending, err := s.ListNeedsConfirmationTodos()
	if err != nil || len(pending) != 4 || calls.Load() != 3 {
		t.Fatalf("unexpected confirmation queue or model calls: %+v %v", pending, err)
	}
}

func TestLateRoutingResultCannotUndoManualAssignment(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	engine := inboxPlanner{fakeEngine: fakeEngine{run: func(_ context.Context, req planner.Request, _ planner.Report) (model.Plan, model.Usage, error) {
		return jobPlan(req), model.Usage{}, nil
	}}, route: func(ctx context.Context, req planner.RoutingRequest) (model.RouteDecision, error) {
		close(started)
		select {
		case <-ctx.Done():
			return model.RouteDecision{}, ctx.Err()
		case <-release:
		}
		return model.RouteDecision{Decision: "assign", ProjectID: req.Profiles[0].ProjectID, Confidence: 1, Reason: "Exact match"}, nil
	}}
	s, events := inboxService(t, engine, nil)
	project(t, s, "A")
	b := project(t, s, "B")
	enable(t, s, false)
	todo := capture(t, s, "", "2026-12-01", "assign me")
	select {
	case <-started:
	case <-time.After(4 * time.Second):
		t.Fatal("routing did not start")
	}
	if _, err := s.AssignTodoProject(todo.ID, b.ID, ""); err != nil {
		t.Fatal(err)
	}
	close(release)
	run, err := s.RunBatchPlan(t.Context(), b.ID, todo.TargetDate)
	if err != nil {
		t.Fatal(err)
	}
	if event := terminal(t, events, run.ID); event.topic != PlanCompleted {
		t.Fatalf("manual input did not survive routing: %+v", event)
	}
	item, err := s.store.GetTodo(t.Context(), todo.ID)
	if err != nil || item.ProjectID != b.ID || item.AssignmentStatus != model.AssignmentManual {
		t.Fatalf("late route overwrote manual assignment: %+v %v", item, err)
	}
}

func TestProfileRefreshFailureKeepsLastGoodAndHints(t *testing.T) {
	var calls atomic.Int32
	engine := inboxPlanner{profile: func(_ context.Context, _ model.Project) (model.ProfileContent, error) {
		if calls.Add(1) == 1 {
			return fixtureProfile(), nil
		}
		return model.ProfileContent{}, errors.New("private tool output")
	}}
	s, events := inboxService(t, engine, nil)
	enable(t, s, false)
	p := project(t, s, "Docs")
	ready := awaitEvent(t, events, ProjectProfile, func(value model.ProjectProfileEvent) bool {
		return value.ProjectID == p.ID && value.Profile.Status == model.ProfileReady
	})
	if _, err := s.UpdateProjectHints(p.ID, model.ProjectHintsInput{Aliases: []string{"文档中心"}, Notes: "本地业务文档"}); err != nil {
		t.Fatal(err)
	}
	if pending, err := s.RefreshProjectProfile(t.Context(), p.ID); err != nil || pending.Status != model.ProfilePending {
		t.Fatalf("refresh: %+v %v", pending, err)
	}
	failed := awaitEvent(t, events, ProjectProfile, func(value model.ProjectProfileEvent) bool {
		return value.ProjectID == p.ID && value.Profile.Status == model.ProfileFailed
	})
	got := failed.Profile
	if got.Summary != ready.Profile.Summary || got.ProfiledAt == nil || !got.ProfiledAt.Equal(*ready.Profile.ProfiledAt) ||
		got.Error == nil || got.Error.Message == "private tool output" || !slices.Contains(got.Aliases, "文档中心") {
		t.Fatalf("failure erased data or exposed diagnostics: %+v", got)
	}
}

func jobPlan(req planner.Request) model.Plan {
	sources := make([]string, 0, len(req.Todos))
	images := make([]string, 0)
	dispositions := make([]model.Disposition, 0, len(req.Todos))
	for _, todo := range req.Todos {
		sources = append(sources, todo.ID)
		for _, image := range todo.Images {
			if !slices.Contains(images, image.ID) {
				images = append(images, image.ID)
			}
		}
		dispositions = append(dispositions, model.Disposition{TodoID: todo.ID, TaskIDs: []string{"work"}, QuestionIDs: []string{}})
	}
	return model.Plan{ProjectSummary: "Plan", Questions: []model.Question{}, Dispositions: dispositions, Tasks: []model.Task{
		{ID: "work", Title: "Do the work", Prompt: "Keep the context", SourceIDs: sources, ImageIDs: images, DependencyIDs: []string{}, Evidence: []model.Evidence{}},
	}}
}

func TestTodayDebounceAndDeferRetainsScreenshot(t *testing.T) {
	base := time.Date(2026, 12, 1, 11, 0, 0, 0, time.UTC)
	var offset atomic.Int64
	now := func() time.Time { return base.Add(time.Duration(offset.Load()) * time.Second) }
	published := make(chan planner.Request, 4)
	engine := fakeEngine{run: func(_ context.Context, req planner.Request, _ planner.Report) (model.Plan, model.Usage, error) {
		published <- req
		return jobPlan(req), model.Usage{}, nil
	}}
	s, events := inboxService(t, engine, now)
	p := project(t, s, "One")
	settings, err := s.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.ConsentGranted, settings.AutoPlanTodayEnabled = true, true
	if _, err := s.UpdateSettings(model.SettingsInput{Settings: settings, ConfirmDataTransfer: true}); err != nil {
		t.Fatal(err)
	}
	fixture, cleanup, err := planner.AcceptanceFixture()
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	var items []model.TodoItem
	for i := range 3 {
		offset.Store(int64(i * 5))
		var images []model.ImageInput
		if i == 0 {
			images = []model.ImageInput{{Path: fixture.ImagePaths["red-fixture"]}}
		}
		todo := capture(t, s, "", "2026-12-01", "capture", images...)
		items = append(items, routed(t, events, todo.ID))
	}
	offset.Store(54)
	s.signalWork()
	if runs, err := s.ListRecentRuns(p.ID); err != nil || len(runs) != 0 {
		t.Fatalf("debounce was not reset by the third capture: %+v %v", runs, err)
	}
	offset.Store(55)
	s.signalWork()
	result := awaitEvent(t, events, PlanCompleted, func(value model.Completion) bool {
		return value.Run.ProjectID == p.ID
	})
	if req := <-published; len(req.Todos) != 3 {
		t.Fatalf("auto plan fragmented its inputs: %d", len(req.Todos))
	}
	if result.Run.Trigger != model.AutoToday || result.Run.InputRevision != 3 {
		t.Fatalf("wrong today dispatch: %+v", result.Run)
	}
	deferred, err := s.DeferTaskToDate(result.Batch.Plan.Tasks[0].ID, model.MoveTodoInput{DateChoice: model.Tomorrow})
	if err != nil || deferred.TargetDate != "2026-12-02" || len(deferred.Images) != 1 || deferred.Images[0].ID != items[0].Images[0].ID {
		t.Fatalf("defer lost task context: %+v %v", deferred, err)
	}
	if _, err := s.DeleteTask(result.Batch.Plan.Tasks[0].ID); err != nil {
		t.Fatal(err)
	}
	for _, todo := range items {
		if err := s.DeleteTodo(todo.ID); err != nil {
			t.Fatal(err)
		}
	}
	capture(t, s, p.ID, "2026-12-01", "replacement")
	manual, err := s.RunBatchPlan(t.Context(), p.ID, "2026-12-01")
	if err != nil {
		t.Fatal(err)
	}
	if event := terminal(t, events, manual.ID); event.topic != PlanCompleted {
		t.Fatalf("could not replace old image-bearing plan: %+v", event)
	}
	imageID := deferred.Images[0].ID
	if _, err := s.GetImage(imageID); err != nil {
		t.Fatalf("deferred screenshot was collected: %v", err)
	}
	imagePath, err := s.archive.Path(deferred.Images[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteTodo(deferred.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(imagePath); !os.IsNotExist(err) {
		t.Fatalf("unreferenced screenshot was not removed: %v", err)
	}
}

func TestLegacySettingsJSONDoesNotTurnOffAutomaticRouting(t *testing.T) {
	s, _ := inboxService(t, fakeEngine{}, nil)
	var input model.SettingsInput
	if err := json.Unmarshal([]byte(`{"connectionMode":"direct","nightlyTime":"23:00"}`), &input); err != nil {
		t.Fatal(err)
	}
	value, err := s.UpdateSettings(input)
	if err != nil || !value.AutoRouteEnabled {
		t.Fatalf("v0.1 settings form disabled default routing: %+v %v", value, err)
	}
	if err := json.Unmarshal([]byte(`{"connectionMode":"direct","nightlyTime":"23:00","autoRouteEnabled":false}`), &input); err != nil {
		t.Fatal(err)
	}
	value, err = s.UpdateSettings(input)
	if err != nil || value.AutoRouteEnabled {
		t.Fatalf("explicit false was not applied: %+v %v", value, err)
	}
}

func TestBackgroundPrioritiesShareOneCodexSlot(t *testing.T) {
	now := time.Date(2026, 12, 1, 21, 0, 0, 0, time.UTC)
	order := make(chan string, 16)
	release := make(chan struct{})
	var profiles atomic.Int32
	var inFlight atomic.Int32
	take := func(stage string) func() {
		if inFlight.Add(1) != 1 {
			t.Errorf("overlapping Codex work at %s", stage)
		}
		order <- stage
		return func() { inFlight.Add(-1) }
	}
	engine := inboxPlanner{
		fakeEngine: fakeEngine{run: func(_ context.Context, req planner.Request, _ planner.Report) (model.Plan, model.Usage, error) {
			done := take("plan:" + req.TargetDate)
			defer done()
			return jobPlan(req), model.Usage{}, nil
		}},
		profile: func(ctx context.Context, p model.Project) (model.ProfileContent, error) {
			done := take("profile")
			defer done()
			if profiles.Add(1) == 1 {
				select {
				case <-ctx.Done():
					return model.ProfileContent{}, ctx.Err()
				case <-release:
				}
			}
			return fixtureProfile(), nil
		},
		route: func(_ context.Context, _ planner.RoutingRequest) (model.RouteDecision, error) {
			done := take("routing")
			defer done()
			return manualChoice("Test classification"), nil
		},
	}
	s, _ := inboxService(t, engine, func() time.Time { return now })
	p := project(t, s, "Primary")
	project(t, s, "Secondary")
	enable(t, s, true)
	wantNext := func(expected string) {
		t.Helper()
		select {
		case got := <-order:
			if got != expected {
				t.Fatalf("background order got %q, want %q", got, expected)
			}
		case <-time.After(4 * time.Second):
			t.Fatalf("did not dispatch %s", expected)
		}
	}
	wantNext("profile")
	capture(t, s, p.ID, "2026-12-02", "nightly")
	capture(t, s, p.ID, "2026-12-03", "manual")
	if _, err := s.queue(t.Context(), p.ID, "2026-12-02", model.Nightly, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RunBatchPlan(t.Context(), p.ID, "2026-12-03"); err != nil {
		t.Fatal(err)
	}
	capture(t, s, "", "2026-12-01", "routing")
	close(release)
	for _, stage := range []string{"routing", "plan:2026-12-03", "profile", "plan:2026-12-02"} {
		wantNext(stage)
	}
}

func TestPlanningQueueIsBoundedWithoutLosingIdempotence(t *testing.T) {
	started := make(chan struct{}, 1)
	engine := fakeEngine{run: func(ctx context.Context, _ planner.Request, _ planner.Report) (model.Plan, model.Usage, error) {
		select {
		case started <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return model.Plan{}, model.Usage{}, ctx.Err()
	}}
	s, events := inboxService(t, engine, nil)
	enable(t, s, false)
	p := project(t, s, "Queue")
	date := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	firstDay := date.Format(model.DateLayout)
	capture(t, s, p.ID, firstDay, "first")
	first, err := s.RunBatchPlan(t.Context(), p.ID, firstDay)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(4 * time.Second):
		t.Fatal("first planner did not start")
	}
	for n := 1; n <= maxPendingPlans+1; n++ {
		day := date.AddDate(0, 0, n).Format(model.DateLayout)
		capture(t, s, p.ID, day, "queued")
		_, err := s.RunBatchPlan(t.Context(), p.ID, day)
		if n <= maxPendingPlans && err != nil {
			t.Fatal(err)
		}
		if n > maxPendingPlans && model.PublicError(err).Code != model.Conflict {
			t.Fatalf("queue exceeded its bound: %v", err)
		}
	}
	repeated, err := s.RunBatchPlan(t.Context(), p.ID, firstDay)
	if err != nil || repeated.ID != first.ID {
		t.Fatalf("full queue broke deduplication: %+v %v", repeated, err)
	}
	runs, err := s.ListRecentRuns(p.ID)
	if err != nil || len(runs) != maxPendingPlans+1 {
		t.Fatalf("queue overflow created a durable run: %d %v", len(runs), err)
	}
	// Drain emitted shutdown events so the bounded test observer does not block Close.
	done := make(chan error, 1)
	go func() { done <- s.Close() }()
	for {
		select {
		case <-events:
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
			return
		case <-time.After(4 * time.Second):
			t.Fatal("queued jobs did not close")
		}
	}
}
