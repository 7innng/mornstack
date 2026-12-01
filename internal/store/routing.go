package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"time"

	"github.com/7innng/mornstack/internal/model"
)

func (s *Store) ListTodosByDate(ctx context.Context, date, projectID string) ([]model.TodoItem, error) {
	if projectID != "" {
		return s.ListTodos(ctx, projectID, date)
	}
	return readList[model.TodoItem](s.db.QueryContext(ctx,
		"SELECT payload FROM todos WHERE target_date=? ORDER BY created_at,id", date))
}

func (s *Store) ListNeedsConfirmationTodos(ctx context.Context) ([]model.TodoItem, error) {
	return readList[model.TodoItem](s.db.QueryContext(ctx, `SELECT payload FROM todos
		WHERE assignment_status IN (?,?) ORDER BY target_date,created_at,id`, model.NeedsConfirmation, model.Unassigned))
}

func (s *Store) saveTodo(ctx context.Context, tx *sql.Tx, previous, next model.TodoItem) error {
	scopeChanged := previous.ProjectID != next.ProjectID || previous.TargetDate != next.TargetDate
	inputChanged := scopeChanged || previous.Text != next.Text || !slices.Equal(previous.Images, next.Images)
	var wasPending bool
	if scopeChanged && previous.ProjectID != "" {
		if err := tx.QueryRowContext(ctx, "SELECT row_version<>planned_version FROM todos WHERE id=?", previous.ID).Scan(&wasPending); err != nil {
			return err
		}
	}
	data, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if inputChanged {
		_, err = tx.ExecContext(ctx, `UPDATE todos SET project_id=NULLIF(?,''),target_date=?,payload=?,
			assignment_status=?,row_version=row_version+1,planned_version=CASE WHEN ? THEN 0 ELSE planned_version END,auto_due_at=CASE WHEN ? THEN NULL ELSE auto_due_at END WHERE id=?`,
			next.ProjectID, next.TargetDate, data, next.AssignmentStatus, scopeChanged, scopeChanged, next.ID)
	} else {
		// Routing touches the row version for CAS, not its planning disposition.
		_, err = tx.ExecContext(ctx, `UPDATE todos SET payload=?,assignment_status=?,row_version=row_version+1,
			planned_version=CASE WHEN planned_version=row_version THEN row_version+1 ELSE planned_version END WHERE id=?`,
			data, next.AssignmentStatus, next.ID)
	}
	if err != nil || !inputChanged {
		return err
	}
	if scopeChanged {
		if err := s.removePlanningInput(ctx, tx, previous, wasPending); err != nil {
			return err
		}
	}
	if err := bump(ctx, tx, next.ProjectID, next.TargetDate); err != nil {
		return err
	}
	if scopeChanged {
		return s.scheduleToday(ctx, tx, next, next.UpdatedAt)
	}
	return nil
}

type RoutingJob struct {
	Item    model.TodoItem
	Version int64
}

func (s *Store) StartRoute(ctx context.Context) (RoutingJob, bool, error) {
	var job RoutingJob
	found := false
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		var data []byte
		err := tx.QueryRowContext(ctx, `SELECT payload,row_version FROM todos
			WHERE assignment_status=? ORDER BY created_at,id LIMIT 1`, model.Unassigned).Scan(&data, &job.Version)
		if err == sql.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		var before model.TodoItem
		if err := json.Unmarshal(data, &before); err != nil {
			return err
		}
		job.Item = before
		job.Item.AssignmentStatus = model.Routing
		job.Version++
		found = true
		return s.saveTodo(ctx, tx, before, job.Item)
	})
	return job, found, err
}

func (s *Store) FinishRoute(ctx context.Context, job RoutingJob, decision model.RouteDecision, now time.Time) (model.TodoItem, bool, error) {
	var item model.TodoItem
	applied := false
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		var version int64
		var data []byte
		err := tx.QueryRowContext(ctx, "SELECT payload,row_version FROM todos WHERE id=?", job.Item.ID).Scan(&data, &version)
		if err == sql.ErrNoRows || err == nil && version != job.Version {
			return nil
		}
		if err != nil {
			return err
		}
		if err := json.Unmarshal(data, &item); err != nil {
			return err
		}
		if item.AssignmentStatus != model.Routing {
			return nil
		}
		before := item
		item.AssignmentStatus = model.NeedsConfirmation
		item.RouteCandidates = make([]model.RouteCandidate, 0, 3)
		item.RouteReason = decision.Reason
		item.UpdatedAt = now
		for _, candidate := range decision.Candidates {
			p, err := readOne[model.Project](tx.QueryRowContext(ctx, "SELECT payload FROM projects WHERE id=?", candidate.ProjectID))
			if err != nil {
				if model.PublicError(err).Code == model.NotFound {
					continue
				}
				return err
			}
			candidate.ProjectName = p.Name
			item.RouteCandidates = append(item.RouteCandidates, candidate)
			if len(item.RouteCandidates) == 3 {
				break
			}
		}
		if decision.Decision == "assign" && decision.Confidence >= 0.78 && decision.ProjectID != "" {
			var exists int
			if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM projects WHERE id=?)", decision.ProjectID).Scan(&exists); err != nil {
				return err
			}
			if exists != 0 {
				item.ProjectID = decision.ProjectID
				item.AssignmentStatus = model.AutoAssigned
			} else {
				item.RouteReason = "The suggested project is no longer available. Choose a project."
			}
		}
		if err := s.saveTodo(ctx, tx, before, item); err != nil {
			return err
		}

		applied = true
		return nil
	})
	return item, applied, err
}

func (s *Store) AssignTodoProject(ctx context.Context, todoID, projectID, alias string, now time.Time) (model.TodoItem, *model.ProjectProfile, error) {
	var item model.TodoItem
	var changedProfile *model.ProjectProfile
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		before, err := todo(ctx, tx, todoID)
		if err != nil {
			return err
		}
		if _, err := readOne[model.Project](tx.QueryRowContext(ctx, "SELECT payload FROM projects WHERE id=?", projectID)); err != nil {
			return err
		}
		item = before
		item.ProjectID, item.AssignmentStatus, item.UpdatedAt = projectID, model.AssignmentManual, now
		item.RouteCandidates, item.RouteReason = []model.RouteCandidate{}, ""
		if alias != "" {
			profile, err := appendAlias(ctx, tx, projectID, alias)
			if err != nil {
				return err
			}
			changedProfile = &profile
		}
		return s.saveTodo(ctx, tx, before, item)
	})
	return item, changedProfile, err
}

func (s *Store) RetryRouteTodo(ctx context.Context, todoID string, now time.Time) (model.TodoItem, error) {
	var item model.TodoItem
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		before, err := todo(ctx, tx, todoID)
		if err != nil {
			return err
		}
		if before.AssignmentStatus == model.AssignmentManual {
			return model.NewError(model.Conflict, "This todo is manually assigned. Choose another project to move it.")
		}
		item = before
		if before.AssignmentStatus == model.Unassigned || before.AssignmentStatus == model.Routing {
			return nil
		}
		item.ProjectID, item.AssignmentStatus, item.UpdatedAt = "", model.Unassigned, now
		item.RouteCandidates, item.RouteReason = []model.RouteCandidate{}, ""
		decision, err := localRoute(ctx, tx, item.Text)
		if err != nil {
			return err
		}
		applyLocalRoute(&item, decision)
		return s.saveTodo(ctx, tx, before, item)
	})
	return item, err
}

type TodayDispatch struct {
	ProjectID   string
	ProjectName string
	Date        string
	Due         int64
}

func (s *Store) ListPendingRoutes(ctx context.Context) ([]model.TodoItem, error) {
	return readList[model.TodoItem](s.db.QueryContext(ctx, `SELECT payload FROM todos
		WHERE assignment_status=? ORDER BY created_at,id`, model.Unassigned))
}

func (s *Store) ListTodayDispatches(ctx context.Context) ([]TodayDispatch, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT td.project_id, p.name, td.target_date, td.due_at
		FROM today_dispatches td JOIN projects p ON p.id = td.project_id
		ORDER BY td.due_at, td.project_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]TodayDispatch, 0)
	for rows.Next() {
		var entry TodayDispatch
		if err := rows.Scan(&entry.ProjectID, &entry.ProjectName, &entry.Date, &entry.Due); err != nil {
			return nil, err
		}
		items = append(items, entry)
	}
	return items, rows.Err()
}

func (s *Store) TakeTodayDispatch(ctx context.Context, projectID string) (TodayDispatch, bool, error) {
	var entry TodayDispatch
	found := false
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `SELECT project_id, target_date, due_at
			FROM today_dispatches WHERE project_id=?`, projectID).Scan(&entry.ProjectID, &entry.Date, &entry.Due)
		if err == sql.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		found = true
		_, err = tx.ExecContext(ctx, "UPDATE todos SET auto_due_at=NULL WHERE project_id=? AND auto_due_at IS NOT NULL", projectID)
		return err
	})
	return entry, found, err
}

func (s *Store) NextTodayDispatch(ctx context.Context, now time.Time) (TodayDispatch, bool, error) {
	var entry TodayDispatch
	err := s.db.QueryRowContext(ctx, `SELECT project_id,target_date,due_at FROM today_dispatches
		WHERE due_at<=? ORDER BY due_at,project_id LIMIT 1`, now.UnixNano()).Scan(&entry.ProjectID, &entry.Date, &entry.Due)
	if err == sql.ErrNoRows {
		return entry, false, nil
	}
	return entry, err == nil, err
}

func (s *Store) MatchesTodayDispatch(ctx context.Context, projectID, date string, due time.Time) (bool, error) {
	var matches bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM today_dispatches
		WHERE project_id=? AND target_date=? AND due_at=?)`, projectID, date, due.UnixNano()).Scan(&matches)
	return matches, err
}

func (s *Store) NextTodayWake(ctx context.Context) (int64, bool, error) {
	var due int64
	err := s.db.QueryRowContext(ctx, "SELECT due_at FROM today_dispatches ORDER BY due_at LIMIT 1").Scan(&due)
	if err == sql.ErrNoRows {
		return 0, false, nil
	}
	return due, err == nil, err
}

func (s *Store) RemoveTodayDispatch(ctx context.Context, entry TodayDispatch) error {
	_, err := s.db.ExecContext(ctx, `UPDATE todos SET auto_due_at=NULL WHERE project_id=? AND target_date=? AND auto_due_at IS NOT NULL AND EXISTS (SELECT 1 FROM today_dispatches WHERE project_id=? AND target_date=? AND due_at=?)`, entry.ProjectID, entry.Date, entry.ProjectID, entry.Date, entry.Due)
	return err
}

func (s *Store) DeferTaskToDate(ctx context.Context, taskID, date, newID string, now time.Time) (model.TodoItem, error) {
	var item model.TodoItem
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		batch, task, err := publishedTask(ctx, tx, taskID)
		if err != nil {
			return err
		}
		if task.Done {
			return model.NewError(model.Conflict, "This task is already done.")
		}
		images := make([]model.Image, 0, len(task.ImageIDs))
		for _, image := range batch.SourceImages {
			if slices.Contains(task.ImageIDs, image.ID) {
				images = append(images, image)
			}
		}
		item = model.TodoItem{ID: newID, ProjectID: batch.ProjectID, TargetDate: date,
			CreatedAt: now, UpdatedAt: now, Text: task.Title + "\n\n" + task.Prompt, Images: images,
			AssignmentStatus: model.AssignmentManual, RouteCandidates: []model.RouteCandidate{}}
		return s.insertTodo(ctx, tx, item)
	})
	return item, err
}
