package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/blingmoon/agentflow/internal/store"
	"github.com/blingmoon/agentflow/internal/workflow"
	dashboard "github.com/blingmoon/agentflow/ui"
)

type Handler struct {
	store    *store.Store
	wake     func()
	shutdown func()
	mux      *http.ServeMux
}

type LoadWorkflowRequest struct {
	Path        string `json:"path,omitempty"`
	Content     string `json:"content,omitempty"`
	Description string `json:"description,omitempty"`
	Source      string `json:"source,omitempty"`
	CWD         string `json:"cwd,omitempty"`
}

type LoadWorkflowResponse struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Version   int    `json:"version"`
	Latest    bool   `json:"latest"`
	Unchanged bool   `json:"unchanged"`
}

type CreateWorkflowInstanceRequest struct {
	WorkflowID      string          `json:"workflow_id"`
	WorkflowVersion int             `json:"workflow_version,omitempty"`
	Context         json.RawMessage `json:"context"`
}

type CreateWorkflowInstanceResponse struct {
	ID string `json:"id"`
}

type SendEventRequest struct {
	NodeID string          `json:"node_id"`
	Event  json.RawMessage `json:"event"`
}

type CancelWorkflowInstanceResponse struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

type SystemStatusResponse struct {
	Status string             `json:"status"`
	Time   time.Time          `json:"time"`
	Store  store.SystemStatus `json:"store"`
}

type WorkflowSummary struct {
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

type ListWorkflowsResponse struct {
	Workflows []WorkflowSummary `json:"workflows"`
}

type WorkflowVersionSummary struct {
	ID          string    `json:"id"`
	Version     int       `json:"version"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	Source      string    `json:"source"`
	CWD         string    `json:"cwd"`
	BodyHash    string    `json:"body_hash"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type ListWorkflowVersionsResponse struct {
	Versions []WorkflowVersionSummary `json:"versions"`
}

type ListWorkflowInstancesResponse struct {
	Instances []store.WorkflowInstance `json:"instances"`
}

type WorkflowInstanceDetailResponse struct {
	Instance   store.WorkflowInstance `json:"instance"`
	Nodes      []store.NodeInstance   `json:"nodes"`
	Definition workflow.Definition    `json:"definition"`
	Version    int                    `json:"version"`
}

func NewHandler(st *store.Store, wake func()) http.Handler {
	return NewHandlerWithShutdown(st, wake, nil)
}

func NewHandlerWithShutdown(st *store.Store, wake func(), shutdown func()) http.Handler {
	h := &Handler{store: st, wake: wake, shutdown: shutdown, mux: http.NewServeMux()}
	h.routes()
	return h
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

func (h *Handler) routes() {
	h.mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/ui", http.StatusFound)
	})
	h.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	h.mux.HandleFunc("GET /ui", dashboard.Index)
	h.mux.Handle("GET /ui/", http.StripPrefix("/ui/", dashboard.Assets()))
	h.mux.HandleFunc("GET /v1/status", h.systemStatus)
	h.mux.HandleFunc("POST /v1/shutdown", h.shutdownDaemon)
	h.mux.HandleFunc("GET /v1/workflows", h.listWorkflows)
	h.mux.HandleFunc("POST /v1/workflows/load", h.loadWorkflow)
	h.mux.HandleFunc("GET /v1/workflows/{id}/versions", h.listWorkflowVersions)
	h.mux.HandleFunc("GET /v1/workflows/{id}/versions/{version}", h.getWorkflowVersion)
	h.mux.HandleFunc("GET /v1/workflow-instances", h.listWorkflowInstances)
	h.mux.HandleFunc("POST /v1/workflow-instances", h.createWorkflowInstance)
	h.mux.HandleFunc("GET /v1/workflow-instances/{id}", h.getWorkflowInstance)
	h.mux.HandleFunc("POST /v1/workflow-instances/{id}/events", h.sendEvent)
	h.mux.HandleFunc("GET /v1/workflow-instances/{id}/logs", h.logs)
	h.mux.HandleFunc("POST /v1/workflow-instances/{id}/cancel", h.cancelWorkflowInstance)
}

func (h *Handler) systemStatus(w http.ResponseWriter, r *http.Request) {
	status, err := h.store.SystemStatus(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, SystemStatusResponse{Status: "ok", Time: time.Now().UTC(), Store: status})
}

func (h *Handler) shutdownDaemon(w http.ResponseWriter, r *http.Request) {
	if h.shutdown == nil {
		writeError(w, http.StatusNotFound, errors.New("daemon shutdown is not available"))
		return
	}
	if !isLoopbackRemote(r.RemoteAddr) {
		writeError(w, http.StatusForbidden, errors.New("daemon shutdown requires a loopback client"))
		return
	}
	h.shutdown()
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "stopping"})
}

func (h *Handler) listWorkflows(w http.ResponseWriter, r *http.Request) {
	workflows, err := h.store.ListWorkflowDefinitions(r.Context(), 100)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	summaries := make([]WorkflowSummary, 0, len(workflows))
	for _, rec := range workflows {
		summaries = append(summaries, WorkflowSummary{
			ID:            rec.ID,
			Name:          rec.Name,
			Description:   rec.Description,
			LatestVersion: rec.LatestVersion,
			Source:        rec.Source,
			CWD:           rec.CWD,
			BodyHash:      rec.BodyHash,
			CreatedAt:     rec.CreatedAt,
			UpdatedAt:     rec.UpdatedAt,
		})
	}
	writeJSON(w, http.StatusOK, ListWorkflowsResponse{Workflows: summaries})
}

func (h *Handler) listWorkflowVersions(w http.ResponseWriter, r *http.Request) {
	versions, err := h.store.ListWorkflowDefinitionVersions(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	summaries := make([]WorkflowVersionSummary, 0, len(versions))
	for _, rec := range versions {
		summaries = append(summaries, WorkflowVersionSummary{
			ID:          rec.ID,
			Version:     rec.Version,
			Name:        rec.Name,
			Description: rec.Description,
			Source:      rec.Source,
			CWD:         rec.CWD,
			BodyHash:    rec.BodyHash,
			CreatedAt:   rec.CreatedAt,
			UpdatedAt:   rec.UpdatedAt,
		})
	}
	writeJSON(w, http.StatusOK, ListWorkflowVersionsResponse{Versions: summaries})
}

func (h *Handler) getWorkflowVersion(w http.ResponseWriter, r *http.Request) {
	version, err := parsePositiveInt(r.PathValue("version"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	rec, err := h.store.GetWorkflowDefinitionVersion(r.Context(), r.PathValue("id"), version)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (h *Handler) loadWorkflow(w http.ResponseWriter, r *http.Request) {
	var req LoadWorkflowRequest
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	loaded, err := loadWorkflowDefinition(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	name := loaded.Definition.Name
	if name == "" {
		name = loaded.Definition.ID
	}
	result, err := h.store.SaveWorkflowDefinitionVersion(r.Context(), store.WorkflowDefinitionRecord{
		ID:          loaded.Definition.ID,
		Name:        name,
		Description: strings.TrimSpace(req.Description),
		Source:      loaded.Source,
		CWD:         loaded.DefaultCWD,
		Body:        string(loaded.Body),
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, LoadWorkflowResponse{
		ID:        result.Record.ID,
		Name:      result.Record.Name,
		Version:   result.Record.Version,
		Latest:    result.Latest,
		Unchanged: result.Unchanged,
	})
}

func loadWorkflowDefinition(req LoadWorkflowRequest) (*workflow.LoadedDefinition, error) {
	if strings.TrimSpace(req.Content) != "" {
		if strings.TrimSpace(req.Path) != "" {
			return nil, errors.New("path and content cannot both be set")
		}
		source := strings.TrimSpace(req.Source)
		if source == "" {
			source = "inline.yaml"
		}
		def, err := workflow.ParseDefinition([]byte(req.Content), source)
		if err != nil {
			return nil, err
		}
		cwd := strings.TrimSpace(req.CWD)
		if cwd == "" {
			cwd, err = os.Getwd()
			if err != nil {
				return nil, err
			}
		}
		if !filepath.IsAbs(cwd) {
			cwd, err = filepath.Abs(cwd)
			if err != nil {
				return nil, err
			}
		}
		return &workflow.LoadedDefinition{
			Definition: *def,
			Source:     source,
			DefaultCWD: filepath.Clean(cwd),
			Body:       []byte(req.Content),
		}, nil
	}
	if strings.TrimSpace(req.Path) == "" {
		return nil, errors.New("workflow path or content is required")
	}
	return workflow.LoadDefinition(req.Path)
}

func (h *Handler) listWorkflowInstances(w http.ResponseWriter, r *http.Request) {
	instances, err := h.store.ListWorkflowInstances(r.Context(), 100)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, ListWorkflowInstancesResponse{Instances: instances})
}

func (h *Handler) createWorkflowInstance(w http.ResponseWriter, r *http.Request) {
	var req CreateWorkflowInstanceRequest
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if req.WorkflowVersion < 0 {
		writeError(w, http.StatusBadRequest, errors.New("workflow_version must be positive"))
		return
	}
	var rec store.WorkflowDefinitionRecord
	var err error
	if req.WorkflowVersion > 0 {
		rec, err = h.store.GetWorkflowDefinitionVersion(r.Context(), req.WorkflowID, req.WorkflowVersion)
	} else {
		rec, err = h.store.GetWorkflowDefinition(r.Context(), req.WorkflowID)
	}
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	def, err := workflow.DecodeStoredDefinition(rec)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	contextBody := req.Context
	if len(contextBody) == 0 {
		contextBody = []byte("{}")
	}
	normalizedContext, err := workflow.NormalizeContext(contextBody)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	workflowInstanceID := store.NewWorkflowInstanceID()
	instance := store.WorkflowInstance{
		ID:              workflowInstanceID,
		WorkflowID:      req.WorkflowID,
		WorkflowVersion: rec.Version,
		Status:          store.WorkflowInstanceStatusPending,
		Context:         string(normalizedContext),
	}
	if err := h.store.CreateWorkflowInstance(r.Context(), instance, workflow.InitialNodeInstances(workflowInstanceID, *def)); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	_ = h.store.AddLog(r.Context(), workflowInstanceID, "", store.LogLevelInfo, "workflow instance created")
	h.wake()
	writeJSON(w, http.StatusAccepted, CreateWorkflowInstanceResponse{ID: workflowInstanceID})
}

func (h *Handler) getWorkflowInstance(w http.ResponseWriter, r *http.Request) {
	snapshot, err := h.store.GetWorkflowInstanceSnapshot(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	rec, err := h.store.GetWorkflowDefinitionVersion(r.Context(), snapshot.Instance.WorkflowID, snapshot.Instance.WorkflowVersion)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	def, err := workflow.DecodeStoredDefinition(rec)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, WorkflowInstanceDetailResponse{
		Instance:   snapshot.Instance,
		Nodes:      snapshot.Nodes,
		Definition: *def,
		Version:    rec.Version,
	})
}

func (h *Handler) sendEvent(w http.ResponseWriter, r *http.Request) {
	workflowInstanceID := r.PathValue("id")
	var req SendEventRequest
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(req.NodeID) == "" {
		writeError(w, http.StatusBadRequest, errors.New("node_id is required"))
		return
	}
	snapshot, err := h.store.GetWorkflowInstanceSnapshot(r.Context(), workflowInstanceID)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	if isTerminalWorkflowInstance(snapshot.Instance.Status) {
		writeError(w, http.StatusConflict, errors.New("cannot send event to a terminal workflow instance"))
		return
	}
	rec, err := h.store.GetWorkflowDefinitionVersion(r.Context(), snapshot.Instance.WorkflowID, snapshot.Instance.WorkflowVersion)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	def, err := workflow.DecodeStoredDefinition(rec)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if !isWaitEventNode(*def, req.NodeID) {
		writeError(w, http.StatusBadRequest, errors.New("node is not a wait_event node"))
		return
	}
	body := req.Event
	if len(body) == 0 {
		body = []byte("{}")
	}
	if err := h.store.AddEventInstance(r.Context(), workflowInstanceID, req.NodeID, string(body)); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if err := h.store.SetWorkflowInstanceStatus(r.Context(), workflowInstanceID, store.WorkflowInstanceStatusRunning, ""); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	_ = h.store.AddLog(r.Context(), workflowInstanceID, req.NodeID, store.LogLevelInfo, "external event queued")
	h.wake()
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "queued"})
}

func (h *Handler) logs(w http.ResponseWriter, r *http.Request) {
	logs, err := h.store.ListLogs(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, logs)
}

func (h *Handler) cancelWorkflowInstance(w http.ResponseWriter, r *http.Request) {
	workflowInstanceID := r.PathValue("id")
	if err := h.store.SetWorkflowInstanceStatus(r.Context(), workflowInstanceID, store.WorkflowInstanceStatusCanceled, ""); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, err)
			return
		}
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	_ = h.store.AddLog(r.Context(), workflowInstanceID, "", store.LogLevelInfo, "workflow instance canceled")
	writeJSON(w, http.StatusOK, CancelWorkflowInstanceResponse{ID: workflowInstanceID, Status: store.WorkflowInstanceStatusCanceled})
}

func readJSON(r *http.Request, target any) error {
	defer r.Body.Close()
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return nil
	}
	return json.Unmarshal(body, target)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func isWaitEventNode(def workflow.Definition, nodeID string) bool {
	for _, node := range def.Nodes {
		if node.ID == nodeID {
			return node.WaitEvent
		}
	}
	return false
}

func isTerminalWorkflowInstance(status string) bool {
	return status == store.WorkflowInstanceStatusSucceeded || status == store.WorkflowInstanceStatusFailed || status == store.WorkflowInstanceStatusCanceled
}

func isLoopbackRemote(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func parsePositiveInt(value string) (int, error) {
	n, err := strconv.Atoi(value)
	if err != nil || n <= 0 {
		return 0, errors.New("version must be a positive integer")
	}
	return n, nil
}
