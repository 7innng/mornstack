// Package store persists captured inputs, run claims, and published plans.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/7innng/mornstack/internal/model"
	_ "modernc.org/sqlite"
)

type Store struct {
	db            *sql.DB
	path          string
	todayDebounce time.Duration
}

func DefaultDir() (string, error) {
	if runtime.GOOS == "darwin" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, "Library", "Application Support", "Mornstack"), nil
	}
	if cfg, err := os.UserConfigDir(); err == nil && cfg != "" {
		return filepath.Join(cfg, "Mornstack"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".mornstack"), nil
}

func Open(path string, debounce ...time.Duration) (*Store, error) {
	delay := DefaultTodayDebounce
	if len(debounce) > 0 && debounce[0] > 0 {
		delay = debounce[0]
	}
	if path == "" {
		dir, err := DefaultDir()
		if err != nil {
			return nil, err
		}
		path = filepath.Join(dir, "mornstack.db")
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	params := url.Values{"_pragma": {"foreign_keys(1)", "busy_timeout(5000)", "journal_mode(WAL)", "cache_size(-2000)", "temp_store(FILE)", "mmap_size(0)"}, "_txlock": {"immediate"}}
	uriPath := filepath.ToSlash(path)
	if !strings.HasPrefix(uriPath, "/") {
		uriPath = "/" + uriPath
	}
	dsn := url.URL{Scheme: "file", Path: uriPath, RawQuery: params.Encode()}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, path: path, todayDebounce: delay}
	if err := s.transaction(context.Background(), func(tx *sql.Tx) error {
		return migrate(tx)
	}); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) DatabaseBytes() int64 {
	var total int64
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if info, err := os.Stat(s.path + suffix); err == nil {
			total += info.Size()
		}
	}
	return total
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) transaction(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

type queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func readOne[T any](row *sql.Row) (T, error) {
	var value T
	var data []byte
	if err := row.Scan(&data); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			err = model.NewError(model.NotFound, "The requested record does not exist.")
		}
		return value, err
	}
	if err := json.Unmarshal(data, &value); err != nil {
		return value, err
	}
	return value, nil
}

func readList[T any](rows *sql.Rows, err error) ([]T, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := make([]T, 0)
	for rows.Next() {
		var value T
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, &value); err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

const schema = `
CREATE TABLE IF NOT EXISTS projects (
	id TEXT PRIMARY KEY, name TEXT NOT NULL, payload BLOB NOT NULL
);
CREATE TABLE IF NOT EXISTS buckets (
	project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	target_date TEXT NOT NULL,
	revision INTEGER NOT NULL CHECK(revision > 0),
	PRIMARY KEY(project_id, target_date)
);
CREATE TABLE IF NOT EXISTS todos (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	target_date TEXT NOT NULL, created_at INTEGER NOT NULL, payload BLOB NOT NULL
);
CREATE INDEX IF NOT EXISTS todos_by_batch ON todos(project_id, target_date, created_at, id);
CREATE INDEX IF NOT EXISTS todos_by_date ON todos(target_date, project_id);
CREATE TABLE IF NOT EXISTS plan_runs (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	target_date TEXT NOT NULL,
	revision INTEGER NOT NULL,
	state TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	payload BLOB NOT NULL,
	UNIQUE(project_id, target_date, revision)
);
CREATE INDEX IF NOT EXISTS runs_by_project ON plan_runs(project_id, created_at DESC);
CREATE TABLE IF NOT EXISTS nightly_dispatches (
	project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	target_date TEXT NOT NULL,
	run_id TEXT NOT NULL REFERENCES plan_runs(id) ON DELETE CASCADE,
	PRIMARY KEY(project_id, target_date)
);
CREATE TABLE IF NOT EXISTS plans (
	project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	target_date TEXT NOT NULL,
	payload BLOB NOT NULL,
	PRIMARY KEY(project_id, target_date)
);
CREATE TABLE IF NOT EXISTS settings (
	id INTEGER PRIMARY KEY CHECK(id=1), payload BLOB NOT NULL
);
`
