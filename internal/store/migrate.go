package store

import (
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/7innng/mornstack/internal/model"
)

func migrate(tx *sql.Tx) error {
	var version int
	if err := tx.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	switch version {
	case 5:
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
		if _, err := tx.Exec(todayTimerMigration); err != nil {
			return err
		}
		fallthrough
	case 4:
		return migrateToV5(tx)
	default:
		return fmt.Errorf("unsupported Mornstack database schema version: %d", version)
	}
}

func migrateToV5(tx *sql.Tx) error {
	if _, err := tx.Exec(`ALTER TABLE projects ADD COLUMN next_task_number INTEGER NOT NULL DEFAULT 1;`); err != nil {
		return err
	}
	projRows, err := tx.Query(`SELECT id FROM projects ORDER BY id`)
	if err != nil {
		return err
	}
	var projectIDs []string
	for projRows.Next() {
		var pid string
		if err := projRows.Scan(&pid); err != nil {
			projRows.Close()
			return err
		}
		projectIDs = append(projectIDs, pid)
	}
	if err := projRows.Err(); err != nil {
		projRows.Close()
		return err
	}
	projRows.Close()

	for _, pid := range projectIDs {
		type planRow struct {
			date  string
			batch model.Batch
		}
		rows, err := tx.Query(`SELECT target_date, payload FROM plans WHERE project_id=? ORDER BY target_date ASC`, pid)
		if err != nil {
			return err
		}
		var plans []planRow
		maxNum := 0
		for rows.Next() {
			var date string
			var payload []byte
			if err := rows.Scan(&date, &payload); err != nil {
				rows.Close()
				return err
			}
			var batch model.Batch
			if err := json.Unmarshal(payload, &batch); err != nil {
				rows.Close()
				return err
			}
			for _, t := range batch.Plan.Tasks {
				if t.Number > maxNum {
					maxNum = t.Number
				}
			}
			plans = append(plans, planRow{date: date, batch: batch})
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()

		nextNum := maxNum + 1
		for i := range plans {
			dirty := false
			for j := range plans[i].batch.Plan.Tasks {
				if plans[i].batch.Plan.Tasks[j].Number <= 0 {
					plans[i].batch.Plan.Tasks[j].Number = nextNum
					nextNum++
					dirty = true
				}
			}
			if dirty {
				data, err := json.Marshal(plans[i].batch)
				if err != nil {
					return err
				}
				if _, err := tx.Exec(`UPDATE plans SET payload=? WHERE project_id=? AND target_date=?`, data, pid, plans[i].date); err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(`UPDATE projects SET next_task_number=? WHERE id=?`, nextNum, pid); err != nil {
			return err
		}
	}
	_, err = tx.Exec(`PRAGMA user_version=5;`)
	return err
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
