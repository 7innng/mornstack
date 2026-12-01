package planner

import (
	"strings"
	"testing"
)

func TestSummarizeCommand(t *testing.T) {
	root := "/Users/demo/HIMITBOM"

	cases := []struct {
		name      string
		cmd       string
		wantKind  string
		wantSub   string
		wantFiles int
	}{
		{
			name:      "grep chinese pattern with exclude flags and target dir",
			cmd:       `/bin/zsh -lc "grep -rnI --exclude-dir=node_modules --exclude-dir=.git '运费\|合计' web/src/components"`,
			wantKind:  "search",
			wantSub:   "检索「运费 / 合计」 · web/src/components",
			wantFiles: 0,
		},
		{
			name:      "nl and sed range single file",
			cmd:       `/bin/zsh -lc "nl -ba /Users/demo/HIMITBOM/web/src/components/ProcurementDocumentSheet.tsx | sed -n '700,780p'"`,
			wantKind:  "read",
			wantSub:   "查看 components/ProcurementDocumentSheet.tsx (L700-780)",
			wantFiles: 1,
		},
		{
			name:      "batched multi-file read",
			cmd:       `/bin/sh -c "head -n 80 web/src/App.tsx && sed -n '1,60p' internal/service/plans.go && cat internal/store/plans.go"`,
			wantKind:  "read",
			wantSub:   "查看 App.tsx、plans.go 等 3 个文件",
			wantFiles: 3,
		},
		{
			name:      "find directory scan",
			cmd:       `/bin/zsh -lc "find web/src/pages -maxdepth 3 -not -path '*/node_modules/*'"`,
			wantKind:  "list",
			wantSub:   "扫描目录 web/src/pages",
			wantFiles: 0,
		},
		{
			name:      "sensitive paths filtered out",
			cmd:       `/bin/zsh -lc "cat .env /etc/passwd /Users/demo/HIMITBOM/secrets.key"`,
			wantKind:  "read",
			wantSub:   "阅读项目文件内容",
			wantFiles: 0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			kind, label, files := summarizeCommand(tc.cmd, root)
			if kind != tc.wantKind {
				t.Fatalf("kind = %q, want %q (label=%q)", kind, tc.wantKind, label)
			}
			if label != tc.wantSub {
				t.Fatalf("label = %q, want %q", label, tc.wantSub)
			}
			if len(files) != tc.wantFiles {
				t.Fatalf("files = %v (len %d), want %d", files, len(files), tc.wantFiles)
			}
			for _, bad := range []string{".env", "/etc/passwd", "secrets.key"} {
				if strings.Contains(label, bad) {
					t.Fatalf("sensitive string %q leaked into label %q", bad, label)
				}
			}
		})
	}
}

func TestSummarizeReasoning(t *testing.T) {
	got := summarizeReasoning("**核对询价单含税含运费合计逻辑**\n接着检查 PurchaseAwardSection.tsx 中的展示字段。")
	if got != "核对询价单含税含运费合计逻辑" {
		t.Fatalf("got %q", got)
	}
	plain := summarizeReasoning("## Checking budget detail tab structure\nMore details here")
	if plain != "Checking budget detail tab structure" {
		t.Fatalf("got %q", plain)
	}
}

func TestPlanStreamTracksStepsFilesAndNeverLeaksRawOutput(t *testing.T) {
	var updates []StreamUpdate
	stream := &planStream{
		projectRoot: "/repo",
		report: func(u StreamUpdate) {
			updates = append(updates, u)
		},
	}
	lines := []string{
		`{"type":"thread.started"}`,
		`{"type":"turn.started"}`,
		`{"type":"item.started","item":{"id":"cmd_1","type":"command_execution","command":"/bin/zsh -lc \"grep -rnI '运费' web/src\"","status":"in_progress"}}`,
		`{"type":"item.completed","item":{"id":"cmd_1","type":"command_execution","command":"/bin/zsh -lc \"grep -rnI '运费' web/src\"","status":"completed","exit_code":0,"aggregated_output":"TOP_SECRET_RAW_FILE_BODY"}}`,
		`{"type":"item.started","item":{"id":"cmd_2","type":"command_execution","command":"/bin/zsh -lc \"nl -ba web/src/Quote.tsx | sed -n '10,40p'\"","status":"in_progress"}}`,
		`{"type":"item.completed","item":{"id":"cmd_2","type":"command_execution","command":"/bin/zsh -lc \"nl -ba web/src/Quote.tsx | sed -n '10,40p'\"","status":"completed","exit_code":0}}`,
		`{"type":"item.completed","item":{"id":"rsn_1","type":"reasoning","text":"**定位询价单详情运费汇总字段** 然后准备输出任务。"}}`,
		`{"type":"item.started","item":{"id":"msg_1","type":"agent_message"}}`,
		`{"type":"turn.completed","usage":{"input_tokens":1200,"cached_input_tokens":400,"output_tokens":350}}`,
	}
	for _, line := range lines {
		stream.onLine([]byte(line))
	}

	if !stream.finished {
		t.Fatalf("expected stream.finished=true")
	}
	if stream.stepCount != 3 {
		t.Fatalf("stepCount = %d, want 3 (2 commands + 1 reasoning, no double counting)", stream.stepCount)
	}
	if len(stream.seenFiles) != 1 {
		t.Fatalf("seenFiles = %v, want 1", stream.seenFiles)
	}
	if len(updates) < 7 {
		t.Fatalf("expected at least 7 updates, got %d", len(updates))
	}

	sawGenerating := false
	sawReasoning := false
	for _, u := range updates {
		if strings.Contains(u.Detail, "TOP_SECRET_RAW_FILE_BODY") {
			t.Fatalf("raw aggregated_output leaked into progress detail: %q", u.Detail)
		}
		if u.Stage == "generating" {
			sawGenerating = true
		}
		if u.Stage == "thinking" && u.Detail == "定位询价单详情运费汇总字段" {
			sawReasoning = true
		}
	}
	if !sawGenerating {
		t.Fatalf("expected generating stage on agent_message")
	}
	if !sawReasoning {
		t.Fatalf("expected reasoning summary update")
	}
	last := updates[len(updates)-1]
	if last.Stage != "validating" || last.Usage.OutputTokens != 350 || last.FilesRead != 1 {
		t.Fatalf("unexpected final update: %+v", last)
	}
}

func TestWindowsProjectProfileDistinguishesListingDeniedReadsAndSuccess(t *testing.T) {
	stream := &planStream{requireProjectRead: true, projectRoot: `E:\vs2022 project\control_module`}
	stream.onLine([]byte(`{"type":"item.completed","item":{"type":"command_execution","command":"Get-ChildItem -LiteralPath '.'","status":"completed","exit_code":0}}`))
	stream.onLine([]byte(`{"type":"item.started","item":{"type":"command_execution","command":"Get-Content -LiteralPath 'Panel.cpp'","status":"in_progress"}}`))
	if stream.projectRead || len(stream.seenFiles) != 0 || stream.projectReadFailure() == nil {
		t.Fatal("directory listing or started command counted as a successful file read")
	}
	stream.onLine([]byte(`{"type":"item.completed","item":{"type":"command_execution","command":"Get-Content -LiteralPath 'Panel.cpp'","status":"failed","exit_code":1,"aggregated_output":"CreateProcess: rejected: blocked by policy (PRIVATE_RUNTIME_DETAILS)"}}`))
	if err := stream.projectReadFailure(); err == nil || !strings.Contains(err.Error(), "只读读取被拒绝") || strings.Contains(err.Error(), "PRIVATE_RUNTIME_DETAILS") || len(stream.seenFiles) != 0 {
		t.Fatalf("denied read should report a safe diagnostic, got %v", err)
	}
	stream.onLine([]byte(`{"type":"item.completed","item":{"type":"command_execution","command":"powershell.exe -NoProfile -Command \"Get-Content -LiteralPath 'Panel.cpp' -ErrorAction Stop\"","status":"completed","exit_code":0}}`))
	stream.onLine([]byte(`{"type":"error","message":"exec_command failed: blocked by policy"}`))
	if err := stream.projectReadFailure(); err != nil {
		t.Fatalf("an optional denied command should not invalidate an observed read: %v", err)
	}
}
