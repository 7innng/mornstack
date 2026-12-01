package store

import (
	"context"
	"database/sql"
	"strings"

	"github.com/7innng/mornstack/internal/model"
)

// Build a planning view without changing the published task. Clarifications
// and advice belong to the version that received them, not to its replacement.
func tasksForGeneration(ctx context.Context, tx *sql.Tx, batch *model.Batch) ([]model.Task, error) {
	supplemental := map[string]map[string]bool{}
	for _, q := range batch.Plan.Questions {
		if strings.TrimSpace(q.Answer) == "" || len(q.ImageIDs) == 0 {
			continue
		}
		for _, id := range q.BlockedTaskIDs {
			if supplemental[id] == nil {
				supplemental[id] = map[string]bool{}
			}
			for _, image := range q.ImageIDs {
				supplemental[id][image] = true
			}
		}
	}
	originals := map[string]bool{}
	if len(supplemental) > 0 {
		rows, err := tx.QueryContext(ctx, `SELECT DISTINCT json_extract(i.value,'$.id') FROM todos t,
    json_each(CAST(t.payload AS TEXT),'$.images') i WHERE project_id=? AND target_date=?`, batch.ProjectID, batch.TargetDate)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return nil, err
			}
			originals[id] = true
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	tasks := make([]model.Task, 0, len(batch.Plan.Tasks))
	for _, task := range batch.Plan.Tasks {
		for _, marker := range []string{"[已澄清]\n问：", "[已澄清][长期记住]\n问："} {
			if strings.HasPrefix(task.Prompt, marker) {
				task.Prompt = ""
				break
			}
			before, _, found := strings.Cut(task.Prompt, "\n\n"+marker)
			if found {
				task.Prompt = strings.TrimSpace(before)
			}
		}
		if excluded := supplemental[task.ID]; len(excluded) > 0 {
			images := make([]string, 0, len(task.ImageIDs))
			for _, id := range task.ImageIDs {
				if !excluded[id] || originals[id] {
					images = append(images, id)
				}
			}
			task.ImageIDs = images
		}
		task.Discussions = nil
		tasks = append(tasks, task)
	}
	return tasks, nil
}
