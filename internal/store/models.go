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
	ID          string    `json:"id"`
	Version     int       `json:"version"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	Source      string    `json:"source"`
	CWD         string    `json:"cwd"`
	Body        string    `json:"body"`
	BodyHash    string    `json:"body_hash,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type SaveWorkflowDefinitionResult struct {
	Record    WorkflowDefinitionRecord `json:"record"`
	Latest    bool                     `json:"latest"`
	Unchanged bool                     `json:"unchanged"`
}

type WorkflowType struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Description   string    `json:"description,omitempty"`
	LatestVersion int       `json:"latest_version"`
	Source        string    `json:"source"`
	CWD           string    `json:"cwd"`
	BodyHash      string    `json:"body_hash"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type WorkflowInstance struct {
	ID              string     `json:"id"`
	WorkflowID      string     `json:"workflow_id"`
	WorkflowVersion int        `json:"workflow_version"`
	Status          string     `json:"status"`
	Context         string     `json:"context"`
	Error           string     `json:"error,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	StartedAt       *time.Time `json:"started_at,omitempty"`
	FinishedAt      *time.Time `json:"finished_at,omitempty"`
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

type SystemStatus struct {
	SchemaVersion          int            `json:"schema_version"`
	SupportedSchemaVersion int            `json:"supported_schema_version"`
	WorkflowDefinitions    int            `json:"workflow_definitions"`
	WorkflowInstances      int            `json:"workflow_instances"`
	InstancesByStatus      map[string]int `json:"instances_by_status"`
	RunnableInstances      int            `json:"runnable_instances"`
	WaitingInstances       int            `json:"waiting_instances"`
}

type WorkflowInstanceSnapshot struct {
	Instance WorkflowInstance `json:"instance"`
	Nodes    []NodeInstance   `json:"nodes"`
}
