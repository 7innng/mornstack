package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/7innng/mornstack/internal/model"
	"github.com/7innng/mornstack/internal/planner"
)

func testColorPNG(r, g, b uint8) string {
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: r, G: g, B: b, A: 255})
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestReplanAbsorbsCarriedOrdersCrossDepsProtectsDoneAndOrganizesNotes(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.Local)
	today := "2026-12-01"
	tomorrow := "2026-12-02"

	var lastReq planner.Request
	engine := inboxPlanner{
		fakeEngine: fakeEngine{
			run: func(_ context.Context, req planner.Request, _ planner.Report) (model.Plan, model.Usage, error) {
				lastReq = req
				if req.TargetDate == today {
					tasks := make([]model.Task, 0, len(req.Todos))
					disps := make([]model.Disposition, 0, len(req.Todos))
					for i, td := range req.Todos {
						tid := "t" + string(rune('a'+i))
						tasks = append(tasks, model.Task{
							ID: tid, Title: td.Text, Prompt: "Do " + td.Text,
							SourceIDs: []string{td.ID}, ImageIDs: []string{}, DependencyIDs: []string{}, Evidence: []model.Evidence{},
						})
						disps = append(disps, model.Disposition{TodoID: td.ID, TaskIDs: []string{tid}, QuestionIDs: []string{}})
					}
					return model.Plan{
						ProjectSummary: "Today plan",
						Tasks:          tasks,
						Questions:      []model.Question{},
						Dispositions:   disps,
					}, model.Usage{InputTokens: 10, OutputTokens: 5}, nil
				}

				// Tomorrow run: absorb carried[0], make carried[1] depend on new prereq, and auto-organize notes!
				td := req.Todos[0]
				var carriedB, carriedC model.Task
				for _, ct := range req.CarriedTasks {
					if ct.Title == "Task B" {
						carriedB = ct
					}
					if ct.Title == "Task C" {
						carriedC = ct
					}
				}
				return model.Plan{
					ProjectSummary: "Tomorrow integrated plan",
					Tasks: []model.Task{
						{
							ID: "prereq", Title: "New Prereq", Prompt: "Build prereq first",
							SourceIDs: []string{td.ID}, ImageIDs: []string{}, DependencyIDs: []string{}, Evidence: []model.Evidence{},
						},
						{
							ID: "merged-b", Title: "Updated Task B", Prompt: "Merged Task B + new requirement",
							SourceIDs: []string{td.ID}, ImageIDs: []string{}, DependencyIDs: []string{},
							ReplacesCarriedIDs: []string{carriedB.ID}, Evidence: []model.Evidence{},
						},
					},
					Questions: []model.Question{},
					Dispositions: []model.Disposition{
						{TodoID: td.ID, TaskIDs: []string{"prereq", "merged-b"}, QuestionIDs: []string{}},
					},
					CarriedTaskUpdates: []model.CarriedTaskUpdate{
						{ID: carriedC.ID, AddDependencyIDs: []string{"prereq"}},
					},
					UpdatedProjectNotes: "【技术约定】\n- 接口统一使用 REST",
				}, model.Usage{InputTokens: 20, OutputTokens: 10}, nil
			},
		},
	}

	var clockMu sync.Mutex
	clock := now
	advanceClock := func(d time.Duration) {
		clockMu.Lock()
		clock = clock.Add(d)
		clockMu.Unlock()
	}
	s, events := inboxService(t, engine, func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return clock
	})
	enable(t, s, false)
	p := project(t, s, "SmartReplan")
	awaitEvent(t, events, ProjectProfile, func(ev model.ProjectProfileEvent) bool {
		return ev.ProjectID == p.ID && ev.Profile.Status == model.ProfileReady
	})

	capture(t, s, p.ID, today, "Task A")
	capture(t, s, p.ID, today, "Task B")
	capture(t, s, p.ID, today, "Task C")

	advanceClock(time.Minute)
	run1, err := s.RunBatchPlan(t.Context(), p.ID, today)
	if err != nil {
		t.Fatalf("RunBatchPlan today: %v", err)
	}
	batch1 := terminal(t, events, run1.ID).payload.(model.Completion).Batch
	var taskAID, taskBID, taskCID string
	for _, tk := range batch1.Plan.Tasks {
		switch tk.Title {
		case "Task A":
			taskAID = tk.ID
		case "Task B":
			taskBID = tk.ID
		case "Task C":
			taskCID = tk.ID
		}
	}

	// Mark Task A done, then add a new todo on today and re-plan: Task A must stay Done!
	if _, err := s.SetTaskDone(taskAID, true); err != nil {
		t.Fatalf("SetTaskDone: %v", err)
	}
	advanceClock(time.Minute)
	capture(t, s, p.ID, today, "Task D")
	advanceClock(time.Minute)
	runTodayReplan, err := s.RunBatchPlan(t.Context(), p.ID, today)
	if err != nil {
		t.Fatalf("replan today: %v", err)
	}
	batchTodayReplan := terminal(t, events, runTodayReplan.ID).payload.(model.Completion).Batch
	var foundDoneA bool
	for _, tk := range batchTodayReplan.Plan.Tasks {
		if tk.Title == "Task A" {
			foundDoneA = tk.Done
		}
		if tk.Title == "Task B" {
			taskBID = tk.ID
		}
		if tk.Title == "Task C" {
			taskCID = tk.ID
		}
	}
	if !foundDoneA {
		t.Fatalf("expected Task A to stay Done after same-day replan, got %+v", batchTodayReplan.Plan.Tasks)
	}

	// Defer Task B and Task C to tomorrow.
	if _, err := s.DeferTaskToPlan(taskBID, model.MoveTodoInput{TargetDate: tomorrow}); err != nil {
		t.Fatalf("defer B: %v", err)
	}
	if _, err := s.DeferTaskToPlan(taskCID, model.MoveTodoInput{TargetDate: tomorrow}); err != nil {
		t.Fatalf("defer C: %v", err)
	}

	// Add a tomorrow todo and run tomorrow planning.
	capture(t, s, p.ID, tomorrow, "Modify Task B and add prereq for C [长期记住] 接口统一 REST")
	runTomorrow, err := s.RunBatchPlan(t.Context(), p.ID, tomorrow)
	if err != nil {
		t.Fatalf("RunBatchPlan tomorrow: %v", err)
	}
	tomorrowBatch := terminal(t, events, runTomorrow.ID).payload.(model.Completion).Batch
	if !lastReq.OrganizeNotes {
		t.Fatalf("expected OrganizeNotes to be true on first daily run / memory signal")
	}

	// Must have 3 tasks total: New Prereq -> carried Task C, plus Updated Task B (carried Task B absorbed, no duplicate!).
	if len(tomorrowBatch.Plan.Tasks) != 3 {
		t.Fatalf("expected 3 tasks (1 kept carried + 2 new, old B absorbed), got %+v", tomorrowBatch.Plan.Tasks)
	}
	var prereqIdx, carriedCIdx, mergedBIdx = -1, -1, -1
	for i, tk := range tomorrowBatch.Plan.Tasks {
		switch tk.Title {
		case "New Prereq":
			prereqIdx = i
		case "Task C":
			carriedCIdx = i
		case "Updated Task B":
			mergedBIdx = i
			if tk.CarriedFrom != today {
				t.Fatalf("expected merged Task B to inherit CarriedFrom=%s, got %q", today, tk.CarriedFrom)
			}
		}
	}
	if prereqIdx < 0 || carriedCIdx < 0 || mergedBIdx < 0 {
		t.Fatalf("missing expected tasks: %+v", tomorrowBatch.Plan.Tasks)
	}
	if prereqIdx > carriedCIdx {
		t.Fatalf("expected New Prereq (idx %d) to be ordered before Task C (idx %d): %+v", prereqIdx, carriedCIdx, tomorrowBatch.Plan.Tasks)
	}
	carriedCTask := tomorrowBatch.Plan.Tasks[carriedCIdx]
	prereqID := tomorrowBatch.Plan.Tasks[prereqIdx].ID
	if len(carriedCTask.DependencyIDs) != 1 || carriedCTask.DependencyIDs[0] != prereqID {
		t.Fatalf("expected Task C to depend on %s, got %+v", prereqID, carriedCTask.DependencyIDs)
	}

	// Verify auto-organized project notes persisted and stamped!
	prof, err := s.GetProjectProfile(p.ID)
	if err != nil {
		t.Fatalf("GetProjectProfile: %v", err)
	}
	if !strings.Contains(prof.Notes, "接口统一使用 REST") || prof.NotesOrganizedDate != today {
		t.Fatalf("expected auto-organized notes and date=%s, got %+v", today, prof)
	}
}

func TestReplanBatchCarriedOnlyRefreshesWithoutRawTodos(t *testing.T) {
	today := "2026-12-01"
	tomorrow := "2026-12-02"
	var sawIncludeCarried bool

	engine := inboxPlanner{
		fakeEngine: fakeEngine{
			run: func(_ context.Context, req planner.Request, _ planner.Report) (model.Plan, model.Usage, error) {
				if req.TargetDate == today {
					td := req.Todos[0]
					return model.Plan{
						ProjectSummary: "Today",
						Tasks: []model.Task{{
							ID: "t1", Title: "Legacy carried", Prompt: "Old prompt",
							SourceIDs: []string{td.ID}, ImageIDs: []string{}, DependencyIDs: []string{}, Evidence: []model.Evidence{},
						}},
						Questions:    []model.Question{},
						Dispositions: []model.Disposition{{TodoID: td.ID, TaskIDs: []string{"t1"}, QuestionIDs: []string{}}},
					}, model.Usage{}, nil
				}
				sawIncludeCarried = req.IncludeCarried
				ct := req.CarriedTasks[0]
				return model.Plan{
					ProjectSummary: "Refreshed carried tasks",
					Tasks: []model.Task{{
						ID: "refreshed", Title: "Refreshed carried", Prompt: "Updated prompt against latest code",
						SourceIDs: []string{}, ImageIDs: []string{}, DependencyIDs: []string{},
						ReplacesCarriedIDs: []string{ct.ID}, Evidence: []model.Evidence{},
					}},
					Questions:    []model.Question{},
					Dispositions: []model.Disposition{},
				}, model.Usage{}, nil
			},
		},
	}

	s, events := inboxService(t, engine, nil)
	enable(t, s, false)
	p := project(t, s, "CarriedOnly")
	awaitEvent(t, events, ProjectProfile, func(ev model.ProjectProfileEvent) bool {
		return ev.ProjectID == p.ID && ev.Profile.Status == model.ProfileReady
	})

	capture(t, s, p.ID, today, "Work item")
	run1, err := s.RunBatchPlan(t.Context(), p.ID, today)
	if err != nil {
		t.Fatalf("RunBatchPlan: %v", err)
	}
	b1 := terminal(t, events, run1.ID).payload.(model.Completion).Batch
	if _, err := s.DeferTaskToPlan(b1.Plan.Tasks[0].ID, model.MoveTodoInput{TargetDate: tomorrow}); err != nil {
		t.Fatalf("DeferTaskToPlan: %v", err)
	}

	// Tomorrow has 0 raw todos; ReplanBatch(..., includeCarried=true) must succeed!
	run2, err := s.ReplanBatch(t.Context(), p.ID, tomorrow, true)
	if err != nil {
		t.Fatalf("ReplanBatch includeCarried: %v", err)
	}
	b2 := terminal(t, events, run2.ID).payload.(model.Completion).Batch
	if !sawIncludeCarried {
		t.Fatal("expected planner to receive IncludeCarried=true")
	}
	if len(b2.Plan.Tasks) != 1 || b2.Plan.Tasks[0].Title != "Refreshed carried" || b2.Plan.Tasks[0].CarriedFrom != today {
		t.Fatalf("unexpected refreshed carried batch: %+v", b2.Plan.Tasks)
	}
}

func TestProfileGitHeadStalenessAndAppendProjectMemory(t *testing.T) {
	s, events := inboxService(t, inboxPlanner{}, nil)
	enable(t, s, false)

	dir := t.TempDir()
	gitRefs := filepath.Join(dir, ".git", "refs", "heads")
	if err := os.MkdirAll(gitRefs, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gitRefs, "main"), []byte("1111111111111111111111111111111111111111\n"), 0644); err != nil {
		t.Fatal(err)
	}

	p, err := s.CreateProject(model.ProjectInput{Name: "GitRepo", Path: dir})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	awaitEvent(t, events, ProjectProfile, func(ev model.ProjectProfileEvent) bool {
		return ev.ProjectID == p.ID && ev.Profile.Status == model.ProfileReady
	})

	prof, err := s.GetProjectProfile(p.ID)
	if err != nil {
		t.Fatalf("GetProjectProfile: %v", err)
	}
	if prof.ProfiledCommit != "1111111111111111111111111111111111111111" || prof.Stale {
		t.Fatalf("expected fresh profile commit, got %+v", prof)
	}

	// Advance HEAD commit -> profile must now report Stale=true.
	if err := os.WriteFile(filepath.Join(gitRefs, "main"), []byte("2222222222222222222222222222222222222222\n"), 0644); err != nil {
		t.Fatal(err)
	}
	prof2, err := s.GetProjectProfile(p.ID)
	if err != nil {
		t.Fatalf("GetProjectProfile after commit: %v", err)
	}
	if !prof2.Stale {
		t.Fatalf("expected Stale=true after git HEAD advanced, got %+v", prof2)
	}

	// AppendProjectMemory appends durable rule and resets NotesOrganizedDate.
	prof3, err := s.AppendProjectMemory(p.ID, "所有 API 返回统一错误码结构")
	if err != nil {
		t.Fatalf("AppendProjectMemory: %v", err)
	}
	if !strings.Contains(prof3.Notes, "所有 API 返回统一错误码结构") || prof3.NotesOrganizedDate != "" {
		t.Fatalf("unexpected memory profile: %+v", prof3)
	}
}

func TestStorageStatsAndCleanupHistoryProtectsTodayAndReclaimsOldImages(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.Local)
	s, _ := inboxService(t, inboxPlanner{}, func() time.Time { return now })
	p := project(t, s, "StorageProj")

	oldDate := "2026-10-15"
	today := "2026-12-01"

	if _, err := s.AddTodo(model.AddTodoInput{
		ProjectID: p.ID, TargetDate: oldDate, Text: "Old note",
		Images: []model.ImageInput{{Base64: testColorPNG(220, 40, 40)}},
	}); err != nil {
		t.Fatalf("add old todo: %v", err)
	}
	if _, err := s.AddTodo(model.AddTodoInput{
		ProjectID: p.ID, TargetDate: today, Text: "Today note",
		Images: []model.ImageInput{{Base64: testColorPNG(40, 80, 220)}},
	}); err != nil {
		t.Fatalf("add today todo: %v", err)
	}

	stats, err := s.GetStorageStats(30)
	if err != nil {
		t.Fatalf("GetStorageStats: %v", err)
	}
	if stats.OldTodoCount != 1 || stats.ImageCount != 2 || stats.DatabaseBytes <= 0 {
		t.Fatalf("unexpected stats before cleanup: %+v", stats)
	}

	res, err := s.CleanupHistory(30)
	if err != nil {
		t.Fatalf("CleanupHistory: %v", err)
	}
	if res.DeletedTodos != 1 {
		t.Fatalf("expected 1 deleted todo, got %+v", res)
	}

	afterStats, err := s.GetStorageStats(30)
	if err != nil {
		t.Fatalf("GetStorageStats after: %v", err)
	}
	if afterStats.OldTodoCount != 0 || afterStats.ImageCount != 1 {
		t.Fatalf("expected old image reclaimed and today image preserved, got %+v", afterStats)
	}

	todayTodos, err := s.ListTodos(p.ID, today)
	if err != nil || len(todayTodos) != 1 {
		t.Fatalf("expected today todo preserved, got %+v %v", todayTodos, err)
	}
}

func TestAnswerQuestionWritesPromptInPlaceUnblocksChainAndNeverRunsAI(t *testing.T) {
	today := "2026-12-01"
	tomorrow := "2026-12-02"
	runCount := 0

	engine := inboxPlanner{
		fakeEngine: fakeEngine{
			run: func(_ context.Context, req planner.Request, _ planner.Report) (model.Plan, model.Usage, error) {
				runCount++
				td := req.Todos[0]
				return model.Plan{
					ProjectSummary: "Three tasks with one blocked",
					Tasks: []model.Task{
						{ID: "t1", Title: "Task 1", Prompt: "Build base", SourceIDs: []string{td.ID}, ImageIDs: []string{}, DependencyIDs: []string{}, Evidence: []model.Evidence{}},
						{ID: "t2", Title: "Task 2", Prompt: "Implement export", SourceIDs: []string{td.ID}, ImageIDs: []string{}, DependencyIDs: []string{}, Evidence: []model.Evidence{}},
						{ID: "t3", Title: "Task 3", Prompt: "Test export", SourceIDs: []string{td.ID}, ImageIDs: []string{}, DependencyIDs: []string{"t2"}, Evidence: []model.Evidence{}},
					},
					Questions: []model.Question{
						{ID: "q1", Question: "导出格式？", Options: []string{"CSV", "Excel"}, SourceIDs: []string{td.ID}, BlockedTaskIDs: []string{"t2"}},
					},
					Dispositions: []model.Disposition{
						{TodoID: td.ID, TaskIDs: []string{"t1", "t2", "t3"}, QuestionIDs: []string{"q1"}},
					},
				}, model.Usage{}, nil
			},
		},
	}

	s, events := inboxService(t, engine, nil)
	enable(t, s, false)
	p := project(t, s, "InstantClarify")
	awaitEvent(t, events, ProjectProfile, func(ev model.ProjectProfileEvent) bool {
		return ev.ProjectID == p.ID && ev.Profile.Status == model.ProfileReady
	})

	capture(t, s, p.ID, today, "Build and export")
	run1, err := s.RunBatchPlan(t.Context(), p.ID, today)
	if err != nil {
		t.Fatalf("RunBatchPlan: %v", err)
	}
	b1 := terminal(t, events, run1.ID).payload.(model.Completion).Batch
	if len(b1.ReadyTaskIDs) != 1 || len(b1.Plan.Questions) != 1 {
		t.Fatalf("expected 1 ready task and 1 question before answer, got ready=%v q=%+v", b1.ReadyTaskIDs, b1.Plan.Questions)
	}
	qid := b1.Plan.Questions[0].ID

	// Answer directly in-place: ZERO extra AI run, all 3 tasks preserved & unblocked!
	b2, err := s.AnswerQuestion(qid, model.AnswerQuestionInput{
		Answer:       "CSV",
		Images:       []model.ImageInput{{Base64: testColorPNG(10, 120, 200)}},
		RememberRule: true,
	})
	if err != nil {
		t.Fatalf("AnswerQuestion: %v", err)
	}
	if runCount != 1 {
		t.Fatalf("expected ZERO extra AI runs, got %d", runCount)
	}
	if len(b2.Plan.Tasks) != 3 || len(b2.ReadyTaskIDs) != 3 {
		t.Fatalf("expected all 3 tasks preserved and unblocked, got tasks=%d ready=%v", len(b2.Plan.Tasks), b2.ReadyTaskIDs)
	}
	if b2.InputRevision != b2.CurrentInputRevision {
		t.Fatalf("in-place answer must not mark batch stale: %d vs %d", b2.InputRevision, b2.CurrentInputRevision)
	}
	var task2 model.Task
	for _, tk := range b2.Plan.Tasks {
		if tk.Blocked {
			t.Fatalf("expected task %s unblocked after answer", tk.Title)
		}
		if tk.Title == "Task 2" {
			task2 = tk
		}
	}
	if !strings.Contains(task2.Prompt, "[已澄清]\n问：导出格式？\n答：CSV") || len(task2.ImageIDs) != 1 {
		t.Fatalf("expected Q&A and image attached directly to Task 2 prompt, got %+v", task2)
	}
	prof, err := s.GetProjectProfile(p.ID)
	if err != nil || !strings.Contains(prof.Notes, "导出格式：CSV") {
		t.Fatalf("expected RememberRule saved to project notes, got %+v %v", prof, err)
	}

	// Editing the answer replaces the Q&A block in-place without duplicating.
	b3, err := s.AnswerQuestion(qid, model.AnswerQuestionInput{Answer: "Excel"})
	if err != nil {
		t.Fatalf("re-answer: %v", err)
	}
	for _, tk := range b3.Plan.Tasks {
		if tk.Title == "Task 2" {
			if strings.Count(tk.Prompt, "[已澄清]") != 1 || !strings.Contains(tk.Prompt, "答：Excel") {
				t.Fatalf("expected single updated [已澄清] block, got %q", tk.Prompt)
			}
			task2 = tk
		}
	}

	// Deferring an already-clarified task carries its clarified prompt without dragging the resolved question along.
	if _, err := s.DeferTaskToPlan(task2.ID, model.MoveTodoInput{TargetDate: tomorrow}); err != nil {
		t.Fatalf("DeferTaskToPlan: %v", err)
	}
	tomBatches, err := s.ListBatchesByDate(tomorrow)
	if err != nil || len(tomBatches) != 1 {
		t.Fatalf("expected tomorrow batch, got %+v %v", tomBatches, err)
	}
	if len(tomBatches[0].Plan.Questions) != 0 {
		t.Fatalf("expected resolved question not re-carried, got %+v", tomBatches[0].Plan.Questions)
	}
	if !strings.Contains(tomBatches[0].Plan.Tasks[0].Prompt, "答：Excel") {
		t.Fatalf("expected clarified prompt preserved on tomorrow, got %+v", tomBatches[0].Plan.Tasks[0])
	}

	// Moving the deferred task chain back from tomorrow to today must restore it on today and clean up the empty synthetic tomorrow plan!
	tomTaskID := tomBatches[0].Plan.Tasks[0].ID
	if _, err := s.DeferTaskToPlan(tomTaskID, model.MoveTodoInput{TargetDate: today}); err != nil {
		t.Fatalf("move back to today: %v", err)
	}
	tomAfter, err := s.ListBatchesByDate(tomorrow)
	if err != nil || len(tomAfter) != 0 {
		t.Fatalf("expected empty synthetic tomorrow batch removed after moving back, got %+v %v", tomAfter, err)
	}
	todayAfter, err := s.ListBatchesByDate(today)
	if err != nil || len(todayAfter) != 1 || len(todayAfter[0].Plan.Tasks) != 3 {
		t.Fatalf("expected all 3 tasks back on today, got %+v %v", todayAfter, err)
	}
	for _, tk := range todayAfter[0].Plan.Tasks {
		if tk.Title == "Task 2" && tk.CarriedFrom != "" {
			t.Fatalf("expected returned task on its origin date to clear CarriedFrom, got %+v", tk)
		}
	}
}

func TestDeleteTaskCleansExclusiveOrphanQuestionsAndUnblocksDependents(t *testing.T) {
	today := "2026-12-01"
	engine := inboxPlanner{
		fakeEngine: fakeEngine{
			run: func(_ context.Context, req planner.Request, _ planner.Report) (model.Plan, model.Usage, error) {
				tdA := req.Todos[0]
				tdB := req.Todos[1]
				return model.Plan{
					ProjectSummary: "Delete cleanup test",
					Tasks: []model.Task{
						{ID: "t1", Title: "Blocked Root", Prompt: "Root", SourceIDs: []string{tdA.ID}, ImageIDs: []string{}, DependencyIDs: []string{}, Evidence: []model.Evidence{}},
						{ID: "t2", Title: "Downstream Task", Prompt: "Child", SourceIDs: []string{tdB.ID}, ImageIDs: []string{}, DependencyIDs: []string{"t1"}, Evidence: []model.Evidence{}},
					},
					Questions: []model.Question{
						{ID: "q1", Question: "Root blocker?", SourceIDs: []string{tdA.ID}, BlockedTaskIDs: []string{"t1"}},
						{ID: "qOrphan", Question: "Extra orphan question for tdA?", SourceIDs: []string{tdA.ID}, BlockedTaskIDs: []string{}},
					},
					Dispositions: []model.Disposition{
						{TodoID: tdA.ID, TaskIDs: []string{"t1"}, QuestionIDs: []string{"q1", "qOrphan"}},
						{TodoID: tdB.ID, TaskIDs: []string{"t2"}, QuestionIDs: []string{}},
					},
				}, model.Usage{}, nil
			},
		},
	}

	s, events := inboxService(t, engine, nil)
	enable(t, s, false)
	p := project(t, s, "DeleteCleanup")
	awaitEvent(t, events, ProjectProfile, func(ev model.ProjectProfileEvent) bool {
		return ev.ProjectID == p.ID && ev.Profile.Status == model.ProfileReady
	})

	capture(t, s, p.ID, today, "Todo A")
	capture(t, s, p.ID, today, "Todo B")
	run1, err := s.RunBatchPlan(t.Context(), p.ID, today)
	if err != nil {
		t.Fatalf("RunBatchPlan: %v", err)
	}
	b1 := terminal(t, events, run1.ID).payload.(model.Completion).Batch
	if len(b1.ReadyTaskIDs) != 0 {
		t.Fatalf("expected both tasks blocked initially, got ready=%v", b1.ReadyTaskIDs)
	}

	var rootID string
	for _, tk := range b1.Plan.Tasks {
		if tk.Title == "Blocked Root" {
			rootID = tk.ID
		}
	}
	afterDel, err := s.DeleteTask(rootID)
	if err != nil {
		t.Fatalf("DeleteTask: %v", err)
	}
	if len(afterDel.Plan.Questions) != 0 {
		t.Fatalf("expected both direct and exclusive orphan questions dropped, got %+v", afterDel.Plan.Questions)
	}
	if len(afterDel.Plan.Tasks) != 1 || afterDel.Plan.Tasks[0].Blocked || len(afterDel.ReadyTaskIDs) != 1 {
		t.Fatalf("expected downstream task unblocked and ready after deleting blocked root, got tasks=%+v ready=%v", afterDel.Plan.Tasks, afterDel.ReadyTaskIDs)
	}
}

func TestScanProjectPageFilesPrioritizesPagesAndSkipsIgnoredDirs(t *testing.T) {
	root := t.TempDir()
	files := []string{
		"web/src/pages/ProjectBudgetPage.tsx",
		"web/src/pages/SupplierQuotePage.tsx",
		"web/src/components/EngineeringCostPanel.tsx",
		"web/src/locales/zh-CN.ts",
		"web/src/utils/format.ts",
		"node_modules/pkg/pages/IgnoredPage.tsx",
		"web/src/pages/Budget.test.tsx",
	}
	for _, rel := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("export {}"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	got := scanProjectPageFiles(root)
	if len(got) != 4 {
		t.Fatalf("expected 4 UI page/component/locale files, got %v", got)
	}
	if !strings.HasPrefix(got[0], "web/src/pages/") || !strings.HasPrefix(got[1], "web/src/pages/") {
		t.Fatalf("expected pages/ prioritized first, got %v", got)
	}
	for _, p := range got {
		if strings.Contains(p, "node_modules") || strings.Contains(p, ".test.") || strings.Contains(p, "utils/format.ts") {
			t.Fatalf("unexpected file in page index: %s", p)
		}
	}
}

func TestRepoIndexAndCodeHintsFindFullStackMatchesAndExcludeSecrets(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.go")
	if err := os.WriteFile(outside, []byte("预计毛利 OUTSIDE_SECRET"), 0644); err != nil {
		t.Fatal(err)
	}

	write := func(rel, content string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}

	write("web/src/pages/ProjectBudgetPage.tsx", "export function ProjectBudgetPage() {\n  return <div>预计毛利 / 项目人工投入 / 分段名称</div>;\n}\n")
	write("internal/handler/budget_handler.go", "package handler\n// 预算毛利与人工成本接口\nfunc GetBudgetSummary() {}\n")
	write("internal/service/budget_service.go", "package service\n// 计算原始预算毛利与工种人工投入\nfunc CalcBudgetMargin() {}\n")
	write("internal/service/budget_service_test.go", "package service\n// 预计毛利测试\nfunc TestCalcBudgetMargin() {}\n")
	write("internal/model/budget.go", "package model\ntype BudgetItem struct { SegmentName string }\n")
	write(".env", "预计毛利=TOP_SECRET_ENV\n")
	write("config/secrets.yaml", "预计毛利: TOP_SECRET_YAML\n")
	write("certs/server.pem", "预计毛利 TOP_SECRET_PEM\n")
	if err := os.Symlink(outside, filepath.Join(root, "linked_outside.go")); err != nil {
		t.Fatal(err)
	}

	idx := scanProjectRepoIndex(root)
	if len(idx.PageFiles) == 0 || idx.PageFiles[0] != "web/src/pages/ProjectBudgetPage.tsx" {
		t.Fatalf("expected ProjectBudgetPage.tsx in PageFiles, got %v", idx.PageFiles)
	}
	if len(idx.BackendFiles) < 3 {
		t.Fatalf("expected backend handler/service/model in BackendFiles, got %v", idx.BackendFiles)
	}
	for _, p := range append(append([]string(nil), idx.PageFiles...), idx.BackendFiles...) {
		if strings.Contains(p, ".env") || strings.Contains(p, "secret") || strings.Contains(p, ".pem") || strings.Contains(p, "linked_outside") {
			t.Fatalf("sensitive or symlink file leaked into repo index: %s", p)
		}
	}

	todos := []model.TodoItem{{
		ID:   "td-budget",
		Text: "把这个改成：设计人工、装配人工、厂内调试人工、厂外售后人工\n把这个改成：“原始预算项目贡献毛利”\n分段在分段名前写个序号",
	}}
	hints := searchProjectCodeHints(root, idx, todos)
	if len(hints) == 0 {
		t.Fatal("expected local pre-search to find Chinese stem code hints")
	}

	foundFrontend := false
	foundBackend := false
	for _, h := range hints {
		for _, m := range h.Matches {
			if strings.Contains(m.Path, ".env") || strings.Contains(m.Path, "secret") || strings.Contains(m.Path, ".pem") || strings.Contains(m.Path, "linked_outside") {
				t.Fatalf("secret or symlink leaked into codeHints: %+v", m)
			}
			if m.Path == "web/src/pages/ProjectBudgetPage.tsx" && m.Line == 2 {
				foundFrontend = true
			}
			if m.Path == "internal/service/budget_service.go" || m.Path == "internal/handler/budget_handler.go" {
				foundBackend = true
			}
		}
	}
	if !foundFrontend || !foundBackend {
		t.Fatalf("expected both frontend and backend matches in codeHints (fe=%v be=%v), got %+v", foundFrontend, foundBackend, hints)
	}
}

func TestProgressiveProfileLearningCompoundsAcrossRunsClarificationsAndRefresh(t *testing.T) {
	today := "2026-12-01"
	var seenSecondRunKnowledge []string
	runCount := 0

	engine := inboxPlanner{
		fakeEngine: fakeEngine{
			run: func(_ context.Context, req planner.Request, _ planner.Report) (model.Plan, model.Usage, error) {
				runCount++
				td := req.Todos[0]
				if runCount == 1 {
					return model.Plan{
						ProjectSummary: "Initial budget plan",
						Tasks: []model.Task{{
							ID: "t1", Title: "Update budget labor", Prompt: "Update budget page.",
							SourceIDs: []string{td.ID}, ImageIDs: []string{}, DependencyIDs: []string{}, Evidence: []model.Evidence{},
						}},
						Questions: []model.Question{{
							ID: "q1", Question: "四类人工单价从哪里取？",
							Basis:          "web/src/pages/BudgetPage.tsx:10 未见工种单价配置",
							Options:        []string{"按人工类别统一配置"},
							SourceIDs:      []string{td.ID},
							BlockedTaskIDs: []string{"t1"},
						}},
						Dispositions: []model.Disposition{{TodoID: td.ID, TaskIDs: []string{"t1"}, QuestionIDs: []string{"q1"}}},
						ProfileUpdates: &model.ProfileLearning{
							Modules: []model.ProfileModule{{
								Name:     "项目原始预算页",
								Area:     "web/src/pages/ProjectBudgetPage.tsx",
								Keywords: []string{"原始预算项目贡献毛利", "设计人工"},
							}},
							UIKeywords: []string{"原始预算项目贡献毛利", "物料成本明细"},
							Knowledge:  []string{"【页面映射】项目原始预算页：web/src/pages/ProjectBudgetPage.tsx"},
						},
					}, model.Usage{}, nil
				}
				if req.Profile != nil {
					seenSecondRunKnowledge = append([]string(nil), req.Profile.Knowledge...)
				}
				return model.Plan{
					ProjectSummary: "Second run with learned profile",
					Tasks: []model.Task{{
						ID: "t2", Title: "Follow-up", Prompt: "Use learned pricing rule.",
						SourceIDs: []string{td.ID}, ImageIDs: []string{}, DependencyIDs: []string{}, Evidence: []model.Evidence{},
					}},
					Questions:    []model.Question{},
					Dispositions: []model.Disposition{{TodoID: td.ID, TaskIDs: []string{"t2"}, QuestionIDs: []string{}}},
				}, model.Usage{}, nil
			},
		},
	}

	s, events := inboxService(t, engine, nil)
	enable(t, s, false)
	p := project(t, s, "HIMITBOM")
	awaitEvent(t, events, ProjectProfile, func(ev model.ProjectProfileEvent) bool {
		return ev.ProjectID == p.ID && ev.Profile.Status == model.ProfileReady
	})

	// Loop 1: Planning run piggybacks profileUpdates without extra AI calls.
	capture(t, s, p.ID, today, "修改预算人工项")
	run1, err := s.RunBatchPlan(t.Context(), p.ID, today)
	if err != nil {
		t.Fatalf("RunBatchPlan 1: %v", err)
	}
	b1 := terminal(t, events, run1.ID).payload.(model.Completion).Batch

	prof1, err := s.GetProjectProfile(p.ID)
	if err != nil {
		t.Fatalf("GetProjectProfile 1: %v", err)
	}
	if prof1.LearningCount != 1 {
		t.Fatalf("expected LearningCount=1 after first run, got %d", prof1.LearningCount)
	}
	if !strings.Contains(strings.Join(prof1.UIKeywords, ","), "原始预算项目贡献毛利") {
		t.Fatalf("expected learned UI keyword, got %v", prof1.UIKeywords)
	}
	if len(prof1.Knowledge) != 1 || !strings.Contains(prof1.Knowledge[0], "ProjectBudgetPage.tsx") {
		t.Fatalf("expected learned knowledge from run 1, got %v", prof1.Knowledge)
	}

	// A task-specific answer must stay out of the project profile.
	if _, err := s.AnswerQuestion(b1.Plan.Questions[0].ID, model.AnswerQuestionInput{
		Answer:       "按人工类别统一配置",
		RememberRule: false,
	}); err != nil {
		t.Fatalf("AnswerQuestion: %v", err)
	}
	prof2, err := s.GetProjectProfile(p.ID)
	if err != nil {
		t.Fatalf("GetProjectProfile 2: %v", err)
	}
	if prof2.LearningCount != prof1.LearningCount || len(prof2.Knowledge) != 1 {
		t.Fatalf("unexpected durable learning after a task-only answer, got count=%d knowledge=%v", prof2.LearningCount, prof2.Knowledge)
	}

	// Loop 3: Manual routing assignment harvests quoted UI labels into UIKeywords!
	tdUnassigned, err := s.AddTodo(model.AddTodoInput{
		TargetDate: today,
		Text:       "检查「工程差旅投入」统计是否重复",
	})
	if err != nil {
		t.Fatalf("AddTodo unassigned: %v", err)
	}
	if _, err := s.AssignTodoProject(tdUnassigned.ID, p.ID, ""); err != nil {
		t.Fatalf("AssignTodoProject: %v", err)
	}
	prof3, err := s.GetProjectProfile(p.ID)
	if err != nil {
		t.Fatalf("GetProjectProfile 3: %v", err)
	}
	if !strings.Contains(strings.Join(prof3.UIKeywords, ","), "工程差旅投入") {
		t.Fatalf("expected quoted UI keyword harvested on manual assignment, got %v", prof3.UIKeywords)
	}

	// The next planning run sees repository facts, not the task-only answer.
	run2, err := s.RunBatchPlan(t.Context(), p.ID, today)
	if err != nil {
		t.Fatalf("RunBatchPlan 2: %v", err)
	}
	_ = terminal(t, events, run2.ID)
	if len(seenSecondRunKnowledge) != 1 || strings.Contains(strings.Join(seenSecondRunKnowledge, "\n"), "按人工类别统一配置") {
		t.Fatalf("expected second planning run to receive accumulated knowledge, got %v", seenSecondRunKnowledge)
	}

	// Loop 4: Full re-analysis preserves accumulated Knowledge, LearningCount, and learned UIKeywords!
	if _, err := s.RefreshProjectProfile(t.Context(), p.ID); err != nil {
		t.Fatalf("RefreshProjectProfile: %v", err)
	}
	awaitEvent(t, events, ProjectProfile, func(ev model.ProjectProfileEvent) bool {
		return ev.ProjectID == p.ID && ev.Profile.Status == model.ProfileReady
	})
	prof4, err := s.GetProjectProfile(p.ID)
	if err != nil {
		t.Fatalf("GetProjectProfile 4: %v", err)
	}
	if len(prof4.Knowledge) != 1 || prof4.LearningCount < 2 {
		t.Fatalf("expected full refresh to preserve Knowledge and LearningCount, got count=%d knowledge=%v", prof4.LearningCount, prof4.Knowledge)
	}
	if !strings.Contains(strings.Join(prof4.UIKeywords, ","), "原始预算项目贡献毛利") {
		t.Fatalf("expected full refresh to preserve learned UI keywords, got %v", prof4.UIKeywords)
	}

	// User can prune outdated learned facts cleanly via UpdateProjectKnowledge.
	prof5, err := s.UpdateProjectKnowledge(p.ID, nil)
	if err != nil {
		t.Fatalf("UpdateProjectKnowledge: %v", err)
	}
	if len(prof5.Knowledge) != 0 {
		t.Fatalf("expected no knowledge facts after user prune, got %v", prof5.Knowledge)
	}
}

type taskQAPlanner struct {
	inboxPlanner
	ask func(context.Context, planner.TaskQARequest) (planner.TaskQAResult, error)
}

func (p taskQAPlanner) AskTask(ctx context.Context, _ model.Settings, req planner.TaskQARequest) (planner.TaskQAResult, error) {
	return p.ask(ctx, req)
}

func TestTargetedTaskQAAndAdjustRegeneratesUnfinishedOnly(t *testing.T) {
	today := "2026-12-01"
	var (
		qaReq     planner.TaskQARequest
		adjustReq planner.Request
		runStep   int
	)

	engine := taskQAPlanner{
		inboxPlanner: inboxPlanner{
			fakeEngine: fakeEngine{
				run: func(_ context.Context, req planner.Request, _ planner.Report) (model.Plan, model.Usage, error) {
					runStep++
					if runStep == 1 {
						td := req.Todos[0]
						return model.Plan{
							ProjectSummary: "Initial 4 tasks",
							Tasks: []model.Task{
								{ID: "done_pre", Title: "Done Prereq", Prompt: "Done prereq", SourceIDs: []string{td.ID}, ImageIDs: []string{}, DependencyIDs: []string{}, Evidence: []model.Evidence{}},
								{ID: "target", Title: "Target Labor Split", Prompt: "Original 4 labor types", SourceIDs: []string{td.ID}, ImageIDs: []string{}, DependencyIDs: []string{"done_pre"}, Evidence: []model.Evidence{}},
								{ID: "down", Title: "Downstream Summary", Prompt: "Sum 4 labor types", SourceIDs: []string{td.ID}, ImageIDs: []string{}, DependencyIDs: []string{"target"}, Evidence: []model.Evidence{}},
								{ID: "other", Title: "Unrelated Procurement", Prompt: "Keep untouched", SourceIDs: []string{td.ID}, ImageIDs: []string{}, DependencyIDs: []string{}, Evidence: []model.Evidence{}},
							},
							Questions:    []model.Question{},
							Dispositions: []model.Disposition{{TodoID: td.ID, TaskIDs: []string{"done_pre", "target", "down", "other"}, QuestionIDs: []string{}}},
						}, model.Usage{}, nil
					}
					adjustReq = req
					td := req.Todos[0]
					targetID := req.TargetTaskIDs[0]
					downID := req.RelatedTaskIDs[0]
					return model.Plan{
						ProjectSummary: "Adjusted target and unfinished downstream only",
						Tasks: []model.Task{
							{
								ID: "target_v2", Title: "Target Labor Split (5 stages)", Prompt: "Updated 5 labor types",
								SourceIDs: []string{td.ID}, ImageIDs: []string{}, DependencyIDs: []string{},
								ReplacesCarriedIDs: []string{targetID}, Evidence: []model.Evidence{},
							},
							{
								ID: "down_v2", Title: "Downstream Summary (5 stages)", Prompt: "Sum 5 labor types",
								SourceIDs: []string{td.ID}, ImageIDs: []string{}, DependencyIDs: []string{"target_v2"},
								ReplacesCarriedIDs: []string{downID}, Evidence: []model.Evidence{},
							},
						},
						Questions:    []model.Question{},
						Dispositions: []model.Disposition{{TodoID: td.ID, TaskIDs: []string{"target_v2", "down_v2"}, QuestionIDs: []string{}}},
					}, model.Usage{}, nil
				},
			},
		},
		ask: func(_ context.Context, req planner.TaskQARequest) (planner.TaskQAResult, error) {
			qaReq = req
			return planner.TaskQAResult{
				Answer:              "后端已在 internal/model/budget.go:18 定义了工种单价表，拆成 5 类只需扩展枚举并联动汇总。",
				SuggestedAdjustment: "将四类人工扩展为五类并同步更新汇总口径",
				Evidence:            []model.Evidence{{Path: "internal/model/budget.go", Line: 18, Note: "工种单价结构"}},
			}, nil
		},
	}

	s, events := inboxService(t, engine, nil)
	enable(t, s, false)
	p := project(t, s, "HIMITBOM")
	awaitEvent(t, events, ProjectProfile, func(ev model.ProjectProfileEvent) bool {
		return ev.ProjectID == p.ID && ev.Profile.Status == model.ProfileReady
	})

	capture(t, s, p.ID, today, "Initial batch")
	run1, err := s.RunBatchPlan(t.Context(), p.ID, today)
	if err != nil {
		t.Fatalf("RunBatchPlan: %v", err)
	}
	b1 := terminal(t, events, run1.ID).payload.(model.Completion).Batch
	var donePreID, targetID, downID, otherID string
	for _, tk := range b1.Plan.Tasks {
		switch tk.Title {
		case "Done Prereq":
			donePreID = tk.ID
		case "Target Labor Split":
			targetID = tk.ID
		case "Downstream Summary":
			downID = tk.ID
		case "Unrelated Procurement":
			otherID = tk.ID
		}
	}
	if _, err := s.SetTaskDone(donePreID, true); err != nil {
		t.Fatalf("SetTaskDone: %v", err)
	}

	// Completed task MUST be rejected for both Q&A and adjustment.
	if _, err := s.AskTaskQuestion(t.Context(), model.AskTaskInput{
		ProjectID: p.ID, TargetDate: today, TargetTaskIDs: []string{donePreID}, Question: "能改吗？",
	}); err == nil || model.PublicError(err).Code != model.Conflict {
		t.Fatalf("expected conflict error when asking on completed task, got %v", err)
	}
	if _, err := s.AdjustTasks(t.Context(), model.AddTodoInput{
		ProjectID: p.ID, TargetDate: today, TargetTaskIDs: []string{donePreID}, Text: "调整已完成任务",
	}); err == nil || model.PublicError(err).Code != model.Conflict {
		t.Fatalf("expected conflict error when adjusting completed task, got %v", err)
	}

	// Q&A on unfinished targetTask receives unfinished downstream only (NOT completed prereq, NOT unrelated).
	afterQA, err := s.AskTaskQuestion(t.Context(), model.AskTaskInput{
		ProjectID: p.ID, TargetDate: today, TargetTaskIDs: []string{targetID}, Question: "后端有工种单价表吗？",
	})
	if err != nil {
		t.Fatalf("AskTaskQuestion: %v", err)
	}
	if len(qaReq.TargetTasks) != 1 || qaReq.TargetTasks[0].ID != targetID {
		t.Fatalf("unexpected QA targetTasks: %+v", qaReq.TargetTasks)
	}
	if len(qaReq.RelatedTasks) != 1 || qaReq.RelatedTasks[0].ID != downID {
		t.Fatalf("expected only unfinished downstream task in QA relatedTasks, got %+v", qaReq.RelatedTasks)
	}
	var savedDiscussions int
	for _, tk := range afterQA.Plan.Tasks {
		if tk.ID == targetID {
			savedDiscussions = len(tk.Discussions)
		}
	}
	if savedDiscussions != 1 {
		t.Fatalf("expected 1 persisted discussion on target task, got %d", savedDiscussions)
	}

	// Targeted adjustment immediately starts regeneration and preserves discussions, done task, and unrelated task.
	adjRes, err := s.AdjustTasks(t.Context(), model.AddTodoInput{
		ProjectID: p.ID, TargetDate: today, TargetTaskIDs: []string{targetID}, Text: "拆成五类并同步更新汇总口径",
	})
	if err != nil {
		t.Fatalf("AdjustTasks: %v", err)
	}
	b2 := terminal(t, events, adjRes.Run.ID).payload.(model.Completion).Batch
	if len(adjustReq.TargetTaskIDs) != 1 || adjustReq.TargetTaskIDs[0] != targetID {
		t.Fatalf("expected TargetTaskIDs=[%s], got %v", targetID, adjustReq.TargetTaskIDs)
	}
	if len(adjustReq.RelatedTaskIDs) != 1 || adjustReq.RelatedTaskIDs[0] != downID {
		t.Fatalf("expected RelatedTaskIDs=[%s], got %v", downID, adjustReq.RelatedTaskIDs)
	}

	for _, task := range adjustReq.CarriedTasks {
		if len(task.Discussions) > 0 {
			t.Fatal("an unaccepted suggestion entered the regeneration context")
		}
	}
	var sawDonePre, sawTargetV2WithQA, sawDownV2, sawUnrelated bool
	for _, tk := range b2.Plan.Tasks {
		switch tk.Title {
		case "Done Prereq":
			sawDonePre = tk.Done && tk.ID == donePreID
		case "Target Labor Split (5 stages)":
			sawTargetV2WithQA = !tk.Done && len(tk.Discussions) == 1 && tk.Discussions[0].Archived
		case "Downstream Summary (5 stages)":
			sawDownV2 = !tk.Done
		case "Unrelated Procurement":
			sawUnrelated = !tk.Done && tk.ID == otherID
		}
	}
	if len(b2.Plan.Tasks) != 4 || !sawDonePre || !sawTargetV2WithQA || !sawDownV2 || !sawUnrelated {
		t.Fatalf("unexpected adjusted batch tasks: %+v", b2.Plan.Tasks)
	}
}
