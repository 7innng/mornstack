package store

import (
	"database/sql"
	"fmt"
)

func migrate(tx *sql.Tx) error {
	var version int
	if err := tx.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	switch version {
	case 4:
		return nil
	case 0:
		if _, err := tx.Exec(schema); err != nil {
			return err
		}
		if _, err := tx.Exec(inboxMigration); err != nil {
			return err
		}
		fallthrough
	case 2:
		if _, err := tx.Exec(incrementalMigration); err != nil {
			return err
		}
		fallthrough
	case 3:
		_, err := tx.Exec(todayTimerMigration)
		return err
	default:
		return fmt.Errorf("unsupported Mornstack database schema version: %d", version)
	}
}

const inboxMigration = `
CREATE TABLE todos_v2 (
	id TEXT PRIMARY KEY,
	project_id TEXT REFERENCES projects(id) ON DELETE CASCADE,
	target_date TEXT NOT NULL, created_at INTEGER NOT NULL, payload BLOB NOT NULL,
	assignment_status TEXT NOT NULL,
	row_version INTEGER NOT NULL DEFAULT 1
);
INSERT INTO todos_v2(id,project_id,target_date,created_at,payload,assignment_status)
SELECT id,project_id,target_date,created_at,
	json_set(CAST(payload AS TEXT), '$.assignmentStatus', 'manual', '$.routeCandidates', json('[]'), '$.routeReason', ''),
	'manual'
FROM todos;
DROP TABLE todos;
ALTER TABLE todos_v2 RENAME TO todos;
CREATE INDEX todos_by_batch ON todos(project_id, target_date, created_at, id);
CREATE INDEX todos_by_date ON todos(target_date, project_id);
CREATE INDEX todos_by_assignment ON todos(assignment_status, created_at, id);
CREATE TABLE project_profiles (
	project_id TEXT PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
	status TEXT NOT NULL, payload BLOB NOT NULL
);
CREATE INDEX profiles_by_status ON project_profiles(status, project_id);
INSERT INTO project_profiles(project_id,status,payload)
SELECT id,'pending','{"status":"pending","summary":"","techStack":[],"modules":[],"uiKeywords":[],"aliases":[],"notes":"","profiledAt":null,"error":null}' FROM projects;
CREATE TABLE today_dispatches (
	project_id TEXT PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
	target_date TEXT NOT NULL, due_at INTEGER NOT NULL
);
CREATE INDEX today_by_due ON today_dispatches(due_at, project_id);
PRAGMA user_version=2;
`

const incrementalMigration = `
ALTER TABLE todos ADD COLUMN planned_version INTEGER NOT NULL DEFAULT 0;
UPDATE todos SET planned_version=row_version
WHERE EXISTS (
	SELECT 1 FROM plans, json_each(CAST(plans.payload AS TEXT), '$.plan.dispositions') AS disposition
	WHERE plans.project_id=todos.project_id AND plans.target_date=todos.target_date
	AND json_extract(disposition.value, '$.todoId')=todos.id
	AND julianday(json_extract(todos.payload,'$.updatedAt')) <= julianday(json_extract(plans.payload,'$.createdAt'))
);
PRAGMA user_version=3;
`

// The project deadline comes from the newest remaining eligible arrival.
const todayTimerMigration = `
ALTER TABLE todos ADD COLUMN auto_due_at INTEGER;
UPDATE todos SET auto_due_at = (SELECT due_at FROM today_dispatches d
 WHERE d.project_id=todos.project_id AND d.target_date=todos.target_date)
 WHERE planned_version=0 AND EXISTS(SELECT 1 FROM today_dispatches d
 WHERE d.project_id=todos.project_id AND d.target_date=todos.target_date);
DROP TABLE today_dispatches;
CREATE INDEX todos_by_auto_due ON todos(project_id,target_date,auto_due_at) WHERE auto_due_at IS NOT NULL;
CREATE VIEW today_dispatches AS SELECT project_id,target_date,max(auto_due_at) AS due_at FROM todos
 WHERE auto_due_at IS NOT NULL GROUP BY project_id,target_date;
PRAGMA user_version=4;
`
