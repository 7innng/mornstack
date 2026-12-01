package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/7innng/mornstack/internal/model"
)

func makeStore(t *testing.T) (*Store, time.Time) {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "mornstack.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	now := time.Now()
	if err := db.CreateProject(t.Context(), model.Project{ID: "p", Name: "Panel", Path: "/example", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	return db, now
}

const firstDate = "2026-11-30"
const secondDate = "2026-12-01"

func item(id, date string, now time.Time) model.TodoItem {
	return model.TodoItem{ID: id, ProjectID: "p", TargetDate: date, Text: "Todo", Images: []model.Image{}, CreatedAt: now, UpdatedAt: now}
}

func claim(t *testing.T, db *Store, id, date string, now time.Time, revision int64) model.PlanRun {
	t.Helper()
	snapshot, added, err := db.Claim(t.Context(), model.PlanRun{ID: id, ProjectID: "p", TargetDate: date, CreatedAt: now, Trigger: model.Manual})
	if err != nil || !added || snapshot.Run.InputRevision != revision {
		t.Fatalf("claim got revision %d and added %v: %v", snapshot.Run.InputRevision, added, err)
	}
	return snapshot.Run
}

func TestTodoMoveBumpsBothDatesAndRollbackKeepsOldRevision(t *testing.T) {
	db, now := makeStore(t)
	ctx := t.Context()
	for _, todo := range []model.TodoItem{item("one", firstDate, now), item("two", firstDate, now)} {
		if err := db.AddTodo(ctx, todo); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.db.Exec("CREATE TRIGGER fail_second_bucket BEFORE INSERT ON buckets WHEN NEW.target_date='2026-12-01' BEGIN SELECT RAISE(ABORT,'test rollback'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.MoveTodo(ctx, "one", secondDate, now); err == nil {
		t.Fatal("expected second bucket to fail")
	}
	stored, err := db.GetTodo(ctx, "one")
	if err != nil || stored.TargetDate != firstDate {
		t.Fatalf("move committed only partially: %+v %v", stored, err)
	}
	claim(t, db, "first", firstDate, now, 2)
	if _, err := db.db.Exec("DROP TRIGGER fail_second_bucket"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.MoveTodo(ctx, "one", secondDate, now); err != nil {
		t.Fatal(err)
	}
	claim(t, db, "after-move", firstDate, now, 3)
	claim(t, db, "moved", secondDate, now, 1)
	if err := db.DeleteTodo(ctx, "two"); err != nil {
		t.Fatal(err)
	}
	if err := db.AddTodo(ctx, item("three", firstDate, now)); err != nil {
		t.Fatal(err)
	}
	claim(t, db, "after-delete", firstDate, now, 5)
}

func TestAtomicReplacementAndFailedRunPreservePublishedPlan(t *testing.T) {
	db, now := makeStore(t)
	ctx := t.Context()
	if err := db.AddTodo(ctx, item("one", firstDate, now)); err != nil {
		t.Fatal(err)
	}
	finishPlan := func(run model.PlanRun, summary string) error {
		run.State, run.FinishedAt = model.Succeeded, &now
		_, _, err := db.Finish(ctx, run, &model.Plan{ProjectSummary: summary}, nil, nil)
		return err
	}
	first := claim(t, db, "first", firstDate, now, 1)
	if err := finishPlan(first, "old"); err != nil {
		t.Fatal(err)
	}
	edits := 0
	update := func() {
		t.Helper()
		edits++
		if _, err := db.UpdateTodo(ctx, "one", fmt.Sprintf("new text %d", edits), nil, now); err != nil {
			t.Fatal(err)
		}
	}
	update()
	failed := claim(t, db, "failed", firstDate, now, 2)
	failed.State, failed.FinishedAt = model.Failed, &now
	failed.Error = model.NewError(model.RunFailed, "Test error.")
	if _, _, err := db.Finish(ctx, failed, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	update()
	replacement := claim(t, db, "replacement", firstDate, now, 3)
	if _, err := db.db.Exec("CREATE TRIGGER fail_publish_run BEFORE UPDATE ON plan_runs WHEN NEW.state='succeeded' BEGIN SELECT RAISE(ABORT,'test rollback'); END"); err != nil {
		t.Fatal(err)
	}
	if err := finishPlan(replacement, "new"); err == nil {
		t.Fatal("expected terminal run update to fail")
	}
	saved, err := db.LatestBatch(ctx, "p", firstDate)
	if err != nil || saved.Plan.ProjectSummary != "old" || saved.InputRevision != 1 {
		t.Fatalf("failed result replaced old plan: %+v %v", saved, err)
	}
	runs, err := db.ListRecentRuns(ctx, "p")
	if err != nil || len(runs) != 3 {
		t.Fatalf("run history: %v %v", runs, err)
	}
	if _, err := db.db.Exec("DROP TRIGGER fail_publish_run"); err != nil {
		t.Fatal(err)
	}
	if err := finishPlan(replacement, "new"); err != nil {
		t.Fatal(err)
	}
	saved, err = db.LatestBatch(ctx, "p", firstDate)
	if err != nil || saved.Plan.ProjectSummary != "new" || saved.InputRevision != 3 {
		t.Fatalf("replacement did not publish: %+v %v", saved, err)
	}
	update()
	stale := claim(t, db, "stale", firstDate, now, 4)
	update()
	stale.State, stale.FinishedAt = model.Succeeded, &now
	terminal, batch, err := db.Finish(ctx, stale, &model.Plan{ProjectSummary: "stale"}, nil, nil)
	if err != nil || terminal.State != model.Stale || batch != nil {
		t.Fatalf("stale result was not rejected: %+v %+v %v", terminal, batch, err)
	}
}

func TestConcurrentClaimsUseOneDurableID(t *testing.T) {
	db, now := makeStore(t)
	if err := db.AddTodo(t.Context(), item("one", firstDate, now)); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	claims := make(chan bool, 2)
	ids := make(chan string, 2)
	for _, candidate := range []struct {
		id      string
		trigger model.Trigger
	}{{"manual", model.Manual}, {"night", model.Nightly}} {
		wg.Go(func() {
			snapshot, added, err := db.Claim(t.Context(), model.PlanRun{
				ID: candidate.id, ProjectID: "p", TargetDate: firstDate, Trigger: candidate.trigger, CreatedAt: now,
			})
			if err != nil {
				t.Error(err)
			}
			claims <- added
			ids <- snapshot.Run.ID
		})
	}
	wg.Wait()
	if (<-claims) == (<-claims) || (<-ids) != (<-ids) {
		t.Fatal("one revision must produce one claim and one shared run ID")
	}
}

func TestMissingProjectDoesNotLeaveTodo(t *testing.T) {
	db, now := makeStore(t)
	bad := item("orphan", firstDate, now)
	bad.ProjectID = "absent"
	var typed *model.Error
	if err := db.AddTodo(t.Context(), bad); !errors.As(err, &typed) || typed.Code != model.NotFound {
		t.Fatalf("unexpected error: %v", err)
	}
}
