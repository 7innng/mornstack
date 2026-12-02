// Package model defines the desktop backend's wire types.
package model

import (
	"errors"
	"time"
)

type Code string

const (
	InvalidInput       Code = "invalid_input"
	NotFound           Code = "not_found"
	Conflict           Code = "conflict"
	ConsentRequired    Code = "consent_required"
	NoTodos            Code = "no_todos"
	CodexNotFound      Code = "codex_not_found"
	SandboxUnsupported Code = "sandbox_unsupported"
	LoginRequired      Code = "login_required"
	GatewayUnavailable Code = "gateway_unavailable"
	ModelUnavailable   Code = "model_unavailable"
	RateLimited        Code = "rate_limited"
	RunFailed          Code = "run_failed"
	InvalidPlan        Code = "invalid_plan"
	InputTooLarge      Code = "input_too_large"
	TimedOut           Code = "timed_out"
	Canceled           Code = "canceled"
	Superseded         Code = "superseded"
	Interrupted        Code = "interrupted"
	PRRequired         Code = "pr_required"
	Internal           Code = "internal"
)

type Error struct {
	Code    Code   `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return string(e.Code) + ": " + e.Message }

func NewError(code Code, message string) *Error {
	return &Error{Code: code, Message: message}
}

// PublicError keeps infrastructure diagnostics out of events and UI responses.
func PublicError(err error) *Error {
	var known *Error
	if errors.As(err, &known) {
		return known
	}
	return NewError(Internal, "Mornstack could not complete the operation.")
}

type Project struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Path      string    `json:"path"`
	PRMode    bool      `json:"prMode,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type ProjectInput struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	PRMode bool   `json:"prMode,omitempty"`
}

type DateChoice string

const (
	Today    DateChoice = "today"
	Tomorrow DateChoice = "tomorrow"
)

type ImageInput struct {
	Path   string `json:"path"`
	Base64 string `json:"base64"`
}

type Image struct {
	ID        string `json:"id"`
	MIMEType  string `json:"mimeType"`
	SizeBytes int64  `json:"sizeBytes"`
}

type ImageData struct {
	Image
	Base64 string `json:"base64"`
}

type TodoItem struct {
	ID               string           `json:"id"`
	ProjectID        string           `json:"projectId"`
	TargetDate       string           `json:"targetDate"`
	Text             string           `json:"text"`
	Images           []Image          `json:"images"`
	TargetTaskIDs    []string         `json:"targetTaskIds,omitempty"`
	CreatedAt        time.Time        `json:"createdAt"`
	UpdatedAt        time.Time        `json:"updatedAt"`
	AssignmentStatus AssignmentStatus `json:"assignmentStatus"`
	RouteCandidates  []RouteCandidate `json:"routeCandidates"`
	RouteReason      string           `json:"routeReason"`
}

type AddTodoInput struct {
	ProjectID     string       `json:"projectId"`
	TargetDate    string       `json:"targetDate"`
	DateChoice    DateChoice   `json:"dateChoice"`
	Text          string       `json:"text"`
	Images        []ImageInput `json:"images"`
	TargetTaskIDs []string     `json:"targetTaskIds,omitempty"`
}

type AskTaskInput struct {
	ProjectID     string       `json:"projectId"`
	TargetDate    string       `json:"targetDate"`
	TargetTaskIDs []string     `json:"targetTaskIds"`
	Question      string       `json:"question"`
	Images        []ImageInput `json:"images"`
}

type AdjustTasksResult struct {
	Todo TodoItem `json:"todo"`
	Run  PlanRun  `json:"run"`
}

type UpdateTodoInput struct {
	Text string `json:"text"`
	// RetainedImageIDs must belong to this todo. New images are appended in order.
	RetainedImageIDs []string     `json:"retainedImageIds"`
	Images           []ImageInput `json:"images"`
}

type MoveTodoInput struct {
	TargetDate string     `json:"targetDate"`
	DateChoice DateChoice `json:"dateChoice"`
}

type ConnectionMode string

const (
	Direct ConnectionMode = "direct"
	Magpie ConnectionMode = "magpie"
	Custom ConnectionMode = "custom"
	API    ConnectionMode = "api"
)

func (mode ConnectionMode) UsesProviderEndpoint() bool {
	return mode == Custom || mode == API
}

type Settings struct {
	BaseURL              string         `json:"baseUrl"`
	HasAPIKey            bool           `json:"hasApiKey"`
	ProxyMode            string         `json:"proxyMode"`
	ProxyURL             string         `json:"proxyUrl"`
	ContextWindow        int            `json:"contextWindow"`
	CodexPath            string         `json:"codexPath"`
	ConnectionMode       ConnectionMode `json:"connectionMode"`
	Model                string         `json:"model"`
	ConsentGranted       bool           `json:"consentGranted"`
	NightlyEnabled       bool           `json:"nightlyEnabled"`
	NightlyTime          string         `json:"nightlyTime"`
	AutoRouteEnabled     bool           `json:"autoRouteEnabled"`
	AutoPlanTodayEnabled bool           `json:"autoPlanTodayEnabled"`
}

type SettingsInput struct {
	RemoveAPIKey bool   `json:"removeApiKey,omitempty"`
	APIKey       string `json:"apiKey,omitempty"`
	Settings
	ConfirmDataTransfer bool `json:"confirmDataTransfer"`
	keepAutoRoute       bool
	keepAutoPlan        bool
}

func DefaultSettings() Settings {
	return Settings{ConnectionMode: Direct, ProxyMode: "auto", NightlyTime: "23:00", AutoRouteEnabled: true, AutoPlanTodayEnabled: true, NightlyEnabled: true}
}

type Runtime struct {
	Path    string `json:"path"`
	Version string `json:"version"`
	Source  string `json:"source"`
}

type AuthStatus struct {
	SignedIn bool   `json:"signedIn"`
	Source   string `json:"source"` // local_codex | mornstack | none
}

type ModelOption struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	Description string `json:"description,omitempty"`
	IsDefault   bool   `json:"isDefault"`
}

type Gateway struct {
	BaseURL string   `json:"baseUrl"`
	Version string   `json:"version"`
	Models  []string `json:"models"`
}

type LoginStatus struct {
	State string `json:"state"`
	URL   string `json:"url,omitempty"`
	Error *Error `json:"error,omitempty"`
}

type Trigger string

const (
	Manual    Trigger = "manual"
	Nightly   Trigger = "nightly"
	AutoToday Trigger = "auto_today"
)

type RunState string

const (
	Queued    RunState = "queued"
	Running   RunState = "running"
	Succeeded RunState = "succeeded"
	Failed    RunState = "failed"
	Cancelled RunState = "canceled"
	Stale     RunState = "superseded"
)

type Usage struct {
	InputTokens       int64 `json:"inputTokens"`
	CachedInputTokens int64 `json:"cachedInputTokens"`
	OutputTokens      int64 `json:"outputTokens"`
}

type PlanRun struct {
	ID            string     `json:"id"`
	ProjectID     string     `json:"projectId"`
	TargetDate    string     `json:"targetDate"`
	InputRevision int64      `json:"inputRevision"`
	State         RunState   `json:"state"`
	Trigger       Trigger    `json:"trigger"`
	CreatedAt     time.Time  `json:"createdAt"`
	StartedAt     *time.Time `json:"startedAt,omitempty"`
	FinishedAt    *time.Time `json:"finishedAt,omitempty"`
	ElapsedMs     int64      `json:"elapsedMs"`
	Usage         Usage      `json:"usage"`
	Error         *Error     `json:"error,omitempty"`
}

type ProgressStep struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"` // "stage" | "search" | "read" | "list" | "think" | "generate"
	Label     string `json:"label"`
	ElapsedMs int64  `json:"elapsedMs"`
	Done      bool   `json:"done"`
}

type Progress struct {
	RunID      string         `json:"runId"`
	ProjectID  string         `json:"projectId"`
	TargetDate string         `json:"targetDate"`
	Stage      string         `json:"stage"`
	Detail     string         `json:"detail,omitempty"`
	StepKind   string         `json:"stepKind,omitempty"`
	StepCount  int            `json:"stepCount,omitempty"`
	FilesRead  int            `json:"filesRead,omitempty"`
	Steps      []ProgressStep `json:"steps,omitempty"`
	ElapsedMs  int64          `json:"elapsedMs"`
	Usage      Usage          `json:"usage"`
}

type Evidence struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Note string `json:"note"`
}

type TaskQA struct {
	Archived            bool       `json:"archived,omitempty"`
	ID                  string     `json:"id"`
	Question            string     `json:"question"`
	Answer              string     `json:"answer"`
	SuggestedAdjustment string     `json:"suggestedAdjustment,omitempty"`
	Evidence            []Evidence `json:"evidence,omitempty"`
	CreatedAt           time.Time  `json:"createdAt"`
}

type RelatedTaskRef struct {
	TaskID     string `json:"taskId"`
	Number     int    `json:"number,omitempty"`
	TargetDate string `json:"targetDate,omitempty"`
	Title      string `json:"title,omitempty"`
	Reason     string `json:"reason"`
}

type CrossDayTask struct {
	TaskID     string     `json:"taskId"`
	Number     int        `json:"number,omitempty"`
	TargetDate string     `json:"targetDate"`
	Title      string     `json:"title"`
	Prompt     string     `json:"prompt,omitempty"`
	Evidence   []Evidence `json:"evidence,omitempty"`
	Blocked    bool       `json:"blocked,omitempty"`
}

type Task struct {
	ID                 string           `json:"id"`
	Number             int              `json:"number,omitempty"`
	Title              string           `json:"title"`
	Prompt             string           `json:"prompt"`
	SourceIDs          []string         `json:"sourceIds"`
	ImageIDs           []string         `json:"imageIds"`
	DependencyIDs      []string         `json:"dependencyIds"`
	Evidence           []Evidence       `json:"evidence"`
	Discussions        []TaskQA         `json:"discussions,omitempty"`
	RelatedTasks       []RelatedTaskRef `json:"relatedTasks,omitempty"`
	Blocked            bool             `json:"blocked"`
	Done               bool             `json:"done"`
	DoneOrder          int              `json:"doneOrder,omitempty"`
	PRNumber           string           `json:"prNumber,omitempty"`
	PRURL              string           `json:"prUrl,omitempty"`
	CompletionNote     string           `json:"completionNote,omitempty"`
	CompletedBy        string           `json:"completedBy,omitempty"`
	CompletedAt        *time.Time       `json:"completedAt,omitempty"`
	CarriedFrom        string           `json:"carriedFrom,omitempty"`
	ReplacesCarriedIDs []string         `json:"replacesCarriedIds,omitempty"`
}

type CompleteTaskInput struct {
	Done           bool   `json:"done"`
	PRNumber       string `json:"prNumber,omitempty"`
	PRURL          string `json:"prUrl,omitempty"`
	CompletionNote string `json:"completionNote,omitempty"`
	CompletedBy    string `json:"completedBy,omitempty"`
	EnforcePRMode  bool   `json:"enforcePrMode,omitempty"`
}

type CarriedTaskUpdate struct {
	ID                  string   `json:"id"`
	AddDependencyIDs    []string `json:"addDependencyIds"`
	RemoveDependencyIDs []string `json:"removeDependencyIds,omitempty"`
}

type Question struct {
	ID             string   `json:"id"`
	Question       string   `json:"question"`
	Basis          string   `json:"basis,omitempty"`
	Options        []string `json:"options,omitempty"`
	Answer         string   `json:"answer,omitempty"`
	SourceIDs      []string `json:"sourceIds"`
	BlockedTaskIDs []string `json:"blockedTaskIds"`
	ImageIDs       []string `json:"imageIds,omitempty"`
	Expanded       bool     `json:"expanded,omitempty"`
}

type AnswerQuestionInput struct {
	Answer       string       `json:"answer"`
	Images       []ImageInput `json:"images"`
	RememberRule bool         `json:"rememberRule"`
}

type Disposition struct {
	TodoID      string   `json:"todoId"`
	TaskIDs     []string `json:"taskIds"`
	QuestionIDs []string `json:"questionIds"`
}

type Plan struct {
	ProjectSummary      string              `json:"projectSummary"`
	Tasks               []Task              `json:"tasks"`
	Questions           []Question          `json:"questions"`
	Dispositions        []Disposition       `json:"dispositions"`
	CarriedTaskUpdates  []CarriedTaskUpdate `json:"carriedTaskUpdates,omitempty"`
	UpdatedProjectNotes string              `json:"updatedProjectNotes,omitempty"`
	ProfileUpdates      *ProfileLearning    `json:"profileUpdates,omitempty"`
}

type Batch struct {
	RunID                string    `json:"runId"`
	ProjectID            string    `json:"projectId"`
	TargetDate           string    `json:"targetDate"`
	InputRevision        int64     `json:"inputRevision"`
	CurrentInputRevision int64     `json:"currentInputRevision"`
	CreatedAt            time.Time `json:"createdAt"`
	Plan                 Plan      `json:"plan"`
	SourceImages         []Image   `json:"sourceImages"`
	ReadyTaskIDs         []string  `json:"readyTaskIds"`
}

type Completion struct {
	Run   PlanRun `json:"run"`
	Batch Batch   `json:"batch"`
}

type StorageStats struct {
	DatabaseBytes int64 `json:"databaseBytes"`
	ImageCount    int   `json:"imageCount"`
	ImageBytes    int64 `json:"imageBytes"`
	OldTodoCount  int   `json:"oldTodoCount"`
	OldPlanCount  int   `json:"oldPlanCount"`
	OldRunCount   int   `json:"oldRunCount"`
}

type CleanupResult struct {
	DeletedTodos   int   `json:"deletedTodos"`
	DeletedPlans   int   `json:"deletedPlans"`
	DeletedRuns    int   `json:"deletedRuns"`
	ReclaimedBytes int64 `json:"reclaimedBytes"`
}

type SkillInstallResult struct {
	Target string `json:"target"`
	Path   string `json:"path"`
}

type ControlStatus struct {
	Running     bool   `json:"running"`
	URL         string `json:"url,omitempty"`
	ControlFile string `json:"controlFile,omitempty"`
}
