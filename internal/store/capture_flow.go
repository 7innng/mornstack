package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/7innng/mornstack/internal/model"
)

const DefaultTodayDebounce = 45 * time.Second

// LocalRoute matches the live names and aliases without loading profile bodies.
func (s *Store) LocalRoute(ctx context.Context, text string) (model.RouteDecision, error) {
	return localRoute(ctx, s.db, text)
}

func localRoute(ctx context.Context, db queryer, text string) (model.RouteDecision, error) {
	rows, err := db.QueryContext(ctx, `SELECT projects.id, projects.name, coalesce(json_extract(project_profiles.payload,'$.aliases'),'[]')
		FROM projects LEFT JOIN project_profiles ON project_profiles.project_id=projects.id`)
	if err != nil {
		return model.RouteDecision{}, err
	}
	defer rows.Close()
	text = strings.ToLower(text)
	var only, match model.RouteCandidate
	var projects, matches int
	for rows.Next() {
		var candidate model.RouteCandidate
		var raw []byte
		if err := rows.Scan(&candidate.ProjectID, &candidate.ProjectName, &raw); err != nil {
			return model.RouteDecision{}, err
		}
		projects++
		only = candidate
		if matches > 1 || strings.TrimSpace(text) == "" {
			continue
		}
		var aliases []string
		if err := json.Unmarshal(raw, &aliases); err != nil {
			return model.RouteDecision{}, err
		}
		for _, name := range append(aliases, candidate.ProjectName) {
			if mentionsProject(text, strings.ToLower(strings.TrimSpace(name))) {
				match = candidate
				matches++
				break
			}
		}
	}
	if err := rows.Err(); err != nil {
		return model.RouteDecision{}, err
	}
	switch {
	case projects == 0:
		return model.RouteDecision{Decision: "needs_confirmation", Reason: "Add a project, then assign this capture."}, nil
	case projects == 1:
		match = only
		match.Reason = "This is the only project."
	case matches == 1:
		match.Reason = "The capture mentions this project by name or alias."
	default:
		return model.RouteDecision{}, nil
	}
	match.Confidence = 1
	return model.RouteDecision{Decision: "assign", ProjectID: match.ProjectID, Confidence: 1,
		Reason: match.Reason, Candidates: []model.RouteCandidate{match}}, nil
}

func mentionsProject(text, name string) bool {
	if name == "" {
		return false
	}
	first, _ := utf8.DecodeRuneInString(name)
	last, _ := utf8.DecodeLastRuneInString(name)
	word := func(r rune) bool {
		return (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_') &&
			!unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
	}
	for offset := 0; offset < len(text); {
		index := strings.Index(text[offset:], name)
		if index < 0 {
			return false
		}
		start := offset + index
		end := start + len(name)
		left, _ := utf8.DecodeLastRuneInString(text[:start])
		right, _ := utf8.DecodeRuneInString(text[end:])
		if (!word(first) || !word(left)) && (!word(last) || !word(right)) {
			return true
		}
		offset = start + utf8.RuneLen(first)
	}
	return false
}

func applyLocalRoute(item *model.TodoItem, decision model.RouteDecision) {
	item.RouteReason = decision.Reason
	if decision.Decision == "assign" {
		item.ProjectID = decision.ProjectID
		item.AssignmentStatus = model.AutoAssigned
		item.RouteCandidates = decision.Candidates
	} else if decision.Decision == "needs_confirmation" {
		item.AssignmentStatus = model.NeedsConfirmation
	}
}

// CaptureTodo persists a local decision with the capture in one transaction.
// Only an unresolved capture enters the model work queue.
func (s *Store) CaptureTodo(ctx context.Context, item model.TodoItem) (model.TodoItem, error) {
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		item.AssignmentStatus = model.AssignmentManual
		item.RouteCandidates = []model.RouteCandidate{}
		if item.ProjectID == "" {
			item.AssignmentStatus = model.Unassigned
			decision, err := localRoute(ctx, tx, item.Text)
			if err != nil {
				return err
			}
			applyLocalRoute(&item, decision)
		}
		return s.insertTodo(ctx, tx, item)
	})
	return item, err
}

func (s *Store) scheduleToday(ctx context.Context, tx *sql.Tx, item model.TodoItem, now time.Time) error {
	if item.ProjectID == "" || now.IsZero() || item.TargetDate != now.Format(model.DateLayout) {
		return nil
	}
	record, err := getSettings(ctx, tx)
	if err != nil {
		return err
	}
	if !record.Settings.ConsentGranted || !record.Settings.AutoPlanTodayEnabled {
		return nil
	}
	if _, err := tx.ExecContext(ctx, "UPDATE todos SET auto_due_at=NULL WHERE project_id=? AND auto_due_at IS NOT NULL AND target_date<>?", item.ProjectID, item.TargetDate); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE todos SET auto_due_at=? WHERE id=?", now.Add(s.todayDebounce).UnixNano(), item.ID)
	return err
}

func hasPendingTodos(ctx context.Context, db queryer, projectID, date string) (bool, error) {
	var pending bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM todos WHERE project_id=? AND target_date=?
		AND row_version<>planned_version)`, projectID, date).Scan(&pending)
	return pending, err
}

func (s *Store) removePlanningInput(ctx context.Context, tx *sql.Tx, item model.TodoItem, wasPending bool) error {
	if item.ProjectID == "" || !wasPending {
		return nil
	}
	if err := bump(ctx, tx, item.ProjectID, item.TargetDate); err != nil {
		return err
	}
	pending, err := hasPendingTodos(ctx, tx, item.ProjectID, item.TargetDate)
	if err != nil || pending {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE plans SET payload=json_set(CAST(payload AS TEXT),'$.inputRevision',
		(SELECT revision FROM buckets WHERE project_id=? AND target_date=?))
		WHERE project_id=? AND target_date=?`, item.ProjectID, item.TargetDate, item.ProjectID, item.TargetDate)
	return err
}

func lookupPublishedBatch(ctx context.Context, db queryer, project, date string) (*model.Batch, error) {
	batch, err := readOne[model.Batch](db.QueryRowContext(ctx, "SELECT payload FROM plans WHERE project_id=? AND target_date=?", project, date))
	var known *model.Error
	if errors.As(err, &known) && known.Code == model.NotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &batch, nil
}
