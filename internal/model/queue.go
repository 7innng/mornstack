package model

import "time"

type QueueItemKind string

const (
	QueueRoute      QueueItemKind = "route"
	QueuePlan       QueueItemKind = "plan"
	QueueProfile    QueueItemKind = "profile"
	QueueTaskQA     QueueItemKind = "task_qa"
	QueueTodayDelay QueueItemKind = "today_delay"
)

type QueueItemState string

const (
	QueueRunning QueueItemState = "running"
	QueueQueued  QueueItemState = "queued"
	QueueBlocked QueueItemState = "blocked"
	QueueWaiting QueueItemState = "waiting"
)

type QueueItem struct {
	ID            string         `json:"id"`
	Kind          QueueItemKind  `json:"kind"`
	State         QueueItemState `json:"state"`
	Title         string         `json:"title"`
	ProjectID     string         `json:"projectId,omitempty"`
	TargetDate    string         `json:"targetDate,omitempty"`
	Trigger       Trigger        `json:"trigger,omitempty"`
	Stage         string         `json:"stage,omitempty"`
	Detail        string         `json:"detail,omitempty"`
	StepCount     int            `json:"stepCount,omitempty"`
	FilesRead     int            `json:"filesRead,omitempty"`
	StartedAt     *time.Time     `json:"startedAt,omitempty"`
	DueAt         *time.Time     `json:"dueAt,omitempty"`
	BlockedReason string         `json:"blockedReason,omitempty"`
	Prioritized   bool           `json:"prioritized,omitempty"`
	CanRunNow     bool           `json:"canRunNow"`
	CanCancel     bool           `json:"canCancel"`
}

type QueueSnapshot struct {
	Active *QueueItem  `json:"active"`
	Items  []QueueItem `json:"items"`
}
