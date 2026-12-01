package model

import (
	"encoding/json"
	"time"
)

type AssignmentStatus string

const (
	AssignmentManual  AssignmentStatus = "manual"
	Unassigned        AssignmentStatus = "unassigned"
	Routing           AssignmentStatus = "routing"
	AutoAssigned      AssignmentStatus = "auto_assigned"
	NeedsConfirmation AssignmentStatus = "needs_confirmation"
)

type RouteCandidate struct {
	ProjectID   string  `json:"projectId"`
	ProjectName string  `json:"projectName"`
	Confidence  float64 `json:"confidence"`
	Reason      string  `json:"reason"`
}

type RouteDecision struct {
	Decision   string           `json:"decision"`
	ProjectID  string           `json:"projectId"`
	Confidence float64          `json:"confidence"`
	Reason     string           `json:"reason"`
	Candidates []RouteCandidate `json:"candidates"`
}

type ProfileStatus string

const (
	ProfilePending ProfileStatus = "pending"
	Profiling      ProfileStatus = "profiling"
	ProfileReady   ProfileStatus = "ready"
	ProfileFailed  ProfileStatus = "failed"
)

type ProfileModule struct {
	Name     string   `json:"name"`
	Area     string   `json:"area"`
	Keywords []string `json:"keywords"`
}

type ProfileContent struct {
	Summary    string          `json:"summary"`
	TechStack  []string        `json:"techStack"`
	Modules    []ProfileModule `json:"modules"`
	UIKeywords []string        `json:"uiKeywords"`
}

// ProfileLearning represents incremental project knowledge discovered during
// planning runs, clarifications, or routing corrections.
type ProfileLearning struct {
	Modules    []ProfileModule `json:"modules,omitempty"`
	UIKeywords []string        `json:"uiKeywords,omitempty"`
	Knowledge  []string        `json:"knowledge,omitempty"`
}

type ProjectHintsInput struct {
	Aliases []string `json:"aliases"`
	Notes   string   `json:"notes"`
}

type ProjectProfile struct {
	Status ProfileStatus `json:"status"`
	ProfileContent
	ProjectHintsInput
	Knowledge          []string   `json:"knowledge,omitempty"`
	LearningCount      int        `json:"learningCount,omitempty"`
	LastLearnedAt      *time.Time `json:"lastLearnedAt,omitempty"`
	ProfiledAt         *time.Time `json:"profiledAt"`
	ProfiledCommit     string     `json:"profiledCommit,omitempty"`
	Stale              bool       `json:"stale,omitempty"`
	NotesOrganizedDate string     `json:"notesOrganizedDate,omitempty"`
	Error              *Error     `json:"error"`
}

func EmptyProfile() ProjectProfile {
	return ProjectProfile{
		Status:            ProfilePending,
		ProfileContent:    ProfileContent{TechStack: []string{}, Modules: []ProfileModule{}, UIKeywords: []string{}},
		ProjectHintsInput: ProjectHintsInput{Aliases: []string{}},
		Knowledge:         []string{},
	}
}

type ProjectProfileEvent struct {
	ProjectID string         `json:"projectId"`
	Profile   ProjectProfile `json:"profile"`
}

type RoutingProfile struct {
	ProjectID   string         `json:"projectId"`
	ProjectName string         `json:"projectName"`
	Profile     ProjectProfile `json:"profile"`
}

// UnmarshalJSON keeps an omitted v0.2 toggle distinct from an explicit false
// when a v0.1 desktop adapter sends its existing settings form.
func (input *SettingsInput) UnmarshalJSON(data []byte) error {
	type plain SettingsInput
	if err := json.Unmarshal(data, (*plain)(input)); err != nil {
		return err
	}
	var toggles struct {
		AutoRoute *bool `json:"autoRouteEnabled"`
		AutoPlan  *bool `json:"autoPlanTodayEnabled"`
	}
	if err := json.Unmarshal(data, &toggles); err != nil {
		return err
	}
	input.keepAutoRoute = toggles.AutoRoute == nil
	input.keepAutoPlan = toggles.AutoPlan == nil
	return nil
}

func (input SettingsInput) WithPreviousToggles(previous Settings) Settings {
	settings := input.Settings
	if input.keepAutoRoute {
		settings.AutoRouteEnabled = previous.AutoRouteEnabled
	}
	if input.keepAutoPlan {
		settings.AutoPlanTodayEnabled = previous.AutoPlanTodayEnabled
	}
	return settings
}
