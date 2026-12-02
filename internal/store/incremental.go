package store

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/7innng/mornstack/internal/model"
)

func listPendingTodos(ctx context.Context, tx *sql.Tx, project, date string) ([]model.TodoItem, error) {
	var size int64
	if err := tx.QueryRowContext(ctx, `SELECT coalesce(sum(length(CAST(payload AS BLOB))),0) FROM todos
		WHERE project_id=? AND target_date=? AND row_version<>planned_version`, project, date).Scan(&size); err != nil {
		return nil, err
	}
	if size > 1<<20 {
		return nil, model.NewError(model.InputTooLarge, "This batch exceeds the planning snapshot budget.")
	}
	return readList[model.TodoItem](tx.QueryContext(ctx, `SELECT payload FROM todos WHERE project_id=? AND target_date=?
		AND row_version<>planned_version ORDER BY created_at,id`, project, date))
}

func answeredOrphans(batch *model.Batch) []model.Question {
	var result []model.Question
	if batch == nil {
		return result
	}
	for _, q := range batch.Plan.Questions {
		if len(q.BlockedTaskIDs) == 0 && strings.TrimSpace(q.Answer) != "" && !q.Expanded {
			result = append(result, q)
		}
	}
	return result
}

func (s *Store) addOrphanInputs(ctx context.Context, tx *sql.Tx, snapshot Snapshot) ([]model.TodoItem, error) {
	todos := snapshot.Todos
	for _, q := range answeredOrphans(snapshot.Existing) {
		item := model.TodoItem{ID: q.ID, ProjectID: snapshot.Project.ID, TargetDate: snapshot.Run.TargetDate}
		var sourceTexts []string
		for _, id := range q.SourceIDs {
			source, err := todo(ctx, tx, id)
			if err != nil {
				if model.PublicError(err).Code == model.NotFound {
					continue
				}
				return nil, err
			}
			sourceTexts = append(sourceTexts, source.Text)
			item.Images = appendUnique(item.Images, source.Images...)
		}
		item.Text = strings.Join(sourceTexts, "\n\n")

		item.Text = upsertPromptClarification(item.Text, q.Question, q.Answer)
		for _, image := range snapshot.Existing.SourceImages {
			if containsID(q.ImageIDs, image.ID) {
				item.Images = appendUnique(item.Images, image)
			}
		}
		todos = append(todos, item)
	}
	return todos, nil
}

func containsID(values []string, id string) bool {
	for _, value := range values {
		if value == id {
			return true
		}
	}
	return false
}

func appendUnique[T comparable](values []T, extra ...T) []T {
	for _, value := range extra {
		exists := false
		for _, existing := range values {
			if existing == value {
				exists = true
				break
			}
		}
		if !exists {
			values = append(values, value)
		}
	}
	return values
}

func allocateTaskNumbers(ctx context.Context, tx *sql.Tx, projectID string, tasks []model.Task) error {
	need := 0
	for _, t := range tasks {
		if t.Number <= 0 {
			need++
		}
	}
	if need == 0 {
		return nil
	}
	var nextNum int
	if err := tx.QueryRowContext(ctx, "SELECT next_task_number FROM projects WHERE id=?", projectID).Scan(&nextNum); err != nil {
		return err
	}
	if nextNum < 1 {
		nextNum = 1
	}
	for i := range tasks {
		if tasks[i].Number <= 0 {
			tasks[i].Number = nextNum
			nextNum++
		}
	}
	_, err := tx.ExecContext(ctx, "UPDATE projects SET next_task_number=? WHERE id=?", nextNum, projectID)
	return err
}

// Merge against the live batch, not the copy sent to the planner. Local edits
// made while Codex was running remain authoritative.
func publishIncrement(ctx context.Context, tx *sql.Tx, next *model.Batch, originalQuestions []model.Question) error {
	delta := next.Plan
	for _, disposition := range delta.Dispositions {
		if _, err := tx.ExecContext(ctx, `UPDATE todos SET planned_version=row_version,auto_due_at=NULL
			WHERE id=? AND project_id=? AND target_date=?`, disposition.TodoID, next.ProjectID, next.TargetDate); err != nil {
			return err
		}
	}
	existing, err := lookupPublishedBatch(ctx, tx, next.ProjectID, next.TargetDate)
	if err != nil {
		return err
	}
	if existing == nil {
		if err := allocateTaskNumbers(ctx, tx, next.ProjectID, next.Plan.Tasks); err != nil {
			return err
		}
		next.Plan.CarriedTaskUpdates = nil
		next.Plan.UpdatedProjectNotes = ""
		recomputeBatchBlocked(next)
		return nil
	}

	oldTasks := make(map[string]model.Task, len(existing.Plan.Tasks))
	for _, task := range existing.Plan.Tasks {
		oldTasks[task.ID] = task
	}
	oldQuestions := make(map[string]model.Question, len(existing.Plan.Questions))
	for _, q := range existing.Plan.Questions {
		oldQuestions[q.ID] = q
	}
	// Local answers may change without incrementing the input revision. Reject
	// stale replacements, but allow edits to tasks this delta leaves intact.
	affected := make(map[string]bool)
	for _, task := range delta.Tasks {
		for _, id := range task.ReplacesCarriedIDs {
			affected[id] = true
		}
	}
	for _, d := range delta.Dispositions {
		affected[d.TodoID] = true
	}
	for _, before := range originalQuestions {
		if !affected[before.ID] && !slices.ContainsFunc(before.BlockedTaskIDs, func(id string) bool { return affected[id] }) {
			continue
		}
		current, exists := oldQuestions[before.ID]
		if !exists || current.Answer != before.Answer || !slices.Equal(current.ImageIDs, before.ImageIDs) {
			return model.NewError(model.Superseded, "生成期间澄清已更改，已保留当前任务与最新答复。")
		}
	}
	replacementImages := map[string][]string{}
	for _, task := range delta.Tasks {
		if len(task.ReplacesCarriedIDs) == 0 {
			continue
		}
		cleaned, err := tasksForGeneration(ctx, tx, existing)
		if err != nil {
			return err
		}
		for _, clean := range cleaned {
			replacementImages[clean.ID] = clean.ImageIDs
		}
		break
	}
	replacements := make(map[string]string)
	for i := range delta.Tasks {
		task := &delta.Tasks[i]
		if len(task.ReplacesCarriedIDs) == 1 {
			if old, ok := oldTasks[task.ReplacesCarriedIDs[0]]; ok && old.Number > 0 {
				// One-to-one regeneration preserves the task's permanent project number.
				task.Number = old.Number
			}
		}
		for _, oldID := range task.ReplacesCarriedIDs {
			old, ok := oldTasks[oldID]
			if !ok || old.Done {
				return model.NewError(model.Superseded, "An existing task changed before it could be merged.")
			}
			replacements[oldID] = task.ID
			task.SourceIDs = appendUnique(task.SourceIDs, old.SourceIDs...)
			task.ImageIDs = appendUnique(task.ImageIDs, replacementImages[old.ID]...)
			// Do not blindly union old.DependencyIDs back in: the regenerated task
			// declares the authoritative dependency list so stale dependencies can be released.
			history := append([]model.TaskQA(nil), old.Discussions...)
			for j := range history {
				history[j].Archived = true
			}
			task.Discussions = mergeTaskDiscussions(history, task.Discussions)
			if old.CarriedFrom != "" && (task.CarriedFrom == "" || old.CarriedFrom < task.CarriedFrom) {
				task.CarriedFrom = old.CarriedFrom
			}
		}
		task.ReplacesCarriedIDs = nil
	}

	addUpdates := make(map[string][]string, len(delta.CarriedTaskUpdates))
	removeUpdates := make(map[string]map[string]bool, len(delta.CarriedTaskUpdates))
	for _, update := range delta.CarriedTaskUpdates {
		task, ok := oldTasks[update.ID]
		if !ok || task.Done {
			return model.NewError(model.Superseded, "An existing task changed before its dependency could be updated.")
		}
		if len(update.AddDependencyIDs) > 0 {
			addUpdates[update.ID] = update.AddDependencyIDs
		}
		if len(update.RemoveDependencyIDs) > 0 {
			rm := make(map[string]bool, len(update.RemoveDependencyIDs))
			for _, dep := range update.RemoveDependencyIDs {
				rm[dep] = true
			}
			removeUpdates[update.ID] = rm
		}
	}

	// Source IDs for an explicitly expanded orphan point back to its original
	// material. Its answer is input to this generation, not a new question card.
	orphanSources := make(map[string][]string)
	for _, disposition := range delta.Dispositions {
		if !strings.Contains(disposition.TodoID, ":") {
			continue
		}
		q, exists := oldQuestions[disposition.TodoID]
		if !exists || q.Expanded || q.Answer == "" || len(q.BlockedTaskIDs) != 0 {
			return model.NewError(model.Superseded, "The clarification changed before task generation completed.")
		}
		orphanSources[q.ID] = q.SourceIDs
		q.Expanded = true
		for _, id := range disposition.TaskIDs {
			for i := range delta.Tasks {
				if delta.Tasks[i].ID == id {
					delta.Tasks[i].ImageIDs = appendUnique(delta.Tasks[i].ImageIDs, q.ImageIDs...)
				}
			}
		}
		oldQuestions[q.ID] = q
	}
	resolveSources := func(ids []string) []string {
		resolved := make([]string, 0, len(ids))
		for _, id := range ids {
			if sources, ok := orphanSources[id]; ok {
				resolved = appendUnique(resolved, sources...)
			} else {
				resolved = appendUnique(resolved, id)
			}
		}
		return resolved
	}

	combined := make([]model.Task, 0, len(existing.Plan.Tasks)+len(delta.Tasks))
	for _, task := range existing.Plan.Tasks {
		if replacements[task.ID] == "" {
			if rm := removeUpdates[task.ID]; len(rm) > 0 && len(task.DependencyIDs) > 0 {
				kept := make([]string, 0, len(task.DependencyIDs))
				for _, dep := range task.DependencyIDs {
					if rm[dep] {
						continue
					}
					if repl := replacements[dep]; repl != "" && rm[repl] {
						continue
					}
					kept = append(kept, dep)
				}
				task.DependencyIDs = kept
			}
			if adds := addUpdates[task.ID]; len(adds) > 0 {
				task.DependencyIDs = appendUnique(task.DependencyIDs, adds...)
			}
			combined = append(combined, task)
		}
	}
	for _, task := range delta.Tasks {
		task.SourceIDs = resolveSources(task.SourceIDs)
		combined = append(combined, task)
	}
	indexes := make(map[string]int, len(combined))
	for index, task := range combined {
		indexes[task.ID] = index
	}
	remapTasks := func(ids []string, self string) []string {
		mapped := make([]string, 0, len(ids))
		for _, id := range ids {
			if repl := replacements[id]; repl != "" {
				id = repl
			}
			if id != self {
				if _, exists := indexes[id]; exists {
					mapped = appendUnique(mapped, id)
				}
			}
		}
		return mapped
	}
	for i := range combined {
		task := &combined[i]
		// A dependency removed during planning is no longer a prerequisite.
		task.DependencyIDs = remapTasks(task.DependencyIDs, task.ID)
	}

	questions := make([]model.Question, 0, len(existing.Plan.Questions)+len(delta.Questions))
	retired := map[string]bool{}
	for _, old := range existing.Plan.Questions {
		q := oldQuestions[old.ID]
		if _, consumed := orphanSources[q.ID]; consumed {
			retired[q.ID] = true
			continue
		}
		if q.Answer != "" && len(q.BlockedTaskIDs) > 0 {
			kept := make([]string, 0, len(q.BlockedTaskIDs))
			for _, id := range q.BlockedTaskIDs {
				if replacements[id] == "" {
					kept = append(kept, id)
				}
			}
			if len(kept) == 0 {
				retired[q.ID] = true
				continue
			}
			q.BlockedTaskIDs = kept
		}
		q.BlockedTaskIDs = remapTasks(q.BlockedTaskIDs, "")
		questions = append(questions, q)
	}
	questionIDs := make(map[string]string)
	for _, q := range delta.Questions {
		q.SourceIDs = resolveSources(q.SourceIDs)
		matched := false
		for i := range questions {
			previous := &questions[i]
			if previous.Answer != "" || strings.TrimSpace(q.Question) != strings.TrimSpace(previous.Question) || !shareTask(q.BlockedTaskIDs, previous.BlockedTaskIDs) {
				continue
			}
			previous.BlockedTaskIDs = appendUnique(previous.BlockedTaskIDs, q.BlockedTaskIDs...)
			previous.SourceIDs = appendUnique(previous.SourceIDs, q.SourceIDs...)
			questionIDs[q.ID] = previous.ID
			matched = true
			break
		}
		if !matched {
			questions = append(questions, q)
		}
	}

	dispositions := make([]model.Disposition, 0, len(existing.Plan.Dispositions)+len(delta.Dispositions))
	bySource := make(map[string]int)
	for _, list := range [][]model.Disposition{existing.Plan.Dispositions, delta.Dispositions} {
		for _, d := range list {
			for _, source := range resolveSources([]string{d.TodoID}) {
				i, exists := bySource[source]
				if !exists {
					i = len(dispositions)
					bySource[source] = i
					dispositions = append(dispositions, model.Disposition{TodoID: source, TaskIDs: []string{}, QuestionIDs: []string{}})
				}
				dest := &dispositions[i]
				dest.TaskIDs = appendUnique(dest.TaskIDs, remapTasks(d.TaskIDs, "")...)
				for _, qid := range d.QuestionIDs {
					if retired[qid] {
						continue
					}
					if replacement := questionIDs[qid]; replacement != "" {
						qid = replacement
					}
					dest.QuestionIDs = appendUnique(dest.QuestionIDs, qid)
				}
			}
		}
	}
	ordered, err := topoSortBatchTasks(combined)
	if err != nil {
		return err
	}
	if err := allocateTaskNumbers(ctx, tx, next.ProjectID, ordered); err != nil {
		return err
	}
	next.Plan = model.Plan{ProjectSummary: delta.ProjectSummary, Tasks: ordered, Questions: questions, Dispositions: dispositions}
	next.SourceImages = appendUnique(next.SourceImages, existing.SourceImages...)
	pruneBatchImages(next)
	recomputeBatchBlocked(next)
	return nil
}

func mergeTaskDiscussions(existing, extra []model.TaskQA) []model.TaskQA {
	if len(existing) == 0 && len(extra) == 0 {
		return nil
	}
	out := make([]model.TaskQA, 0, len(existing)+len(extra))
	seen := make(map[string]bool, len(existing)+len(extra))
	for _, list := range [][]model.TaskQA{existing, extra} {
		for _, qa := range list {
			if qa.ID != "" && seen[qa.ID] {
				continue
			}
			if qa.ID != "" {
				seen[qa.ID] = true
			}
			out = append(out, qa)
		}
	}
	if len(out) > 20 {
		out = out[len(out)-20:]
	}
	return out
}

func shareTask(left, right []string) bool {
	for _, id := range left {
		if containsID(right, id) {
			return true
		}
	}
	return false
}

func pruneBatchImages(batch *model.Batch) {
	used := make(map[string]bool)
	for _, task := range batch.Plan.Tasks {
		for _, id := range task.ImageIDs {
			used[id] = true
		}
	}
	for _, question := range batch.Plan.Questions {
		for _, id := range question.ImageIDs {
			used[id] = true
		}
	}
	kept := batch.SourceImages[:0]
	for _, image := range batch.SourceImages {
		if used[image.ID] {
			kept = append(kept, image)
		}
	}
	batch.SourceImages = kept
}
