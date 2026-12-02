// Package ctl implements the headless command-line interface used by
// `mornstack-ctl` and `Mornstack ctl ...` to control a running Mornstack app.
package ctl

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/7innng/mornstack/internal/control"
)

func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printUsage(stdout)
		return 0
	}
	sub := args[0]
	rest := args[1:]

	cwdDefault, _ := os.Getwd()

	switch sub {
	case "projects":
		fs := flag.NewFlagSet("projects", flag.ContinueOnError)
		fs.SetOutput(stderr)
		cwd := fs.String("cwd", cwdDefault, "working directory for project matching")
		asJSON := fs.Bool("json", false, "output JSON")
		controlFile := fs.String("control-file", "", "override control.json path")
		if err := fs.Parse(rest); err != nil {
			return 2
		}
		client, err := control.Connect(*controlFile)
		if err != nil {
			return fail(stderr, err, *asJSON)
		}
		res, err := client.Projects(ctx, *cwd)
		if err != nil {
			return fail(stderr, err, *asJSON)
		}
		if *asJSON {
			return printJSON(stdout, res)
		}
		if len(res.Projects) == 0 {
			fmt.Fprintln(stdout, "暂无已登记项目。")
			return 0
		}
		for _, p := range res.Projects {
			mark := ""
			if res.MatchedProject != nil && res.MatchedProject.ID == p.ID {
				mark = " [当前目录]"
			}
			pr := ""
			if p.PRMode {
				pr = " [PR模式]"
			}
			fmt.Fprintf(stdout, "- %s%s%s (%s)\n", p.Name, mark, pr, p.Path)
		}
		return 0

	case "list", "tasks":
		fs := flag.NewFlagSet("list", flag.ContinueOnError)
		fs.SetOutput(stderr)
		project := fs.String("project", "", "project name, id, or path")
		cwd := fs.String("cwd", cwdDefault, "working directory for project auto-match")
		date := fs.String("date", "today", "today | tomorrow | yesterday | all | YYYY-MM-DD")
		status := fs.String("status", "all", "all | open | done")
		asJSON := fs.Bool("json", false, "output JSON")
		controlFile := fs.String("control-file", "", "override control.json path")
		if err := fs.Parse(rest); err != nil {
			return 2
		}
		client, err := control.Connect(*controlFile)
		if err != nil {
			return fail(stderr, err, *asJSON)
		}
		res, err := client.ListTasks(ctx, *project, *cwd, *date, *status)
		if err != nil {
			return fail(stderr, err, *asJSON)
		}
		if *asJSON {
			return printJSON(stdout, res)
		}
		prLabel := "关闭"
		if res.Project.PRMode {
			prLabel = "已开启（标记完成需登记 PR 编号并说明完成情况）"
		}
		fmt.Fprintf(stdout, "# %s (%s) · PR模式：%s\n\n", res.Project.Name, res.Date, prLabel)
		if len(res.Tasks) == 0 {
			fmt.Fprintln(stdout, "当前条件下没有任务。")
			return 0
		}
		for _, t := range res.Tasks {
			box := "[ ]"
			if t.Done {
				box = "[x]"
			} else if t.Blocked {
				box = "[!]"
			}
			var meta []string
			if res.Date == "all" {
				meta = append(meta, t.TargetDate)
			}
			if len(t.DependencyNumbers) > 0 {
				var ds []string
				for _, d := range t.DependencyNumbers {
					ds = append(ds, fmt.Sprintf("#%d", d))
				}
				meta = append(meta, "依赖 "+strings.Join(ds, ","))
			}
			if t.PRNumber != "" {
				meta = append(meta, "PR "+t.PRNumber)
			}
			for _, rel := range t.RelatedTasks {
				meta = append(meta, fmt.Sprintf("关联 %s #%d", rel.TargetDate, rel.Number))
			}
			suffix := ""
			if len(meta) > 0 {
				suffix = "  (" + strings.Join(meta, " · ") + ")"
			}
			fmt.Fprintf(stdout, "- %s #%d %s%s\n", box, t.Number, t.Title, suffix)
			if t.CompletionNote != "" {
				fmt.Fprintf(stdout, "    完成说明：%s\n", t.CompletionNote)
			}
		}
		return 0

	case "show", "get":
		fs := flag.NewFlagSet("show", flag.ContinueOnError)
		fs.SetOutput(stderr)
		project := fs.String("project", "", "project name, id, or path")
		cwd := fs.String("cwd", cwdDefault, "working directory for project auto-match")
		asJSON := fs.Bool("json", false, "output JSON")
		controlFile := fs.String("control-file", "", "override control.json path")
		numArg, flagArgs := extractPositionalFirst(rest)
		if err := fs.Parse(flagArgs); err != nil {
			return 2
		}
		if numArg == "" && fs.NArg() > 0 {
			numArg = fs.Arg(0)
		}
		num, err := parseTaskNumber(numArg)
		if err != nil {
			return fail(stderr, err, *asJSON)
		}
		client, err := control.Connect(*controlFile)
		if err != nil {
			return fail(stderr, err, *asJSON)
		}
		res, err := client.GetTaskByNumber(ctx, *project, *cwd, num)
		if err != nil {
			return fail(stderr, err, *asJSON)
		}
		if *asJSON {
			return printJSON(stdout, res)
		}
		statusText := "待执行"
		if res.Task.Done {
			statusText = "已完成"
		} else if res.Task.Blocked {
			statusText = "阻塞中"
		}
		fmt.Fprintf(stdout, "# #%d %s\n", res.Task.Number, res.Task.Title)
		fmt.Fprintf(stdout, "项目：%s (%s) | 日期：%s | 状态：%s | PR模式：%v\n",
			res.Project.Name, res.Project.Path, res.TargetDate, statusText, res.Project.PRMode)
		if res.Task.PRNumber != "" {
			prLine := res.Task.PRNumber
			if res.Task.PRURL != "" {
				prLine += " (" + res.Task.PRURL + ")"
			}
			fmt.Fprintf(stdout, "已登记 PR：%s\n", prLine)
		}
		if res.Task.CompletionNote != "" {
			fmt.Fprintf(stdout, "完成说明：%s\n", res.Task.CompletionNote)
		}
		if len(res.Dependencies) > 0 {
			fmt.Fprintln(stdout, "\n## 前置依赖")
			for _, d := range res.Dependencies {
				st := "未完成"
				if d.Done {
					st = "已完成"
				}
				fmt.Fprintf(stdout, "- #%d %s (%s)\n", d.Number, d.Title, st)
			}
		}
		if len(res.Task.RelatedTasks) > 0 {
			fmt.Fprintln(stdout, "\n## 跨天关联任务（仅供参考）")
			for _, rel := range res.Task.RelatedTasks {
				fmt.Fprintf(stdout, "- %s #%d %s：%s\n", rel.TargetDate, rel.Number, rel.Title, rel.Reason)
			}
		}
		fmt.Fprintf(stdout, "\n## 执行说明 (Prompt)\n%s\n", res.Task.Prompt)
		if len(res.Task.Evidence) > 0 {
			fmt.Fprintln(stdout, "\n## 代码定位证据")
			for _, ev := range res.Task.Evidence {
				fmt.Fprintf(stdout, "- %s:%d — %s\n", ev.Path, ev.Line, ev.Note)
			}
		}
		if len(res.Sources) > 0 {
			fmt.Fprintln(stdout, "\n## 原始素材（原文与截图）")
			for i, src := range res.Sources {
				fmt.Fprintf(stdout, "### 原文 %d (%s)\n%s\n", i+1, src.TargetDate, src.Text)
				for _, im := range src.Images {
					if im.Path != "" {
						fmt.Fprintf(stdout, "- 截图：%s\n", im.Path)
					}
				}
			}
		}
		if len(res.TaskImages) > 0 {
			fmt.Fprintln(stdout, "\n## 任务附图")
			for _, im := range res.TaskImages {
				if im.Path != "" {
					fmt.Fprintf(stdout, "- %s\n", im.Path)
				}
			}
		}
		return 0

	case "sources", "inbox":
		fs := flag.NewFlagSet("sources", flag.ContinueOnError)
		fs.SetOutput(stderr)
		project := fs.String("project", "", "project name, id, or path")
		cwd := fs.String("cwd", cwdDefault, "working directory for project auto-match")
		date := fs.String("date", "today", "today | tomorrow | yesterday | YYYY-MM-DD")
		asJSON := fs.Bool("json", false, "output JSON")
		controlFile := fs.String("control-file", "", "override control.json path")
		if err := fs.Parse(rest); err != nil {
			return 2
		}
		client, err := control.Connect(*controlFile)
		if err != nil {
			return fail(stderr, err, *asJSON)
		}
		res, err := client.ListSources(ctx, *project, *cwd, *date)
		if err != nil {
			return fail(stderr, err, *asJSON)
		}
		if *asJSON {
			return printJSON(stdout, res)
		}
		fmt.Fprintf(stdout, "# %s 原始素材 (%s)\n\n", res.Project.Name, res.Date)
		if len(res.Sources) == 0 {
			fmt.Fprintln(stdout, "当日没有原始素材。")
			return 0
		}
		for i, src := range res.Sources {
			var refs []string
			for _, n := range src.TaskNumbers {
				refs = append(refs, fmt.Sprintf("#%d", n))
			}
			refStr := ""
			if len(refs) > 0 {
				refStr = " -> " + strings.Join(refs, ", ")
			}
			fmt.Fprintf(stdout, "## [%d]%s\n%s\n", i+1, refStr, src.Text)
			for _, im := range src.Images {
				if im.Path != "" {
					fmt.Fprintf(stdout, "- 截图：%s\n", im.Path)
				}
			}
			fmt.Fprintln(stdout)
		}
		return 0

	case "done", "complete", "undone", "reopen":
		markDone := sub == "done" || sub == "complete"
		fs := flag.NewFlagSet(sub, flag.ContinueOnError)
		fs.SetOutput(stderr)
		project := fs.String("project", "", "project name, id, or path")
		cwd := fs.String("cwd", cwdDefault, "working directory for project auto-match")
		prNumber := fs.String("pr", "", "PR number or URL (required when project PR mode is enabled)")
		prURL := fs.String("pr-url", "", "optional PR URL")
		note := fs.String("note", "", "completion summary note")
		asJSON := fs.Bool("json", false, "output JSON")
		controlFile := fs.String("control-file", "", "override control.json path")
		numArg, flagArgs := extractPositionalFirst(rest)
		if err := fs.Parse(flagArgs); err != nil {
			return 2
		}
		if numArg == "" && fs.NArg() > 0 {
			numArg = fs.Arg(0)
		}
		num, err := parseTaskNumber(numArg)
		if err != nil {
			return fail(stderr, err, *asJSON)
		}
		client, err := control.Connect(*controlFile)
		if err != nil {
			return fail(stderr, err, *asJSON)
		}
		res, err := client.CompleteTask(ctx, control.CompleteTaskRequest{
			Project:     *project,
			Cwd:         *cwd,
			Number:      num,
			Done:        &markDone,
			PRNumber:    *prNumber,
			PRURL:       *prURL,
			Note:        *note,
			CompletedBy: "ai",
		})
		if err != nil {
			return fail(stderr, err, *asJSON)
		}
		if *asJSON {
			return printJSON(stdout, res)
		}
		if markDone {
			extra := ""
			if res.Task.PRNumber != "" {
				extra += " · PR " + res.Task.PRNumber
			}
			fmt.Fprintf(stdout, "已完成 #%d %s%s\n", res.Task.Number, res.Task.Title, extra)
			if res.Task.CompletionNote != "" {
				fmt.Fprintf(stdout, "完成说明：%s\n", res.Task.CompletionNote)
			}
		} else {
			fmt.Fprintf(stdout, "已恢复未完成：#%d %s\n", res.Task.Number, res.Task.Title)
		}
		return 0

	case "pr-mode":
		fs := flag.NewFlagSet("pr-mode", flag.ContinueOnError)
		fs.SetOutput(stderr)
		project := fs.String("project", "", "project name, id, or path")
		cwd := fs.String("cwd", cwdDefault, "working directory for project auto-match")
		asJSON := fs.Bool("json", false, "output JSON")
		controlFile := fs.String("control-file", "", "override control.json path")
		modeArg, flagArgs := extractPositionalFirst(rest)
		if err := fs.Parse(flagArgs); err != nil {
			return 2
		}
		if modeArg == "" && fs.NArg() > 0 {
			modeArg = fs.Arg(0)
		}
		var enabled bool
		switch strings.ToLower(strings.TrimSpace(modeArg)) {
		case "on", "true", "1", "enable":
			enabled = true
		case "off", "false", "0", "disable":
			enabled = false
		default:
			return fail(stderr, fmt.Errorf("请指定 on 或 off"), *asJSON)
		}
		client, err := control.Connect(*controlFile)
		if err != nil {
			return fail(stderr, err, *asJSON)
		}
		p, err := client.SetPRMode(ctx, control.SetPRModeRequest{Project: *project, Cwd: *cwd, Enabled: enabled})
		if err != nil {
			return fail(stderr, err, *asJSON)
		}
		if *asJSON {
			return printJSON(stdout, map[string]any{"project": p})
		}
		state := "关闭"
		if p.PRMode {
			state = "开启"
		}
		fmt.Fprintf(stdout, "项目「%s」PR 模式已%s。\n", p.Name, state)
		return 0

	case "capture":
		fs := flag.NewFlagSet("capture", flag.ContinueOnError)
		fs.SetOutput(stderr)
		project := fs.String("project", "", "project name, id, or path")
		cwd := fs.String("cwd", cwdDefault, "working directory for project auto-match")
		date := fs.String("date", "today", "today | tomorrow | YYYY-MM-DD")
		text := fs.String("text", "", "todo text")
		asJSON := fs.Bool("json", false, "output JSON")
		controlFile := fs.String("control-file", "", "override control.json path")
		if err := fs.Parse(rest); err != nil {
			return 2
		}
		content := strings.TrimSpace(*text)
		if content == "" && fs.NArg() > 0 {
			content = strings.TrimSpace(strings.Join(fs.Args(), " "))
		}
		if content == "" {
			return fail(stderr, fmt.Errorf("请提供 --text 内容"), *asJSON)
		}
		client, err := control.Connect(*controlFile)
		if err != nil {
			return fail(stderr, err, *asJSON)
		}
		todo, err := client.CaptureTodo(ctx, control.CaptureTodoRequest{
			Project: *project, Cwd: *cwd, Date: *date, Text: content,
		})
		if err != nil {
			return fail(stderr, err, *asJSON)
		}
		if *asJSON {
			return printJSON(stdout, map[string]any{"todo": todo})
		}
		fmt.Fprintf(stdout, "已添加到 %s：%s\n", todo.TargetDate, todo.Text)
		return 0

	default:
		fmt.Fprintf(stderr, "未知命令: %s\n", sub)
		printUsage(stderr)
		return 2
	}
}

func extractPositionalFirst(args []string) (string, []string) {
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		return args[0], args[1:]
	}
	return "", args
}

func parseTaskNumber(raw string) (int, error) {
	clean := strings.TrimPrefix(strings.TrimSpace(raw), "#")
	n, err := strconv.Atoi(clean)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("请提供有效的任务编号（例如 3 或 #3）")
	}
	return n, nil
}

func printJSON(w io.Writer, payload any) int {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(payload)
	return 0
}

func fail(w io.Writer, err error, asJSON bool) int {
	if asJSON {
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
	} else {
		fmt.Fprintln(w, "错误:", err.Error())
	}
	return 1
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, `Mornstack CLI — 控制本地运行的 Mornstack 桌面应用

用法:
  mornstack-ctl projects [--cwd .] [--json]
  mornstack-ctl list     [--project <name>] [--cwd .] [--date today|tomorrow|all|YYYY-MM-DD] [--status open|done|all] [--json]
  mornstack-ctl show     <任务编号|#n> [--project <name>] [--cwd .] [--json]
  mornstack-ctl sources  [--project <name>] [--cwd .] [--date today|tomorrow|YYYY-MM-DD] [--json]
  mornstack-ctl done     <任务编号|#n> [--pr "#128"] [--pr-url "https://..."] [--note "完成情况说明"] [--project <name>] [--cwd .] [--json]
  mornstack-ctl undone   <任务编号|#n> [--project <name>] [--cwd .] [--json]
  mornstack-ctl pr-mode  <on|off> [--project <name>] [--cwd .] [--json]
  mornstack-ctl capture  --text "待办内容" [--date today|tomorrow|YYYY-MM-DD] [--project <name>] [--cwd .] [--json]`)
}
