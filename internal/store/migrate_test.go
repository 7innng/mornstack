package store

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/7innng/mornstack/internal/model"
)

func TestMigrateV01WithoutLosingData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v01.db")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer legacy.Close()
	for _, statement := range []string{
		schema,
		`INSERT INTO projects VALUES('p','旧项目','{"id":"p","name":"旧项目","path":"/fixture"}')`,
		`INSERT INTO buckets VALUES('p','2026-11-30',17)`,
		`INSERT INTO todos VALUES('t','p','2026-11-30',30,'{"id":"t","projectId":"p","targetDate":"2026-11-30","text":"旧内容","images":[{"id":"image-reference","mimeType":"image/png","sizeBytes":8}]}')`,
		`INSERT INTO plan_runs VALUES('run','p','2026-11-30',16,'succeeded',29,'{"id":"run","projectId":"p","targetDate":"2026-11-30","inputRevision":16,"state":"succeeded"}')`,
		`INSERT INTO plans VALUES('p','2026-11-30','{"runId":"run","projectId":"p","targetDate":"2026-11-30","inputRevision":16,"plan":{"projectSummary":"旧计划","tasks":[{"id":"run:a","title":"旧任务 A","prompt":"执行 A","sourceIds":["t"],"imageIds":[],"dependencyIds":[],"evidence":[]},{"id":"run:b","title":"旧任务 B","prompt":"执行 B","sourceIds":["t"],"imageIds":[],"dependencyIds":[],"evidence":[]}]}}')`,
		`INSERT INTO settings VALUES(1,'{"settings":{"connectionMode":"magpie","model":"gpt-fixture","consentGranted":true,"nightlyEnabled":false,"nightlyTime":"22:00"}}')`,
	} {
		if _, err := legacy.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	item, err := db.GetTodo(ctx, "t")
	if err != nil || item.Text != "旧内容" || item.AssignmentStatus != model.AssignmentManual || len(item.Images) != 1 || item.Images[0].ID != "image-reference" {
		t.Fatalf("legacy todo changed: %+v %v", item, err)
	}
	batch, err := db.ListBatchesByDate(ctx, "2026-11-30")
	if err != nil || len(batch) != 1 || batch[0].Plan.ProjectSummary != "旧计划" || batch[0].InputRevision != 16 || batch[0].CurrentInputRevision != 17 {
		t.Fatalf("legacy plan changed: %+v %v", batch, err)
	}
	if len(batch[0].Plan.Tasks) != 2 || batch[0].Plan.Tasks[0].Number != 1 || batch[0].Plan.Tasks[1].Number != 2 {
		t.Fatalf("legacy tasks did not get stable backfilled numbers: %+v", batch[0].Plan.Tasks)
	}
	p, err := db.GetProjectProfile(ctx, "p")
	if err != nil || p.Status != model.ProfilePending {
		t.Fatalf("legacy project did not enter profile queue: %+v %v", p, err)
	}
	set, err := db.GetSettings(ctx)
	if err != nil || !set.Settings.AutoRouteEnabled || set.Settings.AutoPlanTodayEnabled || set.Settings.NightlyTime != "22:00" || set.Settings.ConnectionMode != model.Magpie {
		t.Fatalf("settings migration changed contract: %+v %v", set, err)
	}
	if err := db.CreateProject(ctx, model.Project{ID: "another", Name: "另一个项目", Path: "/fixture2"}); err != nil {
		t.Fatal(err)
	}
	if err := db.AddTodo(ctx, model.TodoItem{ID: "inbox", TargetDate: "2026-11-30", Text: "capture", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	all, err := db.ListTodosByDate(ctx, "2026-11-30", "")
	if err != nil || len(all) != 2 || all[1].ProjectID != "" {
		t.Fatalf("nullable inbox migration broken: %+v %v", all, err)
	}
	for pragma, want := range map[string]int{"cache_size": -2000, "temp_store": 1, "mmap_size": 0, "foreign_keys": 1, "user_version": 5} {
		var got int
		err := db.db.QueryRow("PRAGMA " + pragma).Scan(&got)
		if err != nil || got != want {
			t.Fatalf("%s=%d, want %d: %v", pragma, got, want, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if _, err := reopened.GetTodo(ctx, "inbox"); err != nil {
		t.Fatal("v0.2 reopen lost inbox capture:", err)
	}
}
