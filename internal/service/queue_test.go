package service

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/7innng/mornstack/internal/model"
	"github.com/7innng/mornstack/internal/planner"
)

func TestQueueSnapshotShowsBlockedProfileAndRunsOnConsent(t *testing.T) {
	engine := inboxPlanner{}
	s, events := inboxService(t, engine, nil)

	p := project(t, s, "Docs")
	snap, err := s.GetQueueSnapshot()
	if err != nil {
		t.Fatalf("GetQueueSnapshot: %v", err)
	}
	if len(snap.Items) != 1 {
		t.Fatalf("expected 1 blocked profile item, got %+v", snap.Items)
	}
	item := snap.Items[0]
	if item.ID != "profile:"+p.ID || item.State != model.QueueBlocked || item.BlockedReason != string(model.ConsentRequired) {
		t.Fatalf("unexpected blocked item: %+v", item)
	}

	if _, err := s.RunQueueItemNow(t.Context(), item.ID); model.PublicError(err).Code != model.ConsentRequired {
		t.Fatalf("expected consent_required when running blocked profile, got %v", err)
	}

	enable(t, s, false)
	awaitEvent(t, events, ProjectProfile, func(ev model.ProjectProfileEvent) bool {
		return ev.ProjectID == p.ID && ev.Profile.Status == model.ProfileReady
	})

	snap, err = s.GetQueueSnapshot()
	if err != nil {
		t.Fatalf("GetQueueSnapshot after ready: %v", err)
	}
	if snap.Active != nil || len(snap.Items) != 0 {
		t.Fatalf("expected idle queue after profiling finished, got active=%+v items=%+v", snap.Active, snap.Items)
	}
}

func TestQueuePrioritizeAndCancelRunningProfile(t *testing.T) {
	startedA := make(chan struct{})
	releaseA := make(chan struct{})
	var mu sync.Mutex
	order := []string{}

	engine := inboxPlanner{
		profile: func(ctx context.Context, p model.Project) (model.ProfileContent, error) {
			mu.Lock()
			order = append(order, p.Name)
			mu.Unlock()
			if p.Name == "Alpha" {
				close(startedA)
				select {
				case <-releaseA:
				case <-ctx.Done():
					return model.ProfileContent{}, ctx.Err()
				}
			}
			return fixtureProfile(), nil
		},
	}

	s, events := inboxService(t, engine, nil)
	enable(t, s, false)

	pA := project(t, s, "Alpha")
	select {
	case <-startedA:
	case <-time.After(3 * time.Second):
		t.Fatal("Alpha profiling did not start")
	}

	pB := project(t, s, "Beta")
	pC := project(t, s, "Gamma")

	// Prioritize Gamma ahead of Beta while Alpha is running.
	snap, err := s.RunQueueItemNow(t.Context(), "profile:"+pC.ID)
	if err != nil {
		t.Fatalf("RunQueueItemNow Gamma: %v", err)
	}
	if snap.Active == nil || snap.Active.ID != "profile:"+pA.ID {
		t.Fatalf("expected Alpha active, got %+v", snap.Active)
	}
	if len(snap.Items) < 2 || snap.Items[0].ID != "profile:"+pC.ID || !snap.Items[0].Prioritized {
		t.Fatalf("expected Gamma prioritized first, got %+v", snap.Items)
	}

	// Cancel running Alpha; Gamma should run next, then Beta.
	if _, err := s.CancelQueueItem("profile:" + pA.ID); err != nil {
		t.Fatalf("CancelQueueItem Alpha: %v", err)
	}
	close(releaseA)

	awaitEvent(t, events, ProjectProfile, func(ev model.ProjectProfileEvent) bool {
		return ev.ProjectID == pC.ID && ev.Profile.Status == model.ProfileReady
	})
	awaitEvent(t, events, ProjectProfile, func(ev model.ProjectProfileEvent) bool {
		return ev.ProjectID == pB.ID && ev.Profile.Status == model.ProfileReady
	})

	mu.Lock()
	got := append([]string(nil), order...)
	mu.Unlock()
	if len(got) != 3 || got[0] != "Alpha" || got[1] != "Gamma" || got[2] != "Beta" {
		t.Fatalf("expected execution order [Alpha Gamma Beta], got %v", got)
	}
}

func TestNewerRunSupersedesOlderRunAndDeleteTaskWorks(t *testing.T) {
	startedFirst := make(chan struct{})
	var mu sync.Mutex
	calls := 0

	engine := inboxPlanner{
		fakeEngine: fakeEngine{
			run: func(ctx context.Context, req planner.Request, _ planner.Report) (model.Plan, model.Usage, error) {
				mu.Lock()
				calls++
				n := calls
				mu.Unlock()
				if n == 1 {
					close(startedFirst)
					<-ctx.Done()
					return model.Plan{}, model.Usage{}, ctx.Err()
				}
				tid := req.Todos[0].ID
				return model.Plan{
					ProjectSummary: "Clarified",
					Tasks: []model.Task{
						{ID: "t1", Title: "Ready", Prompt: "Do ready", SourceIDs: []string{tid}, ImageIDs: []string{}, DependencyIDs: []string{}, Evidence: []model.Evidence{}},
						{ID: "t2", Title: "Blocked", Prompt: "Do blocked", SourceIDs: []string{tid}, ImageIDs: []string{}, DependencyIDs: []string{"t1"}, Evidence: []model.Evidence{}},
					},
					Questions: []model.Question{
						{ID: "q1", Question: "Which mode?", Options: []string{"Fast", "Safe"}, SourceIDs: []string{tid}, BlockedTaskIDs: []string{"t2"}},
					},
					Dispositions: []model.Disposition{
						{TodoID: tid, TaskIDs: []string{"t1", "t2"}, QuestionIDs: []string{"q1"}},
					},
				}, model.Usage{InputTokens: 10, OutputTokens: 5}, nil
			},
		},
	}

	s, events := inboxService(t, engine, nil)
	enable(t, s, false)
	p := project(t, s, "App")
	awaitEvent(t, events, ProjectProfile, func(ev model.ProjectProfileEvent) bool {
		return ev.ProjectID == p.ID && ev.Profile.Status == model.ProfileReady
	})

	date := "2026-12-01"
	todo := capture(t, s, p.ID, date, "Initial request")
	first, err := s.RunBatchPlan(t.Context(), p.ID, date)
	if err != nil {
		t.Fatalf("first RunBatchPlan: %v", err)
	}
	select {
	case <-startedFirst:
	case <-time.After(3 * time.Second):
		t.Fatal("first run did not start")
	}

	// Clarify again while first run is active, then trigger second run.
	if _, err := s.UpdateTodo(todo.ID, model.UpdateTodoInput{Text: "Initial request\n\n[已澄清]\n问：Which?\n答：Fast"}); err != nil {
		t.Fatalf("UpdateTodo: %v", err)
	}
	second, err := s.RunBatchPlan(t.Context(), p.ID, date)
	if err != nil {
		t.Fatalf("second RunBatchPlan: %v", err)
	}

	firstTerm := terminal(t, events, first.ID)
	if firstTerm.topic != PlanFailed || firstTerm.payload.(model.PlanRun).State != model.Stale {
		t.Fatalf("expected first run to be superseded, got %+v", firstTerm)
	}
	secondTerm := terminal(t, events, second.ID)
	if secondTerm.topic != PlanCompleted {
		t.Fatalf("expected second run to complete, got %+v", secondTerm)
	}
	batch := secondTerm.payload.(model.Completion).Batch
	if len(batch.Plan.Tasks) != 2 || len(batch.Plan.Questions) != 1 {
		t.Fatalf("unexpected batch: %+v", batch)
	}

	// Delete the blocked task; its exclusive question should be removed as well.
	var blockedID string
	for _, task := range batch.Plan.Tasks {
		if task.Blocked {
			blockedID = task.ID
		}
	}
	if blockedID == "" {
		t.Fatalf("expected one blocked task in %+v", batch.Plan.Tasks)
	}
	afterDelete, err := s.DeleteTask(blockedID)
	if err != nil {
		t.Fatalf("DeleteTask: %v", err)
	}
	if len(afterDelete.Plan.Tasks) != 1 || len(afterDelete.Plan.Questions) != 0 {
		t.Fatalf("expected blocked task and exclusive question removed, got tasks=%+v questions=%+v",
			afterDelete.Plan.Tasks, afterDelete.Plan.Questions)
	}
}

func TestDeferTaskToPlanMovesDirectlyAndPreservesAcrossReplan(t *testing.T) {
	var seenCarried []model.Task
	engine := inboxPlanner{
		fakeEngine: fakeEngine{
			run: func(_ context.Context, req planner.Request, _ planner.Report) (model.Plan, model.Usage, error) {
				if len(req.CarriedTasks) > 0 {
					seenCarried = append([]model.Task(nil), req.CarriedTasks...)
				}
				tid := req.Todos[0].ID
				title := "Today task"
				if req.TargetDate == "2026-12-02" {
					title = "Tomorrow fresh task"
				}
				return model.Plan{
					ProjectSummary: "Summary " + req.TargetDate,
					Tasks: []model.Task{
						{
							ID: "t1", Title: title, Prompt: "Execute " + title,
							SourceIDs: []string{tid}, ImageIDs: []string{}, DependencyIDs: []string{},
							Evidence: []model.Evidence{{Path: "main.go", Line: 10, Note: "entry"}},
						},
					},
					Questions: []model.Question{},
					Dispositions: []model.Disposition{
						{TodoID: tid, TaskIDs: []string{"t1"}, QuestionIDs: []string{}},
					},
				}, model.Usage{InputTokens: 10, OutputTokens: 5}, nil
			},
		},
	}

	s, events := inboxService(t, engine, nil)
	enable(t, s, false)
	p := project(t, s, "CarryProj")
	awaitEvent(t, events, ProjectProfile, func(ev model.ProjectProfileEvent) bool {
		return ev.ProjectID == p.ID && ev.Profile.Status == model.ProfileReady
	})

	today := "2026-12-01"
	tomorrow := "2026-12-02"
	capture(t, s, p.ID, today, "Finish widget")
	run1, err := s.RunBatchPlan(t.Context(), p.ID, today)
	if err != nil {
		t.Fatalf("RunBatchPlan today: %v", err)
	}
	todayBatch := terminal(t, events, run1.ID).payload.(model.Completion).Batch
	todayTaskID := todayBatch.Plan.Tasks[0].ID

	// Defer directly to tomorrow's plan.
	updatedToday, err := s.DeferTaskToPlan(todayTaskID, model.MoveTodoInput{TargetDate: tomorrow})
	if err != nil {
		t.Fatalf("DeferTaskToPlan: %v", err)
	}
	if len(updatedToday.Plan.Tasks) != 0 {
		t.Fatalf("expected task removed from today's plan, got %+v", updatedToday.Plan.Tasks)
	}

	// Tomorrow's raw todo inbox must remain empty (not downgraded back to material!).
	tomorrowTodos, err := s.ListTodosByDate(tomorrow, "")
	if err != nil || len(tomorrowTodos) != 0 {
		t.Fatalf("expected 0 raw todos on tomorrow, got %+v %v", tomorrowTodos, err)
	}

	// Tomorrow's plan must immediately contain the carried-over task with full prompt & evidence.
	tomorrowBatches, err := s.ListBatchesByDate(tomorrow)
	if err != nil || len(tomorrowBatches) != 1 || len(tomorrowBatches[0].Plan.Tasks) != 1 {
		t.Fatalf("expected carried task in tomorrow plan, got %+v %v", tomorrowBatches, err)
	}
	carried := tomorrowBatches[0].Plan.Tasks[0]
	if carried.Title != "Today task" || carried.CarriedFrom != today || len(carried.Evidence) != 1 {
		t.Fatalf("unexpected carried task: %+v", carried)
	}

	// Now add a new tomorrow material and run tomorrow's planner: the carried task must be preserved!
	capture(t, s, p.ID, tomorrow, "New tomorrow capture")
	run2, err := s.RunBatchPlan(t.Context(), p.ID, tomorrow)
	if err != nil {
		t.Fatalf("RunBatchPlan tomorrow: %v", err)
	}
	merged := terminal(t, events, run2.ID).payload.(model.Completion).Batch
	if len(merged.Plan.Tasks) != 2 || merged.Plan.Tasks[0].ID != carried.ID || merged.Plan.Tasks[1].Title != "Tomorrow fresh task" {
		t.Fatalf("expected carried task preserved alongside fresh task, got %+v", merged.Plan.Tasks)
	}
	if len(seenCarried) != 1 || seenCarried[0].Title != "Today task" {
		t.Fatalf("expected planner to receive carried task context, got %+v", seenCarried)
	}

	// Carried task must support SetTaskDone cleanly on tomorrow.
	doneTask, err := s.SetTaskDone(carried.ID, true)
	if err != nil || !doneTask.Done {
		t.Fatalf("SetTaskDone on carried task failed: %+v %v", doneTask, err)
	}
}

func TestDeferTaskToPlanCascadesDownstreamDependentsAsWhole(t *testing.T) {
	engine := inboxPlanner{
		fakeEngine: fakeEngine{
			run: func(_ context.Context, req planner.Request, _ planner.Report) (model.Plan, model.Usage, error) {
				tid := req.Todos[0].ID
				return model.Plan{
					ProjectSummary: "Split chain",
					Tasks: []model.Task{
						{ID: "a", Title: "Prereq API", Prompt: "Build API", SourceIDs: []string{tid}, ImageIDs: []string{}, DependencyIDs: []string{}, Evidence: []model.Evidence{}},
						{ID: "b", Title: "UI consumer", Prompt: "Wire UI", SourceIDs: []string{tid}, ImageIDs: []string{}, DependencyIDs: []string{"a"}, Evidence: []model.Evidence{}},
						{ID: "c", Title: "E2E test", Prompt: "Test chain", SourceIDs: []string{tid}, ImageIDs: []string{}, DependencyIDs: []string{"b"}, Evidence: []model.Evidence{}},
						{ID: "d", Title: "Unrelated fix", Prompt: "Fix typo", SourceIDs: []string{tid}, ImageIDs: []string{}, DependencyIDs: []string{}, Evidence: []model.Evidence{}},
					},
					Questions: []model.Question{},
					Dispositions: []model.Disposition{
						{TodoID: tid, TaskIDs: []string{"a", "b", "c", "d"}, QuestionIDs: []string{}},
					},
				}, model.Usage{InputTokens: 10, OutputTokens: 5}, nil
			},
		},
	}

	s, events := inboxService(t, engine, nil)
	enable(t, s, false)
	p := project(t, s, "ChainProj")
	awaitEvent(t, events, ProjectProfile, func(ev model.ProjectProfileEvent) bool {
		return ev.ProjectID == p.ID && ev.Profile.Status == model.ProfileReady
	})

	today := "2026-12-01"
	tomorrow := "2026-12-02"
	capture(t, s, p.ID, today, "Split feature")
	run1, err := s.RunBatchPlan(t.Context(), p.ID, today)
	if err != nil {
		t.Fatalf("RunBatchPlan: %v", err)
	}
	todayBatch := terminal(t, events, run1.ID).payload.(model.Completion).Batch
	var prereqID string
	for _, task := range todayBatch.Plan.Tasks {
		if task.Title == "Prereq API" {
			prereqID = task.ID
		}
	}
	if prereqID == "" {
		t.Fatalf("missing prereq task: %+v", todayBatch.Plan.Tasks)
	}

	// Deferring prerequisite 'a' must carry 'a', 'b', and 'c' together, leaving only 'd' on today.
	updatedToday, err := s.DeferTaskToPlan(prereqID, model.MoveTodoInput{TargetDate: tomorrow})
	if err != nil {
		t.Fatalf("DeferTaskToPlan: %v", err)
	}
	if len(updatedToday.Plan.Tasks) != 1 || updatedToday.Plan.Tasks[0].Title != "Unrelated fix" {
		t.Fatalf("expected only unrelated task left on today, got %+v", updatedToday.Plan.Tasks)
	}

	tomorrowBatches, err := s.ListBatchesByDate(tomorrow)
	if err != nil || len(tomorrowBatches) != 1 {
		t.Fatalf("expected tomorrow batch, got %+v %v", tomorrowBatches, err)
	}
	tasks := tomorrowBatches[0].Plan.Tasks
	if len(tasks) != 3 {
		t.Fatalf("expected 3 cascaded tasks on tomorrow, got %+v", tasks)
	}
	if tasks[0].Title != "Prereq API" || tasks[1].Title != "UI consumer" || tasks[2].Title != "E2E test" {
		t.Fatalf("unexpected task order on tomorrow: %+v", tasks)
	}
	if len(tasks[1].DependencyIDs) != 1 || tasks[1].DependencyIDs[0] != tasks[0].ID {
		t.Fatalf("expected UI consumer to still depend on Prereq API, got %+v", tasks[1].DependencyIDs)
	}
	if len(tasks[2].DependencyIDs) != 1 || tasks[2].DependencyIDs[0] != tasks[1].ID {
		t.Fatalf("expected E2E test to still depend on UI consumer, got %+v", tasks[2].DependencyIDs)
	}
}

func TestQueueRunNowAndCancelTodayDelay(t *testing.T) {
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.Local)
	today := now.Format(model.DateLayout)

	engine := inboxPlanner{
		fakeEngine: fakeEngine{
			run: func(_ context.Context, req planner.Request, _ planner.Report) (model.Plan, model.Usage, error) {
				return jobPlan(req), model.Usage{}, nil
			},
		},
	}

	s, events := inboxService(t, engine, func() time.Time { return now })
	if _, err := s.UpdateSettings(model.SettingsInput{
		Settings: model.Settings{
			ConnectionMode:       model.Direct,
			ConsentGranted:       true,
			NightlyTime:          "23:00",
			AutoPlanTodayEnabled: true,
		},
		ConfirmDataTransfer: true,
	}); err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}

	p := project(t, s, "DelayProj")
	awaitEvent(t, events, ProjectProfile, func(ev model.ProjectProfileEvent) bool {
		return ev.ProjectID == p.ID && ev.Profile.Status == model.ProfileReady
	})

	// Capturing a today todo with AutoPlanTodayEnabled schedules a waiting today_delay queue item.
	capture(t, s, p.ID, today, "First delayed note")
	snap, err := s.GetQueueSnapshot()
	if err != nil {
		t.Fatalf("GetQueueSnapshot: %v", err)
	}
	if len(snap.Items) != 1 || snap.Items[0].Kind != model.QueueTodayDelay || snap.Items[0].ID != "today_delay:"+p.ID {
		t.Fatalf("expected waiting today_delay item with matching prefix, got %+v", snap.Items)
	}

	// CancelQueueItem must succeed on today_delay item.
	afterCancel, err := s.CancelQueueItem(snap.Items[0].ID)
	if err != nil {
		t.Fatalf("CancelQueueItem today_delay: %v", err)
	}
	if len(afterCancel.Items) != 0 {
		t.Fatalf("expected empty queue after canceling today_delay, got %+v", afterCancel.Items)
	}

	// Capture again and trigger RunQueueItemNow immediately.
	capture(t, s, p.ID, today, "Run now delayed note")
	snap2, err := s.GetQueueSnapshot()
	if err != nil || len(snap2.Items) != 1 {
		t.Fatalf("expected 1 today_delay item after second capture, got %+v %v", snap2, err)
	}
	if _, err := s.RunQueueItemNow(t.Context(), snap2.Items[0].ID); err != nil {
		t.Fatalf("RunQueueItemNow today_delay failed: %v", err)
	}

	comp := awaitEvent(t, events, PlanCompleted, func(ev model.Completion) bool {
		return ev.Batch.ProjectID == p.ID && ev.Batch.TargetDate == today
	})
	if len(comp.Batch.Plan.Tasks) == 0 {
		t.Fatalf("expected tasks generated after RunQueueItemNow, got %+v", comp.Batch.Plan)
	}
}
