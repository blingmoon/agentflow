package store

import "time"

const (
	WorkflowInstanceStatusPending   = "pending"
	WorkflowInstanceStatusRunning   = "running"
	WorkflowInstanceStatusWaiting   = "waiting"
	WorkflowInstanceStatusSucceeded = "succeeded"
	WorkflowInstanceStatusFailed    = "failed"
	WorkflowInstanceStatusCanceled  = "canceled"

	NodeInstanceStatusPending   = "pending"
	NodeInstanceStatusRunning   = "running"
	NodeInstanceStatusWaiting   = "waiting"
	NodeInstanceStatusSucceeded = "succeeded"
	NodeInstanceStatusFailed    = "failed"
	NodeInstanceStatusCanceled  = "canceled"
	NodeInstanceStatusSkipped   = "skipped"
	NodeInstanceStatusBlocked   = "blocked"

	LogLevelInfo  = "info"
	LogLevelError = "error"
)

type WorkflowDefinitionRecord struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Source    string    `json:"source"`
	CWD       string    `json:"cwd"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type WorkflowInstance struct {
	ID         string     `json:"id"`
	WorkflowID string     `json:"workflow_id"`
	Status     string     `json:"status"`
	Context    string     `json:"context"`
	Error      string     `json:"error,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

type NodeInstance struct {
	WorkflowInstanceID string     `json:"workflow_instance_id"`
	NodeID             string     `json:"node_id"`
	Status             string     `json:"status"`
	Output             string     `json:"output,omitempty"`
	Error              string     `json:"error,omitempty"`
	StartedAt          *time.Time `json:"started_at,omitempty"`
	FinishedAt         *time.Time `json:"finished_at,omitempty"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

type EventInstance struct {
	ID                 int64     `json:"id"`
	WorkflowInstanceID string    `json:"workflow_instance_id"`
	NodeID             string    `json:"node_id"`
	Body               string    `json:"body"`
	CreatedAt          time.Time `json:"created_at"`
	Consumed           bool      `json:"consumed"`
}

type WorkflowLog struct {
	ID                 int64     `json:"id"`
	WorkflowInstanceID string    `json:"workflow_instance_id"`
	NodeID             string    `json:"node_id,omitempty"`
	Level              string    `json:"level"`
	Message            string    `json:"message"`
	CreatedAt          time.Time `json:"created_at"`
}

type WorkflowInstanceSnapshot struct {
	Instance WorkflowInstance `json:"instance"`
	Nodes    []NodeInstance   `json:"nodes"`
}
