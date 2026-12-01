package store

import (
	"context"
	"database/sql"

	"github.com/7innng/mornstack/internal/model"
)

type HistoryCounts struct {
	Todos int
	Plans int
	Runs  int
}

func (s *Store) CountHistoryBefore(ctx context.Context, cutoffDate string) (HistoryCounts, error) {
	var c HistoryCounts
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM todos WHERE target_date < ?", cutoffDate).Scan(&c.Todos); err != nil {
		return c, err
	}
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM plans WHERE target_date < ?", cutoffDate).Scan(&c.Plans); err != nil {
		return c, err
	}
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM plan_runs WHERE target_date < ? AND state NOT IN (?,?)",
		cutoffDate, model.Queued, model.Running).Scan(&c.Runs); err != nil {
		return c, err
	}
	return c, nil
}

// CleanupHistoryBefore deletes historical todos, plans, buckets, and terminal
// runs strictly older than cutoffDate, then compacts the SQLite file.
func (s *Store) CleanupHistoryBefore(ctx context.Context, cutoffDate string) (HistoryCounts, error) {
	var deleted HistoryCounts
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "DELETE FROM todos WHERE target_date < ?", cutoffDate)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err == nil {
			deleted.Todos = int(n)
		}
		res, err = tx.ExecContext(ctx, "DELETE FROM plans WHERE target_date < ?", cutoffDate)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err == nil {
			deleted.Plans = int(n)
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM nightly_dispatches WHERE target_date < ?", cutoffDate); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE todos SET auto_due_at=NULL WHERE auto_due_at IS NOT NULL AND target_date < ?", cutoffDate); err != nil {
			return err
		}
		res, err = tx.ExecContext(ctx, "DELETE FROM plan_runs WHERE target_date < ? AND state NOT IN (?,?)",
			cutoffDate, model.Queued, model.Running)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err == nil {
			deleted.Runs = int(n)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM buckets WHERE target_date < ?
			AND NOT EXISTS(SELECT 1 FROM todos WHERE todos.project_id=buckets.project_id AND todos.target_date=buckets.target_date)
			AND NOT EXISTS(SELECT 1 FROM plans WHERE plans.project_id=buckets.project_id AND plans.target_date=buckets.target_date)
			AND NOT EXISTS(SELECT 1 FROM plan_runs WHERE plan_runs.project_id=buckets.project_id AND plan_runs.target_date=buckets.target_date)`, cutoffDate); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return deleted, err
	}
	if deleted.Todos > 0 || deleted.Plans > 0 || deleted.Runs > 0 {
		_, _ = s.db.ExecContext(ctx, "VACUUM")
		_, _ = s.db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)")
	}
	return deleted, nil
}
