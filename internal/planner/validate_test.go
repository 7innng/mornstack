package planner

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/7innng/mornstack/internal/model"
)

const acceptanceJSON = `{
 "project_summary": "The filter panel shares one query reset contract; export format is unset.",
 "tasks": [
   {"id":"verify","title":"Test Clear","prompt":"Add filter interaction tests.","sourceIds":["split-c"],"imageIds":[],"dependencyIds":["clear"],"evidence":[]},
   {"id":"export","title":"Export file","prompt":"Implement the confirmed export format.","sourceIds":["split-c"],"imageIds":[],"dependencyIds":[],"evidence":[{"path":"export.txt","line":1,"note":"Format is not specified."}]},
   {"id":"clear","title":"One Clear action","prompt":"Clear the query and restore keyboard focus.","sourceIds":["filter-a","filter-b"],"imageIds":["red-fixture","blue-fixture"],"dependencyIds":[],"evidence":[{"path":"panel.txt","line":2,"note":"Uses the query contract."}]}
 ],
 "questions":[{"id":"format","question":"Which export format?","sourceIds":["split-c"],"blockedTaskIds":["export"]}],
 "dispositions":[
   {"todoId":"filter-a","taskIds":["clear"],"questionIds":[]},
   {"todoId":"filter-b","taskIds":["clear"],"questionIds":[]},
   {"todoId":"split-c","taskIds":["verify","export"],"questionIds":["format"]}
 ]
}`

func mockBatch(t *testing.T) (Request, model.Plan) {
	t.Helper()
	req, close, err := AcceptanceFixture()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(close)
	plan, err := Decode([]byte(acceptanceJSON))
	if err != nil {
		t.Fatal(err)
	}
	return req, plan
}

func TestAcceptanceFixtureMock(t *testing.T) {
	req, plan := mockBatch(t)
	prompt, paths, err := BuildPrompt(req)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(paths, []string{req.ImagePaths["red-fixture"], req.ImagePaths["blue-fixture"]}) {
		t.Fatalf("attachment order: %v", paths)
	}
	for _, fragment := range []string{`"imageNumber":1`, `"imageId":"red-fixture"`, `"imageNumber":2`, `"imageId":"blue-fixture"`, `"todoId":"split-c"`} {
		if !strings.Contains(prompt, fragment) {
			t.Fatalf("prompt missing %q", fragment)
		}
	}
	result, err := Validate(plan, req.Todos)
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckAcceptancePlan(result); err != nil {
		t.Fatal(err)
	}
	var names, ready []string
	for _, task := range result.Tasks {
		names = append(names, task.ID)
		if !task.Blocked {
			ready = append(ready, task.ID)
		}
	}
	if !slices.Equal(names, []string{"export", "clear", "verify"}) || !slices.Equal(ready, []string{"clear", "verify"}) {
		t.Fatalf("sorted %v, ready %v", names, ready)
	}
	ScopeIDs(&result, "run")
	if result.Tasks[2].DependencyIDs[0] != "run:clear" || result.Questions[0].BlockedTaskIDs[0] != "run:export" {
		t.Fatalf("references were not scoped: %+v", result)
	}
}

func TestValidateRejectsBrokenPlans(t *testing.T) {
	cases := map[string]func(*model.Plan){
		"missing source":            func(p *model.Plan) { p.Dispositions = p.Dispositions[:2] },
		"unknown source":            func(p *model.Plan) { p.Tasks[0].SourceIDs[0] = "missing" },
		"unknown image":             func(p *model.Plan) { p.Tasks[0].ImageIDs = []string{"red-fixture"} },
		"dangling dependency":       func(p *model.Plan) { p.Tasks[0].DependencyIDs[0] = "missing" },
		"dependency cycle":          func(p *model.Plan) { p.Tasks[2].DependencyIDs = []string{"verify"} },
		"unknown blocker":           func(p *model.Plan) { p.Questions[0].BlockedTaskIDs[0] = "missing" },
		"duplicate disposition":     func(p *model.Plan) { p.Dispositions = append(p.Dispositions, p.Dispositions[0]) },
		"contradictory disposition": func(p *model.Plan) { p.Dispositions[0].TaskIDs[0] = "verify" },
		"outside evidence":          func(p *model.Plan) { p.Tasks[2].Evidence[0].Path = "../secret" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			req, plan := mockBatch(t)
			mutate(&plan)
			_, err := Validate(plan, req.Todos)
			var typed *model.Error
			if !errors.As(err, &typed) || typed.Code != model.InvalidPlan {
				t.Fatalf("expected invalid_plan, got %v", err)
			}
		})
	}
}

func TestBlockedPrerequisitePropagates(t *testing.T) {
	req, plan := mockBatch(t)
	plan.Tasks[0].DependencyIDs = append(plan.Tasks[0].DependencyIDs, "export")
	result, err := Validate(plan, req.Todos)
	if err != nil {
		t.Fatal(err)
	}
	if result.Tasks[2].ID != "verify" || !result.Tasks[2].Blocked {
		t.Fatalf("dependent task must stay blocked: %+v", result.Tasks)
	}
}

func TestBuildPromptPlacesStaticProfileBeforeDynamicImageCount(t *testing.T) {
	req, _ := mockBatch(t)
	req.Profile = &model.ProjectProfile{
		Status: model.ProfileReady,
		ProfileContent: model.ProfileContent{
			Summary:    "Stable profile summary",
			TechStack:  []string{"Go"},
			Modules:    []model.ProfileModule{},
			UIKeywords: []string{"Filter"},
		},
	}
	req.PageFiles = []string{"web/src/pages/BudgetPage.tsx"}
	req.BackendFiles = []string{"internal/service/budget.go"}
	req.CodeHints = []CodeHint{{
		Term:      "毛利",
		FileCount: 2,
		Matches:   []CodeMatch{{Path: "web/src/pages/BudgetPage.tsx", Line: 42, Snippet: "预计毛利"}},
	}}
	prompt, _, err := BuildPrompt(req)
	if err != nil {
		t.Fatal(err)
	}
	profileIdx := strings.Index(prompt, `"projectProfile"`)
	backendIdx := strings.Index(prompt, `"backendFiles"`)
	imagesIdx := strings.Index(prompt, "There are 2 attached images")
	hintsIdx := strings.Index(prompt, `"codeHints"`)
	if profileIdx < 0 || backendIdx < 0 || imagesIdx < 0 || hintsIdx < 0 || profileIdx > imagesIdx || backendIdx > imagesIdx || hintsIdx < imagesIdx {
		t.Fatalf("expected static profile+backendFiles before dynamic image count and codeHints after (profile=%d backend=%d images=%d hints=%d)", profileIdx, backendIdx, imagesIdx, hintsIdx)
	}
}

func TestValidatePreservesAndTrimsQuestionBasis(t *testing.T) {
	req, plan := mockBatch(t)
	plan.Questions[0].Basis = "  export.txt:1 仅标注导出格式未指定，未发现默认导出配置  "
	result, err := Validate(plan, req.Todos)
	if err != nil {
		t.Fatal(err)
	}
	if result.Questions[0].Basis != "export.txt:1 仅标注导出格式未指定，未发现默认导出配置" {
		t.Fatalf("unexpected trimmed basis: %q", result.Questions[0].Basis)
	}
}

func TestValidateWithContextRejectsCarriedCycle(t *testing.T) {
	carried := []model.Task{{
		ID: "carried:abc:1", Title: "Carried", Prompt: "Keep", CarriedFrom: "2026-12-01",
		SourceIDs: []string{}, ImageIDs: []string{}, DependencyIDs: []string{}, Evidence: []model.Evidence{},
	}}
	todos := []model.TodoItem{{ID: "td1", Text: "New work", Images: []model.Image{}}}
	plan := model.Plan{
		ProjectSummary: "Cycle test",
		Tasks: []model.Task{{
			ID: "t1", Title: "New", Prompt: "Do new",
			SourceIDs: []string{"td1"}, ImageIDs: []string{}, DependencyIDs: []string{"carried:abc:1"}, Evidence: []model.Evidence{},
		}},
		Questions:          []model.Question{},
		Dispositions:       []model.Disposition{{TodoID: "td1", TaskIDs: []string{"t1"}, QuestionIDs: []string{}}},
		CarriedTaskUpdates: []model.CarriedTaskUpdate{{ID: "carried:abc:1", AddDependencyIDs: []string{"t1"}}},
	}
	if _, err := ValidateWithContext(plan, todos, carried); err == nil {
		t.Fatal("expected cycle across carried and new task to be rejected")
	}
}
