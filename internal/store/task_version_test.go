package store

import (
	"slices"
	"strings"
	"testing"

	"github.com/7innng/mornstack/internal/model"
)

func TestReplacementRespectsQuestionVersionAndConcurrentAnswers(t *testing.T) {
	db, now := makeStore(t)
	ctx := t.Context()
	if err := db.AddTodo(ctx, item("material", firstDate, now)); err != nil {
		t.Fatal(err)
	}
	oldRun := claim(t, db, "old", firstDate, now, 1)
	oldRun.State, oldRun.FinishedAt = model.Succeeded, &now
	first := model.Plan{Tasks: []model.Task{{ID: "old:a", Prompt: "Export"}, {ID: "old:b", Prompt: "Report"}},
		Questions:    []model.Question{{ID: "old:q", Question: "格式？", SourceIDs: []string{"material"}, BlockedTaskIDs: []string{"old:a", "old:b"}}},
		Dispositions: []model.Disposition{{TodoID: "material", TaskIDs: []string{"old:a", "old:b"}, QuestionIDs: []string{"old:q"}}}}
	if _, _, err := db.Finish(ctx, oldRun, &first, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err := db.AnswerQuestion(ctx, "old:q", "CSV", nil); err != nil {
		t.Fatal(err)
	}
	if err := db.AddTodo(ctx, item("change", firstDate, now)); err != nil {
		t.Fatal(err)
	}
	run := claim(t, db, "new", firstDate, now, 2)
	run.State, run.FinishedAt = model.Succeeded, &now
	view, err := db.LoadSnapshot(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range view.Existing.Plan.Tasks {
		if strings.Contains(task.Prompt, "CSV") {
			t.Fatal("prior answer leaked into planner context")
		}
	}
	// An answer edited after the model began must win the publish race.
	if _, _, err := db.AnswerQuestion(ctx, "old:q", "XLSX", nil); err != nil {
		t.Fatal(err)
	}
	delta := model.Plan{Tasks: []model.Task{{ID: "new:a", Prompt: "Export again", ReplacesCarriedIDs: []string{"old:a"}}},
		Questions:    []model.Question{{ID: "new:q", Question: "格式？", SourceIDs: []string{"change"}, BlockedTaskIDs: []string{"new:a"}}},
		Dispositions: []model.Disposition{{TodoID: "change", TaskIDs: []string{"new:a"}, QuestionIDs: []string{"new:q"}}}}
	if _, _, err := db.Finish(ctx, run, &delta, nil, view.Existing.Plan.Questions); model.PublicError(err).Code != model.Superseded {
		t.Fatalf("outdated replacement was not rejected: %v", err)
	}
	live, err := db.LatestBatch(ctx, "p", firstDate)
	if err != nil || live.RunID != "old" || live.Plan.Questions[0].Answer != "XLSX" {
		t.Fatalf("lost updated local answer: %+v %v", live, err)
	}
	_, batch, err := db.Finish(ctx, run, &delta, nil, live.Plan.Questions)
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Plan.Questions) != 2 || !slices.Equal(batch.ReadyTaskIDs, []string{"old:b"}) {
		t.Fatalf("same-worded unanswered question did not block just its new task: %+v", batch)
	}
	for _, q := range batch.Plan.Questions {
		if q.ID == "old:q" && (q.Answer != "XLSX" || !slices.Equal(q.BlockedTaskIDs, []string{"old:b"})) ||
			q.ID == "new:q" && q.Answer != "" {
			t.Fatalf("incorrect version bindings: %+v", q)
		}
	}
}
