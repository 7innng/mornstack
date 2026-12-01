package main

import (
	"context"
	"testing"
	"time"

	"github.com/7innng/mornstack/internal/model"
	"github.com/7innng/mornstack/internal/service"
)

func TestAppBeforeStartupReturnsPublicError(t *testing.T) {
	app := NewApp()
	_, err := app.ListProjects()
	if err == nil {
		t.Fatal("expected error before Startup")
	}
	pub := model.PublicError(err)
	if pub.Code != model.Internal {
		t.Fatalf("expected internal code, got %q", pub.Code)
	}
}

func TestAppAdapterCRUDAndDateContext(t *testing.T) {
	dir := t.TempDir()
	projectDir := t.TempDir()

	svc, err := service.New(service.Options{DataDir: dir})
	if err != nil {
		t.Fatalf("service.New: %v", err)
	}
	app := NewApp()
	app.ctx = context.Background()
	app.svc = svc
	t.Cleanup(func() { app.Shutdown(context.Background()) })

	dates := app.GetDateContext()
	if err := model.CheckDate(dates.Today); err != nil {
		t.Fatalf("invalid today date %q: %v", dates.Today, err)
	}
	if err := model.CheckDate(dates.Tomorrow); err != nil {
		t.Fatalf("invalid tomorrow date %q: %v", dates.Tomorrow, err)
	}
	if dates.Today == dates.Tomorrow {
		t.Fatalf("expected today (%s) != tomorrow (%s)", dates.Today, dates.Tomorrow)
	}

	projects, err := app.ListProjects()
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	if projects == nil || len(projects) != 0 {
		t.Fatalf("expected non-nil empty project slice, got %#v", projects)
	}

	project, err := app.CreateProject(model.ProjectInput{Name: "Demo", Path: projectDir})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}

	todo, err := app.AddTodo(model.AddTodoInput{
		ProjectID:  project.ID,
		DateChoice: model.Tomorrow,
		Text:       "Fix header spacing on mobile",
	})
	if err != nil {
		t.Fatalf("AddTodo: %v", err)
	}
	if todo.TargetDate != dates.Tomorrow {
		t.Fatalf("expected targetDate %s, got %s", dates.Tomorrow, todo.TargetDate)
	}

	batch, err := app.GetLatestBatch(project.ID, dates.Tomorrow)
	if err != nil {
		t.Fatalf("GetLatestBatch: %v", err)
	}
	if batch != nil {
		t.Fatalf("expected nil batch before first run, got %#v", batch)
	}

	if err := app.OpenExternalURL("javascript:alert(1)"); err == nil {
		t.Fatal("expected OpenExternalURL to reject javascript: scheme")
	}
}

func TestAppAdapterV02UnifiedInboxAndProfiles(t *testing.T) {
	dir := t.TempDir()
	projDirA := t.TempDir()
	projDirB := t.TempDir()

	svc, err := service.New(service.Options{DataDir: dir})
	if err != nil {
		t.Fatalf("service.New: %v", err)
	}
	app := NewApp()
	app.ctx = context.Background()
	app.svc = svc
	t.Cleanup(func() { app.Shutdown(context.Background()) })

	dates := app.GetDateContext()

	// Zero projects: capture with empty projectId stays unassigned and appears in needs-confirmation.
	unassigned, err := app.AddTodo(model.AddTodoInput{
		ProjectID:  "",
		DateChoice: model.Tomorrow,
		Text:       "Investigate login button alignment",
	})
	if err != nil {
		t.Fatalf("AddTodo (empty projectId): %v", err)
	}
	if unassigned.ProjectID != "" {
		t.Fatalf("expected empty projectId with zero projects, got %q", unassigned.ProjectID)
	}

	allTodos, err := app.ListTodosByDate(dates.Tomorrow, "")
	if err != nil {
		t.Fatalf("ListTodosByDate: %v", err)
	}
	if len(allTodos) != 1 || allTodos[0].ID != unassigned.ID {
		t.Fatalf("expected 1 unified todo, got %#v", allTodos)
	}

	// Background router may briefly transition unassigned -> routing -> needs_confirmation.
	deadline := time.Now().Add(2 * time.Second)
	var needs []model.TodoItem
	for {
		needs, err = app.ListNeedsConfirmationTodos()
		if err != nil {
			t.Fatalf("ListNeedsConfirmationTodos: %v", err)
		}
		if len(needs) == 1 && needs[0].ID == unassigned.ID {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected 1 needs-confirmation todo, got %#v", needs)
		}
		time.Sleep(15 * time.Millisecond)
	}

	// Create two projects and inspect/update profile hints.
	projA, err := app.CreateProject(model.ProjectInput{Name: "WebApp", Path: projDirA})
	if err != nil {
		t.Fatalf("CreateProject A: %v", err)
	}
	projB, err := app.CreateProject(model.ProjectInput{Name: "Admin", Path: projDirB})
	if err != nil {
		t.Fatalf("CreateProject B: %v", err)
	}

	profile, err := app.GetProjectProfile(projA.ID)
	if err != nil {
		t.Fatalf("GetProjectProfile: %v", err)
	}
	if profile.Status != model.ProfilePending {
		t.Fatalf("expected pending profile before consent, got %q", profile.Status)
	}

	snap, err := app.GetQueueSnapshot()
	if err != nil {
		t.Fatalf("GetQueueSnapshot: %v", err)
	}
	if len(snap.Items) < 2 || snap.Items[0].State != model.QueueBlocked {
		t.Fatalf("expected blocked profile items in queue snapshot before consent, got %#v", snap)
	}

	updatedProfile, err := app.UpdateProjectHints(projA.ID, model.ProjectHintsInput{
		Aliases: []string{"前端", "官网"},
		Notes:   "Next.js marketing site",
	})
	if err != nil {
		t.Fatalf("UpdateProjectHints: %v", err)
	}
	if len(updatedProfile.Aliases) != 2 || updatedProfile.Notes != "Next.js marketing site" {
		t.Fatalf("unexpected updated profile hints: %#v", updatedProfile)
	}

	// Manually assign the unassigned todo to projB with an alias hint.
	assigned, err := app.AssignTodoProject(unassigned.ID, projB.ID, "后台")
	if err != nil {
		t.Fatalf("AssignTodoProject: %v", err)
	}
	if assigned.ProjectID != projB.ID || assigned.AssignmentStatus != model.AssignmentManual {
		t.Fatalf("unexpected assigned todo: %#v", assigned)
	}

	profileB, err := app.GetProjectProfile(projB.ID)
	if err != nil {
		t.Fatalf("GetProjectProfile B: %v", err)
	}
	if len(profileB.Aliases) != 1 || profileB.Aliases[0] != "后台" {
		t.Fatalf("expected alias hint persisted on projB, got %#v", profileB.Aliases)
	}

	// Unified morning batches should return non-nil empty slice before any plan runs.
	batches, err := app.ListBatchesByDate(dates.Tomorrow)
	if err != nil {
		t.Fatalf("ListBatchesByDate: %v", err)
	}
	if batches == nil || len(batches) != 0 {
		t.Fatalf("expected non-nil empty batches slice, got %#v", batches)
	}
}
