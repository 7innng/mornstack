package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/7innng/mornstack/internal/model"
)

func (s *Store) GetProject(ctx context.Context, id string) (model.Project, error) {
	return readOne[model.Project](s.db.QueryRowContext(ctx, "SELECT payload FROM projects WHERE id=?", id))
}

func (s *Store) ListProjects(ctx context.Context) ([]model.Project, error) {
	return readList[model.Project](s.db.QueryContext(ctx, "SELECT payload FROM projects ORDER BY name COLLATE NOCASE, id"))
}

func (s *Store) CreateProject(ctx context.Context, project model.Project) error {
	data, err := json.Marshal(project)
	if err != nil {
		return err
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO projects(id, name, payload, next_task_number) VALUES (?, ?, ?, 1)", project.ID, project.Name, data); err != nil {
			return err
		}
		return saveProfile(ctx, tx, project.ID, model.EmptyProfile())
	})
}

func (s *Store) UpdateProject(ctx context.Context, id string, input model.ProjectInput, now time.Time) (model.Project, error) {
	var project model.Project
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		current, err := readOne[model.Project](tx.QueryRowContext(ctx, "SELECT payload FROM projects WHERE id=?", id))
		if err != nil {
			return err
		}
		project = current
		project.Name, project.Path, project.PRMode, project.UpdatedAt = input.Name, input.Path, input.PRMode, now
		data, err := json.Marshal(project)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE projects SET name=?, payload=? WHERE id=?", project.Name, data, id); err != nil {
			return err
		}
		if current.Path != project.Path {
			profile, err := projectProfile(ctx, tx, id)
			if err != nil {
				return err
			}
			replacement := model.EmptyProfile()
			replacement.ProjectHintsInput = profile.ProjectHintsInput
			if err := saveProfile(ctx, tx, id, replacement); err != nil {
				return err
			}
		}
		if current.Path != project.Path || current.Name != project.Name {
			_, err = tx.ExecContext(ctx, "UPDATE buckets SET revision=revision+1 WHERE project_id=?", id)
		}
		return err
	})
	return project, err
}

func (s *Store) SetProjectPRMode(ctx context.Context, id string, enabled bool, now time.Time) (model.Project, error) {
	var project model.Project
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		current, err := readOne[model.Project](tx.QueryRowContext(ctx, "SELECT payload FROM projects WHERE id=?", id))
		if err != nil {
			return err
		}
		project = current
		project.PRMode = enabled
		project.UpdatedAt = now
		data, err := json.Marshal(project)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE projects SET payload=? WHERE id=?", data, id)
		return err
	})
	return project, err
}

func (s *Store) DeleteProject(ctx context.Context, id string) error {
	return requireChange(s.db.ExecContext(ctx, "DELETE FROM projects WHERE id=?", id))
}

func (s *Store) ListTodos(ctx context.Context, projectID, date string) ([]model.TodoItem, error) {
	return listTodos(ctx, s.db, projectID, date)
}

func listTodos(ctx context.Context, db queryer, projectID, date string) ([]model.TodoItem, error) {
	return readList[model.TodoItem](db.QueryContext(ctx,
		"SELECT payload FROM todos WHERE project_id=? AND target_date=? ORDER BY created_at, id", projectID, date))
}

func (s *Store) GetTodo(ctx context.Context, id string) (model.TodoItem, error) {
	return todo(ctx, s.db, id)
}

func todo(ctx context.Context, db queryer, id string) (model.TodoItem, error) {
	return readOne[model.TodoItem](db.QueryRowContext(ctx, "SELECT payload FROM todos WHERE id=?", id))
}

func (s *Store) AddTodo(ctx context.Context, item model.TodoItem) error {
	_, err := s.CaptureTodo(ctx, item)
	return err
}

func (s *Store) insertTodo(ctx context.Context, tx *sql.Tx, item model.TodoItem) error {
	if item.ProjectID != "" {
		if _, err := readOne[model.Project](tx.QueryRowContext(ctx, "SELECT payload FROM projects WHERE id=?", item.ProjectID)); err != nil {
			return err
		}
	}
	data, err := json.Marshal(item)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO todos(id,project_id,target_date,created_at,payload,assignment_status)
		VALUES (?, NULLIF(?,''), ?, ?, ?, ?)`, item.ID, item.ProjectID, item.TargetDate, item.CreatedAt.UnixNano(), data, item.AssignmentStatus); err != nil {
		return err
	}
	if err := bump(ctx, tx, item.ProjectID, item.TargetDate); err != nil {
		return err
	}
	return s.scheduleToday(ctx, tx, item, item.UpdatedAt)
}

func (s *Store) UpdateTodo(ctx context.Context, id string, text string, images []model.Image, now time.Time) (model.TodoItem, error) {
	return s.changeTodo(ctx, id, now, func(item *model.TodoItem) {
		item.Text, item.Images = text, images
	})
}

func (s *Store) MoveTodo(ctx context.Context, id string, date string, now time.Time) (model.TodoItem, error) {
	return s.changeTodo(ctx, id, now, func(item *model.TodoItem) { item.TargetDate = date })
}

func (s *Store) changeTodo(ctx context.Context, id string, now time.Time, apply func(*model.TodoItem)) (model.TodoItem, error) {
	var item model.TodoItem
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		current, err := todo(ctx, tx, id)
		if err != nil {
			return err
		}
		item = current
		apply(&item)
		if item.TargetDate == current.TargetDate && item.Text == current.Text && slices.Equal(item.Images, current.Images) {
			return nil
		}
		item.UpdatedAt = now
		if item.AssignmentStatus == model.Routing {
			item.AssignmentStatus = model.Unassigned
		}
		return s.saveTodo(ctx, tx, current, item)
	})
	return item, err
}

func (s *Store) DeleteTodo(ctx context.Context, id string) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		item, err := todo(ctx, tx, id)
		if err != nil {
			return err
		}
		var pending bool
		if err := tx.QueryRowContext(ctx, "SELECT row_version<>planned_version FROM todos WHERE id=?", id).Scan(&pending); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM todos WHERE id=?", id); err != nil {
			return err
		}
		return s.removePlanningInput(ctx, tx, item, pending)
	})
}

func bump(ctx context.Context, tx *sql.Tx, projectID, date string) error {
	if projectID == "" {
		return nil
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO buckets(project_id,target_date,revision) VALUES(?,?,1)
		ON CONFLICT(project_id,target_date) DO UPDATE SET revision=revision+1`, projectID, date)
	return err
}

const imageReferences = `
	SELECT image.value AS payload FROM todos, json_each(CAST(todos.payload AS TEXT), '$.images') AS image
	UNION ALL
	SELECT image.value FROM plans, json_each(CAST(plans.payload AS TEXT), '$.sourceImages') AS image`

func (s *Store) Image(ctx context.Context, id string) (model.Image, error) {
	return readOne[model.Image](s.db.QueryRowContext(ctx,
		"SELECT payload FROM ("+imageReferences+") WHERE json_extract(payload,'$.id')=? LIMIT 1", id))
}

func (s *Store) Images(ctx context.Context) (map[string]model.Image, error) {
	rows, err := s.db.QueryContext(ctx, imageReferences)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	images := make(map[string]model.Image)
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		var image model.Image
		if err := json.Unmarshal(data, &image); err != nil {
			return nil, err
		}
		images[image.ID] = image
	}
	return images, rows.Err()
}

func (s *Store) ProjectsWithNewTodos(ctx context.Context, date string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT DISTINCT project_id FROM todos WHERE target_date=? AND project_id IS NOT NULL AND planned_version=0 ORDER BY project_id", date)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

type SettingsRecord struct {
	Settings     model.Settings `json:"settings"`
	NightlySince time.Time      `json:"nightlySince"`
}

func (s *Store) GetSettings(ctx context.Context) (SettingsRecord, error) {
	return getSettings(ctx, s.db)
}

func getSettings(ctx context.Context, db queryer) (SettingsRecord, error) {
	record := SettingsRecord{Settings: model.DefaultSettings()}
	var data []byte
	err := db.QueryRowContext(ctx, "SELECT payload FROM settings WHERE id=1").Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return record, nil
	}
	if err != nil {
		return record, err
	}
	// Persisted preferences keep already configured installations opt-in.
	record.Settings.AutoPlanTodayEnabled = false
	err = json.Unmarshal(data, &record)
	return record, err
}

func (s *Store) SetSettings(ctx context.Context, record SettingsRecord) error {
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO settings VALUES (1, ?) ON CONFLICT(id) DO UPDATE SET payload=excluded.payload", data); err != nil {
			return err
		}
		if !record.Settings.AutoPlanTodayEnabled || !record.Settings.ConsentGranted {
			if _, err := tx.ExecContext(ctx, "UPDATE todos SET auto_due_at=NULL WHERE auto_due_at IS NOT NULL"); err != nil {
				return err
			}
		}
		return nil
	})
}

func requireChange(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return model.NewError(model.NotFound, "The requested record does not exist.")
	}
	return nil
}
