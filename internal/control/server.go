// Package control provides a localhost-only authenticated HTTP API so external
// AI Skills and CLIs can read Mornstack tasks/sources and mark tasks done with
// live UI updates and PR-mode enforcement.
package control

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/7innng/mornstack/internal/model"
	"github.com/7innng/mornstack/internal/service"
)

const ControlFileName = "control.json"

type Discovery struct {
	Version int    `json:"version"`
	PID     int    `json:"pid"`
	URL     string `json:"url"`
	Token   string `json:"token"`
}

type Server struct {
	svc         *service.Service
	token       string
	url         string
	controlFile string
	ln          net.Listener
	srv         *http.Server
	closeOnce   sync.Once
}

func Start(svc *service.Service) (*Server, error) {
	if svc == nil {
		return nil, errors.New("service is required")
	}
	var rawToken [32]byte
	if _, err := rand.Read(rawToken[:]); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(rawToken[:])

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	addr := ln.Addr().String()
	s := &Server{
		svc:         svc,
		token:       token,
		url:         "http://" + addr,
		controlFile: filepath.Join(svc.DataDir(), ControlFileName),
		ln:          ln,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/health", s.auth(s.handleHealth))
	mux.HandleFunc("GET /v1/projects", s.auth(s.handleProjects))
	mux.HandleFunc("GET /v1/tasks", s.auth(s.handleListTasks))
	mux.HandleFunc("GET /v1/tasks/by-number", s.auth(s.handleGetTaskByNumber))
	mux.HandleFunc("GET /v1/sources", s.auth(s.handleListSources))
	mux.HandleFunc("POST /v1/tasks/complete", s.auth(s.handleCompleteTask))
	mux.HandleFunc("POST /v1/projects/pr-mode", s.auth(s.handleSetPRMode))
	mux.HandleFunc("POST /v1/todos", s.auth(s.handleCaptureTodo))

	s.srv = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	if err := s.writeDiscovery(); err != nil {
		_ = ln.Close()
		return nil, err
	}
	go func() {
		_ = s.srv.Serve(ln)
	}()
	return s, nil
}

func (s *Server) URL() string         { return s.url }
func (s *Server) ControlFile() string { return s.controlFile }
func (s *Server) Token() string       { return s.token }

func (s *Server) Status() model.ControlStatus {
	if s == nil {
		return model.ControlStatus{}
	}
	return model.ControlStatus{
		Running:     true,
		URL:         s.url,
		ControlFile: s.controlFile,
	}
}

func (s *Server) Close() error {
	var closeErr error
	s.closeOnce.Do(func() {
		_ = os.Remove(s.controlFile)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		closeErr = s.srv.Shutdown(ctx)
	})
	return closeErr
}

func (s *Server) writeDiscovery() error {
	payload, err := json.MarshalIndent(Discovery{
		Version: 1,
		PID:     os.Getpid(),
		URL:     s.url,
		Token:   s.token,
	}, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.controlFile + ".tmp"
	if err := os.WriteFile(tmp, payload, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, s.controlFile)
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if got == "" || len(got) != len(s.token) || subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) != 1 {
			writeError(w, http.StatusUnauthorized, model.NewError(model.InvalidInput, "Unauthorized control request."))
			return
		}
		next(w, r)
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	pub := model.PublicError(err)
	if status == 0 {
		switch pub.Code {
		case model.InvalidInput:
			status = http.StatusBadRequest
		case model.NotFound:
			status = http.StatusNotFound
		case model.Conflict:
			status = http.StatusConflict
		case model.PRRequired:
			status = http.StatusUnprocessableEntity
		default:
			status = http.StatusInternalServerError
		}
	}
	writeJSON(w, status, pub)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"pid":     os.Getpid(),
		"dataDir": s.svc.DataDir(),
	})
}

type ProjectsResponse struct {
	Projects       []model.Project `json:"projects"`
	MatchedProject *model.Project  `json:"matchedProject,omitempty"`
}

func (s *Server) handleProjects(w http.ResponseWriter, r *http.Request) {
	projects, err := s.svc.ListProjects()
	if err != nil {
		writeError(w, 0, err)
		return
	}
	res := ProjectsResponse{Projects: projects}
	if cwd := strings.TrimSpace(r.URL.Query().Get("cwd")); cwd != "" {
		if matched := matchProjectByPath(projects, cwd); matched != nil {
			res.MatchedProject = matched
		}
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) resolveProject(projectQuery, cwd string) (model.Project, error) {
	projects, err := s.svc.ListProjects()
	if err != nil {
		return model.Project{}, err
	}
	if len(projects) == 0 {
		return model.Project{}, model.NewError(model.NotFound, "Mornstack 中还没有添加任何项目。")
	}
	q := strings.TrimSpace(projectQuery)
	if q != "" {
		for _, p := range projects {
			if p.ID == q {
				return p, nil
			}
		}
		for _, p := range projects {
			if strings.EqualFold(p.Name, q) {
				return p, nil
			}
		}
		if matched := matchProjectByPath(projects, q); matched != nil {
			return *matched, nil
		}
		names := make([]string, 0, len(projects))
		for _, p := range projects {
			names = append(names, p.Name)
		}
		return model.Project{}, model.NewError(model.NotFound, fmt.Sprintf("未找到项目 %q。可用项目：%s", q, strings.Join(names, "、")))
	}
	if strings.TrimSpace(cwd) != "" {
		if matched := matchProjectByPath(projects, cwd); matched != nil {
			return *matched, nil
		}
	}
	if len(projects) == 1 {
		return projects[0], nil
	}
	names := make([]string, 0, len(projects))
	for _, p := range projects {
		names = append(names, p.Name)
	}
	return model.Project{}, model.NewError(model.NotFound, fmt.Sprintf("当前目录未匹配到已登记项目，请用 --project 指定：%s", strings.Join(names, "、")))
}

func normalizePathForMatch(p string) string {
	clean, err := filepath.Abs(strings.TrimSpace(p))
	if err != nil {
		clean = filepath.Clean(strings.TrimSpace(p))
	}
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		clean = resolved
	}
	clean = filepath.Clean(clean)
	if runtime.GOOS == "windows" {
		clean = strings.ToLower(clean)
	}
	return clean
}

func matchProjectByPath(projects []model.Project, cwd string) *model.Project {
	target := normalizePathForMatch(cwd)
	if target == "" {
		return nil
	}
	var best *model.Project
	bestLen := -1
	sep := string(filepath.Separator)
	for i := range projects {
		root := normalizePathForMatch(projects[i].Path)
		if root == "" {
			continue
		}
		if target == root || strings.HasPrefix(target, root+sep) {
			if len(root) > bestLen {
				bestLen = len(root)
				p := projects[i]
				best = &p
			}
		}
	}
	return best
}

type TaskSummary struct {
	Number            int                    `json:"number"`
	ID                string                 `json:"id"`
	TargetDate        string                 `json:"targetDate"`
	Title             string                 `json:"title"`
	Done              bool                   `json:"done"`
	Blocked           bool                   `json:"blocked"`
	DependencyNumbers []int                  `json:"dependencyNumbers,omitempty"`
	RelatedTasks      []model.RelatedTaskRef `json:"relatedTasks,omitempty"`
	PRNumber          string                 `json:"prNumber,omitempty"`
	PRURL             string                 `json:"prUrl,omitempty"`
	CompletionNote    string                 `json:"completionNote,omitempty"`
	CompletedBy       string                 `json:"completedBy,omitempty"`
	CarriedFrom       string                 `json:"carriedFrom,omitempty"`
	SourceCount       int                    `json:"sourceCount"`
	ImageCount        int                    `json:"imageCount"`
}

type ListTasksResponse struct {
	Project  model.Project `json:"project"`
	Date     string        `json:"date"`
	Today    string        `json:"today"`
	Tomorrow string        `json:"tomorrow"`
	Tasks    []TaskSummary `json:"tasks"`
}

func resolveDateQuery(raw string, now time.Time) (string, bool, error) {
	q := strings.TrimSpace(strings.ToLower(raw))
	switch q {
	case "", "today":
		return now.Format(model.DateLayout), false, nil
	case "tomorrow":
		return now.AddDate(0, 0, 1).Format(model.DateLayout), false, nil
	case "yesterday":
		return now.AddDate(0, 0, -1).Format(model.DateLayout), false, nil
	case "all":
		return "all", true, nil
	default:
		if err := model.CheckDate(q); err != nil {
			return "", false, err
		}
		return q, false, nil
	}
}

func (s *Server) handleListTasks(w http.ResponseWriter, r *http.Request) {
	project, err := s.resolveProject(r.URL.Query().Get("project"), r.URL.Query().Get("cwd"))
	if err != nil {
		writeError(w, 0, err)
		return
	}
	now := s.svc.Now()
	dateStr, isAll, err := resolveDateQuery(r.URL.Query().Get("date"), now)
	if err != nil {
		writeError(w, 0, err)
		return
	}
	statusFilter := strings.TrimSpace(strings.ToLower(r.URL.Query().Get("status")))
	if statusFilter == "" {
		statusFilter = "all"
	}

	var batches []model.Batch
	if isAll {
		batches, err = s.svc.ListProjectBatches(project.ID)
		if err != nil {
			writeError(w, 0, err)
			return
		}
	} else {
		b, err := s.svc.GetLatestBatch(project.ID, dateStr)
		if err != nil {
			writeError(w, 0, err)
			return
		}
		if b != nil {
			batches = []model.Batch{*b}
		}
	}

	out := make([]TaskSummary, 0)
	for _, b := range batches {
		numByID := taskNumberMap(b.Plan.Tasks)
		for _, t := range orderedBatchTasks(b) {
			if statusFilter == "open" && t.Done {
				continue
			}
			if statusFilter == "done" && !t.Done {
				continue
			}
			depNums := make([]int, 0, len(t.DependencyIDs))
			for _, dep := range t.DependencyIDs {
				if n := numByID[dep]; n > 0 {
					depNums = append(depNums, n)
				}
			}
			out = append(out, TaskSummary{
				Number:            numByID[t.ID],
				ID:                t.ID,
				TargetDate:        b.TargetDate,
				Title:             t.Title,
				Done:              t.Done,
				Blocked:           t.Blocked,
				DependencyNumbers: depNums,
				RelatedTasks:      t.RelatedTasks,
				PRNumber:          t.PRNumber,
				PRURL:             t.PRURL,
				CompletionNote:    t.CompletionNote,
				CompletedBy:       t.CompletedBy,
				CarriedFrom:       t.CarriedFrom,
				SourceCount:       len(t.SourceIDs),
				ImageCount:        len(t.ImageIDs),
			})
		}
	}

	writeJSON(w, http.StatusOK, ListTasksResponse{
		Project:  project,
		Date:     dateStr,
		Today:    now.Format(model.DateLayout),
		Tomorrow: now.AddDate(0, 0, 1).Format(model.DateLayout),
		Tasks:    out,
	})
}

type ImageFileRef struct {
	ID        string `json:"id"`
	MIMEType  string `json:"mimeType"`
	SizeBytes int64  `json:"sizeBytes"`
	Path      string `json:"path,omitempty"`
}

type SourceTodoDetail struct {
	ID          string         `json:"id"`
	TargetDate  string         `json:"targetDate"`
	Text        string         `json:"text"`
	CreatedAt   time.Time      `json:"createdAt"`
	Images      []ImageFileRef `json:"images,omitempty"`
	TaskNumbers []int          `json:"taskNumbers,omitempty"`
}

type DependencyRef struct {
	Number  int    `json:"number"`
	ID      string `json:"id"`
	Title   string `json:"title"`
	Done    bool   `json:"done"`
	Blocked bool   `json:"blocked"`
}

type TaskDetailResponse struct {
	Project           model.Project      `json:"project"`
	TargetDate        string             `json:"targetDate"`
	Task              model.Task         `json:"task"`
	DependencyNumbers []int              `json:"dependencyNumbers,omitempty"`
	Dependencies      []DependencyRef    `json:"dependencies,omitempty"`
	Sources           []SourceTodoDetail `json:"sources,omitempty"`
	TaskImages        []ImageFileRef     `json:"taskImages,omitempty"`
	Questions         []model.Question   `json:"questions,omitempty"`
}

func (s *Server) handleGetTaskByNumber(w http.ResponseWriter, r *http.Request) {
	project, err := s.resolveProject(r.URL.Query().Get("project"), r.URL.Query().Get("cwd"))
	if err != nil {
		writeError(w, 0, err)
		return
	}
	rawNum := strings.TrimPrefix(strings.TrimSpace(r.URL.Query().Get("number")), "#")
	num, err := strconv.Atoi(rawNum)
	if err != nil || num <= 0 {
		writeError(w, http.StatusBadRequest, model.NewError(model.InvalidInput, "请提供有效的任务编号（正整数）。"))
		return
	}
	batch, task, err := s.svc.FindTaskByNumber(project.ID, num)
	if err != nil {
		writeError(w, 0, err)
		return
	}
	numByID := taskNumberMap(batch.Plan.Tasks)
	taskByID := make(map[string]model.Task, len(batch.Plan.Tasks))
	for _, t := range batch.Plan.Tasks {
		taskByID[t.ID] = t
	}
	depNums := make([]int, 0, len(task.DependencyIDs))
	deps := make([]DependencyRef, 0, len(task.DependencyIDs))
	for _, depID := range task.DependencyIDs {
		if dt, ok := taskByID[depID]; ok {
			dn := numByID[depID]
			depNums = append(depNums, dn)
			deps = append(deps, DependencyRef{
				Number: dn, ID: dt.ID, Title: dt.Title, Done: dt.Done, Blocked: dt.Blocked,
			})
		}
	}

	rawSources, err := s.svc.GetTodosByIDs(task.SourceIDs)
	if err != nil {
		writeError(w, 0, err)
		return
	}
	sources := make([]SourceTodoDetail, 0, len(rawSources))
	for _, src := range rawSources {
		sources = append(sources, SourceTodoDetail{
			ID:         src.ID,
			TargetDate: src.TargetDate,
			Text:       src.Text,
			CreatedAt:  src.CreatedAt,
			Images:     s.resolveImageRefs(src.Images),
		})
	}

	srcImgByID := make(map[string]model.Image, len(batch.SourceImages))
	for _, im := range batch.SourceImages {
		srcImgByID[im.ID] = im
	}
	taskImgs := make([]model.Image, 0, len(task.ImageIDs))
	for _, id := range task.ImageIDs {
		if im, ok := srcImgByID[id]; ok {
			taskImgs = append(taskImgs, im)
		}
	}

	var questions []model.Question
	for _, q := range batch.Plan.Questions {
		if slices.Contains(q.BlockedTaskIDs, task.ID) {
			questions = append(questions, q)
		}
	}

	writeJSON(w, http.StatusOK, TaskDetailResponse{
		Project:           project,
		TargetDate:        batch.TargetDate,
		Task:              task,
		DependencyNumbers: depNums,
		Dependencies:      deps,
		Sources:           sources,
		TaskImages:        s.resolveImageRefs(taskImgs),
		Questions:         questions,
	})
}

type ListSourcesResponse struct {
	Project model.Project      `json:"project"`
	Date    string             `json:"date"`
	Sources []SourceTodoDetail `json:"sources"`
}

func (s *Server) handleListSources(w http.ResponseWriter, r *http.Request) {
	project, err := s.resolveProject(r.URL.Query().Get("project"), r.URL.Query().Get("cwd"))
	if err != nil {
		writeError(w, 0, err)
		return
	}
	dateStr, isAll, err := resolveDateQuery(r.URL.Query().Get("date"), s.svc.Now())
	if err != nil {
		writeError(w, 0, err)
		return
	}
	if isAll {
		dateStr = s.svc.Now().Format(model.DateLayout)
	}
	todos, err := s.svc.ListTodos(project.ID, dateStr)
	if err != nil {
		writeError(w, 0, err)
		return
	}
	linkedNumbers := make(map[string][]int)
	if batch, err := s.svc.GetLatestBatch(project.ID, dateStr); err == nil && batch != nil {
		numByID := taskNumberMap(batch.Plan.Tasks)
		for _, t := range batch.Plan.Tasks {
			n := numByID[t.ID]
			for _, sid := range t.SourceIDs {
				if !slices.Contains(linkedNumbers[sid], n) {
					linkedNumbers[sid] = append(linkedNumbers[sid], n)
				}
			}
		}
	}
	sources := make([]SourceTodoDetail, 0, len(todos))
	for _, td := range todos {
		nums := linkedNumbers[td.ID]
		slices.Sort(nums)
		sources = append(sources, SourceTodoDetail{
			ID:          td.ID,
			TargetDate:  td.TargetDate,
			Text:        td.Text,
			CreatedAt:   td.CreatedAt,
			Images:      s.resolveImageRefs(td.Images),
			TaskNumbers: nums,
		})
	}
	writeJSON(w, http.StatusOK, ListSourcesResponse{
		Project: project,
		Date:    dateStr,
		Sources: sources,
	})
}

type CompleteTaskRequest struct {
	Project     string `json:"project"`
	Cwd         string `json:"cwd"`
	Number      int    `json:"number"`
	TaskID      string `json:"taskId"`
	Done        *bool  `json:"done"`
	PRNumber    string `json:"prNumber"`
	PRURL       string `json:"prUrl"`
	Note        string `json:"note"`
	CompletedBy string `json:"completedBy"`
}

type CompleteTaskResponse struct {
	Project    model.Project `json:"project"`
	TargetDate string        `json:"targetDate"`
	Task       model.Task    `json:"task"`
}

func (s *Server) handleCompleteTask(w http.ResponseWriter, r *http.Request) {
	var body CompleteTaskRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, model.NewError(model.InvalidInput, "请求 JSON 格式无效。"))
		return
	}
	done := true
	if body.Done != nil {
		done = *body.Done
	}
	completedBy := strings.TrimSpace(body.CompletedBy)
	if completedBy == "" {
		completedBy = "ai"
	}
	input := model.CompleteTaskInput{
		Done:           done,
		PRNumber:       body.PRNumber,
		PRURL:          body.PRURL,
		CompletionNote: body.Note,
		CompletedBy:    completedBy,
		EnforcePRMode:  true,
	}

	var (
		project model.Project
		batch   model.Batch
		task    model.Task
		err     error
	)
	if strings.TrimSpace(body.TaskID) != "" {
		batch, task, err = s.svc.CompleteTask(strings.TrimSpace(body.TaskID), input)
		if err == nil {
			project, _ = s.resolveProject(batch.ProjectID, "")
		}
	} else {
		project, err = s.resolveProject(body.Project, body.Cwd)
		if err == nil {
			batch, task, err = s.svc.CompleteTaskByNumber(project.ID, body.Number, input)
		}
	}
	if err != nil {
		writeError(w, 0, err)
		return
	}
	writeJSON(w, http.StatusOK, CompleteTaskResponse{
		Project:    project,
		TargetDate: batch.TargetDate,
		Task:       task,
	})
}

type SetPRModeRequest struct {
	Project string `json:"project"`
	Cwd     string `json:"cwd"`
	Enabled bool   `json:"enabled"`
}

func (s *Server) handleSetPRMode(w http.ResponseWriter, r *http.Request) {
	var body SetPRModeRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, model.NewError(model.InvalidInput, "请求 JSON 格式无效。"))
		return
	}
	project, err := s.resolveProject(body.Project, body.Cwd)
	if err != nil {
		writeError(w, 0, err)
		return
	}
	updated, err := s.svc.SetProjectPRMode(project.ID, body.Enabled)
	if err != nil {
		writeError(w, 0, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"project": updated})
}

type CaptureTodoRequest struct {
	Project    string `json:"project"`
	Cwd        string `json:"cwd"`
	Date       string `json:"date"`
	DateChoice string `json:"dateChoice"`
	Text       string `json:"text"`
}

func (s *Server) handleCaptureTodo(w http.ResponseWriter, r *http.Request) {
	var body CaptureTodoRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, model.NewError(model.InvalidInput, "请求 JSON 格式无效。"))
		return
	}
	project, err := s.resolveProject(body.Project, body.Cwd)
	if err != nil {
		writeError(w, 0, err)
		return
	}
	dateChoice := model.DateChoice(strings.TrimSpace(body.DateChoice))
	targetDate := strings.TrimSpace(body.Date)
	if targetDate == "today" || targetDate == "tomorrow" {
		dateChoice = model.DateChoice(targetDate)
		targetDate = ""
	}
	if targetDate == "" && dateChoice == "" {
		dateChoice = model.Today
	}
	todo, err := s.svc.AddTodo(model.AddTodoInput{
		ProjectID:  project.ID,
		TargetDate: targetDate,
		DateChoice: dateChoice,
		Text:       body.Text,
	})
	if err != nil {
		writeError(w, 0, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"project": project, "todo": todo})
}

func (s *Server) resolveImageRefs(images []model.Image) []ImageFileRef {
	if len(images) == 0 {
		return nil
	}
	out := make([]ImageFileRef, 0, len(images))
	for _, im := range images {
		ref := ImageFileRef{ID: im.ID, MIMEType: im.MIMEType, SizeBytes: im.SizeBytes}
		if p, err := s.svc.ImageFilePath(im); err == nil {
			if info, statErr := os.Stat(p); statErr == nil && info.Mode().IsRegular() {
				ref.Path = p
			}
		}
		out = append(out, ref)
	}
	return out
}

func taskNumberMap(tasks []model.Task) map[string]int {
	out := make(map[string]int, len(tasks))
	used := make(map[int]bool, len(tasks))
	for _, t := range tasks {
		if t.Number > 0 {
			out[t.ID] = t.Number
			used[t.Number] = true
		}
	}
	next := 1
	for _, t := range tasks {
		if out[t.ID] > 0 {
			continue
		}
		for used[next] {
			next++
		}
		out[t.ID] = next
		used[next] = true
		next++
	}
	return out
}

func orderedBatchTasks(b model.Batch) []model.Task {
	all := b.Plan.Tasks
	byID := make(map[string]model.Task, len(all))
	for _, t := range all {
		byID[t.ID] = t
	}
	ready := make([]model.Task, 0)
	seen := make(map[string]bool)
	for _, id := range b.ReadyTaskIDs {
		if t, ok := byID[id]; ok && !t.Done && !t.Blocked && !seen[id] {
			ready = append(ready, t)
			seen[id] = true
		}
	}
	for _, t := range all {
		if !t.Done && !t.Blocked && !seen[t.ID] {
			ready = append(ready, t)
			seen[t.ID] = true
		}
	}
	blocked := make([]model.Task, 0)
	type doneEntry struct {
		task model.Task
		idx  int
	}
	doneList := make([]doneEntry, 0)
	for idx, t := range all {
		if t.Done {
			doneList = append(doneList, doneEntry{task: t, idx: idx})
		} else if t.Blocked {
			blocked = append(blocked, t)
		}
	}
	slices.SortFunc(doneList, func(a, b doneEntry) int {
		ao, bo := a.task.DoneOrder, b.task.DoneOrder
		if ao == 0 && bo == 0 {
			return a.idx - b.idx
		}
		if ao == 0 {
			return -1
		}
		if bo == 0 {
			return 1
		}
		if ao != bo {
			return ao - bo
		}
		return a.idx - b.idx
	})
	ordered := make([]model.Task, 0, len(all))
	ordered = append(ordered, ready...)
	ordered = append(ordered, blocked...)
	for _, d := range doneList {
		ordered = append(ordered, d.task)
	}
	return ordered
}
