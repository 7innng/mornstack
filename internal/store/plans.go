package store

import (
	"container/heap"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/7innng/mornstack/internal/model"
)

type Snapshot struct {
	Project        model.Project
	Todos          []model.TodoItem
	Run            model.PlanRun
	Existing       *model.Batch
	OtherDateTasks []model.CrossDayTask
}

// Claim takes the input snapshot and claims its revision in one write transaction.
func (s *Store) Claim(ctx context.Context, run model.PlanRun) (Snapshot, bool, error) {
	return s.claim(ctx, run, true, false, false)
}

func (s *Store) ClaimRun(ctx context.Context, run model.PlanRun) (model.PlanRun, bool, error) {
	snapshot, accepted, err := s.claim(ctx, run, false, false, false)
	return snapshot.Run, accepted, err
}

func (s *Store) ClaimRunWithOptions(ctx context.Context, run model.PlanRun, allowCarriedOnly, forceNewRevision bool) (model.PlanRun, bool, error) {
	snapshot, accepted, err := s.claim(ctx, run, false, allowCarriedOnly, forceNewRevision)
	return snapshot.Run, accepted, err
}

func (s *Store) claim(ctx context.Context, run model.PlanRun, withSnapshot, allowCarriedOnly, forceNewRevision bool) (Snapshot, bool, error) {
	var snapshot Snapshot
	claimed := false
	nightly := run.Trigger == model.Nightly
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		if nightly {
			var dispatchedID string
			err := tx.QueryRowContext(ctx, "SELECT run_id FROM nightly_dispatches WHERE project_id=? AND target_date=?", run.ProjectID, run.TargetDate).Scan(&dispatchedID)
			if err == nil {
				snapshot.Run, err = readOne[model.PlanRun](tx.QueryRowContext(ctx, "SELECT payload FROM plan_runs WHERE id=?", dispatchedID))
				return err
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			var hasNew bool
			if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM todos WHERE project_id=? AND target_date=? AND planned_version=0)", run.ProjectID, run.TargetDate).Scan(&hasNew); err != nil {
				return err
			}
			if !hasNew {
				return model.NewError(model.NoTodos, "该批次没有新增素材。")
			}
		}
		project, err := readOne[model.Project](tx.QueryRowContext(ctx, "SELECT payload FROM projects WHERE id=?", run.ProjectID))
		if err != nil {
			return err
		}
		pending, err := hasPendingTodos(ctx, tx, run.ProjectID, run.TargetDate)
		if err != nil {
			return err
		}
		var existing *model.Batch
		if !pending || run.Trigger == model.Manual || allowCarriedOnly {
			existing, err = lookupPublishedBatch(ctx, tx, run.ProjectID, run.TargetDate)
			if err != nil {
				return err
			}
		}
		orphan := run.Trigger == model.Manual && len(answeredOrphans(existing)) > 0
		canRefresh := allowCarriedOnly && existing != nil && slices.ContainsFunc(existing.Plan.Tasks, func(task model.Task) bool {
			return !task.Done
		})
		var current model.PlanRun
		current, currentErr := readOne[model.PlanRun](tx.QueryRowContext(ctx, `
			SELECT plan_runs.payload FROM plan_runs JOIN buckets USING(project_id,target_date,revision)
			WHERE plan_runs.project_id=? AND plan_runs.target_date=?`, run.ProjectID, run.TargetDate))
		if currentErr != nil && model.PublicError(currentErr).Code != model.NotFound {
			return currentErr
		}
		if currentErr == nil && (current.State == model.Queued || current.State == model.Running) {
			snapshot.Run = current
			if nightly {
				_, err := tx.ExecContext(ctx, "INSERT INTO nightly_dispatches VALUES(?,?,?)", run.ProjectID, run.TargetDate, current.ID)
				return err
			}
			return nil
		}
		if !pending && !orphan && !canRefresh {
			if existing != nil {
				previous, err := readOne[model.PlanRun](tx.QueryRowContext(ctx, "SELECT payload FROM plan_runs WHERE id=?", existing.RunID))
				if err == nil {
					snapshot.Run = previous
					return nil
				}
				if model.PublicError(err).Code != model.NotFound {
					return err
				}
			}
			return model.NewError(model.NoTodos, "This project and date have no material left to plan.")
		}
		if forceNewRevision || orphan && currentErr == nil || current.State == model.Stale {
			if err := bump(ctx, tx, run.ProjectID, run.TargetDate); err != nil {
				return err
			}
		}
		if err := tx.QueryRowContext(ctx, "SELECT revision FROM buckets WHERE project_id=? AND target_date=?", run.ProjectID, run.TargetDate).Scan(&run.InputRevision); err != nil {
			return err
		}
		var todos []model.TodoItem
		if withSnapshot {
			todos, err = listPendingTodos(ctx, tx, run.ProjectID, run.TargetDate)
			if err != nil {
				return err
			}
		}
		run.State = model.Queued
		data, err := json.Marshal(run)
		if err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, `
			INSERT INTO plan_runs VALUES(?,?,?,?,?,?,?)
			ON CONFLICT(project_id,target_date,revision) DO NOTHING`,
			run.ID, run.ProjectID, run.TargetDate, run.InputRevision, run.State, run.CreatedAt.UnixNano(), data)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		claimed = count == 1
		if !claimed {
			run, err = readOne[model.PlanRun](tx.QueryRowContext(ctx,
				"SELECT payload FROM plan_runs WHERE project_id=? AND target_date=? AND revision=?", run.ProjectID, run.TargetDate, run.InputRevision))
			if err != nil {
				return err
			}
		}
		if nightly {
			if _, err := tx.ExecContext(ctx, "INSERT INTO nightly_dispatches VALUES(?,?,?)", run.ProjectID, run.TargetDate, run.ID); err != nil {
				return err
			}
		}
		snapshot = Snapshot{Project: project, Todos: todos, Run: run}
		return nil
	})
	return snapshot, claimed, err
}

func (s *Store) CurrentRun(ctx context.Context, projectID, date string) (model.PlanRun, bool, error) {
	run, err := readOne[model.PlanRun](s.db.QueryRowContext(ctx, `
		SELECT plan_runs.payload FROM plan_runs JOIN buckets USING(project_id,target_date,revision)
		WHERE plan_runs.project_id=? AND plan_runs.target_date=?`, projectID, date))
	if err != nil && model.PublicError(err).Code == model.NotFound {
		return run, false, nil
	}
	return run, err == nil, err
}

func (s *Store) StartRun(ctx context.Context, run model.PlanRun) error {
	data, err := json.Marshal(run)
	if err != nil {
		return err
	}
	return requireChange(s.db.ExecContext(ctx,
		"UPDATE plan_runs SET state=?,payload=? WHERE id=? AND state=?", run.State, data, run.ID, model.Queued))
}

// Finish publishes a successful plan and terminal status together. A newer
// capture revision can invalidate a running snapshot, but never the saved plan.
func (s *Store) Finish(ctx context.Context, run model.PlanRun, plan *model.Plan, images []model.Image, originalQuestions []model.Question) (model.PlanRun, *model.Batch, error) {
	var batch *model.Batch
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		if plan != nil {
			var revision int64
			err := tx.QueryRowContext(ctx, "SELECT revision FROM buckets WHERE project_id=? AND target_date=?", run.ProjectID, run.TargetDate).Scan(&revision)
			if err != nil {
				return err
			}
			if revision != run.InputRevision {
				run.State = model.Stale
				run.Error = model.NewError(model.Superseded, "The input changed while this plan was running.")
			} else {
				batch = &model.Batch{RunID: run.ID, ProjectID: run.ProjectID, TargetDate: run.TargetDate,
					InputRevision: run.InputRevision, CurrentInputRevision: revision, CreatedAt: *run.FinishedAt, Plan: *plan, SourceImages: images, ReadyTaskIDs: make([]string, 0)}
				if err := publishIncrement(ctx, tx, batch, originalQuestions); err != nil {
					return err
				}
				data, err := json.Marshal(batch)
				if err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, `INSERT INTO plans VALUES(?,?,?)
					ON CONFLICT(project_id,target_date) DO UPDATE SET payload=excluded.payload`,
					run.ProjectID, run.TargetDate, data); err != nil {
					return err
				}
			}
		}
		data, err := json.Marshal(run)
		if err != nil {
			return err
		}
		return requireChange(tx.ExecContext(ctx,
			"UPDATE plan_runs SET state=?,payload=? WHERE id=? AND state IN (?,?)",
			run.State, data, run.ID, model.Queued, model.Running))
	})
	if err != nil {
		batch = nil
	}
	return run, batch, err
}

func (s *Store) LatestBatch(ctx context.Context, projectID, date string) (model.Batch, error) {
	var batch model.Batch
	var payload []byte
	var revision int64
	err := s.db.QueryRowContext(ctx, `
		SELECT plans.payload,buckets.revision FROM plans
		JOIN buckets USING(project_id,target_date)
		WHERE plans.project_id=? AND plans.target_date=?`, projectID, date).Scan(&payload, &revision)
	if errors.Is(err, sql.ErrNoRows) {
		return batch, model.NewError(model.NotFound, "This project and date have no published plan.")
	}
	if err != nil {
		return batch, err
	}
	if err := json.Unmarshal(payload, &batch); err != nil {
		return batch, err
	}
	batch.CurrentInputRevision = revision
	return batch, nil
}

func (s *Store) ListActiveRuns(ctx context.Context) ([]model.PlanRun, error) {
	return readList[model.PlanRun](s.db.QueryContext(ctx, "SELECT payload FROM plan_runs WHERE state IN (?,?) ORDER BY created_at,id", model.Queued, model.Running))
}

func (s *Store) ListRecentRuns(ctx context.Context, projectID string) ([]model.PlanRun, error) {
	return readList[model.PlanRun](s.db.QueryContext(ctx,
		"SELECT payload FROM plan_runs WHERE project_id=? ORDER BY created_at DESC, id DESC LIMIT 50", projectID))
}

func (s *Store) RecoverInterrupted(ctx context.Context, now time.Time) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		runs, err := readList[model.PlanRun](tx.QueryContext(ctx,
			"SELECT payload FROM plan_runs WHERE state IN (?,?)", model.Queued, model.Running))
		if err != nil {
			return err
		}
		for _, run := range runs {
			run.State, run.FinishedAt = model.Failed, &now
			run.Error = model.NewError(model.Interrupted, "Mornstack closed before this planning run finished.")
			data, err := json.Marshal(run)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "UPDATE plan_runs SET state=?,payload=? WHERE id=?", run.State, data, run.ID); err != nil {
				return err
			}
		}
		return nil
	})
}

func publishedTask(ctx context.Context, db queryer, id string) (model.Batch, model.Task, error) {
	runID, _, ok := strings.Cut(id, ":")
	if !ok {
		return model.Batch{}, model.Task{}, model.NewError(model.InvalidInput, "Invalid task ID.")
	}
	if runID != "carried" {
		if batch, err := readOne[model.Batch](db.QueryRowContext(ctx, `
			SELECT plans.payload FROM plans JOIN plan_runs USING(project_id,target_date)
			WHERE plan_runs.id=?`, runID)); err == nil {
			for _, task := range batch.Plan.Tasks {
				if task.ID == id {
					return batch, task, nil
				}
			}
		}
	}
	// Fallback scan across current published plans (handles carried-over tasks whose date changed).
	rows, err := db.QueryContext(ctx, "SELECT payload FROM plans")
	if err != nil {
		return model.Batch{}, model.Task{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return model.Batch{}, model.Task{}, err
		}
		var batch model.Batch
		if err := json.Unmarshal(data, &batch); err != nil {
			return model.Batch{}, model.Task{}, err
		}
		for _, task := range batch.Plan.Tasks {
			if task.ID == id {
				return batch, task, nil
			}
		}
	}
	if err := rows.Err(); err != nil {
		return model.Batch{}, model.Task{}, err
	}
	return model.Batch{}, model.Task{}, model.NewError(model.NotFound, "The task no longer belongs to the latest plan.")
}

var (
	prURLNumRe  = regexp.MustCompile(`(?i)/(?:pull|pulls|merge_requests)/(\d+)(?:[/?#].*)?$`)
	prDigitsRe  = regexp.MustCompile(`^(?:pr|mr)?[\s#!-]*(\d+)$`)
	gitlabMRRe  = regexp.MustCompile(`^!(\d+)$`)
)

func truncateUTF8Bytes(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	cut := 0
	for i := range s {
		if i > maxBytes {
			break
		}
		cut = i
	}
	return strings.TrimSpace(s[:cut])
}

func normalizePRRef(rawNumber, rawURL string) (string, string) {
	num := strings.TrimSpace(rawNumber)
	u := strings.TrimSpace(rawURL)
	if u == "" && (strings.HasPrefix(strings.ToLower(num), "http://") || strings.HasPrefix(strings.ToLower(num), "https://")) {
		u = num
		if m := prURLNumRe.FindStringSubmatch(num); len(m) == 2 {
			if strings.Contains(strings.ToLower(num), "/merge_requests/") {
				num = "!" + m[1]
			} else {
				num = "#" + m[1]
			}
		}
	}
	if num == "" && u != "" {
		if m := prURLNumRe.FindStringSubmatch(u); len(m) == 2 {
			if strings.Contains(strings.ToLower(u), "/merge_requests/") {
				num = "!" + m[1]
			} else {
				num = "#" + m[1]
			}
		}
	}
	if num != "" {
		if m := gitlabMRRe.FindStringSubmatch(num); len(m) == 2 {
			num = "!" + m[1]
		} else if m := prDigitsRe.FindStringSubmatch(strings.ToLower(num)); len(m) == 2 {
			num = "#" + m[1]
		}
	}
	if len(num) > 64 {
		num = num[:64]
	}
	if len(u) > 512 {
		u = u[:512]
	}
	return num, u
}

func (s *Store) SetTaskDone(ctx context.Context, id string, done bool) (model.Task, error) {
	_, task, err := s.CompleteTask(ctx, id, model.CompleteTaskInput{Done: done}, time.Now())
	return task, err
}

func (s *Store) CompleteTask(ctx context.Context, id string, input model.CompleteTaskInput, now time.Time) (model.Batch, model.Task, error) {
	var updatedBatch model.Batch
	var task model.Task
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		batch, found, err := publishedTask(ctx, tx, id)
		if err != nil {
			return err
		}
		task = found
		if input.Done && task.Blocked {
			return model.NewError(model.Conflict, "A blocked task cannot be marked done.")
		}
		prNum, prURL := normalizePRRef(input.PRNumber, input.PRURL)
		note := truncateUTF8Bytes(strings.TrimSpace(input.CompletionNote), 2000)
		if input.Done && input.EnforcePRMode {
			project, err := readOne[model.Project](tx.QueryRowContext(ctx, "SELECT payload FROM projects WHERE id=?", batch.ProjectID))
			if err != nil {
				return err
			}
			if project.PRMode {
				effPR := prNum
				if effPR == "" {
					effPR = task.PRNumber
				}
				effNote := note
				if effNote == "" {
					effNote = task.CompletionNote
				}
				if effPR == "" || effNote == "" {
					label := task.ID
					if task.Number > 0 {
						label = fmt.Sprintf("#%d", task.Number)
					}
					return model.NewError(model.PRRequired, fmt.Sprintf("该项目已开启 PR 模式，完成任务 %s 前必须登记 PR 编号（--pr）并说明完成情况（--note）。", label))
				}
			}
		}
		switch {
		case input.Done && !task.Done:
			maxOrder := 0
			for _, other := range batch.Plan.Tasks {
				if other.Done && other.DoneOrder > maxOrder {
					maxOrder = other.DoneOrder
				}
			}
			task.Done = true
			task.DoneOrder = maxOrder + 1
			ts := now
			task.CompletedAt = &ts
		case !input.Done:
			task.Done = false
			task.DoneOrder = 0
			task.CompletedAt = nil
		default:
			task.Done = true
			if task.CompletedAt == nil {
				ts := now
				task.CompletedAt = &ts
			}
		}
		if prNum != "" {
			task.PRNumber = prNum
		}
		if prURL != "" {
			task.PRURL = prURL
		}
		if note != "" {
			task.CompletionNote = note
		}
		if by := strings.TrimSpace(input.CompletedBy); by != "" {
			task.CompletedBy = by
		}
		for i := range batch.Plan.Tasks {
			if batch.Plan.Tasks[i].ID == task.ID {
				batch.Plan.Tasks[i] = task
				break
			}
		}
		recomputeBatchBlocked(&batch)
		data, err := json.Marshal(batch)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE plans SET payload=? WHERE project_id=? AND target_date=?", data, batch.ProjectID, batch.TargetDate); err != nil {
			return err
		}
		var revision int64
		if err := tx.QueryRowContext(ctx, "SELECT revision FROM buckets WHERE project_id=? AND target_date=?", batch.ProjectID, batch.TargetDate).Scan(&revision); err == nil {
			batch.CurrentInputRevision = revision
		}
		updatedBatch = batch
		return nil
	})
	return updatedBatch, task, err
}

func (s *Store) UpdateTaskCompletionMeta(ctx context.Context, id, rawPRNumber, rawPRURL, rawNote string) (model.Batch, model.Task, error) {
	var updatedBatch model.Batch
	var task model.Task
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		batch, found, err := publishedTask(ctx, tx, id)
		if err != nil {
			return err
		}
		task = found
		prNum, prURL := normalizePRRef(rawPRNumber, rawPRURL)
		note := truncateUTF8Bytes(strings.TrimSpace(rawNote), 2000)
		task.PRNumber = prNum
		task.PRURL = prURL
		task.CompletionNote = note
		for i := range batch.Plan.Tasks {
			if batch.Plan.Tasks[i].ID == task.ID {
				batch.Plan.Tasks[i] = task
				break
			}
		}
		data, err := json.Marshal(batch)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE plans SET payload=? WHERE project_id=? AND target_date=?", data, batch.ProjectID, batch.TargetDate); err != nil {
			return err
		}
		var revision int64
		if err := tx.QueryRowContext(ctx, "SELECT revision FROM buckets WHERE project_id=? AND target_date=?", batch.ProjectID, batch.TargetDate).Scan(&revision); err == nil {
			batch.CurrentInputRevision = revision
		}
		updatedBatch = batch
		return nil
	})
	return updatedBatch, task, err
}

func (s *Store) FindTaskByNumber(ctx context.Context, projectID string, number int) (model.Batch, model.Task, error) {
	if number <= 0 {
		return model.Batch{}, model.Task{}, model.NewError(model.InvalidInput, "Task number must be a positive integer.")
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT plans.payload, coalesce(buckets.revision, 1)
		FROM plans LEFT JOIN buckets USING(project_id, target_date)
		WHERE plans.project_id=?
		ORDER BY plans.target_date DESC`, projectID)
	if err != nil {
		return model.Batch{}, model.Task{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var data []byte
		var revision int64
		if err := rows.Scan(&data, &revision); err != nil {
			return model.Batch{}, model.Task{}, err
		}
		var batch model.Batch
		if err := json.Unmarshal(data, &batch); err != nil {
			return model.Batch{}, model.Task{}, err
		}
		batch.CurrentInputRevision = revision
		for _, t := range batch.Plan.Tasks {
			if t.Number == number {
				return batch, t, nil
			}
		}
	}
	if err := rows.Err(); err != nil {
		return model.Batch{}, model.Task{}, err
	}
	return model.Batch{}, model.Task{}, model.NewError(model.NotFound, fmt.Sprintf("未在该项目中找到编号为 #%d 的任务。", number))
}

func (s *Store) ListProjectBatches(ctx context.Context, projectID string) ([]model.Batch, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT plans.payload, coalesce(buckets.revision, 1)
		FROM plans LEFT JOIN buckets USING(project_id, target_date)
		WHERE plans.project_id=?
		ORDER BY plans.target_date DESC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]model.Batch, 0)
	for rows.Next() {
		var data []byte
		var revision int64
		if err := rows.Scan(&data, &revision); err != nil {
			return nil, err
		}
		var batch model.Batch
		if err := json.Unmarshal(data, &batch); err != nil {
			return nil, err
		}
		batch.CurrentInputRevision = revision
		result = append(result, batch)
	}
	return result, rows.Err()
}

func (s *Store) GetTodosByIDs(ctx context.Context, ids []string) ([]model.TodoItem, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	out := make([]model.TodoItem, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		item, err := todo(ctx, s.db, id)
		if err != nil {
			if model.PublicError(err).Code == model.NotFound {
				continue
			}
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

func recomputeBatchBlocked(batch *model.Batch) {
	directBlocked := make(map[string]bool)
	for _, q := range batch.Plan.Questions {
		if strings.TrimSpace(q.Answer) != "" {
			continue
		}
		for _, bid := range q.BlockedTaskIDs {
			directBlocked[bid] = true
		}
	}

	idxByID := make(map[string]int, len(batch.Plan.Tasks))
	blocked := make([]bool, len(batch.Plan.Tasks))
	for i, t := range batch.Plan.Tasks {
		idxByID[t.ID] = i
		if !t.Done && directBlocked[t.ID] {
			blocked[i] = true
		}
	}

	// Propagate blocked state along dependencies until fixpoint.
	for {
		changed := false
		for i, t := range batch.Plan.Tasks {
			if t.Done || blocked[i] {
				continue
			}
			for _, dep := range t.DependencyIDs {
				if dIdx, ok := idxByID[dep]; ok && blocked[dIdx] {
					blocked[i] = true
					changed = true
					break
				}
			}
		}
		if !changed {
			break
		}
	}

	ready := make([]string, 0, len(batch.Plan.Tasks))
	for i := range batch.Plan.Tasks {
		if batch.Plan.Tasks[i].Done {
			batch.Plan.Tasks[i].Blocked = false
		} else {
			batch.Plan.Tasks[i].Blocked = blocked[i]
		}
		if !batch.Plan.Tasks[i].Done && !batch.Plan.Tasks[i].Blocked {
			ready = append(ready, batch.Plan.Tasks[i].ID)
		}
	}
	batch.ReadyTaskIDs = ready
}

func upsertPromptClarification(prompt, question, answer string) string {
	q := strings.TrimSpace(question)
	a := strings.TrimSpace(answer)
	block := "[已澄清]\n问：" + q + "\n答：" + a
	markers := []string{
		"[已澄清][长期记住]\n问：" + q + "\n答：",
		"[已澄清]\n问：" + q + "\n答：",
	}
	bestStart := -1
	bestLen := 0
	for _, m := range markers {
		if idx := strings.LastIndex(prompt, m); idx > bestStart {
			bestStart = idx
			bestLen = len(m)
		}
	}
	if bestStart == -1 {
		trimmed := strings.TrimRight(prompt, "\n ")
		if trimmed == "" {
			return block
		}
		return trimmed + "\n\n" + block
	}
	answerStart := bestStart + bestLen
	rest := prompt[answerStart:]
	end := len(prompt)
	if next := strings.Index(rest, "\n\n[已澄清]"); next != -1 {
		end = answerStart + next
	}
	before := strings.TrimRight(prompt[:bestStart], "\n ")
	after := strings.TrimLeft(prompt[end:], "\n ")
	parts := make([]string, 0, 3)
	if before != "" {
		parts = append(parts, before)
	}
	parts = append(parts, block)
	if after != "" {
		parts = append(parts, after)
	}
	return strings.Join(parts, "\n\n")
}

func removeTaskFromBatch(batch *model.Batch, id string) {
	deletedSources := make(map[string]bool)
	remainingSources := make(map[string]bool)
	tasks := make([]model.Task, 0, len(batch.Plan.Tasks))
	for _, task := range batch.Plan.Tasks {
		if task.ID == id {
			for _, sid := range task.SourceIDs {
				deletedSources[sid] = true
			}
			continue
		}
		for _, sid := range task.SourceIDs {
			remainingSources[sid] = true
		}
		if len(task.DependencyIDs) > 0 {
			deps := make([]string, 0, len(task.DependencyIDs))
			for _, dep := range task.DependencyIDs {
				if dep != id {
					deps = append(deps, dep)
				}
			}
			task.DependencyIDs = deps
		}
		tasks = append(tasks, task)
	}
	batch.Plan.Tasks = tasks

	droppedQuestions := make(map[string]bool)
	questions := make([]model.Question, 0, len(batch.Plan.Questions))
	for _, q := range batch.Plan.Questions {
		hadTarget := false
		blocked := make([]string, 0, len(q.BlockedTaskIDs))
		for _, bid := range q.BlockedTaskIDs {
			if bid == id {
				hadTarget = true
				continue
			}
			blocked = append(blocked, bid)
		}
		if hadTarget && len(blocked) == 0 {
			droppedQuestions[q.ID] = true
			continue
		}
		// Also drop orphan questions whose sources belonged solely to the deleted task.
		if len(q.BlockedTaskIDs) == 0 && len(q.SourceIDs) > 0 && len(deletedSources) > 0 {
			exclusiveToDeleted := true
			for _, sid := range q.SourceIDs {
				if !deletedSources[sid] || remainingSources[sid] {
					exclusiveToDeleted = false
					break
				}
			}
			if exclusiveToDeleted {
				droppedQuestions[q.ID] = true
				continue
			}
		}
		q.BlockedTaskIDs = blocked
		questions = append(questions, q)
	}
	batch.Plan.Questions = questions

	dispositions := make([]model.Disposition, 0, len(batch.Plan.Dispositions))
	for _, d := range batch.Plan.Dispositions {
		tids := make([]string, 0, len(d.TaskIDs))
		for _, tid := range d.TaskIDs {
			if tid != id {
				tids = append(tids, tid)
			}
		}
		qids := make([]string, 0, len(d.QuestionIDs))
		for _, qid := range d.QuestionIDs {
			if !droppedQuestions[qid] {
				qids = append(qids, qid)
			}
		}
		d.TaskIDs, d.QuestionIDs = tids, qids
		dispositions = append(dispositions, d)
	}
	batch.Plan.Dispositions = dispositions
	pruneBatchImages(batch)
	recomputeBatchBlocked(batch)
}

type taskIdxHeap []int

func (h taskIdxHeap) Len() int           { return len(h) }
func (h taskIdxHeap) Less(i, j int) bool { return h[i] < h[j] }
func (h taskIdxHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *taskIdxHeap) Push(x any)        { *h = append(*h, x.(int)) }
func (h *taskIdxHeap) Pop() any {
	old := *h
	n := old[len(old)-1]
	*h = old[:len(old)-1]
	return n
}

func topoSortBatchTasks(tasks []model.Task) ([]model.Task, error) {
	idxByID := make(map[string]int, len(tasks))
	for i, t := range tasks {
		idxByID[t.ID] = i
	}
	indegree := make([]int, len(tasks))
	dependents := make([][]int, len(tasks))
	blocked := make([]bool, len(tasks))
	q := &taskIdxHeap{}
	for i, t := range tasks {
		blocked[i] = t.Blocked
		seen := make(map[string]bool, len(t.DependencyIDs))
		for _, dep := range t.DependencyIDs {
			if seen[dep] || dep == t.ID {
				continue
			}
			if dIdx, ok := idxByID[dep]; ok {
				seen[dep] = true
				indegree[i]++
				dependents[dIdx] = append(dependents[dIdx], i)
			}
		}
		if indegree[i] == 0 {
			heap.Push(q, i)
		}
	}
	ordered := make([]model.Task, 0, len(tasks))
	for q.Len() > 0 {
		i := heap.Pop(q).(int)
		t := tasks[i]
		if !t.Done {
			t.Blocked = blocked[i]
		}
		ordered = append(ordered, t)
		for _, child := range dependents[i] {
			if t.Blocked && !tasks[child].Done {
				blocked[child] = true
			}
			indegree[child]--
			if indegree[child] == 0 {
				heap.Push(q, child)
			}
		}
	}
	if len(ordered) != len(tasks) {
		return nil, model.NewError(model.InvalidPlan, "The merged plan contains a dependency cycle.")
	}
	return ordered, nil
}

func (s *Store) DeleteTask(ctx context.Context, id string) (model.Batch, error) {
	var updated model.Batch
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		batch, _, err := publishedTask(ctx, tx, id)
		if err != nil {
			return err
		}
		removeTaskFromBatch(&batch, id)
		if len(batch.Plan.Tasks) == 0 && len(batch.Plan.Questions) == 0 && strings.HasPrefix(batch.RunID, "carried:") {
			if _, err := tx.ExecContext(ctx, "DELETE FROM plans WHERE project_id=? AND target_date=?", batch.ProjectID, batch.TargetDate); err != nil {
				return err
			}
		} else {
			data, err := json.Marshal(batch)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "UPDATE plans SET payload=? WHERE project_id=? AND target_date=?", data, batch.ProjectID, batch.TargetDate); err != nil {
				return err
			}
		}
		var revision int64
		if err := tx.QueryRowContext(ctx, "SELECT revision FROM buckets WHERE project_id=? AND target_date=?", batch.ProjectID, batch.TargetDate).Scan(&revision); err == nil {
			batch.CurrentInputRevision = revision
		}
		updated = batch
		return nil
	})
	return updated, err
}

func publishedQuestion(ctx context.Context, db queryer, id string) (model.Batch, int, error) {
	runID, _, ok := strings.Cut(id, ":")
	if !ok {
		return model.Batch{}, -1, model.NewError(model.InvalidInput, "Invalid question ID.")
	}
	if runID != "carried" {
		if batch, err := readOne[model.Batch](db.QueryRowContext(ctx, `
			SELECT plans.payload FROM plans JOIN plan_runs USING(project_id,target_date)
			WHERE plan_runs.id=?`, runID)); err == nil {
			for i, q := range batch.Plan.Questions {
				if q.ID == id {
					return batch, i, nil
				}
			}
		}
	}
	rows, err := db.QueryContext(ctx, "SELECT payload FROM plans")
	if err != nil {
		return model.Batch{}, -1, err
	}
	defer rows.Close()
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return model.Batch{}, -1, err
		}
		var batch model.Batch
		if err := json.Unmarshal(data, &batch); err != nil {
			return model.Batch{}, -1, err
		}
		for i, q := range batch.Plan.Questions {
			if q.ID == id {
				return batch, i, nil
			}
		}
	}
	if err := rows.Err(); err != nil {
		return model.Batch{}, -1, err
	}
	return model.Batch{}, -1, model.NewError(model.NotFound, "The question no longer belongs to the latest plan.")
}

// AnswerQuestion writes the clarification Q&A directly into every blocked
// task's prompt, attaches any supplemental screenshots, marks the question
// answered, and immediately recomputes unblocked states without calling AI.
func (s *Store) AnswerQuestion(ctx context.Context, questionID, answer string, images []model.Image) (model.Batch, model.Question, error) {
	var updated model.Batch
	var answered model.Question
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		batch, qIdx, err := publishedQuestion(ctx, tx, questionID)
		if err != nil {
			return err
		}
		q := batch.Plan.Questions[qIdx]
		q.Answer = strings.TrimSpace(answer)
		for _, image := range images {
			q.ImageIDs = appendUnique(q.ImageIDs, image.ID)
		}
		batch.Plan.Questions[qIdx] = q
		answered = q

		blockedSet := make(map[string]bool, len(q.BlockedTaskIDs))
		for _, bid := range q.BlockedTaskIDs {
			blockedSet[bid] = true
		}

		if len(blockedSet) > 0 {
			for i := range batch.Plan.Tasks {
				t := &batch.Plan.Tasks[i]
				if !blockedSet[t.ID] {
					continue
				}
				t.Prompt = upsertPromptClarification(t.Prompt, q.Question, q.Answer)
				if len(images) > 0 {
					have := make(map[string]bool, len(t.ImageIDs))
					for _, imgID := range t.ImageIDs {
						have[imgID] = true
					}
					for _, im := range images {
						if !have[im.ID] {
							t.ImageIDs = append(t.ImageIDs, im.ID)
							have[im.ID] = true
						}
					}
				}
			}
		}

		if len(images) > 0 {
			haveSrc := make(map[string]bool, len(batch.SourceImages))
			for _, im := range batch.SourceImages {
				haveSrc[im.ID] = true
			}
			for _, im := range images {
				if !haveSrc[im.ID] {
					batch.SourceImages = append(batch.SourceImages, im)
					haveSrc[im.ID] = true
				}
			}
		}

		recomputeBatchBlocked(&batch)

		data, err := json.Marshal(batch)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE plans SET payload=? WHERE project_id=? AND target_date=?",
			data, batch.ProjectID, batch.TargetDate); err != nil {
			return err
		}
		var revision int64
		if err := tx.QueryRowContext(ctx, "SELECT revision FROM buckets WHERE project_id=? AND target_date=?",
			batch.ProjectID, batch.TargetDate).Scan(&revision); err == nil {
			batch.CurrentInputRevision = revision
		}
		updated = batch
		return nil
	})
	return updated, answered, err
}

// DismissQuestion removes a clarification question from its published batch and
// recomputes blocked states across remaining tasks.
func (s *Store) DismissQuestion(ctx context.Context, questionID string) (model.Batch, error) {
	var updated model.Batch
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		batch, qIdx, err := publishedQuestion(ctx, tx, questionID)
		if err != nil {
			return err
		}
		batch.Plan.Questions = append(batch.Plan.Questions[:qIdx], batch.Plan.Questions[qIdx+1:]...)
		for i := range batch.Plan.Dispositions {
			qids := make([]string, 0, len(batch.Plan.Dispositions[i].QuestionIDs))
			for _, qid := range batch.Plan.Dispositions[i].QuestionIDs {
				if qid != questionID {
					qids = append(qids, qid)
				}
			}
			batch.Plan.Dispositions[i].QuestionIDs = qids
		}
		pruneBatchImages(&batch)
		recomputeBatchBlocked(&batch)

		data, err := json.Marshal(batch)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE plans SET payload=? WHERE project_id=? AND target_date=?",
			data, batch.ProjectID, batch.TargetDate); err != nil {
			return err
		}
		var revision int64
		if err := tx.QueryRowContext(ctx, "SELECT revision FROM buckets WHERE project_id=? AND target_date=?",
			batch.ProjectID, batch.TargetDate).Scan(&revision); err == nil {
			batch.CurrentInputRevision = revision
		}
		updated = batch
		return nil
	})
	return updated, err
}

// DeferTaskToPlan moves a planned task — together with all unfinished downstream
// tasks that transitively depend on it — directly into targetDate's plan stack
// while preserving internal dependencies, prompts, evidence, screenshots, and
// blocking questions.
func (s *Store) DeferTaskToPlan(ctx context.Context, taskID, targetDate, newID string, now time.Time) (model.Batch, error) {
	var updatedSource model.Batch
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		srcBatch, rootTask, err := publishedTask(ctx, tx, taskID)
		if err != nil {
			return err
		}
		if rootTask.Done {
			return model.NewError(model.Conflict, "This task is already done.")
		}
		if srcBatch.TargetDate == targetDate {
			return model.NewError(model.Conflict, "This task is already scheduled for that date.")
		}

		// Keep all unfinished prerequisites and dependents on the same date.
		neighbors := make(map[string][]string)
		unfinished := make(map[string]bool)
		for _, task := range srcBatch.Plan.Tasks {
			unfinished[task.ID] = !task.Done
		}
		for _, task := range srcBatch.Plan.Tasks {
			if task.Done {
				continue
			}
			for _, dependency := range task.DependencyIDs {
				if unfinished[dependency] {
					neighbors[task.ID] = append(neighbors[task.ID], dependency)
					neighbors[dependency] = append(neighbors[dependency], task.ID)
				}
			}
		}
		selected := map[string]bool{rootTask.ID: true}
		frontier := []string{rootTask.ID}
		for i := 0; i < len(frontier); i++ {
			for _, adjacent := range neighbors[frontier[i]] {
				if !selected[adjacent] {
					selected[adjacent] = true
					frontier = append(frontier, adjacent)
				}
			}
		}

		group := make([]model.Task, 0, len(selected))
		for _, t := range srcBatch.Plan.Tasks {
			if selected[t.ID] {
				group = append(group, t)
			}
		}

		idMap := make(map[string]string, len(group))
		for i, t := range group {
			if len(group) == 1 {
				idMap[t.ID] = "carried:" + newID
			} else {
				idMap[t.ID] = fmt.Sprintf("carried:%s:%d", newID, i+1)
			}
		}

		carriedTasks := make([]model.Task, 0, len(group))
		needImgs := make(map[string]bool)
		for _, t := range group {
			carriedFrom := t.CarriedFrom
			if carriedFrom == "" {
				carriedFrom = srcBatch.TargetDate
			}
			// Returning a task to its original date clears the carriedFrom tag.
			if carriedFrom == targetDate {
				carriedFrom = ""
			}
			// Preserve dependencies inside the carried group; drop completed external deps.
			deps := make([]string, 0, len(t.DependencyIDs))
			for _, dep := range t.DependencyIDs {
				if mapped, ok := idMap[dep]; ok {
					deps = append(deps, mapped)
				}
			}
			imgs := append([]string(nil), t.ImageIDs...)
			if imgs == nil {
				imgs = []string{}
			}
			for _, imgID := range imgs {
				needImgs[imgID] = true
			}
			ev := append([]model.Evidence(nil), t.Evidence...)
			if ev == nil {
				ev = []model.Evidence{}
			}
			carriedTasks = append(carriedTasks, model.Task{
				ID:             idMap[t.ID],
				Number:         t.Number,
				Title:          t.Title,
				Prompt:         t.Prompt,
				SourceIDs:      []string{},
				ImageIDs:       imgs,
				DependencyIDs:  deps,
				Evidence:       ev,
				Discussions:    append([]model.TaskQA(nil), t.Discussions...),
				RelatedTasks:   append([]model.RelatedTaskRef(nil), t.RelatedTasks...),
				Blocked:        t.Blocked,
				Done:           false,
				PRNumber:       t.PRNumber,
				PRURL:          t.PRURL,
				CompletionNote: t.CompletionNote,
				CarriedFrom:    carriedFrom,
			})
		}

		carriedQuestions := make([]model.Question, 0)
		for i, q := range srcBatch.Plan.Questions {
			// Already-answered clarifications are baked into the task prompt; only carry open questions.
			if strings.TrimSpace(q.Answer) != "" {
				continue
			}
			mappedBlocked := make([]string, 0)
			for _, bid := range q.BlockedTaskIDs {
				if mapped, ok := idMap[bid]; ok {
					mappedBlocked = append(mappedBlocked, mapped)
				}
			}
			if len(mappedBlocked) > 0 {
				carriedQuestions = append(carriedQuestions, model.Question{
					ID:             fmt.Sprintf("carried:%s:q%d", newID, i+1),
					Question:       q.Question,
					Basis:          q.Basis,
					Options:        append([]string(nil), q.Options...),
					SourceIDs:      []string{},
					BlockedTaskIDs: mappedBlocked,
				})
			}
		}

		carriedImages := make([]model.Image, 0, len(needImgs))
		for _, im := range srcBatch.SourceImages {
			if needImgs[im.ID] {
				carriedImages = append(carriedImages, im)
			}
		}

		// Ensure target bucket exists so LatestBatch / ListBatchesByDate join cleanly even with 0 raw todos.
		if _, err := tx.ExecContext(ctx,
			"INSERT OR IGNORE INTO buckets(project_id,target_date,revision) VALUES(?,?,1)",
			srcBatch.ProjectID, targetDate); err != nil {
			return err
		}
		var targetRev int64
		if err := tx.QueryRowContext(ctx,
			"SELECT revision FROM buckets WHERE project_id=? AND target_date=?",
			srcBatch.ProjectID, targetDate).Scan(&targetRev); err != nil {
			return err
		}

		targetBatch, err := readOne[model.Batch](tx.QueryRowContext(ctx,
			"SELECT payload FROM plans WHERE project_id=? AND target_date=?",
			srcBatch.ProjectID, targetDate))
		if err != nil {
			if model.PublicError(err).Code != model.NotFound {
				return err
			}
			targetBatch = model.Batch{
				RunID:                "carried:" + newID,
				ProjectID:            srcBatch.ProjectID,
				TargetDate:           targetDate,
				InputRevision:        targetRev,
				CurrentInputRevision: targetRev,
				CreatedAt:            now,
				Plan: model.Plan{
					Tasks:        []model.Task{},
					Questions:    []model.Question{},
					Dispositions: []model.Disposition{},
				},
				SourceImages: []model.Image{},
				ReadyTaskIDs: []string{},
			}
		}

		targetBatch.Plan.Tasks = append(targetBatch.Plan.Tasks, carriedTasks...)
		targetBatch.Plan.Questions = append(targetBatch.Plan.Questions, carriedQuestions...)
		recomputeBatchBlocked(&targetBatch)
		haveTargetImgs := make(map[string]bool, len(targetBatch.SourceImages))
		for _, im := range targetBatch.SourceImages {
			haveTargetImgs[im.ID] = true
		}
		for _, im := range carriedImages {
			if !haveTargetImgs[im.ID] {
				targetBatch.SourceImages = append(targetBatch.SourceImages, im)
				haveTargetImgs[im.ID] = true
			}
		}

		targetData, err := json.Marshal(targetBatch)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO plans VALUES(?,?,?)
			ON CONFLICT(project_id,target_date) DO UPDATE SET payload=excluded.payload`,
			targetBatch.ProjectID, targetBatch.TargetDate, targetData); err != nil {
			return err
		}

		// Remove every deferred task from source date's plan in the same transaction.
		for _, t := range group {
			removeTaskFromBatch(&srcBatch, t.ID)
		}
		if len(srcBatch.Plan.Tasks) == 0 && len(srcBatch.Plan.Questions) == 0 && strings.HasPrefix(srcBatch.RunID, "carried:") {
			if _, err := tx.ExecContext(ctx, "DELETE FROM plans WHERE project_id=? AND target_date=?",
				srcBatch.ProjectID, srcBatch.TargetDate); err != nil {
				return err
			}
		} else {
			srcData, err := json.Marshal(srcBatch)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "UPDATE plans SET payload=? WHERE project_id=? AND target_date=?",
				srcData, srcBatch.ProjectID, srcBatch.TargetDate); err != nil {
				return err
			}
		}
		var srcRev int64
		if err := tx.QueryRowContext(ctx, "SELECT revision FROM buckets WHERE project_id=? AND target_date=?",
			srcBatch.ProjectID, srcBatch.TargetDate).Scan(&srcRev); err == nil {
			srcBatch.CurrentInputRevision = srcRev
		}
		updatedSource = srcBatch
		return nil
	})
	return updatedSource, err
}

func (s *Store) ListBatchesByDate(ctx context.Context, date string) ([]model.Batch, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT plans.payload,buckets.revision FROM plans
		JOIN buckets USING(project_id,target_date) JOIN projects ON projects.id=plans.project_id
		WHERE plans.target_date=? ORDER BY projects.name COLLATE NOCASE,plans.project_id`, date)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]model.Batch, 0)
	for rows.Next() {
		var data []byte
		var revision int64
		if err := rows.Scan(&data, &revision); err != nil {
			return nil, err
		}
		var batch model.Batch
		if err := json.Unmarshal(data, &batch); err != nil {
			return nil, err
		}
		batch.CurrentInputRevision = revision
		result = append(result, batch)
	}
	return result, rows.Err()
}

func (s *Store) LoadSnapshot(ctx context.Context, run model.PlanRun) (Snapshot, error) {
	snapshot := Snapshot{Run: run}
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		var revision int64
		if err := tx.QueryRowContext(ctx, "SELECT revision FROM buckets WHERE project_id=? AND target_date=?",
			run.ProjectID, run.TargetDate).Scan(&revision); err != nil {
			return err
		}
		if revision != run.InputRevision {
			return model.NewError(model.Superseded, "The input changed while this plan was queued.")
		}
		var err error
		snapshot.Project, err = readOne[model.Project](tx.QueryRowContext(ctx, "SELECT payload FROM projects WHERE id=?", run.ProjectID))
		if err != nil {
			return err
		}
		snapshot.Existing, err = lookupPublishedBatch(ctx, tx, run.ProjectID, run.TargetDate)
		if err != nil {
			return err
		}
		if snapshot.Existing != nil {
			tasks, err := tasksForGeneration(ctx, tx, snapshot.Existing)
			if err != nil {
				return err
			}
			snapshot.Existing.Plan.Tasks = tasks
		}
		snapshot.Todos, err = listPendingTodos(ctx, tx, run.ProjectID, run.TargetDate)
		if err != nil {
			return err
		}
		if run.Trigger == model.Manual {
			snapshot.Todos, err = s.addOrphanInputs(ctx, tx, snapshot)
			if err != nil {
				return err
			}
		}
		snapshot.OtherDateTasks, err = listOtherDateUnfinishedTasks(ctx, tx, run.ProjectID, run.TargetDate, 24)
		return err
	})
	return snapshot, err
}

func listOtherDateUnfinishedTasks(ctx context.Context, db queryer, projectID, excludeDate string, limit int) ([]model.CrossDayTask, error) {
	if limit <= 0 {
		limit = 24
	}
	rows, err := db.QueryContext(ctx, `
		SELECT target_date, payload FROM plans
		WHERE project_id=? AND target_date<>?
		ORDER BY abs(julianday(target_date) - julianday(?)), target_date DESC
		LIMIT 14`, projectID, excludeDate, excludeDate)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.CrossDayTask, 0)
	for rows.Next() {
		var date string
		var payload []byte
		if err := rows.Scan(&date, &payload); err != nil {
			return nil, err
		}
		var batch model.Batch
		if err := json.Unmarshal(payload, &batch); err != nil {
			return nil, err
		}
		for _, t := range batch.Plan.Tasks {
			if t.Done {
				continue
			}
			promptExcerpt := strings.TrimSpace(t.Prompt)
			if len(promptExcerpt) > 480 {
				promptExcerpt = truncateUTF8Bytes(promptExcerpt, 480) + "…"
			}
			out = append(out, model.CrossDayTask{
				TaskID:     t.ID,
				Number:     t.Number,
				TargetDate: date,
				Title:      t.Title,
				Prompt:     promptExcerpt,
				Evidence:   t.Evidence,
				Blocked:    t.Blocked,
			})
			if len(out) >= limit {
				return out, nil
			}
		}
	}
	return out, rows.Err()
}

// ValidateUnfinishedTargets verifies that every targeted task exists in the
// published plan for (projectID, targetDate) and is NOT completed.
func (s *Store) ValidateUnfinishedTargets(ctx context.Context, projectID, targetDate string, targetTaskIDs []string) (model.Project, model.Batch, []model.Task, []model.Task, error) {
	if len(targetTaskIDs) == 0 {
		return model.Project{}, model.Batch{}, nil, nil, model.NewError(model.InvalidInput, "Select at least one unfinished task.")
	}
	var (
		project model.Project
		batch   model.Batch
		targets []model.Task
		related []model.Task
	)
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		var err error
		project, err = readOne[model.Project](tx.QueryRowContext(ctx, "SELECT payload FROM projects WHERE id=?", projectID))
		if err != nil {
			return err
		}
		existing, err := lookupPublishedBatch(ctx, tx, projectID, targetDate)
		if err != nil {
			return err
		}
		if existing == nil {
			return model.NewError(model.NotFound, "This project and date have no published plan.")
		}
		batch = *existing
		taskByID := make(map[string]model.Task, len(batch.Plan.Tasks))
		for _, t := range batch.Plan.Tasks {
			taskByID[t.ID] = t
		}
		targetSet := make(map[string]bool, len(targetTaskIDs))
		for _, tid := range targetTaskIDs {
			t, ok := taskByID[tid]
			if !ok {
				return model.NewError(model.NotFound, "A referenced task no longer exists in the latest plan.")
			}
			if t.Done {
				return model.NewError(model.Conflict, "Completed tasks cannot be targeted for Q&A or adjustment.")
			}
			if !targetSet[tid] {
				targetSet[tid] = true
				targets = append(targets, t)
			}
		}
		relatedIDs := UnfinishedRelatedTaskIDs(targetTaskIDs, batch.Plan.Tasks)
		for _, rid := range relatedIDs {
			if t, ok := taskByID[rid]; ok && !t.Done && !targetSet[rid] {
				related = append(related, t)
			}
		}
		return nil
	})
	return project, batch, targets, related, err
}

// UnfinishedRelatedTaskIDs returns all unfinished tasks connected to seedIDs
// through upstream or downstream dependency edges, excluding seedIDs themselves.
func UnfinishedRelatedTaskIDs(seedIDs []string, tasks []model.Task) []string {
	if len(seedIDs) == 0 || len(tasks) == 0 {
		return nil
	}
	byID := make(map[string]model.Task, len(tasks))
	dependents := make(map[string][]string, len(tasks))
	for _, t := range tasks {
		byID[t.ID] = t
		for _, dep := range t.DependencyIDs {
			dependents[dep] = append(dependents[dep], t.ID)
		}
	}
	seedSet := make(map[string]bool, len(seedIDs))
	visited := make(map[string]bool, len(seedIDs))
	queue := make([]string, 0, len(seedIDs))
	for _, sid := range seedIDs {
		t, ok := byID[sid]
		if !ok || t.Done || seedSet[sid] {
			continue
		}
		seedSet[sid] = true
		visited[sid] = true
		queue = append(queue, sid)
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		t := byID[cur]
		for _, dep := range t.DependencyIDs {
			if dt, ok := byID[dep]; ok && !dt.Done && !visited[dep] {
				visited[dep] = true
				queue = append(queue, dep)
			}
		}
		for _, child := range dependents[cur] {
			if ct, ok := byID[child]; ok && !ct.Done && !visited[child] {
				visited[child] = true
				queue = append(queue, child)
			}
		}
	}
	related := make([]string, 0)
	for _, t := range tasks {
		if visited[t.ID] && !seedSet[t.ID] && !t.Done {
			related = append(related, t.ID)
		}
	}
	return related
}

// AppendTaskDiscussion persists a Q&A entry onto the primary targeted unfinished task.
func (s *Store) AppendTaskDiscussion(ctx context.Context, projectID, targetDate string, targetTaskIDs []string, qa model.TaskQA) (model.Batch, error) {
	if len(targetTaskIDs) == 0 {
		return model.Batch{}, model.NewError(model.InvalidInput, "Select at least one unfinished task.")
	}
	var updated model.Batch
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		existing, err := lookupPublishedBatch(ctx, tx, projectID, targetDate)
		if err != nil {
			return err
		}
		if existing == nil {
			return model.NewError(model.NotFound, "This project and date have no published plan.")
		}
		var revision int64
		if err := tx.QueryRowContext(ctx, "SELECT revision FROM buckets WHERE project_id=? AND target_date=?", projectID, targetDate).Scan(&revision); err != nil {
			return err
		}
		batch := *existing
		primaryIdx := -1
		for _, tid := range targetTaskIDs {
			foundIdx := -1
			for i, t := range batch.Plan.Tasks {
				if t.ID == tid {
					foundIdx = i
					break
				}
			}
			if foundIdx < 0 {
				return model.NewError(model.NotFound, "A referenced task no longer exists in the latest plan.")
			}
			if batch.Plan.Tasks[foundIdx].Done {
				return model.NewError(model.Conflict, "Completed tasks cannot be targeted for Q&A.")
			}
			if primaryIdx < 0 {
				primaryIdx = foundIdx
			}
		}
		batch.Plan.Tasks[primaryIdx].Discussions = mergeTaskDiscussions(batch.Plan.Tasks[primaryIdx].Discussions, []model.TaskQA{qa})
		batch.CurrentInputRevision = revision
		data, err := json.Marshal(batch)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO plans VALUES(?,?,?)
			ON CONFLICT(project_id,target_date) DO UPDATE SET payload=excluded.payload`,
			projectID, targetDate, data); err != nil {
			return err
		}
		updated = batch
		return nil
	})
	return updated, err
}
