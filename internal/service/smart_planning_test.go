package service

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/7innng/mornstack/internal/model"
	"github.com/7innng/mornstack/internal/planner"
)

func TestStableNumbersImplicitSiblingsStaleDepReleaseAndCrossDayContext(t *testing.T) {
	yesterday := "2026-12-01"
	today := "2026-12-02"
	tomorrow := "2026-12-03"
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.Local)

	var lastReq planner.Request
	runStep := 0
	engine := inboxPlanner{
		fakeEngine: fakeEngine{
			run: func(_ context.Context, req planner.Request, _ planner.Report) (model.Plan, model.Usage, error) {
				lastReq = req
				runStep++
				switch runStep {
				case 1:
					// Yesterday plan: #1 Quote five-stage baseline (stays unfinished on yesterday).
					td := req.Todos[0]
					return model.Plan{
						ProjectSummary: "Yesterday quote baseline",
						Tasks: []model.Task{{
							ID: "y1", Title: "报价五阶段口径改造", Prompt: "统一按五阶段口径计算报价单",
							SourceIDs: []string{td.ID}, ImageIDs: []string{}, DependencyIDs: []string{},
							Evidence: []model.Evidence{{Path: "internal/quote/calc.go", Line: 10, Note: "quote calc"}},
						}},
						Questions:    []model.Question{},
						Dispositions: []model.Disposition{{TodoID: td.ID, TaskIDs: []string{"y1"}, QuestionIDs: []string{}}},
					}, model.Usage{}, nil

				case 2:
					// Today initial plan: #2 API refactor, #3 Quote formula, #4 Export summary (depends on #2, NO dep on #3!), #5 Unrelated theme tweak.
					// Also link #3 to yesterday's #1 via relatedTasks!
					var relatedY1 []model.RelatedTaskRef
					if len(req.OtherDateTasks) > 0 {
						relatedY1 = []model.RelatedTaskRef{{TaskID: req.OtherDateTasks[0].TaskID, Reason: "共用报价五阶段口径"}}
					}
					td := req.Todos[0]
					return model.Plan{
						ProjectSummary: "Today initial plan",
						Tasks: []model.Task{
							{
								ID: "api", Title: "原报价接口改造", Prompt: "改造报价汇总接口字段",
								SourceIDs: []string{td.ID}, ImageIDs: []string{}, DependencyIDs: []string{},
								Evidence: []model.Evidence{{Path: "internal/api/quote.go", Line: 20, Note: "api"}},
							},
							{
								ID: "quote", Title: "报价按五阶段算", Prompt: "调整报价汇总口径为五阶段计算规则",
								SourceIDs: []string{td.ID}, ImageIDs: []string{}, DependencyIDs: []string{},
								RelatedTasks: relatedY1,
								Evidence:     []model.Evidence{{Path: "internal/quote/calc.go", Line: 42, Note: "quote rule"}},
							},
							{
								ID: "export", Title: "导出仍按四阶段汇总", Prompt: "导出报表同步使用报价汇总口径",
								SourceIDs: []string{td.ID}, ImageIDs: []string{}, DependencyIDs: []string{"api"},
								Evidence: []model.Evidence{{Path: "internal/export/excel.go", Line: 15, Note: "export"}},
							},
							{
								ID: "theme", Title: "登录页配色微调", Prompt: "调整登录页按钮圆角和留白",
								SourceIDs: []string{td.ID}, ImageIDs: []string{}, DependencyIDs: []string{},
								Evidence: []model.Evidence{{Path: "web/src/pages/Login.tsx", Line: 8, Note: "login"}},
							},
						},
						Questions: []model.Question{},
						Dispositions: []model.Disposition{{
							TodoID: td.ID, TaskIDs: []string{"api", "quote", "export", "theme"}, QuestionIDs: []string{},
						}},
					}, model.Usage{}, nil

				case 3:
					// Targeted adjustment on @#3 (quote) — ALSO regenerates implicit sibling #4 (export)
					// WITHOUT adding a dependency between #3 and #4, AND RELEASES #4's stale dependency on #2 (api)!
					var quoteOld, exportOld model.Task
					for _, ct := range req.CarriedTasks {
						if ct.Title == "报价按五阶段算" {
							quoteOld = ct
						}
						if ct.Title == "导出仍按四阶段汇总" {
							exportOld = ct
						}
					}
					td := req.Todos[0]
					return model.Plan{
						ProjectSummary: "Adjusted quote and sibling export",
						Tasks: []model.Task{
							{
								ID: "quote_v2", Title: "报价按五阶段算（含税）", Prompt: "按五阶段含税口径计算报价",
								SourceIDs: []string{td.ID}, ImageIDs: []string{}, DependencyIDs: []string{},
								ReplacesCarriedIDs: []string{quoteOld.ID},
								Evidence:           []model.Evidence{{Path: "internal/quote/calc.go", Line: 42, Note: "quote rule"}},
							},
							{
								ID: "export_v2", Title: "导出改为五阶段独立数据源", Prompt: "导出改用独立视图按五阶段含税口径汇总，不再依赖原接口改造",
								SourceIDs: []string{td.ID}, ImageIDs: []string{}, DependencyIDs: []string{}, // Stale dep on api RELEASED!
								ReplacesCarriedIDs: []string{exportOld.ID},
								Evidence:           []model.Evidence{{Path: "internal/export/excel.go", Line: 15, Note: "export"}},
							},
						},
						Questions: []model.Question{},
						Dispositions: []model.Disposition{{
							TodoID: td.ID, TaskIDs: []string{"quote_v2", "export_v2"}, QuestionIDs: []string{},
						}},
					}, model.Usage{}, nil

				default:
					return jobPlan(req), model.Usage{}, nil
				}
			},
		},
	}

	s, events := inboxService(t, engine, func() time.Time { return now })
	enable(t, s, false)
	p := project(t, s, "QuoteERP")
	awaitEvent(t, events, ProjectProfile, func(ev model.ProjectProfileEvent) bool {
		return ev.ProjectID == p.ID && ev.Profile.Status == model.ProfileReady
	})

	// Step 1: Plan yesterday -> gets project-wide #1.
	capture(t, s, p.ID, yesterday, "报价五阶段基线")
	run1, err := s.RunBatchPlan(t.Context(), p.ID, yesterday)
	if err != nil {
		t.Fatal(err)
	}
	yBatch := terminal(t, events, run1.ID).payload.(model.Completion).Batch
	if len(yBatch.Plan.Tasks) != 1 || yBatch.Plan.Tasks[0].Number != 1 {
		t.Fatalf("expected yesterday task #1, got %+v", yBatch.Plan.Tasks)
	}

	// Step 2: Plan today -> receives yesterday's #1 in OtherDateTasks and gets #2, #3, #4, #5!
	capture(t, s, p.ID, today, "报价与导出以及登录页")
	run2, err := s.RunBatchPlan(t.Context(), p.ID, today)
	if err != nil {
		t.Fatal(err)
	}
	tBatch := terminal(t, events, run2.ID).payload.(model.Completion).Batch
	if len(lastReq.OtherDateTasks) != 1 || lastReq.OtherDateTasks[0].Number != 1 || lastReq.OtherDateTasks[0].TargetDate != yesterday {
		t.Fatalf("expected yesterday unfinished #1 in OtherDateTasks, got %+v", lastReq.OtherDateTasks)
	}
	byTitle := map[string]model.Task{}
	for _, tk := range tBatch.Plan.Tasks {
		byTitle[tk.Title] = tk
	}
	apiTask := byTitle["原报价接口改造"]
	quoteTask := byTitle["报价按五阶段算"]
	exportTask := byTitle["导出仍按四阶段汇总"]
	themeTask := byTitle["登录页配色微调"]
	if apiTask.Number != 2 || quoteTask.Number != 3 || exportTask.Number != 4 || themeTask.Number != 5 {
		t.Fatalf("expected project-monotonic numbers 2..5, got api=%d quote=%d export=%d theme=%d",
			apiTask.Number, quoteTask.Number, exportTask.Number, themeTask.Number)
	}
	// Cross-day hint enriched with yesterday's #1 without altering yesterday's date!
	if len(quoteTask.RelatedTasks) != 1 || quoteTask.RelatedTasks[0].Number != 1 || quoteTask.RelatedTasks[0].TargetDate != yesterday {
		t.Fatalf("expected cross-day link to yesterday #1, got %+v", quoteTask.RelatedTasks)
	}
	yStill, err := s.GetLatestBatch(p.ID, yesterday)
	if err != nil || yStill == nil || len(yStill.Plan.Tasks) != 1 || yStill.Plan.Tasks[0].Number != 1 {
		t.Fatalf("yesterday batch must remain untouched: %+v %v", yStill, err)
	}

	// Completing #2 does NOT change #2..#5 numbers.
	doneAPI, err := s.SetTaskDone(apiTask.ID, true)
	if err != nil || doneAPI.Number != 2 {
		t.Fatalf("completing #2 changed its number: %+v %v", doneAPI, err)
	}
	// Uncheck #2 so it stays an active dep for testing stale dep release in Step 3.
	if _, err := s.SetTaskDone(apiTask.ID, false); err != nil {
		t.Fatal(err)
	}

	// Step 3: Targeted adjustment on ONLY @#3 (quoteTask) ->
	// must auto-detect implicit sibling #4 (exportTask) WITHOUT picking up unrelated #5 (themeTask),
	// preserve 1-to-1 numbers (#3 and #4), keep them non-serialized, and RELEASE #4's stale dep on #2!
	adjRes, err := s.AdjustTasks(t.Context(), model.AddTodoInput{
		ProjectID:     p.ID,
		TargetDate:    today,
		Text:          "五阶段报价需要含税，导出也改用独立数据源",
		TargetTaskIDs: []string{quoteTask.ID},
	})
	if err != nil {
		t.Fatalf("AdjustTasks: %v", err)
	}
	adjBatch := terminal(t, events, adjRes.Run.ID).payload.(model.Completion).Batch
	if !slices.Contains(lastReq.ImplicitRelatedTaskIDs, exportTask.ID) {
		t.Fatalf("expected export sibling %s in ImplicitRelatedTaskIDs, got %+v", exportTask.ID, lastReq.ImplicitRelatedTaskIDs)
	}
	if slices.Contains(lastReq.ImplicitRelatedTaskIDs, themeTask.ID) {
		t.Fatalf("unrelated theme task should NOT be in ImplicitRelatedTaskIDs: %+v", lastReq.ImplicitRelatedTaskIDs)
	}

	adjByTitle := map[string]model.Task{}
	for _, tk := range adjBatch.Plan.Tasks {
		adjByTitle[tk.Title] = tk
	}
	quoteV2 := adjByTitle["报价按五阶段算（含税）"]
	exportV2 := adjByTitle["导出改为五阶段独立数据源"]
	if quoteV2.Number != 3 || exportV2.Number != 4 {
		t.Fatalf("expected 1-to-1 regeneration to preserve #3 and #4, got quote=%d export=%d", quoteV2.Number, exportV2.Number)
	}
	if len(exportV2.DependencyIDs) != 0 {
		t.Fatalf("expected stale dependency on api to be released, still got %+v", exportV2.DependencyIDs)
	}

	// Step 4: Defer #4 to tomorrow -> keeps exact Number == 4 on tomorrow!
	if _, err := s.DeferTaskToPlan(exportV2.ID, model.MoveTodoInput{TargetDate: tomorrow}); err != nil {
		t.Fatalf("DeferTaskToPlan: %v", err)
	}
	tomBatch, err := s.GetLatestBatch(p.ID, tomorrow)
	if err != nil || tomBatch == nil || len(tomBatch.Plan.Tasks) != 1 || tomBatch.Plan.Tasks[0].Number != 4 {
		t.Fatalf("expected deferred task to keep #4 on tomorrow, got %+v %v", tomBatch, err)
	}
}
