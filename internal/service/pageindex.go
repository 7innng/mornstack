package service

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/7innng/mornstack/internal/model"
	"github.com/7innng/mornstack/internal/planner"
)

const (
	maxPageIndexFiles    = 80
	maxBackendIndexFiles = 60
	maxRepoWalkEntries   = 15000
	maxRepoWalkDepth     = 8
	maxPresearchFiles    = 1800
	maxPresearchFileSize = 256 << 10
	maxPresearchBytes    = 20 << 20
	maxPresearchTerms    = 40
	maxCodeHints         = 18
	maxMatchesPerHint    = 4
	maxHintFileCount     = 35
)

var ignoredScanDirs = map[string]bool{
	".git": true, "node_modules": true, "dist": true, "build": true, "out": true,
	"vendor": true, ".next": true, ".nuxt": true, ".svelte-kit": true, "target": true,
	"coverage": true, "__pycache__": true, ".venv": true, "venv": true, "Pods": true,
	".gradle": true, "wailsjs": true, "tmp": true, "temp": true, "logs": true,
	"uploads": true, "storage": true, "testdata": true, "fixtures": true,
	".cache": true, ".turbo": true, "storybook-static": true,
}

var uiCodeExts = map[string]bool{
	".tsx": true, ".jsx": true, ".vue": true, ".svelte": true, ".html": true,
	".swift": true, ".kt": true, ".dart": true, ".ts": true, ".js": true,
}

var backendCodeExts = map[string]bool{
	".go": true, ".py": true, ".java": true, ".rs": true, ".rb": true, ".php": true,
	".cs": true, ".sql": true, ".prisma": true, ".graphql": true, ".proto": true,
	".ts": true, ".js": true, ".yaml": true, ".yml": true,
}

var secretExts = map[string]bool{
	".pem": true, ".key": true, ".p12": true, ".pfx": true, ".crt": true,
	".jks": true, ".keystore": true, ".env": true,
}

var skipFileNames = map[string]bool{
	"package-lock.json": true, "pnpm-lock.yaml": true, "yarn.lock": true,
	"go.sum": true, "cargo.lock": true, "poetry.lock": true, "composer.lock": true,
	"id_rsa": true, "id_ed25519": true, "id_ecdsa": true,
}

type repoIndex struct {
	PageFiles    []string
	BackendFiles []string
	sourceFiles  []scoredSource
}

type scoredSource struct {
	path   string
	score  int
	isTest bool
}

// scanProjectPageFiles returns prioritized frontend UI page/component paths.
func scanProjectPageFiles(root string) []string {
	return scanProjectRepoIndex(root).PageFiles
}

// scanProjectRepoIndex performs a breadth-first scan of the repository so top-level
// frontend and backend directories are never starved by lexicographical order.
func scanProjectRepoIndex(root string) repoIndex {
	if root == "" {
		return repoIndex{}
	}
	type dirItem struct {
		abs   string
		rel   string
		depth int
	}
	queue := []dirItem{{abs: root, rel: "", depth: 0}}
	visited := 0

	var pages []scoredSource
	var backends []scoredSource
	var sources []scoredSource

	for len(queue) > 0 && visited < maxRepoWalkEntries {
		cur := queue[0]
		queue = queue[1:]

		entries, err := os.ReadDir(cur.abs)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			visited++
			if visited > maxRepoWalkEntries {
				break
			}
			name := entry.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			rel := name
			if cur.rel != "" {
				rel = cur.rel + "/" + name
			}
			if entry.IsDir() {
				if ignoredScanDirs[name] || cur.depth+1 >= maxRepoWalkDepth {
					continue
				}
				queue = append(queue, dirItem{
					abs:   filepath.Join(cur.abs, name),
					rel:   rel,
					depth: cur.depth + 1,
				})
				continue
			}
			// Skip symlinks so scanning never escapes the project root.
			if entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			lowerName := strings.ToLower(name)
			if isSecretOrGeneratedFile(lowerName) {
				continue
			}
			ext := strings.ToLower(filepath.Ext(lowerName))
			isTest := isTestFile(lowerName, rel)

			uiScore := scoreUIFile(rel, lowerName, ext)
			beScore := scoreBackendFile(rel, lowerName, ext)

			if !isTest && uiScore > 0 {
				pages = append(pages, scoredSource{path: rel, score: uiScore})
			}
			if !isTest && beScore > 0 {
				backends = append(backends, scoredSource{path: rel, score: beScore})
			}
			if isSearchableSource(ext, lowerName) {
				rank := max(uiScore, beScore)
				if rank == 0 {
					rank = 5
				}
				if isTest {
					rank = max(1, rank-25)
				}
				sources = append(sources, scoredSource{path: rel, score: rank, isTest: isTest})
			}
		}
	}

	sortScored := func(list []scoredSource) {
		slices.SortFunc(list, func(a, b scoredSource) int {
			if a.score != b.score {
				if a.score > b.score {
					return -1
				}
				return 1
			}
			return strings.Compare(a.path, b.path)
		})
	}
	sortScored(pages)
	sortScored(backends)
	sortScored(sources)

	take := func(list []scoredSource, limit int) []string {
		n := min(len(list), limit)
		if n == 0 {
			return nil
		}
		out := make([]string, n)
		for i := 0; i < n; i++ {
			out[i] = list[i].path
		}
		return out
	}

	return repoIndex{
		PageFiles:    take(pages, maxPageIndexFiles),
		BackendFiles: take(backends, maxBackendIndexFiles),
		sourceFiles:  sources,
	}
}

func isSecretOrGeneratedFile(lowerName string) bool {
	if skipFileNames[lowerName] {
		return true
	}
	ext := strings.ToLower(filepath.Ext(lowerName))
	if secretExts[ext] {
		return true
	}
	if strings.Contains(lowerName, ".env") || strings.Contains(lowerName, "secret") || strings.Contains(lowerName, "credential") {
		return true
	}
	if strings.HasSuffix(lowerName, ".min.js") || strings.HasSuffix(lowerName, ".min.css") ||
		strings.HasSuffix(lowerName, ".d.ts") || strings.HasSuffix(lowerName, ".map") ||
		strings.HasSuffix(lowerName, ".pb.go") {
		return true
	}
	return false
}

func isTestFile(lowerName, rel string) bool {
	lowerPath := "/" + strings.ToLower(rel)
	return strings.HasSuffix(lowerName, "_test.go") ||
		strings.Contains(lowerName, ".test.") ||
		strings.Contains(lowerName, ".spec.") ||
		strings.Contains(lowerPath, "/__tests__/") ||
		strings.Contains(lowerPath, "/tests/")
}

func isSearchableSource(ext, lowerName string) bool {
	if uiCodeExts[ext] || backendCodeExts[ext] {
		return true
	}
	return ext == ".json" && (strings.Contains(lowerName, "locale") || strings.Contains(lowerName, "i18n") || strings.Contains(lowerName, "zh") || strings.Contains(lowerName, "en") || strings.Contains(lowerName, "menu") || strings.Contains(lowerName, "route"))
}

func scoreUIFile(slash, lowerName, ext string) int {
	if !uiCodeExts[ext] {
		return 0
	}
	lowerPath := "/" + strings.ToLower(slash)
	score := 0
	switch {
	case strings.Contains(lowerPath, "/pages/"), strings.Contains(lowerPath, "/views/"), strings.Contains(lowerPath, "/screens/"):
		score += 42
	case strings.Contains(lowerPath, "/routes/"), strings.Contains(lowerPath, "/router"):
		score += 36
	case strings.Contains(lowerPath, "/modals/"), strings.Contains(lowerPath, "/dialogs/"), strings.Contains(lowerPath, "/drawers/"):
		score += 30
	case strings.Contains(lowerPath, "/locales/"), strings.Contains(lowerPath, "/i18n/"):
		score += 26
	case strings.Contains(lowerPath, "/components/"), strings.Contains(lowerPath, "/features/"), strings.Contains(lowerPath, "/modules/"):
		score += 20
	case strings.Contains(lowerPath, "/api/"), strings.Contains(lowerPath, "/services/"), strings.Contains(lowerPath, "/store/"), strings.Contains(lowerPath, "/hooks/"):
		if strings.Contains(lowerPath, "/web/") || strings.Contains(lowerPath, "/frontend/") || strings.Contains(lowerPath, "/src/") {
			score += 16
		}
	}
	for _, kw := range []string{"page", "view", "screen", "route", "menu", "modal", "dialog", "drawer", "panel", "workbench", "tab", "table", "form", "budget", "quote", "cost", "app."} {
		if strings.Contains(lowerName, kw) {
			score += 12
			break
		}
	}
	if ext == ".tsx" || ext == ".vue" || ext == ".svelte" || ext == ".jsx" {
		score += 6
	}
	// Skip plain utility/helper .ts/.js files outside route/i18n/api directories.
	if (ext == ".ts" || ext == ".js") && score < 16 {
		return 0
	}
	return score
}

func scoreBackendFile(slash, lowerName, ext string) int {
	if !backendCodeExts[ext] {
		return 0
	}
	lowerPath := "/" + strings.ToLower(slash)
	// Avoid duplicating frontend web/src files in backendFiles.
	if (ext == ".ts" || ext == ".js") && (strings.Contains(lowerPath, "/web/") || strings.Contains(lowerPath, "/frontend/") || strings.Contains(lowerPath, "/components/") || strings.Contains(lowerPath, "/pages/")) {
		return 0
	}
	score := 0
	switch {
	case strings.Contains(lowerPath, "/handler"), strings.Contains(lowerPath, "/controller"), strings.Contains(lowerPath, "/api/"), strings.Contains(lowerPath, "/router"), strings.Contains(lowerPath, "/routes/"):
		score += 40
	case strings.Contains(lowerPath, "/service"), strings.Contains(lowerPath, "/domain/"), strings.Contains(lowerPath, "/usecase"):
		score += 36
	case strings.Contains(lowerPath, "/model"), strings.Contains(lowerPath, "/entity"), strings.Contains(lowerPath, "/schema"), strings.Contains(lowerPath, "/migration"):
		score += 34
	case strings.Contains(lowerPath, "/repo"), strings.Contains(lowerPath, "/store/"), strings.Contains(lowerPath, "/dao/"):
		score += 28
	case strings.Contains(lowerPath, "/config"), strings.Contains(lowerPath, "/const"), strings.Contains(lowerPath, "/enum"):
		score += 22
	case strings.Contains(lowerPath, "/internal/"), strings.Contains(lowerPath, "/server/"), strings.Contains(lowerPath, "/backend/"), strings.Contains(lowerPath, "/cmd/"), strings.Contains(lowerPath, "/pkg/"):
		score += 16
	}
	for _, kw := range []string{"router", "route", "handler", "controller", "service", "model", "schema", "migration", "config", "const", "enum", "api", "main."} {
		if strings.Contains(lowerName, kw) {
			score += 10
			break
		}
	}
	if ext == ".sql" || ext == ".prisma" || ext == ".proto" || ext == ".graphql" {
		score += 18
	}
	if (ext == ".yaml" || ext == ".yml") && score < 24 {
		return 0
	}
	return score
}

// searchProjectCodeHints locally scans source files for domain keywords and
// Chinese stems extracted from todos so the planner starts turn 0 with exact
// file:line anchors across frontend and backend instead of guessing.
func searchProjectCodeHints(root string, idx repoIndex, todos []model.TodoItem) []planner.CodeHint {
	if root == "" || len(idx.sourceFiles) == 0 || len(todos) == 0 {
		return nil
	}
	terms := extractSearchTerms(todos)
	if len(terms) == 0 {
		return nil
	}

	type termStat struct {
		term      searchTerm
		fileCount int
		matches   []planner.CodeMatch
	}
	stats := make([]termStat, len(terms))
	for i, t := range terms {
		stats[i] = termStat{term: t}
	}

	var scannedBytes int64
	scannedFiles := 0
	for _, src := range idx.sourceFiles {
		if scannedFiles >= maxPresearchFiles || scannedBytes >= maxPresearchBytes {
			break
		}
		abs := filepath.Join(root, filepath.FromSlash(src.path))
		info, err := os.Stat(abs)
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > maxPresearchFileSize {
			continue
		}
		data, err := os.ReadFile(abs)
		if err != nil || isBinaryData(data) {
			continue
		}
		scannedFiles++
		scannedBytes += int64(len(data))

		content := string(data)
		lowerContent := ""
		var lines []string

		for i := range stats {
			t := stats[i].term
			if t.ascii {
				if lowerContent == "" {
					lowerContent = strings.ToLower(content)
				}
				if !strings.Contains(lowerContent, t.needle) {
					continue
				}
			} else if !strings.Contains(content, t.needle) {
				continue
			}

			stats[i].fileCount++
			if len(stats[i].matches) >= maxMatchesPerHint {
				continue
			}
			if lines == nil {
				lines = strings.Split(content, "\n")
			}
			for lineIdx, line := range lines {
				matched := false
				if t.ascii {
					matched = strings.Contains(strings.ToLower(line), t.needle)
				} else {
					matched = strings.Contains(line, t.needle)
				}
				if matched {
					stats[i].matches = append(stats[i].matches, planner.CodeMatch{
						Path:    src.path,
						Line:    lineIdx + 1,
						Snippet: compactSnippet(line, 140),
					})
					break
				}
			}
		}
	}

	type rankedHint struct {
		hint  planner.CodeHint
		score int
	}
	ranked := make([]rankedHint, 0, len(stats))
	for _, st := range stats {
		if st.fileCount == 0 || st.fileCount > maxHintFileCount || len(st.matches) == 0 {
			continue
		}
		// IDF-like specificity: rare-to-moderate hits & longer domain phrases rank highest.
		score := (maxHintFileCount + 1 - st.fileCount) * 4
		runeLen := utf8.RuneCountInString(st.term.display)
		if !st.term.ascii {
			score += min(runeLen, 6) * 12
		} else {
			score += min(runeLen, 12) * 3
		}
		if st.fileCount <= 8 {
			score += 20
		}
		ranked = append(ranked, rankedHint{
			hint: planner.CodeHint{
				Term:      st.term.display,
				FileCount: st.fileCount,
				Matches:   st.matches,
			},
			score: score,
		})
	}
	if len(ranked) == 0 {
		return nil
	}
	slices.SortFunc(ranked, func(a, b rankedHint) int {
		if a.score != b.score {
			if a.score > b.score {
				return -1
			}
			return 1
		}
		return strings.Compare(a.hint.Term, b.hint.Term)
	})

	limit := min(len(ranked), maxCodeHints)
	out := make([]planner.CodeHint, limit)
	for i := 0; i < limit; i++ {
		out[i] = ranked[i].hint
	}
	return out
}

type searchTerm struct {
	display string
	needle  string
	ascii   bool
	weight  int
}

func extractSearchTerms(todos []model.TodoItem) []searchTerm {
	seen := make(map[string]bool)
	var terms []searchTerm
	add := func(display string, ascii bool, weight int) {
		display = strings.TrimSpace(display)
		if display == "" {
			return
		}
		needle := display
		if ascii {
			needle = strings.ToLower(display)
			if len(needle) < 3 || len(needle) > 36 || englishStopwords[needle] {
				return
			}
		} else {
			rlen := utf8.RuneCountInString(display)
			if rlen < 2 || rlen > 10 || chineseStopwords[display] {
				return
			}
		}
		if seen[needle] {
			return
		}
		seen[needle] = true
		terms = append(terms, searchTerm{display: display, needle: needle, ascii: ascii, weight: weight})
	}

	for _, td := range todos {
		text := td.Text
		if strings.TrimSpace(text) == "" {
			continue
		}
		// Extract quoted strings first (highest signal: e.g. "预计毛利", 「报价明细」).
		extractQuoted(text, func(q string) {
			if isAllASCII(q) {
				add(q, true, 100)
			} else if containsHan(q) {
				extractHanSegments(q, 90, add)
			}
		})
		// Extract ASCII identifiers / technical tokens.
		var curASCII strings.Builder
		flushASCII := func() {
			if curASCII.Len() >= 3 {
				tok := strings.Trim(curASCII.String(), "._-/")
				if len(tok) >= 3 && hasLetter(tok) {
					add(tok, true, 60)
				}
			}
			curASCII.Reset()
		}
		var curHan []rune
		flushHan := func() {
			if len(curHan) >= 2 {
				extractHanSegments(string(curHan), 50, add)
			}
			curHan = curHan[:0]
		}
		for _, r := range text {
			switch {
			case unicode.Is(unicode.Han, r):
				flushASCII()
				curHan = append(curHan, r)
			case r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' || r == '.' || r == '/'):
				flushHan()
				curASCII.WriteRune(r)
			default:
				flushASCII()
				flushHan()
			}
		}
		flushASCII()
		flushHan()
	}

	slices.SortStableFunc(terms, func(a, b searchTerm) int {
		if a.weight != b.weight {
			if a.weight > b.weight {
				return -1
			}
			return 1
		}
		return utf8.RuneCountInString(b.display) - utf8.RuneCountInString(a.display)
	})
	if len(terms) > maxPresearchTerms {
		terms = terms[:maxPresearchTerms]
	}
	return terms
}

func extractHanSegments(segment string, baseWeight int, add func(string, bool, int)) {
	runes := []rune(segment)
	n := len(runes)
	if n < 2 {
		return
	}
	if n <= 6 {
		add(segment, false, baseWeight+20)
	}
	// Sliding 2-char and 3-char domain stems catch partial UI matches when the user
	// writes a new target label like "原始预算项目贡献毛利" (stems: 原始, 预算, 贡献, 毛利).
	limit := min(n, 24)
	for i := 0; i+2 <= limit; i++ {
		w2 := string(runes[i : i+2])
		if !chineseStopwords[w2] && !hasStopCharEdge(runes[i], runes[i+1]) {
			add(w2, false, baseWeight)
		}
	}
	if limit >= 4 && limit <= 12 {
		for i := 0; i+3 <= limit; i++ {
			w3 := string(runes[i : i+3])
			if !chineseStopwords[w3] && !hasStopCharEdge(runes[i], runes[i+2]) {
				add(w3, false, baseWeight+5)
			}
		}
	}
}

func hasStopCharEdge(first, last rune) bool {
	return chineseEdgeStopChars[first] || chineseEdgeStopChars[last]
}

func extractQuoted(text string, fn func(string)) {
	pairs := [][2]rune{{'"', '"'}, {'“', '”'}, {'「', '」'}, {'『', '』'}, {'`', '`'}, {'\'', '\''}}
	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		for _, pair := range pairs {
			if runes[i] != pair[0] {
				continue
			}
			for j := i + 1; j < len(runes) && j-i <= 24; j++ {
				if runes[j] == pair[1] {
					if j > i+1 {
						fn(string(runes[i+1 : j]))
					}
					i = j
					break
				}
			}
			break
		}
	}
}

func isAllASCII(s string) bool {
	for _, r := range s {
		if r >= 128 {
			return false
		}
	}
	return true
}

func containsHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func hasLetter(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

func isBinaryData(data []byte) bool {
	check := min(len(data), 512)
	return bytes.IndexByte(data[:check], 0) >= 0
}

func compactSnippet(line string, maxBytes int) string {
	s := strings.Join(strings.Fields(line), " ")
	if len(s) <= maxBytes {
		return s
	}
	cut := 0
	for i := range s {
		if i > maxBytes {
			break
		}
		cut = i
	}
	return strings.TrimSpace(s[:cut]) + "…"
}

var chineseEdgeStopChars = map[rune]bool{
	'把': true, '在': true, '的': true, '了': true, '是': true, '有': true, '和': true, '与': true,
	'或': true, '个': true, '这': true, '那': true, '给': true, '做': true, '写': true, '看': true,
	'改': true, '变': true, '加': true, '删': true, '去': true, '要': true, '会': true, '能': true,
	'都': true, '也': true, '就': true, '不': true, '没': true, '很': true, '更': true, '最': true,
	'从': true, '到': true, '被': true, '让': true, '用': true, '按': true, '对': true, '中': true,
}

var chineseStopwords = map[string]bool{
	"这个": true, "那个": true, "改成": true, "改为": true, "变成": true, "增加": true, "新增": true,
	"删除": true, "去掉": true, "修改": true, "调整": true, "一下": true, "决定": true, "或者": true,
	"可以": true, "需要": true, "如果": true, "以及": true, "还是": true, "然后": true, "就是": true,
	"目前": true, "现在": true, "页面": true, "功能": true, "问题": true, "显示": true, "支持": true,
	"进行": true, "处理": true, "相关": true, "对应": true, "已经": true, "没有": true, "不是": true,
	"不要": true, "比如": true, "等等": true, "这里": true, "那里": true, "上面": true, "下面": true,
	"左边": true, "右边": true, "里面": true, "外面": true, "其中": true, "包括": true, "确认": true,
	"说明": true, "补充": true, "背景": true, "颜色": true, "变化": true, "序号": true, "名称": true,
	"文字": true, "标题": true, "按钮": true, "列表": true, "字段": true, "样式": true, "效果": true,
	"截图": true, "图片": true, "澄清": true, "长期": true, "记住": true, "回答": true, "问题点": true,
	"之前": true, "之后": true, "前面": true, "后面": true, "同时": true, "另外": true, "一个": true,
	"两个": true, "几个": true, "所有": true, "全部": true, "一下吧": true, "看一下": true, "改一下": true,
}

var englishStopwords = map[string]bool{
	"the": true, "and": true, "for": true, "with": true, "from": true, "this": true, "that": true,
	"have": true, "not": true, "are": true, "was": true, "but": true, "use": true, "add": true,
	"fix": true, "bug": true, "update": true, "change": true, "todo": true, "task": true,
	"page": true, "view": true, "true": true, "false": true, "null": true, "undefined": true,
	"http": true, "https": true, "com": true, "png": true, "jpg": true, "jpeg": true, "gif": true,
	"src": true, "div": true, "img": true, "css": true, "html": true, "json": true, "api": true,
	"new": true, "old": true, "get": true, "set": true, "put": true, "post": true, "delete": true,
}
