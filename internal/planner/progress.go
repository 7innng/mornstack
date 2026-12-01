package planner

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/7innng/mornstack/internal/model"
)

// StreamUpdate carries sanitized, structured progress from Codex's JSONL stream.
// Raw command output is never forwarded.
type StreamUpdate struct {
	Stage     string
	Detail    string
	StepID    string
	StepKind  string // "stage" | "search" | "read" | "list" | "think" | "generate"
	StepDone  bool
	StepCount int
	FilesRead int
	Usage     model.Usage
}

type StreamReport func(StreamUpdate)

func adaptStageReport(report Report) StreamReport {
	if report == nil {
		return nil
	}
	return func(update StreamUpdate) {
		if update.Stage != "" {
			report(update.Stage, update.Usage)
		}
	}
}

type planStream struct {
	lines              lineStream
	projectRoot        string
	report             StreamReport
	usage              model.Usage
	finished           bool
	hardFailure        bool
	failureCode        model.Code
	requireProjectRead bool
	projectRead        bool
	projectReadBlocked bool
	stepCount          int
	stepSeq            int
	seenSteps          map[string]bool
	seenFiles          map[string]struct{}
}

func (s *planStream) markStep(id string) string {
	if id == "" {
		s.stepSeq++
		id = "step-" + strconv.Itoa(s.stepSeq)
	}
	if s.seenSteps == nil {
		s.seenSteps = make(map[string]bool)
	}
	if !s.seenSteps[id] {
		s.seenSteps[id] = true
		s.stepCount++
	}
	return id
}

func (s *planStream) recordFiles(files []string) {
	if len(files) == 0 {
		return
	}
	if s.seenFiles == nil {
		s.seenFiles = make(map[string]struct{})
	}
	for _, f := range files {
		if f != "" {
			s.seenFiles[f] = struct{}{}
		}
	}
}

func (s *planStream) emit(update StreamUpdate) {
	if s.report == nil {
		return
	}
	update.StepCount = s.stepCount
	update.FilesRead = len(s.seenFiles)
	update.Usage = s.usage
	s.report(update)
}

func (s *planStream) onLine(line []byte) {
	var event struct {
		Type    string `json:"type"`
		Message string `json:"message"`
		Error   struct {
			Message string `json:"message"`
		} `json:"error"`
		Item struct {
			ID       string `json:"id"`
			Type     string `json:"type"`
			Command  string `json:"command"`
			ExitCode *int   `json:"exit_code"`
			Text     string `json:"text"`
			Status   string `json:"status"`
			Server   string `json:"server"`
			Tool     string `json:"tool"`
			Query    string `json:"query"`
			Items    []struct {
				Text      string `json:"text"`
				Completed bool   `json:"completed"`
			} `json:"items"`
		} `json:"item"`
		Usage struct {
			InputTokens       int64 `json:"input_tokens"`
			CachedInputTokens int64 `json:"cached_input_tokens"`
			OutputTokens      int64 `json:"output_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(line, &event) != nil {
		return
	}

	switch event.Type {
	case "thread.started":
		s.emit(StreamUpdate{
			Stage:    "starting",
			Detail:   "已建立分析会话，等待模型响应",
			StepID:   "stage:thread",
			StepKind: "stage",
			StepDone: true,
		})
	case "turn.started":
		s.emit(StreamUpdate{
			Stage:    "planning",
			Detail:   "正在理解需求、截图与项目上下文",
			StepID:   "stage:turn",
			StepKind: "stage",
			StepDone: false,
		})
	case "item.started", "item.updated", "item.completed":
		done := event.Type == "item.completed" || event.Item.Status == "completed" || event.Item.Status == "failed"
		switch event.Item.Type {
		case "command_execution":
			kind, label, files := summarizeCommand(event.Item.Command, s.projectRoot)
			if event.Type == "item.completed" {
				succeeded := event.Item.Status == "completed" && event.Item.ExitCode != nil && *event.Item.ExitCode == 0
				if succeeded {
					s.recordFiles(files)
					if s.requireProjectRead && windowsProjectReadCommand.MatchString(event.Item.Command) {
						s.projectRead = true
					}
				} else if s.requireProjectRead && !s.projectRead && (event.Item.Status == "declined" || commandReadWasBlocked(line)) {
					s.projectReadBlocked = true
					label = "只读命令被拒绝"
				}
			}
			id := s.markStep(event.Item.ID)
			s.emit(StreamUpdate{
				Stage:    "readingProject",
				Detail:   label,
				StepID:   id,
				StepKind: kind,
				StepDone: done,
			})
		case "reasoning":
			summary := summarizeReasoning(event.Item.Text)
			if summary == "" {
				if done {
					return
				}
				summary = "正在分析代码逻辑与实现方案"
			}
			id := s.markStep(event.Item.ID)
			s.emit(StreamUpdate{
				Stage:    "thinking",
				Detail:   summary,
				StepID:   id,
				StepKind: "think",
				StepDone: done,
			})
		case "agent_message":
			id := event.Item.ID
			if id == "" {
				id = "stage:generate"
			}
			s.emit(StreamUpdate{
				Stage:    "generating",
				Detail:   "正在输出结构化任务与执行 Prompt",
				StepID:   id,
				StepKind: "generate",
				StepDone: done,
			})
		case "todo_list":
			if label := summarizeTodoList(event.Item.Items); label != "" {
				id := event.Item.ID
				if id == "" {
					id = "stage:todolist"
				}
				s.emit(StreamUpdate{
					Stage:    "thinking",
					Detail:   label,
					StepID:   id,
					StepKind: "think",
					StepDone: done,
				})
			}
		case "mcp_tool_call":
			name := strings.TrimSpace(event.Item.Tool)
			if name == "" {
				name = strings.TrimSpace(event.Item.Server)
			}
			label := "调用只读分析工具"
			if name != "" {
				label = "调用工具 " + clipRunes(sanitizeInline(name), 32)
			}
			id := s.markStep(event.Item.ID)
			s.emit(StreamUpdate{
				Stage:    "readingProject",
				Detail:   label,
				StepID:   id,
				StepKind: "search",
				StepDone: done,
			})
		case "web_search":
			id := s.markStep(event.Item.ID)
			s.emit(StreamUpdate{
				Stage:    "readingProject",
				Detail:   "检索参考信息",
				StepID:   id,
				StepKind: "search",
				StepDone: done,
			})
		}
	case "turn.completed":
		s.finished = true
		s.usage = model.Usage{
			InputTokens:       event.Usage.InputTokens,
			CachedInputTokens: event.Usage.CachedInputTokens,
			OutputTokens:      event.Usage.OutputTokens,
		}
		s.emit(StreamUpdate{
			Stage:    "validating",
			Detail:   "正在校验计划结构、依赖关系与代码引用",
			StepID:   "stage:validate",
			StepKind: "stage",
			StepDone: false,
		})
	case "turn.failed":
		s.hardFailure = true
		s.noteReadRejection(event.Error.Message)
		if code := inferFailure(event.Error.Message); code != "" {
			s.failureCode = code
		}
	case "error":
		s.noteReadRejection(event.Message)
		if code := inferFailure(event.Message); code != "" {
			s.failureCode = code
		}
	}
}

var windowsProjectReadCommand = regexp.MustCompile(`(?i)(?:^|[\s;'"|&])(?:get-content|select-string)(?:\s|$)`)

func commandReadWasBlocked(line []byte) bool {
	var event struct {
		Item struct {
			Output string `json:"aggregated_output"`
		} `json:"item"`
	}
	return json.Unmarshal(line, &event) == nil && readWasBlocked(event.Item.Output)
}

func readWasBlocked(message string) bool {
	text := strings.ToLower(message)
	for _, phrase := range []string{
		"blocked by policy", "sandbox denied", "approval required by policy", "permission denied",
		"unauthorizedaccessexception", "access is denied",
	} {
		if strings.Contains(text, phrase) {
			return true
		}
	}
	return false
}

func (s *planStream) noteReadRejection(message string) {
	if s.requireProjectRead && !s.projectRead && readWasBlocked(message) {
		s.projectReadBlocked = true
	}
}

func (s *planStream) projectReadFailure() error {
	if !s.requireProjectRead || s.projectRead {
		return nil
	}
	if s.projectReadBlocked {
		return model.NewError(model.RunFailed, "只读读取被拒绝。请确认项目目录在 Windows 中可读，再重新分析。")
	}
	return model.NewError(model.RunFailed, "模型未成功读取项目文件。请使用支持工具调用的模型重新分析。")
}

var (
	boldHeadingRe = regexp.MustCompile(`\*\*([^*\n]{2,120})\*\*`)
	sedRangeRe    = regexp.MustCompile(`\b(\d+)\s*,\s*(\d+)p\b`)
)

func summarizeReasoning(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	if m := boldHeadingRe.FindStringSubmatch(text); len(m) == 2 {
		cleaned := cleanReasoningLine(m[1])
		if cleaned != "" {
			return clipRunes(cleaned, 64)
		}
	}
	for _, rawLine := range strings.Split(text, "\n") {
		cleaned := cleanReasoningLine(rawLine)
		if cleaned != "" {
			return clipRunes(cleaned, 64)
		}
	}
	return ""
}

func cleanReasoningLine(line string) string {
	s := strings.TrimSpace(line)
	if s == "" || strings.HasPrefix(s, "```") {
		return ""
	}
	s = strings.TrimLeft(s, "#>*•- \t")
	s = strings.ReplaceAll(s, "**", "")
	s = strings.ReplaceAll(s, "`", "")
	s = sanitizeInline(s)
	return s
}

func summarizeTodoList(items []struct {
	Text      string `json:"text"`
	Completed bool   `json:"completed"`
}) string {
	if len(items) == 0 {
		return ""
	}
	doneCount := 0
	nextText := ""
	for _, item := range items {
		if item.Completed {
			doneCount++
		} else if nextText == "" {
			nextText = sanitizeInline(item.Text)
		}
	}
	if nextText != "" {
		return fmt.Sprintf("进度 %d/%d：%s", doneCount, len(items), clipRunes(nextText, 48))
	}
	return fmt.Sprintf("已完成分析清单 (%d/%d)", doneCount, len(items))
}

func summarizeCommand(raw, projectRoot string) (string, string, []string) {
	cmd := unwrapShellCommand(strings.TrimSpace(raw))
	if cmd == "" {
		return "search", "检索项目代码", nil
	}

	segments := splitShellSegments(cmd)
	allFiles := extractCodeFilesFromCommand(cmd, projectRoot)
	lineRange := extractSedRange(cmd)

	var (
		searchPattern string
		searchTarget  string
		listTarget    string
		sawSearch     bool
		sawList       bool
		sawRead       bool
		sawGit        bool
	)

	for _, seg := range segments {
		pipeParts := splitShellPipes(seg)
		for _, part := range pipeParts {
			tokens := splitShellTokens(part)
			if len(tokens) == 0 {
				continue
			}
			bin := strings.ToLower(strings.TrimSuffix(filepath.Base(strings.ReplaceAll(tokens[0], `\`, "/")), ".exe"))
			args := tokens[1:]
			switch bin {
			case "grep", "egrep", "fgrep", "rg", "ag", "ack", "findstr", "select-string", "sls":
				sawSearch = true
				pat, target := parseGrepArgs(args, projectRoot)
				if searchPattern == "" && pat != "" {
					searchPattern = pat
				}
				if searchTarget == "" && target != "" {
					searchTarget = target
				}
			case "find", "ls", "tree", "dir", "get-childitem", "gci":
				sawList = true
				if listTarget == "" {
					listTarget = parseDirArg(bin, args, projectRoot)
				}
			case "nl", "cat", "sed", "head", "tail", "awk", "wc", "cut", "jq", "less", "more", "type", "get-content", "gc":
				sawRead = true
			case "git":
				sawGit = true
			}
		}
	}

	if sawSearch {
		label := "检索代码"
		if searchPattern != "" {
			label = fmt.Sprintf("检索「%s」", clipRunes(cleanSearchPattern(searchPattern), 28))
		}
		if searchTarget != "" {
			label += " · " + formatCompactPath(searchTarget)
		} else if len(allFiles) > 0 {
			label += " · " + formatFileList(allFiles)
		}
		return "search", clipRunes(label, 72), allFiles
	}

	if len(allFiles) > 0 {
		label := "查看 " + formatFileList(allFiles)
		if len(allFiles) == 1 && lineRange != "" {
			label += " (" + lineRange + ")"
		}
		return "read", clipRunes(label, 72), allFiles
	}

	if sawList {
		if listTarget != "" && listTarget != "." {
			return "list", clipRunes("扫描目录 "+formatCompactPath(listTarget), 72), nil
		}
		return "list", "扫描项目目录结构", nil
	}

	if sawGit {
		return "list", "查看代码仓库变更状态", nil
	}

	if sawRead {
		return "read", "阅读项目文件内容", nil
	}

	return "search", "执行只读代码分析", nil
}

func unwrapShellCommand(raw string) string {
	tokens := splitShellTokens(raw)
	if len(tokens) >= 3 {
		bin := strings.ToLower(strings.TrimSuffix(filepath.Base(strings.ReplaceAll(tokens[0], `\`, "/")), ".exe"))
		if bin == "sh" || bin == "bash" || bin == "zsh" || bin == "dash" {
			flag := tokens[1]
			if flag == "-c" || flag == "-lc" || flag == "-cl" {
				return strings.TrimSpace(tokens[2])
			}
		}
		if bin == "cmd" {
			for i := 1; i < len(tokens)-1; i++ {
				if strings.EqualFold(tokens[i], "/c") {
					return strings.TrimSpace(strings.Join(tokens[i+1:], " "))
				}
			}
		}
		if bin == "powershell" || bin == "pwsh" {
			for i := 1; i < len(tokens)-1; i++ {
				f := strings.ToLower(tokens[i])
				if f == "-command" || f == "-c" {
					return strings.TrimSpace(strings.Join(tokens[i+1:], " "))
				}
			}
		}
		if bin == "env" && len(tokens) >= 4 {
			inner := filepath.Base(tokens[1])
			if (inner == "sh" || inner == "bash" || inner == "zsh") && (tokens[2] == "-c" || tokens[2] == "-lc") {
				return strings.TrimSpace(tokens[3])
			}
		}
	}
	return raw
}

func splitShellSegments(cmd string) []string {
	var parts []string
	var cur strings.Builder
	inSingle, inDouble, escaped := false, false, false
	for i := 0; i < len(cmd); i++ {
		ch := cmd[i]
		if escaped {
			cur.WriteByte(ch)
			escaped = false
			continue
		}
		if ch == '\\' && !inSingle {
			cur.WriteByte(ch)
			escaped = true
			continue
		}
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
			cur.WriteByte(ch)
			continue
		}
		if ch == '"' && !inSingle {
			inDouble = !inDouble
			cur.WriteByte(ch)
			continue
		}
		if !inSingle && !inDouble {
			if ch == ';' || ch == '\n' {
				if s := strings.TrimSpace(cur.String()); s != "" {
					parts = append(parts, s)
				}
				cur.Reset()
				continue
			}
			if (ch == '&' && i+1 < len(cmd) && cmd[i+1] == '&') || (ch == '|' && i+1 < len(cmd) && cmd[i+1] == '|') {
				if s := strings.TrimSpace(cur.String()); s != "" {
					parts = append(parts, s)
				}
				cur.Reset()
				i++
				continue
			}
		}
		cur.WriteByte(ch)
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		parts = append(parts, s)
	}
	return parts
}

func splitShellPipes(seg string) []string {
	var parts []string
	var cur strings.Builder
	inSingle, inDouble, escaped := false, false, false
	for i := 0; i < len(seg); i++ {
		ch := seg[i]
		if escaped {
			cur.WriteByte(ch)
			escaped = false
			continue
		}
		if ch == '\\' && !inSingle {
			cur.WriteByte(ch)
			escaped = true
			continue
		}
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
			cur.WriteByte(ch)
			continue
		}
		if ch == '"' && !inSingle {
			inDouble = !inDouble
			cur.WriteByte(ch)
			continue
		}
		if !inSingle && !inDouble && ch == '|' {
			if s := strings.TrimSpace(cur.String()); s != "" {
				parts = append(parts, s)
			}
			cur.Reset()
			continue
		}
		cur.WriteByte(ch)
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		parts = append(parts, s)
	}
	return parts
}

func splitShellTokens(input string) []string {
	var tokens []string
	var cur strings.Builder
	inSingle, inDouble, escaped, hasToken := false, false, false, false
	for i := 0; i < len(input); i++ {
		ch := input[i]
		if escaped {
			cur.WriteByte(ch)
			escaped = false
			hasToken = true
			continue
		}
		if ch == '\\' && !inSingle {
			escaped = true
			continue
		}
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
			hasToken = true
			continue
		}
		if ch == '"' && !inSingle {
			inDouble = !inDouble
			hasToken = true
			continue
		}
		if !inSingle && !inDouble && (ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n') {
			if hasToken {
				tokens = append(tokens, cur.String())
				cur.Reset()
				hasToken = false
			}
			continue
		}
		cur.WriteByte(ch)
		hasToken = true
	}
	if hasToken {
		tokens = append(tokens, cur.String())
	}
	return tokens
}

func parseGrepArgs(args []string, projectRoot string) (string, string) {
	var pattern string
	var target string
	skipNext := false
	for i := 0; i < len(args); i++ {
		tok := args[i]
		if skipNext {
			skipNext = false
			continue
		}
		if tok == "--" {
			args = args[i+1:]
			for _, rest := range args {
				if pattern == "" {
					pattern = rest
				} else if target == "" {
					target = sanitizeRelPath(rest, projectRoot)
				}
			}
			break
		}
		if tok == "-e" || tok == "--regexp" {
			if i+1 < len(args) {
				if pattern == "" {
					pattern = args[i+1]
				}
				i++
			}
			continue
		}
		if strings.HasPrefix(tok, "--exclude") || strings.HasPrefix(tok, "--include") ||
			strings.HasPrefix(tok, "--color") || strings.HasPrefix(tok, "--glob") || strings.HasPrefix(tok, "--max-count") {
			if !strings.Contains(tok, "=") {
				skipNext = true
			}
			continue
		}
		if tok == "-m" || tok == "-A" || tok == "-B" || tok == "-C" || tok == "-f" || tok == "-g" || tok == "-t" {
			skipNext = true
			continue
		}
		if strings.HasPrefix(tok, "-") {
			continue
		}
		if pattern == "" {
			pattern = tok
		} else if target == "" {
			if clean := sanitizeRelPath(tok, projectRoot); clean != "" && clean != "." {
				target = clean
			}
		}
	}
	return pattern, target
}

func parseDirArg(bin string, args []string, projectRoot string) string {
	for _, tok := range args {
		if strings.HasPrefix(tok, "-") || tok == "(" || tok == ")" || tok == "!" {
			if bin == "find" && (tok == "-name" || tok == "-iname" || tok == "-path" || tok == "-type" || tok == "-maxdepth") {
				break
			}
			continue
		}
		if clean := sanitizeRelPath(tok, projectRoot); clean != "" {
			return clean
		}
	}
	return ""
}

func extractSedRange(cmd string) string {
	m := sedRangeRe.FindStringSubmatch(cmd)
	if len(m) == 3 {
		return "L" + m[1] + "-" + m[2]
	}
	return ""
}

var codeFileExts = map[string]bool{
	".go": true, ".ts": true, ".tsx": true, ".js": true, ".jsx": true, ".mjs": true, ".cjs": true,
	".vue": true, ".svelte": true, ".py": true, ".java": true, ".kt": true, ".rs": true, ".rb": true,
	".php": true, ".c": true, ".cc": true, ".cpp": true, ".h": true, ".hpp": true, ".m": true, ".mm": true,
	".swift": true, ".cs": true, ".sql": true, ".json": true, ".yaml": true, ".yml": true, ".toml": true,
	".xml": true, ".html": true, ".css": true, ".scss": true, ".less": true, ".md": true, ".proto": true,
	".graphql": true, ".gql": true, ".sh": true,
}

func extractCodeFilesFromCommand(cmd, projectRoot string) []string {
	tokens := splitShellTokens(cmd)
	seen := make(map[string]bool)
	var out []string
	for _, tok := range tokens {
		// Also split inside embedded python/sh snippets or comma-separated args cautiously.
		for _, cand := range strings.FieldsFunc(tok, func(r rune) bool {
			return r == ',' || r == ';' || r == '(' || r == ')' || r == '\'' || r == '"'
		}) {
			rel := sanitizeCodeFile(cand, projectRoot)
			if rel == "" || seen[rel] {
				continue
			}
			seen[rel] = true
			out = append(out, rel)
			if len(out) >= 12 {
				return out
			}
		}
	}
	return out
}

func sanitizeCodeFile(raw, projectRoot string) string {
	s := strings.TrimSpace(raw)
	if s == "" || strings.HasPrefix(s, "-") || strings.Contains(s, "*") || strings.Contains(s, "://") {
		return ""
	}
	// Strip optional :line or :line:col suffix.
	if idx := strings.IndexByte(s, ':'); idx > 0 {
		s = s[:idx]
	}
	rel := sanitizeRelPath(s, projectRoot)
	if rel == "" || rel == "." {
		return ""
	}
	base := filepath.Base(rel)
	lowerBase := strings.ToLower(base)
	if strings.HasPrefix(lowerBase, ".env") && lowerBase != ".env.example" {
		return ""
	}
	if isSensitivePath(rel) {
		return ""
	}
	ext := strings.ToLower(filepath.Ext(base))
	if codeFileExts[ext] || base == "Makefile" || base == "Dockerfile" || base == "go.mod" || base == "Cargo.toml" {
		return rel
	}
	return ""
}

func sanitizeRelPath(raw, projectRoot string) string {
	s := strings.TrimSpace(raw)
	if s == "" || strings.HasPrefix(s, "-") || strings.ContainsAny(s, "\r\n\t") {
		return ""
	}
	if projectRoot != "" {
		cleanRoot := filepath.Clean(projectRoot)
		if strings.HasPrefix(s, cleanRoot+"/") {
			s = strings.TrimPrefix(s, cleanRoot+"/")
		} else if s == cleanRoot {
			return "."
		}
	}
	if strings.HasPrefix(s, "/") {
		return ""
	}
	s = strings.TrimPrefix(s, "./")
	clean := filepath.ToSlash(filepath.Clean(s))
	if clean == "" || clean == ".." || strings.HasPrefix(clean, "../") {
		return ""
	}
	if isSensitivePath(clean) {
		return ""
	}
	return clean
}

func isSensitivePath(p string) bool {
	low := strings.ToLower(p)
	for _, bad := range []string{"/etc/", "/dev/", "/tmp/", "/var/", ".git/", ".codex/", "secret", "credential", "keychain", "id_rsa", ".pem", ".key"} {
		if strings.Contains(low, bad) {
			return true
		}
	}
	return false
}

func formatCompactPath(p string) string {
	p = filepath.ToSlash(strings.TrimSpace(p))
	if utf8.RuneCountInString(p) <= 44 {
		return p
	}
	parts := strings.Split(p, "/")
	if len(parts) <= 2 {
		return clipRunes(p, 44)
	}
	tail := strings.Join(parts[len(parts)-2:], "/")
	if utf8.RuneCountInString(tail) <= 44 {
		return tail
	}
	return clipRunes(parts[len(parts)-1], 44)
}

func formatFileList(files []string) string {
	if len(files) == 0 {
		return ""
	}
	if len(files) == 1 {
		return formatCompactPath(files[0])
	}
	if len(files) == 2 {
		return filepath.Base(files[0]) + "、" + filepath.Base(files[1])
	}
	return fmt.Sprintf("%s、%s 等 %d 个文件", filepath.Base(files[0]), filepath.Base(files[1]), len(files))
}

func cleanSearchPattern(pat string) string {
	s := strings.ReplaceAll(pat, `\|`, " / ")
	s = strings.ReplaceAll(s, `|`, " / ")
	s = sanitizeInline(s)
	return s
}

func sanitizeInline(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\t", " ")
	return strings.Join(strings.Fields(s), " ")
}

func clipRunes(s string, limit int) string {
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	if limit <= 1 {
		return string(runes[:limit])
	}
	return string(runes[:limit-1]) + "…"
}
