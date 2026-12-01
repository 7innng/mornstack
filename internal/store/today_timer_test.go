package store

import (
	"testing"
	"time"

	"github.com/7innng/mornstack/internal/model"
)

func TestTodayTimerBelongsOnlyToNewArrivals(t *testing.T) {
	db, _ := makeStore(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.Local)
	today := now.Format(model.DateLayout)
	setEnabled := func(enable bool) {
		t.Helper()
		s := model.DefaultSettings()
		s.ConsentGranted = true
		s.AutoPlanTodayEnabled = enable
		if err := db.SetSettings(ctx, SettingsRecord{Settings: s}); err != nil {
			t.Fatal(err)
		}
	}
	add := func(id string, at time.Time) {
		t.Helper()
		if err := db.AddTodo(ctx, item(id, today, at)); err != nil {
			t.Fatal(err)
		}
	}
	want := func(at time.Time) {
		t.Helper()
		due, ok, err := db.NextTodayWake(ctx)
		if err != nil || ok == at.IsZero() || ok && due != at.UnixNano() {
			t.Fatalf("due=%v present=%v expected %v: %v", due, ok, at, err)
		}
	}
	setEnabled(false)
	add("backlog", now)
	setEnabled(true)
	want(time.Time{})
	add("first", now)
	want(now.Add(DefaultTodayDebounce))
	later := now.Add(15 * time.Second)
	add("second", later)
	if _, err := db.UpdateTodo(ctx, "backlog", "edited", nil, later.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	want(later.Add(DefaultTodayDebounce))
	if err := db.DeleteTodo(ctx, "second"); err != nil {
		t.Fatal(err)
	}
	want(now.Add(DefaultTodayDebounce))
	if _, err := db.MoveTodo(ctx, "first", "2026-12-02", later); err != nil {
		t.Fatal(err)
	}
	want(time.Time{})
	if _, err := db.MoveTodo(ctx, "first", today, later); err != nil {
		t.Fatal(err)
	}
	want(later.Add(DefaultTodayDebounce))
	setEnabled(false)
	setEnabled(true)
	want(time.Time{})
}
