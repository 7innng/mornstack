package main

import (
	"context"
	"log/slog"
	"net/url"
	stdruntime "runtime"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/7innng/mornstack/internal/control"
	"github.com/7innng/mornstack/internal/model"
	"github.com/7innng/mornstack/internal/planner"
	"github.com/7innng/mornstack/internal/service"
	"github.com/7innng/mornstack/skills"
)

// DateContext provides the host's local today/tomorrow YYYY-MM-DD dates so the
// UI stays aligned with the backend's date resolution.
type DateContext struct {
	Today    string `json:"today"`
	Tomorrow string `json:"tomorrow"`
}

// App adapts service.Service for Wails v2 bindings and macOS desktop dialogs.
type App struct {
	mu       sync.RWMutex
	ctx      context.Context
	svc      *service.Service
	ctrl     *control.Server
	initErr  error
	winMu    sync.Mutex
	winReady bool
	winState windowState
}

func NewApp() *App {
	return &App{winState: defaultWindowState()}
}

func (a *App) DomReady(ctx context.Context) {
	a.restoreWindowState(ctx)
	a.winMu.Lock()
	a.winReady = true
	a.winMu.Unlock()
}

func (a *App) BeforeClose(_ context.Context) bool {
	a.SaveWindowState()
	return false
}

func (a *App) Startup(ctx context.Context) {
	a.mu.Lock()
	a.ctx = ctx
	a.mu.Unlock()

	svc, err := service.New(service.Options{
		Emit:   a.emit,
		Logger: slog.Default(),
	})

	a.mu.Lock()
	a.svc = svc
	a.initErr = err
	a.mu.Unlock()

	if err != nil {
		slog.Error("mornstack service startup failed", "error", err)
		return
	}
	ctrl, ctrlErr := control.Start(svc)
	if ctrlErr != nil {
		slog.Warn("mornstack local control server failed to start", "error", ctrlErr)
	} else {
		a.mu.Lock()
		a.ctrl = ctrl
		a.mu.Unlock()
	}
	a.startDesktopAccessory()
}

func (a *App) Shutdown(_ context.Context) {
	a.SaveWindowState()
	a.stopDesktopAccessory()

	a.mu.Lock()
	svc := a.svc
	ctrl := a.ctrl
	a.svc = nil
	a.ctrl = nil
	a.ctx = nil
	a.mu.Unlock()

	if ctrl != nil {
		if err := ctrl.Close(); err != nil {
			slog.Warn("mornstack control server close error", "error", err)
		}
	}
	if svc != nil {
		if err := svc.Close(); err != nil {
			slog.Warn("mornstack service close error", "error", err)
		}
	}
}

func (a *App) emit(topic string, payload any) {
	a.mu.RLock()
	ctx := a.ctx
	a.mu.RUnlock()
	if ctx != nil {
		runtime.EventsEmit(ctx, topic, payload)
	}
}

func (a *App) ready() (*service.Service, context.Context, error) {
	a.mu.RLock()
	svc, ctx, initErr := a.svc, a.ctx, a.initErr
	a.mu.RUnlock()
	if initErr != nil {
		return nil, nil, model.PublicError(initErr)
	}
	if svc == nil || ctx == nil {
		return nil, nil, model.NewError(model.Internal, "Mornstack is still starting up.")
	}
	return svc, ctx, nil
}

// --- Projects & Profiles ---

func (a *App) ListProjects() ([]model.Project, error) {
	svc, _, err := a.ready()
	if err != nil {
		return nil, err
	}
	projects, err := svc.ListProjects()
	if err != nil {
		return nil, err
	}
	if projects == nil {
		return []model.Project{}, nil
	}
	return projects, nil
}

func (a *App) CreateProject(input model.ProjectInput) (model.Project, error) {
	svc, _, err := a.ready()
	if err != nil {
		return model.Project{}, err
	}
	return svc.CreateProject(input)
}

func (a *App) UpdateProject(projectID string, input model.ProjectInput) (model.Project, error) {
	svc, _, err := a.ready()
	if err != nil {
		return model.Project{}, err
	}
	return svc.UpdateProject(projectID, input)
}

func (a *App) DeleteProject(projectID string) error {
	svc, _, err := a.ready()
	if err != nil {
		return err
	}
	return svc.DeleteProject(projectID)
}

func (a *App) GetProjectProfile(projectID string) (model.ProjectProfile, error) {
	svc, _, err := a.ready()
	if err != nil {
		return model.ProjectProfile{}, err
	}
	return svc.GetProjectProfile(projectID)
}

func (a *App) RefreshProjectProfile(projectID string) (model.ProjectProfile, error) {
	svc, ctx, err := a.ready()
	if err != nil {
		return model.ProjectProfile{}, err
	}
	return svc.RefreshProjectProfile(ctx, projectID)
}

func (a *App) UpdateProjectHints(projectID string, input model.ProjectHintsInput) (model.ProjectProfile, error) {
	svc, _, err := a.ready()
	if err != nil {
		return model.ProjectProfile{}, err
	}
	return svc.UpdateProjectHints(projectID, input)
}

func (a *App) UpdateProjectKnowledge(projectID string, knowledge []string) (model.ProjectProfile, error) {
	svc, _, err := a.ready()
	if err != nil {
		return model.ProjectProfile{}, err
	}
	return svc.UpdateProjectKnowledge(projectID, knowledge)
}

func (a *App) AppendProjectMemory(projectID, rule string) (model.ProjectProfile, error) {
	svc, _, err := a.ready()
	if err != nil {
		return model.ProjectProfile{}, err
	}
	return svc.AppendProjectMemory(projectID, rule)
}

// --- Todos, Routing & Media ---

func (a *App) ListTodos(projectID, targetDate string) ([]model.TodoItem, error) {
	svc, _, err := a.ready()
	if err != nil {
		return nil, err
	}
	items, err := svc.ListTodos(projectID, targetDate)
	if err != nil {
		return nil, err
	}
	if items == nil {
		return []model.TodoItem{}, nil
	}
	return items, nil
}

func (a *App) ListTodosByDate(targetDate, projectID string) ([]model.TodoItem, error) {
	svc, _, err := a.ready()
	if err != nil {
		return nil, err
	}
	items, err := svc.ListTodosByDate(targetDate, projectID)
	if err != nil {
		return nil, err
	}
	if items == nil {
		return []model.TodoItem{}, nil
	}
	return items, nil
}

func (a *App) ListNeedsConfirmationTodos() ([]model.TodoItem, error) {
	svc, _, err := a.ready()
	if err != nil {
		return nil, err
	}
	items, err := svc.ListNeedsConfirmationTodos()
	if err != nil {
		return nil, err
	}
	if items == nil {
		return []model.TodoItem{}, nil
	}
	return items, nil
}

func (a *App) AddTodo(input model.AddTodoInput) (model.TodoItem, error) {
	svc, _, err := a.ready()
	if err != nil {
		return model.TodoItem{}, err
	}
	return svc.AddTodo(input)
}

func (a *App) UpdateTodo(todoID string, input model.UpdateTodoInput) (model.TodoItem, error) {
	svc, _, err := a.ready()
	if err != nil {
		return model.TodoItem{}, err
	}
	return svc.UpdateTodo(todoID, input)
}

func (a *App) DeleteTodo(todoID string) error {
	svc, _, err := a.ready()
	if err != nil {
		return err
	}
	return svc.DeleteTodo(todoID)
}

func (a *App) MoveTodoDate(todoID string, input model.MoveTodoInput) (model.TodoItem, error) {
	svc, _, err := a.ready()
	if err != nil {
		return model.TodoItem{}, err
	}
	return svc.MoveTodoDate(todoID, input)
}

func (a *App) AssignTodoProject(todoID, projectID, addAliasHint string) (model.TodoItem, error) {
	svc, _, err := a.ready()
	if err != nil {
		return model.TodoItem{}, err
	}
	return svc.AssignTodoProject(todoID, projectID, addAliasHint)
}

func (a *App) RetryRouteTodo(todoID string) (model.TodoItem, error) {
	svc, _, err := a.ready()
	if err != nil {
		return model.TodoItem{}, err
	}
	return svc.RetryRouteTodo(todoID)
}

func (a *App) GetImage(imageID string) (model.ImageData, error) {
	svc, _, err := a.ready()
	if err != nil {
		return model.ImageData{}, err
	}
	return svc.GetImage(imageID)
}

// --- Planning ---

func (a *App) RunBatchPlan(projectID, targetDate string) (model.PlanRun, error) {
	svc, ctx, err := a.ready()
	if err != nil {
		return model.PlanRun{}, err
	}
	return svc.RunBatchPlan(ctx, projectID, targetDate)
}

func (a *App) ReplanBatch(projectID, targetDate string, includeCarried bool) (model.PlanRun, error) {
	svc, ctx, err := a.ready()
	if err != nil {
		return model.PlanRun{}, err
	}
	return svc.ReplanBatch(ctx, projectID, targetDate, includeCarried)
}

func (a *App) CancelRun(runID string) error {
	svc, _, err := a.ready()
	if err != nil {
		return err
	}
	return svc.CancelRun(runID)
}

func (a *App) GetLatestBatch(projectID, targetDate string) (*model.Batch, error) {
	svc, _, err := a.ready()
	if err != nil {
		return nil, err
	}
	return svc.GetLatestBatch(projectID, targetDate)
}

func (a *App) ListBatchesByDate(targetDate string) ([]model.Batch, error) {
	svc, _, err := a.ready()
	if err != nil {
		return nil, err
	}
	batches, err := svc.ListBatchesByDate(targetDate)
	if err != nil {
		return nil, err
	}
	if batches == nil {
		return []model.Batch{}, nil
	}
	return batches, nil
}

func (a *App) SetProjectPRMode(projectID string, enabled bool) (model.Project, error) {
	svc, _, err := a.ready()
	if err != nil {
		return model.Project{}, err
	}
	return svc.SetProjectPRMode(projectID, enabled)
}

func (a *App) SetTaskDone(taskID string, done bool) (model.Task, error) {
	svc, _, err := a.ready()
	if err != nil {
		return model.Task{}, err
	}
	return svc.SetTaskDone(taskID, done)
}

func (a *App) UpdateTaskCompletionMeta(taskID, prNumber, prURL, note string) (model.Batch, error) {
	svc, _, err := a.ready()
	if err != nil {
		return model.Batch{}, err
	}
	batch, _, err := svc.UpdateTaskCompletionMeta(taskID, prNumber, prURL, note)
	return batch, err
}

func (a *App) GetControlStatus() model.ControlStatus {
	a.mu.RLock()
	ctrl := a.ctrl
	a.mu.RUnlock()
	return ctrl.Status()
}

func (a *App) InstallAISkill(target string) (model.SkillInstallResult, error) {
	return skills.Install(target)
}

func (a *App) GetAISkillInstallPrompt() (string, error) {
	svc, _, err := a.ready()
	if err != nil {
		return "", err
	}
	return skills.BuildUniversalInstallPrompt(svc.DataDir())
}

func (a *App) DeleteTask(taskID string) (model.Batch, error) {
	svc, _, err := a.ready()
	if err != nil {
		return model.Batch{}, err
	}
	return svc.DeleteTask(taskID)
}

func (a *App) AnswerQuestion(questionID string, input model.AnswerQuestionInput) (model.Batch, error) {
	svc, _, err := a.ready()
	if err != nil {
		return model.Batch{}, err
	}
	return svc.AnswerQuestion(questionID, input)
}

func (a *App) DismissQuestion(questionID string) (model.Batch, error) {
	svc, _, err := a.ready()
	if err != nil {
		return model.Batch{}, err
	}
	return svc.DismissQuestion(questionID)
}

func (a *App) AdjustTasks(input model.AddTodoInput) (model.AdjustTasksResult, error) {
	svc, ctx, err := a.ready()
	if err != nil {
		return model.AdjustTasksResult{}, err
	}
	return svc.AdjustTasks(ctx, input)
}

func (a *App) AskTaskQuestion(input model.AskTaskInput) (model.Batch, error) {
	svc, ctx, err := a.ready()
	if err != nil {
		return model.Batch{}, err
	}
	return svc.AskTaskQuestion(ctx, input)
}

func (a *App) DeferTaskToDate(taskID string, input model.MoveTodoInput) (model.TodoItem, error) {
	svc, _, err := a.ready()
	if err != nil {
		return model.TodoItem{}, err
	}
	return svc.DeferTaskToDate(taskID, input)
}

func (a *App) DeferTaskToPlan(taskID string, input model.MoveTodoInput) (model.Batch, error) {
	svc, _, err := a.ready()
	if err != nil {
		return model.Batch{}, err
	}
	return svc.DeferTaskToPlan(taskID, input)
}

func (a *App) ListRecentRuns(projectID string) ([]model.PlanRun, error) {
	svc, _, err := a.ready()
	if err != nil {
		return nil, err
	}
	runs, err := svc.ListRecentRuns(projectID)
	if err != nil {
		return nil, err
	}
	if runs == nil {
		return []model.PlanRun{}, nil
	}
	return runs, nil
}

// --- Background Queue ---

func (a *App) GetQueueSnapshot() (model.QueueSnapshot, error) {
	svc, _, err := a.ready()
	if err != nil {
		return model.QueueSnapshot{}, err
	}
	snap, err := svc.GetQueueSnapshot()
	if err != nil {
		return model.QueueSnapshot{}, err
	}
	if snap.Items == nil {
		snap.Items = []model.QueueItem{}
	}
	return snap, nil
}

func (a *App) RunQueueItemNow(itemID string) (model.QueueSnapshot, error) {
	svc, ctx, err := a.ready()
	if err != nil {
		return model.QueueSnapshot{}, err
	}
	snap, err := svc.RunQueueItemNow(ctx, itemID)
	if err != nil {
		return model.QueueSnapshot{}, err
	}
	if snap.Items == nil {
		snap.Items = []model.QueueItem{}
	}
	return snap, nil
}

func (a *App) CancelQueueItem(itemID string) (model.QueueSnapshot, error) {
	svc, _, err := a.ready()
	if err != nil {
		return model.QueueSnapshot{}, err
	}
	snap, err := svc.CancelQueueItem(itemID)
	if err != nil {
		return model.QueueSnapshot{}, err
	}
	if snap.Items == nil {
		snap.Items = []model.QueueItem{}
	}
	return snap, nil
}

// --- Settings & Runtime ---

func (a *App) GetSettings() (model.Settings, error) {
	svc, _, err := a.ready()
	if err != nil {
		return model.Settings{}, err
	}
	return svc.GetSettings()
}

func (a *App) UpdateSettings(input model.SettingsInput) (model.Settings, error) {
	svc, _, err := a.ready()
	if err != nil {
		return model.Settings{}, err
	}
	return svc.UpdateSettings(input)
}

func (a *App) DetectCodexRuntime() (model.Runtime, error) {
	svc, _, err := a.ready()
	if err != nil {
		return model.Runtime{}, err
	}
	return svc.DetectCodexRuntime()
}

func (a *App) DetectMagpie() (model.Gateway, error) {
	svc, _, err := a.ready()
	if err != nil {
		return model.Gateway{}, err
	}
	return svc.DetectMagpie()
}

func (a *App) GetCodexAuthStatus() (model.AuthStatus, error) {
	svc, _, err := a.ready()
	if err != nil {
		return model.AuthStatus{}, err
	}
	return svc.GetCodexAuthStatus()
}

func (a *App) ListDirectModels() ([]model.ModelOption, error) {
	svc, _, err := a.ready()
	if err != nil {
		return nil, err
	}
	models, err := svc.ListDirectModels()
	if err != nil {
		return nil, err
	}
	if models == nil {
		return []model.ModelOption{}, nil
	}
	return models, nil
}

func (a *App) StartCodexLogin() (model.LoginStatus, error) {
	svc, ctx, err := a.ready()
	if err != nil {
		return model.LoginStatus{}, err
	}
	return svc.StartCodexLogin(ctx)
}

func (a *App) TestPlannerConnection() (model.Runtime, error) {
	svc, ctx, err := a.ready()
	if err != nil {
		return model.Runtime{}, err
	}
	return svc.TestPlannerConnection(ctx)
}

func (a *App) GetStorageStats(retentionDays int) (model.StorageStats, error) {
	svc, _, err := a.ready()
	if err != nil {
		return model.StorageStats{}, err
	}
	return svc.GetStorageStats(retentionDays)
}

func (a *App) CleanupHistory(retentionDays int) (model.CleanupResult, error) {
	svc, _, err := a.ready()
	if err != nil {
		return model.CleanupResult{}, err
	}
	return svc.CleanupHistory(retentionDays)
}

// --- Desktop Helpers ---

func (a *App) GetDateContext() DateContext {
	now := time.Now()
	return DateContext{
		Today:    now.Format(model.DateLayout),
		Tomorrow: now.AddDate(0, 0, 1).Format(model.DateLayout),
	}
}

func (a *App) ToggleQuickCapture() {
	a.toggleQuickCapturePanel()
}

func (a *App) PickProjectDirectory() (string, error) {
	_, ctx, err := a.ready()
	if err != nil {
		return "", err
	}
	path, err := runtime.OpenDirectoryDialog(ctx, runtime.OpenDialogOptions{
		Title:                "选择项目目录",
		CanCreateDirectories: false,
	})
	if err != nil {
		return "", model.PublicError(err)
	}
	return path, nil
}

func (a *App) PickCodexExecutable() (string, error) {
	_, ctx, err := a.ready()
	if err != nil {
		return "", err
	}
	opts := runtime.OpenDialogOptions{
		Title:           "选择 Codex 可执行文件",
		ShowHiddenFiles: true,
	}
	if stdruntime.GOOS == "windows" {
		opts.Filters = []runtime.FileFilter{
			{DisplayName: "可执行文件 (*.exe; *.cmd; *.bat)", Pattern: "*.exe;*.cmd;*.bat"},
			{DisplayName: "所有文件 (*.*)", Pattern: "*.*"},
		}
	}
	path, err := runtime.OpenFileDialog(ctx, opts)
	if err != nil {
		return "", model.PublicError(err)
	}
	return path, nil
}

func (a *App) PickImageFiles() ([]string, error) {
	_, ctx, err := a.ready()
	if err != nil {
		return nil, err
	}
	paths, err := runtime.OpenMultipleFilesDialog(ctx, runtime.OpenDialogOptions{
		Title: "选择截图",
		Filters: []runtime.FileFilter{
			{
				DisplayName: "图片 (PNG, JPEG, GIF)",
				Pattern:     "*.png;*.jpg;*.jpeg;*.gif",
			},
		},
	})
	if err != nil {
		return nil, model.PublicError(err)
	}
	if paths == nil {
		return []string{}, nil
	}
	return paths, nil
}

func (a *App) OpenExternalURL(rawURL string) error {
	_, ctx, err := a.ready()
	if err != nil {
		return err
	}
	trimmed := strings.TrimSpace(rawURL)
	parsed, err := url.Parse(trimmed)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return model.NewError(model.InvalidInput, "Only http and https URLs can be opened.")
	}
	runtime.BrowserOpenURL(ctx, trimmed)
	return nil
}

func (a *App) CheckConnection(id string, input model.SettingsInput) (model.Runtime, error) {
	svc, ctx, err := a.ready()
	if err != nil {
		return model.Runtime{}, err
	}
	return svc.CheckConnection(ctx, id, input)
}
func (a *App) CancelConnectionCheck(id string) error {
	svc, _, err := a.ready()
	if err != nil {
		return err
	}
	svc.CancelConnectionCheck(id)
	return nil
}

func (a *App) DetectLocalProxy() string {
	return planner.DetectLocalProxy(context.Background())
}

func (a *App) ListActiveRuns() ([]model.PlanRun, error) {
	svc, _, err := a.ready()
	if err != nil {
		return nil, err
	}
	return svc.ListActiveRuns()
}
