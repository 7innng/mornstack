package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/7innng/mornstack/internal/media"
	"github.com/7innng/mornstack/internal/model"
	"github.com/7innng/mornstack/internal/planner"
	"github.com/7innng/mornstack/internal/scheduler"
	"github.com/7innng/mornstack/internal/store"
)

// RunBatchPlan claims and queues a snapshot. The caller's context controls
// admission; CancelRun or Close controls the accepted job.
func (s *Service) RunBatchPlan(ctx context.Context, projectID, targetDate string) (model.PlanRun, error) {
	run, err := s.queuePlan(ctx, projectID, targetDate, model.Manual, time.Time{}, false)
	return run, public(err)
}

// ReplanBatch queues a manual planning run; when includeCarried is true, it
// forces a fresh revision and asks the planner to re-verify and refresh all
// unfinished carried-over tasks (even if there are zero raw todos on that date).
func (s *Service) ReplanBatch(ctx context.Context, projectID, targetDate string, includeCarried bool) (model.PlanRun, error) {
	run, err := s.queuePlan(ctx, projectID, targetDate, model.Manual, time.Time{}, includeCarried)
	return run, public(err)
}

func (s *Service) queue(ctx context.Context, projectID, targetDate string, trigger model.Trigger, slotTime time.Time) (model.PlanRun, error) {
	return s.queuePlan(ctx, projectID, targetDate, trigger, slotTime, false)
}

func (s *Service) queuePlan(ctx context.Context, projectID, targetDate string, trigger model.Trigger, slotTime time.Time, includeCarried bool) (model.PlanRun, error) {
	if err := model.CheckDate(targetDate); err != nil {
		return model.PlanRun{}, err
	}
	queued := false
	defer func() {
		if queued {
			s.emitQueue()
		}
	}()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return model.PlanRun{}, model.NewError(model.Canceled, "Mornstack is closing.")
	}
	record, err := s.store.GetSettings(ctx)
	if err != nil {
		return model.PlanRun{}, err
	}
	settings := record.Settings
	if !settings.ConsentGranted {
		return model.PlanRun{}, model.NewError(model.ConsentRequired, "Confirm what data is sent before planning.")
	}
	if trigger == model.AutoToday {
		if !settings.AutoPlanTodayEnabled || targetDate != s.now().Format(model.DateLayout) {
			return model.PlanRun{}, model.NewError(model.Canceled, "Today's automatic planning slot is no longer enabled.")
		}
		matches, err := s.store.MatchesTodayDispatch(ctx, projectID, targetDate, slotTime)
		if err != nil {
			return model.PlanRun{}, err
		}
		if !matches {
			return model.PlanRun{}, model.NewError(model.Canceled, "Today's planning delay was reset by new material.")
		}
	}
	if trigger == model.Nightly && (!settings.NightlyEnabled || slotTime.Before(record.NightlySince)) {
		return model.PlanRun{}, model.NewError(model.Canceled, "This nightly slot is not enabled.")
	}
	limit := maxPendingPlans
	if trigger == model.Nightly {
		limit -= 8 // Reserve room for interactive planning during a nightly batch.
	}
	if len(s.pending) >= limit {
		run, found, err := s.store.CurrentRun(ctx, projectID, targetDate)
		if err != nil || found {
			return run, err
		}
		return model.PlanRun{}, model.NewError(model.Conflict, "The planning queue is full. Try again when a run finishes.")
	}
	run, claimed, err := s.store.ClaimRunWithOptions(ctx, model.PlanRun{
		ID: id(), ProjectID: projectID, TargetDate: targetDate, Trigger: trigger, CreatedAt: s.now(),
	}, includeCarried, includeCarried)
	if err != nil || !claimed {
		return run, err
	}
	runCtx, cancel := context.WithCancel(s.ctx)
	job := &job{run: run, ctx: runCtx, cancel: cancel, includeCarried: includeCarried}
	// Cancel any older active/queued run for the same project & date since its
	// revision is now superseded and can never publish a batch.
	for _, existing := range s.active {
		if existing.run.ProjectID == projectID && existing.run.TargetDate == targetDate && existing.run.ID != run.ID {
			existing.superseded = true
			existing.cancel()
		}
	}
	s.active[run.ID] = job
	s.pending = append(s.pending, job)
	queued = true
	s.signalWork()
	return run, nil
}

func (s *Service) CancelRun(runID string) error {
	s.mu.Lock()
	job := s.active[runID]
	if job == nil {
		s.mu.Unlock()
		return model.NewError(model.NotFound, "This planning run is no longer active.")
	}
	job.cancel()
	s.mu.Unlock()
	s.signalWork()
	return nil
}

func (s *Service) GetLatestBatch(projectID, targetDate string) (*model.Batch, error) {
	if err := model.CheckDate(targetDate); err != nil {
		return nil, err
	}
	batch, err := s.store.LatestBatch(s.ctx, projectID, targetDate)
	if err != nil {
		if model.PublicError(err).Code == model.NotFound {
			return nil, nil
		}
		return nil, public(err)
	}
	return &batch, nil
}

func (s *Service) SetTaskDone(taskID string, done bool) (model.Task, error) {
	_, task, err := s.store.CompleteTask(s.ctx, taskID, model.CompleteTaskInput{Done: done}, s.now())
	return task, public(err)
}

func (s *Service) CompleteTask(taskID string, input model.CompleteTaskInput) (model.Batch, model.Task, error) {
	batch, task, err := s.store.CompleteTask(s.ctx, taskID, input, s.now())
	if err == nil {
		s.send(PlanUpdated, batch)
	}
	return batch, task, public(err)
}

func (s *Service) CompleteTaskByNumber(projectID string, number int, input model.CompleteTaskInput) (model.Batch, model.Task, error) {
	_, found, err := s.store.FindTaskByNumber(s.ctx, projectID, number)
	if err != nil {
		return model.Batch{}, model.Task{}, public(err)
	}
	return s.CompleteTask(found.ID, input)
}

func (s *Service) UpdateTaskCompletionMeta(taskID, prNumber, prURL, note string) (model.Batch, model.Task, error) {
	batch, task, err := s.store.UpdateTaskCompletionMeta(s.ctx, taskID, prNumber, prURL, note)
	if err == nil {
		s.send(PlanUpdated, batch)
	}
	return batch, task, public(err)
}

func (s *Service) FindTaskByNumber(projectID string, number int) (model.Batch, model.Task, error) {
	batch, task, err := s.store.FindTaskByNumber(s.ctx, projectID, number)
	return batch, task, public(err)
}

func (s *Service) ListProjectBatches(projectID string) ([]model.Batch, error) {
	batches, err := s.store.ListProjectBatches(s.ctx, projectID)
	return batches, public(err)
}

func (s *Service) GetTodosByIDs(ids []string) ([]model.TodoItem, error) {
	items, err := s.store.GetTodosByIDs(s.ctx, ids)
	return items, public(err)
}

func (s *Service) ImageFilePath(img model.Image) (string, error) {
	return s.archive.Path(img)
}

func (s *Service) DataDir() string {
	return s.dataDir
}

func (s *Service) Now() time.Time {
	return s.now()
}

func (s *Service) DeleteTask(taskID string) (model.Batch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	batch, err := s.store.DeleteTask(s.ctx, taskID)
	if err == nil {
		s.collect()
	}
	return batch, public(err)
}

// AnswerQuestion writes the user's clarification Q&A directly into the blocked
// task prompt(s), unblocks the task and its dependents immediately without
// re-running AI, and optionally records the rule as durable project memory.
func (s *Service) AnswerQuestion(questionID string, input model.AnswerQuestionInput) (model.Batch, error) {
	answer := strings.TrimSpace(input.Answer)
	if answer == "" && len(input.Images) == 0 {
		return model.Batch{}, model.NewError(model.InvalidInput, "Enter an answer or attach at least one screenshot.")
	}
	if answer == "" {
		answer = "见补充截图"
	}
	if len(answer) > 8192 {
		return model.Batch{}, model.NewError(model.InputTooLarge, "The clarification answer is too long.")
	}
	s.mu.Lock()
	images, err := s.archive.SaveImages(nil, input.Images)
	if err != nil {
		s.collect()
		s.mu.Unlock()
		return model.Batch{}, public(err)
	}
	batch, question, err := s.store.AnswerQuestion(s.ctx, questionID, answer, images)
	if err != nil {
		s.collect()
		s.mu.Unlock()
		return model.Batch{}, public(err)
	}
	s.mu.Unlock()

	if input.RememberRule {
		rule := strings.TrimRight(strings.TrimSpace(question.Question), "？?") + "：" + answer
		if _, err := s.AppendProjectMemory(batch.ProjectID, rule); err != nil {
			return batch, public(err)
		}
	}

	return batch, nil
}

func (s *Service) DismissQuestion(questionID string) (model.Batch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	batch, err := s.store.DismissQuestion(s.ctx, questionID)
	if err == nil {
		s.collect()
	}
	return batch, public(err)
}

// AdjustTasks records a targeted adjustment material referencing one or more
// unfinished tasks (@#n) and immediately queues an incremental planning run to
// regenerate those tasks (plus any impacted unfinished related tasks).
func (s *Service) AdjustTasks(ctx context.Context, input model.AddTodoInput) (model.AdjustTasksResult, error) {
	if len(input.TargetTaskIDs) == 0 {
		return model.AdjustTasksResult{}, model.NewError(model.InvalidInput, "Select at least one unfinished task to adjust.")
	}
	if strings.TrimSpace(input.ProjectID) == "" {
		return model.AdjustTasksResult{}, model.NewError(model.InvalidInput, "Target project is required.")
	}
	settings, err := s.GetSettings()
	if err != nil {
		return model.AdjustTasksResult{}, err
	}
	if !settings.ConsentGranted {
		return model.AdjustTasksResult{}, model.NewError(model.ConsentRequired, "Confirm what data is sent before adjusting tasks.")
	}
	todo, err := s.AddTodo(input)
	if err != nil {
		return model.AdjustTasksResult{}, err
	}
	run, err := s.RunBatchPlan(ctx, todo.ProjectID, todo.TargetDate)
	if err != nil {
		return model.AdjustTasksResult{Todo: todo}, err
	}
	return model.AdjustTasksResult{Todo: todo, Run: run}, nil
}

// AskTaskQuestion answers a codebase-grounded question about one or more
// unfinished planned tasks without modifying their prompts, and persists the
// Q&A record on the primary target task.
func (s *Service) AskTaskQuestion(ctx context.Context, input model.AskTaskInput) (model.Batch, error) {
	if err := model.CheckDate(input.TargetDate); err != nil {
		return model.Batch{}, err
	}
	question := strings.TrimSpace(input.Question)
	if question == "" && len(input.Images) == 0 {
		return model.Batch{}, model.NewError(model.InvalidInput, "Enter a question or attach at least one screenshot.")
	}
	if question == "" {
		question = "结合截图回答并分析此任务"
	}
	if len(question) > planner.MaxTodoTextBytes {
		return model.Batch{}, model.NewError(model.InputTooLarge, "The question is too long.")
	}
	settings, err := s.GetSettings()
	if err != nil {
		return model.Batch{}, err
	}
	if !settings.ConsentGranted {
		return model.Batch{}, model.NewError(model.ConsentRequired, "Confirm what data is sent before asking Codex.")
	}
	asker, ok := s.planner.(interface {
		AskTask(context.Context, model.Settings, planner.TaskQARequest) (planner.TaskQAResult, error)
	})
	if !ok {
		return model.Batch{}, model.NewError(model.Internal, "Task Q&A is unavailable on the current planner.")
	}

	qaCtx, cancel := s.linkedContext(ctx, min(s.timeout, 5*time.Minute))
	defer cancel()
	release, err := s.waitRuntime(qaCtx)
	if err != nil {
		return model.Batch{}, public(err)
	}
	defer release()
	// Read the current task version and connection after any queue wait.
	s.mu.Lock()
	current, err := s.GetSettings()
	if err == nil && (!current.ConsentGranted || current.ConnectionMode != settings.ConnectionMode || current.BaseURL != settings.BaseURL || current.Model != settings.Model) {
		err = model.NewError(model.ConsentRequired, "连接或授权已变更，请重新发起提问。")
	}
	s.taskQACancel = cancel
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.taskQACancel = nil
		s.mu.Unlock()
	}()
	if err != nil {
		return model.Batch{}, err
	}
	project, batch, targets, related, err := s.store.ValidateUnfinishedTargets(qaCtx, input.ProjectID, input.TargetDate, input.TargetTaskIDs)
	if err != nil {
		return model.Batch{}, public(err)
	}

	qaItemID := "task_qa:" + id()
	qaStarted := s.now()
	s.setActiveItem(&model.QueueItem{
		ID:         qaItemID,
		Kind:       model.QueueTaskQA,
		State:      model.QueueRunning,
		Title:      project.Name,
		ProjectID:  project.ID,
		TargetDate: input.TargetDate,
		Stage:      "starting",
		Detail:     "正在结合代码库分析任务问题…",
		StartedAt:  &qaStarted,
		CanCancel:  true,
	})
	s.emitQueue()
	defer func() {
		s.mu.Lock()
		if s.activeItem != nil && s.activeItem.ID == qaItemID {
			s.activeItem = nil
		}
		s.mu.Unlock()
		s.emitQueue()
	}()

	// Stage any newly attached question screenshots into an ephemeral directory
	// using archive validation so they never collide with garbage collection.
	var extraImages []planner.QuestionImage
	if len(input.Images) > 0 {
		tmpDir, merr := os.MkdirTemp("", "mornstack-qa.")
		if merr != nil {
			return model.Batch{}, public(merr)
		}
		defer os.RemoveAll(tmpDir)

		archive, err := media.Open(tmpDir)
		if err != nil {
			return model.Batch{}, public(err)
		}
		if len(input.Images) > media.MaxImagesPerTodo {
			return model.Batch{}, model.NewError(model.InputTooLarge, "一次提问最多可附 16 张截图。")
		}
		saved, err := archive.SaveImages(nil, input.Images)
		if err != nil {
			return model.Batch{}, public(err)
		}
		for _, img := range saved {
			path, err := archive.Path(img)
			if err != nil {
				return model.Batch{}, public(err)
			}
			extraImages = append(extraImages, planner.QuestionImage{Path: path, SizeBytes: img.SizeBytes})
		}
	}

	imgPaths := make(map[string]string)
	imgSizes := make(map[string]int64)
	srcByID := make(map[string]model.Image, len(batch.SourceImages))
	for _, im := range batch.SourceImages {
		srcByID[im.ID] = im
	}
	seedIDs := make([]string, 0, len(targets)+len(related))
	for _, t := range targets {
		seedIDs = append(seedIDs, t.ID)
	}
	for _, t := range related {
		seedIDs = append(seedIDs, t.ID)
	}
	implicitIDs := findImplicitRelatedTaskIDs(seedIDs, batch.Plan.Tasks)
	var implicitTasks []model.Task
	if len(implicitIDs) > 0 {
		taskByID := make(map[string]model.Task, len(batch.Plan.Tasks))
		for _, t := range batch.Plan.Tasks {
			taskByID[t.ID] = t
		}
		for _, iid := range implicitIDs {
			if t, ok := taskByID[iid]; ok && !t.Done {
				implicitTasks = append(implicitTasks, t)
			}
		}
	}
	otherDateTasks := s.listOtherDateUnfinished(project.ID, input.TargetDate, 16)

	for _, list := range [][]model.Task{targets, related, implicitTasks} {
		for _, t := range list {
			for _, imgID := range t.ImageIDs {
				if _, seen := imgPaths[imgID]; seen {
					continue
				}
				if im, ok := srcByID[imgID]; ok {
					if p, perr := s.archive.Path(im); perr == nil {
						if info, statErr := os.Stat(p); statErr == nil && info.Mode().IsRegular() {
							imgPaths[imgID] = p
							imgSizes[imgID] = im.SizeBytes
						}
					}
				}
			}
		}
	}

	var repoIdx repoIndex
	var codeHints []planner.CodeHint
	if current.ConnectionMode != model.API {
		repoIdx = scanProjectRepoIndex(project.Path)
		hintTodos := []model.TodoItem{{ID: "qa", Text: question}}
		for _, t := range targets {
			hintTodos = append(hintTodos, model.TodoItem{ID: t.ID, Text: t.Title + "\n" + t.Prompt})
		}
		codeHints = searchProjectCodeHints(project.Path, repoIdx, hintTodos)
	}
	req := planner.TaskQARequest{
		Project:              project,
		PageFiles:            repoIdx.PageFiles,
		BackendFiles:         repoIdx.BackendFiles,
		CodeHints:            codeHints,
		TargetTasks:          targets,
		RelatedTasks:         related,
		ImplicitRelatedTasks: implicitTasks,
		OtherDateTasks:       otherDateTasks,
		Question:             question,
		ExtraImages:          extraImages,
		ImagePaths:           imgPaths,
		ImageSizes:           imgSizes,
	}
	if prof, perr := s.store.GetProjectProfile(s.ctx, project.ID); perr == nil {
		req.Profile = &prof
	}

	var res planner.TaskQAResult
	if streamAsker, ok := s.planner.(interface {
		AskTaskWithProgress(context.Context, model.Settings, planner.TaskQARequest, planner.StreamReport) (planner.TaskQAResult, error)
	}); ok {
		res, err = streamAsker.AskTaskWithProgress(qaCtx, current, req, func(u planner.StreamUpdate) {
			stage := u.Stage
			if stage == "" {
				stage = "readingProject"
			}
			if s.updateActiveProgress(qaItemID, stage, u.Detail, u.StepCount, u.FilesRead) {
				s.emitQueue()
			}
		})
	} else {
		res, err = asker.AskTask(qaCtx, current, req)
	}
	if err != nil {
		return model.Batch{}, public(err)
	}

	qa := model.TaskQA{
		ID:                  id(),
		Question:            question,
		Answer:              res.Answer,
		SuggestedAdjustment: res.SuggestedAdjustment,
		Evidence:            res.Evidence,
		CreatedAt:           s.now(),
	}
	updated, err := s.store.AppendTaskDiscussion(context.Background(), input.ProjectID, input.TargetDate, input.TargetTaskIDs, qa)
	return updated, public(err)
}

func (s *Service) DeferTaskToPlan(taskID string, input model.MoveTodoInput) (model.Batch, error) {
	now := s.now()
	date, err := model.ResolveDate(input.TargetDate, input.DateChoice, now)
	if err != nil {
		return model.Batch{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	batch, err := s.store.DeferTaskToPlan(s.ctx, taskID, date, id(), now)
	if err == nil {
		s.collect()
	}
	return batch, public(err)
}

func (s *Service) ListActiveRuns() ([]model.PlanRun, error) {
	runs, err := s.store.ListActiveRuns(s.ctx)
	return runs, public(err)
}

func (s *Service) ListRecentRuns(projectID string) ([]model.PlanRun, error) {
	runs, err := s.store.ListRecentRuns(s.ctx, projectID)
	return runs, public(err)
}

func (s *Service) execute(job *job) {
	ctx, run := job.ctx, job.run
	started := s.now()
	title := "项目"
	if project, err := s.store.GetProject(ctx, run.ProjectID); err == nil {
		title = project.Name
	}
	s.setActiveItem(&model.QueueItem{
		ID:         "plan:" + run.ID,
		Kind:       model.QueuePlan,
		State:      model.QueueRunning,
		Title:      title,
		ProjectID:  run.ProjectID,
		TargetDate: run.TargetDate,
		Trigger:    run.Trigger,
		Stage:      "queued",
		StartedAt:  &started,
		CanCancel:  true,
	})
	s.emitQueue()
	s.progress(run, "queued", model.Usage{})
	if err := ctx.Err(); err != nil {
		s.finish(ctx, run, nil, nil, false, "", nil, err)
		return
	}
	record, err := s.store.GetSettings(ctx)
	if err != nil || !record.Settings.ConsentGranted {
		if err == nil {
			err = model.NewError(model.ConsentRequired, "Confirm what data is sent before planning.")
		}
		s.finish(ctx, run, nil, nil, false, "", nil, err)
		return
	}
	if run.Trigger == model.AutoToday && (!record.Settings.AutoPlanTodayEnabled || run.TargetDate != s.now().Format(model.DateLayout)) {
		s.finish(ctx, run, nil, nil, false, "", nil, context.Canceled)
		return
	}
	snapshot, err := s.store.LoadSnapshot(ctx, run)
	if err != nil {
		s.finish(ctx, run, nil, nil, false, "", nil, err)
		return
	}
	if snapshot.Existing != nil {
		job.originalQuestions = snapshot.Existing.Plan.Questions
	}
	now := s.now()
	run.StartedAt, run.State = &now, model.Running
	if err := s.store.StartRun(context.Background(), run); err != nil {
		s.finish(ctx, run, nil, nil, false, "", nil, err)
		return
	}
	if len(snapshot.Todos) == 0 && !job.includeCarried {
		s.finish(ctx, run, nil, nil, false, "", nil, model.NewError(model.Superseded, "There is no new material left to plan."))
		return
	}
	runCtx, stop := context.WithTimeout(ctx, s.timeout)
	defer stop()
	tracker := &progressTracker{}
	if record.Settings.ConnectionMode != model.API {
		s.progressStream(run, planner.StreamUpdate{
			Stage:    "starting",
			Detail:   "正在扫描项目索引与代码线索",
			StepID:   "stage:index",
			StepKind: "list",
			StepDone: false,
		}, tracker)
	}
	req, images, err := s.request(snapshot, job.includeCarried, record.Settings.ConnectionMode)
	if err != nil {
		s.finish(runCtx, run, nil, nil, false, "", nil, err)
		return
	}
	if len(req.PageFiles) > 0 || len(req.BackendFiles) > 0 || len(req.CodeHints) > 0 {
		s.progressStream(run, planner.StreamUpdate{
			Stage:    "starting",
			Detail:   fmt.Sprintf("已扫描项目索引（%d 个页面 / %d 个后端文件 / %d 条线索）", len(req.PageFiles), len(req.BackendFiles), len(req.CodeHints)),
			StepID:   "stage:index",
			StepKind: "list",
			StepDone: true,
		}, tracker)
	}
	if req.Profile != nil {
		job.profileNotes = req.Profile.Notes
	}
	var plan model.Plan
	var usage model.Usage
	if streamPlanner, ok := s.planner.(interface {
		RunWithProgress(context.Context, model.Settings, planner.Request, planner.StreamReport) (model.Plan, model.Usage, error)
	}); ok {
		plan, usage, err = streamPlanner.RunWithProgress(runCtx, record.Settings, req, func(update planner.StreamUpdate) {
			s.progressStream(run, update, tracker)
		})
	} else {
		plan, usage, err = s.planner.Run(runCtx, record.Settings, req, func(stage string, usage model.Usage) {
			s.progressStream(run, planner.StreamUpdate{Stage: stage, Usage: usage}, tracker)
		})
	}
	run.Usage = usage
	if err == nil {
		s.progressStream(run, planner.StreamUpdate{
			Stage:    "validating",
			Detail:   "正在校验任务拆解、依赖关系与引用证据",
			StepID:   "stage:validate",
			StepKind: "stage",
			StepDone: false,
			Usage:    usage,
		}, tracker)
		plan, err = planner.ValidateWithRequest(plan, snapshot.Todos, req.CarriedTasks, req.OtherDateTasks)
		if err == nil {
			err = planner.ValidateRefreshScope(plan, req)
		}
	}
	if err == nil {
		updatedNotes := plan.UpdatedProjectNotes
		profileUpdates := plan.ProfileUpdates
		planner.ScopeIDs(&plan, run.ID)
		s.finish(runCtx, run, &plan, images, req.OrganizeNotes, updatedNotes, profileUpdates, nil)
		return
	}
	s.finish(runCtx, run, nil, nil, false, "", nil, err)
}

func (s *Service) request(snapshot store.Snapshot, includeCarried bool, connection model.ConnectionMode) (planner.Request, []model.Image, error) {
	today := s.now().Format(model.DateLayout)

	// Collect any explicitly targeted unfinished tasks (@#n) from pending todos
	// and expand to their unfinished dependency-connected neighborhood.
	var targetTaskIDs []string
	var relatedTaskIDs []string
	var implicitRelatedTaskIDs []string
	targetSet := make(map[string]bool)
	relatedSet := make(map[string]bool)
	implicitSet := make(map[string]bool)
	if existing := snapshot.Existing; existing != nil {
		unfinishedByID := make(map[string]model.Task, len(existing.Plan.Tasks))
		for _, task := range existing.Plan.Tasks {
			if !task.Done {
				unfinishedByID[task.ID] = task
			}
		}
		for _, todo := range snapshot.Todos {
			for _, tid := range todo.TargetTaskIDs {
				if _, ok := unfinishedByID[tid]; !ok {
					return planner.Request{}, nil, model.NewError(model.Superseded, "所选任务已完成、移走或被替换，请重新选择。")
				}
				if !targetSet[tid] {
					targetSet[tid] = true
					targetTaskIDs = append(targetTaskIDs, tid)
				}
			}
		}
		if len(targetTaskIDs) > 0 {
			relatedTaskIDs = store.UnfinishedRelatedTaskIDs(targetTaskIDs, existing.Plan.Tasks)
			for _, rid := range relatedTaskIDs {
				relatedSet[rid] = true
			}
			seeds := make([]string, 0, len(targetTaskIDs)+len(relatedTaskIDs))
			seeds = append(seeds, targetTaskIDs...)
			seeds = append(seeds, relatedTaskIDs...)
			implicitRelatedTaskIDs = findImplicitRelatedTaskIDs(seeds, existing.Plan.Tasks)
			for _, iid := range implicitRelatedTaskIDs {
				implicitSet[iid] = true
			}
		}
	}

	var repoIdx repoIndex
	var codeHints []planner.CodeHint
	if connection != model.API {
		repoIdx = scanProjectRepoIndex(snapshot.Project.Path)
		hintTodos := append([]model.TodoItem(nil), snapshot.Todos...)
		if existing := snapshot.Existing; existing != nil {
			if len(targetTaskIDs) > 0 {
				for _, task := range existing.Plan.Tasks {
					if !task.Done && (targetSet[task.ID] || relatedSet[task.ID] || implicitSet[task.ID]) {
						hintTodos = append(hintTodos, model.TodoItem{ID: task.ID, Text: task.Title + "\n" + task.Prompt})
					}
				}
			} else if len(hintTodos) == 0 && includeCarried {
				for _, task := range existing.Plan.Tasks {
					if !task.Done {
						hintTodos = append(hintTodos, model.TodoItem{ID: task.ID, Text: task.Title + "\n" + task.Prompt})
					}
				}
			}
		}
		codeHints = searchProjectCodeHints(snapshot.Project.Path, repoIdx, hintTodos)
	}
	req := planner.Request{
		Project:                snapshot.Project,
		PageFiles:              repoIdx.PageFiles,
		BackendFiles:           repoIdx.BackendFiles,
		CodeHints:              codeHints,
		TargetDate:             snapshot.Run.TargetDate,
		Todos:                  snapshot.Todos,
		TargetTaskIDs:          targetTaskIDs,
		RelatedTaskIDs:         relatedTaskIDs,
		ImplicitRelatedTaskIDs: implicitRelatedTaskIDs,
		OtherDateTasks:         snapshot.OtherDateTasks,
		IncludeCarried:         includeCarried,
		ImagePaths:             make(map[string]string),
		ImageSizes:             make(map[string]int64),
	}
	hasMemorySignal := false
	for _, todo := range snapshot.Todos {
		if strings.Contains(todo.Text, "[长期记住]") || strings.Contains(todo.Text, "[已澄清]") {
			hasMemorySignal = true
			break
		}
	}
	if profile, err := s.store.GetProjectProfile(s.ctx, snapshot.Project.ID); err == nil {
		req.Profile = &profile
		if profile.NotesOrganizedDate != today || hasMemorySignal {
			req.OrganizeNotes = true
		}
	}

	images := make([]model.Image, 0)
	attachImage := func(image model.Image, strict bool) error {
		if _, exists := req.ImagePaths[image.ID]; exists {
			return nil
		}
		path, err := s.archive.Path(image)
		if err != nil {
			if strict {
				return err
			}
			return nil
		}
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
			if strict {
				return model.NewError(model.InvalidInput, "A screenshot in this batch is missing.")
			}
			return nil
		}
		req.ImagePaths[image.ID] = path
		req.ImageSizes[image.ID] = image.SizeBytes
		images = append(images, image)
		return nil
	}

	for _, todo := range snapshot.Todos {
		for _, image := range todo.Images {
			if err := attachImage(image, true); err != nil {
				return planner.Request{}, nil, err
			}
		}
	}

	if existing := snapshot.Existing; existing != nil {
		needCarriedImages := includeCarried || len(targetTaskIDs) > 0
		srcImageByID := make(map[string]model.Image, len(existing.SourceImages))
		if needCarriedImages {
			for _, image := range existing.SourceImages {
				srcImageByID[image.ID] = image
			}
		}
		for _, task := range existing.Plan.Tasks {
			if task.Done {
				req.CompletedTasks = append(req.CompletedTasks, task)
				continue
			}
			req.CarriedTasks = append(req.CarriedTasks, task)
			attachTaskImgs := includeCarried || targetSet[task.ID] || relatedSet[task.ID] || implicitSet[task.ID]
			if attachTaskImgs {
				for _, imgID := range task.ImageIDs {
					if image, ok := srcImageByID[imgID]; ok {
						if err := attachImage(image, includeCarried); err != nil {
							return planner.Request{}, nil, err
						}
					}
				}
			}
		}
	}
	return req, images, nil
}

const maxProgressSteps = 16

type progressTracker struct {
	steps     []model.ProgressStep
	stepCount int
	filesRead int
}

func (t *progressTracker) record(update planner.StreamUpdate, elapsedMs int64) (int, int, []model.ProgressStep) {
	if t == nil {
		return update.StepCount, update.FilesRead, nil
	}
	if update.StepCount > t.stepCount {
		t.stepCount = update.StepCount
	}
	if update.FilesRead > t.filesRead {
		t.filesRead = update.FilesRead
	}
	if update.StepID != "" && update.Detail != "" {
		found := false
		for i := range t.steps {
			if t.steps[i].ID == update.StepID {
				t.steps[i].Label = update.Detail
				if update.StepKind != "" {
					t.steps[i].Kind = update.StepKind
				}
				t.steps[i].Done = update.StepDone
				if update.StepDone && elapsedMs > 0 {
					t.steps[i].ElapsedMs = elapsedMs
				}
				found = true
				break
			}
		}
		if !found {
			for i := range t.steps {
				if !t.steps[i].Done {
					t.steps[i].Done = true
				}
			}
			kind := update.StepKind
			if kind == "" {
				kind = "stage"
			}
			t.steps = append(t.steps, model.ProgressStep{
				ID:        update.StepID,
				Kind:      kind,
				Label:     update.Detail,
				ElapsedMs: elapsedMs,
				Done:      update.StepDone,
			})
			if len(t.steps) > maxProgressSteps {
				t.steps = append([]model.ProgressStep(nil), t.steps[len(t.steps)-maxProgressSteps:]...)
			}
		}
	}
	if len(t.steps) == 0 {
		return t.stepCount, t.filesRead, nil
	}
	snapshot := make([]model.ProgressStep, len(t.steps))
	copy(snapshot, t.steps)
	return t.stepCount, t.filesRead, snapshot
}

func (s *Service) progress(run model.PlanRun, stage string, usage model.Usage) {
	s.progressStream(run, planner.StreamUpdate{Stage: stage, Usage: usage}, nil)
}

func (s *Service) progressStream(run model.PlanRun, update planner.StreamUpdate, tracker *progressTracker) {
	switch update.Stage {
	case "queued", "checkingRuntime", "starting", "planning", "readingProject", "thinking", "generating", "validating":
	default:
		return
	}
	ms := elapsed(run, s.now())
	stepCount, filesRead, steps := tracker.record(update, ms)
	s.send(PlanProgress, model.Progress{
		RunID:      run.ID,
		ProjectID:  run.ProjectID,
		TargetDate: run.TargetDate,
		Stage:      update.Stage,
		Detail:     update.Detail,
		StepKind:   update.StepKind,
		StepCount:  stepCount,
		FilesRead:  filesRead,
		Steps:      steps,
		ElapsedMs:  ms,
		Usage:      update.Usage,
	})
	if s.updateActiveProgress("plan:"+run.ID, update.Stage, update.Detail, stepCount, filesRead) {
		s.emitQueue()
	}
}

func elapsed(run model.PlanRun, now time.Time) int64 {
	if run.StartedAt == nil {
		return 0
	}
	return max(0, now.Sub(*run.StartedAt).Milliseconds())
}

func (s *Service) finish(ctx context.Context, run model.PlanRun, plan *model.Plan, images []model.Image, organizedNotesPass bool, updatedNotes string, profileUpdates *model.ProfileLearning, runErr error) {
	// Serialize the terminal transaction with CancelRun and edits. A cancel
	// acknowledged before this point cannot publish a plan.
	s.mu.Lock()
	superseded := false
	var originalQuestions []model.Question
	if j := s.active[run.ID]; j != nil {
		superseded = j.superseded
		originalQuestions = j.originalQuestions
	}
	if err := ctx.Err(); err != nil {
		runErr = err
	}
	now := s.now()
	run.FinishedAt, run.ElapsedMs = &now, elapsed(run, now)
	switch {
	case superseded && errors.Is(runErr, context.Canceled):
		run.State, run.Error = model.Stale, model.NewError(model.Superseded, "The input changed while this plan was running.")
	case errors.Is(runErr, context.Canceled):
		run.State, run.Error = model.Cancelled, model.NewError(model.Canceled, "The planning run was canceled.")
	case errors.Is(runErr, context.DeadlineExceeded):
		run.State, run.Error = model.Failed, model.NewError(model.TimedOut, "The planning run reached its time limit.")
	case runErr != nil:
		run.State, run.Error = model.Failed, model.PublicError(runErr)
		if run.Error.Code == model.Superseded {
			run.State = model.Stale
		}
	default:
		run.State = model.Succeeded
	}
	if run.State != model.Succeeded {
		plan = nil
		images = nil
	}
	finished, batch, err := s.store.Finish(context.Background(), run, plan, images, originalQuestions)
	if err != nil {
		run.State = model.Failed
		run.Error = model.PublicError(err)
		if run.Error.Code == model.Superseded {
			run.State = model.Stale
		}
		finished = run
		if saved, _, saveErr := s.store.Finish(context.Background(), run, nil, nil, nil); saveErr == nil {
			finished = saved
		}
		batch = nil
	}
	var updatedProfile *model.ProjectProfile
	if job := s.active[run.ID]; batch != nil && organizedNotesPass && job != nil {
		cleaned := truncateUTF8Bytes(strings.TrimSpace(updatedNotes), maxProjectNotesBytes)
		organizedDate := ""
		if organizedNotesPass || cleaned != "" {
			organizedDate = now.Format(model.DateLayout)
		}
		if prof, changed, perr := s.store.UpdateOrganizedNotes(context.Background(), run.ProjectID, job.profileNotes, cleaned, organizedDate); perr == nil && changed {
			prof = s.enrichProfile(run.ProjectID, prof)
			updatedProfile = &prof
		}
	}
	if batch != nil && profileUpdates != nil {
		if prof, changed, perr := s.store.MergeProfileLearning(context.Background(), run.ProjectID, *profileUpdates, now); perr == nil && changed {
			prof = s.enrichProfile(run.ProjectID, prof)
			updatedProfile = &prof
		}
	}
	if job := s.active[run.ID]; job != nil {
		job.cancel()
		delete(s.active, run.ID)
	}
	if s.activeItem != nil && s.activeItem.ID == "plan:"+run.ID {
		s.activeItem = nil
	}
	if s.urgentPlanID == run.ID {
		s.urgentPlanID = ""
	}
	s.collect()
	s.mu.Unlock()

	if s.logger != nil {
		category := model.Code("")
		if finished.Error != nil {
			category = finished.Error.Code
		}
		s.logger.Info("planning run", "stage", finished.State, "elapsedMs", finished.ElapsedMs,
			"inputTokens", finished.Usage.InputTokens, "outputTokens", finished.Usage.OutputTokens, "category", category)
	}
	if updatedProfile != nil {
		s.send(ProjectProfile, model.ProjectProfileEvent{ProjectID: run.ProjectID, Profile: *updatedProfile})
	}
	if batch != nil {
		s.send(PlanCompleted, model.Completion{Run: finished, Batch: *batch})
		s.emitQueue()
		return
	}
	s.send(PlanFailed, finished)
	s.emitQueue()
}

func (s *Service) listOtherDateUnfinished(projectID, excludeDate string, limit int) []model.CrossDayTask {
	batches, err := s.store.ListProjectBatches(s.ctx, projectID)
	if err != nil {
		return nil
	}
	out := make([]model.CrossDayTask, 0)
	for _, b := range batches {
		if b.TargetDate == excludeDate {
			continue
		}
		for _, t := range b.Plan.Tasks {
			if t.Done {
				continue
			}
			excerpt := strings.TrimSpace(t.Prompt)
			if len(excerpt) > 480 {
				excerpt = truncateUTF8Bytes(excerpt, 480) + "…"
			}
			out = append(out, model.CrossDayTask{
				TaskID:     t.ID,
				Number:     t.Number,
				TargetDate: b.TargetDate,
				Title:      t.Title,
				Prompt:     excerpt,
				Evidence:   t.Evidence,
				Blocked:    t.Blocked,
			})
			if len(out) >= limit {
				return out
			}
		}
	}
	return out
}

// findImplicitRelatedTaskIDs identifies unfinished sibling tasks in the same
// batch that have no explicit dependency edge to seedIDs yet share files,
// sources, or domain rules/fields (e.g. a quote formula change and an export
// summary sharing the same business rule).
func findImplicitRelatedTaskIDs(seedIDs []string, tasks []model.Task) []string {
	if len(seedIDs) == 0 || len(tasks) == 0 {
		return nil
	}
	seedSet := make(map[string]bool, len(seedIDs))
	for _, id := range seedIDs {
		seedSet[id] = true
	}

	seedFiles := make(map[string]bool)
	seedDirs := make(map[string]bool)
	seedSources := make(map[string]bool)
	seedTerms := make(map[string]searchTerm)

	isGenericDir := func(d string) bool {
		switch strings.ToLower(d) {
		case "", ".", "src", "web", "frontend", "backend", "internal", "pkg", "cmd", "app", "lib":
			return true
		}
		return false
	}

	for _, t := range tasks {
		if !seedSet[t.ID] || t.Done {
			continue
		}
		for _, ev := range t.Evidence {
			p := strings.ToLower(strings.TrimSpace(ev.Path))
			if p == "" {
				continue
			}
			seedFiles[p] = true
			if dir := filepath.ToSlash(filepath.Dir(p)); !isGenericDir(dir) {
				seedDirs[dir] = true
			}
		}
		for _, sid := range t.SourceIDs {
			if sid != "" {
				seedSources[sid] = true
			}
		}
		for _, term := range extractSearchTerms([]model.TodoItem{{ID: t.ID, Text: t.Title + "\n" + t.Prompt}}) {
			seedTerms[term.needle] = term
		}
	}

	var implicit []string
	for _, cand := range tasks {
		if cand.Done || seedSet[cand.ID] {
			continue
		}
		matched := false
		for _, ev := range cand.Evidence {
			p := strings.ToLower(strings.TrimSpace(ev.Path))
			if seedFiles[p] {
				matched = true
				break
			}
		}
		if !matched && len(seedTerms) > 0 {
			candTerms := extractSearchTerms([]model.TodoItem{{ID: cand.ID, Text: cand.Title + "\n" + cand.Prompt}})
			sharedCount := 0
			strongTermMatch := false
			seen := make(map[string]bool)
			for _, term := range candTerms {
				if seen[term.needle] {
					continue
				}
				seen[term.needle] = true
				if _, ok := seedTerms[term.needle]; ok {
					sharedCount++
					if (!term.ascii && utf8.RuneCountInString(term.display) >= 3) || (term.ascii && len(term.needle) >= 6) {
						strongTermMatch = true
					}
				}
			}
			sameDir := false
			for _, ev := range cand.Evidence {
				p := strings.ToLower(strings.TrimSpace(ev.Path))
				if dir := filepath.ToSlash(filepath.Dir(p)); seedDirs[dir] {
					sameDir = true
					break
				}
			}
			sameSource := false
			for _, sid := range cand.SourceIDs {
				if seedSources[sid] {
					sameSource = true
					break
				}
			}
			if sharedCount >= 2 || strongTermMatch || ((sameDir || sameSource) && sharedCount >= 1) {
				matched = true
			}
		}
		if matched {
			implicit = append(implicit, cand.ID)
		}
	}
	return implicit
}

func (s *Service) tick(ctx context.Context) {
	record, err := s.store.GetSettings(ctx)
	if err != nil || !record.Settings.NightlyEnabled || !record.Settings.ConsentGranted {
		return
	}
	for _, due := range scheduler.Due(s.now(), record.NightlySince, record.Settings.NightlyTime) {
		ids, err := s.store.ProjectsWithNewTodos(ctx, due.TargetDate)
		if err != nil {
			return
		}
		for _, projectID := range ids {
			if ctx.Err() != nil {
				return
			}
			_, err := s.queue(ctx, projectID, due.TargetDate, model.Nightly, due.At)
			if err != nil && s.logger != nil {
				code := model.PublicError(err).Code
				if code == model.Internal {
					s.logger.Warn("nightly dispatch", "category", code)
				}
			}
		}
	}
}
