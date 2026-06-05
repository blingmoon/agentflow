package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/blingmoon/agentflow/internal/store"
	"github.com/blingmoon/agentflow/internal/workflow"
)

type Handler struct {
	store *store.Store
	wake  func()
	mux   *http.ServeMux
}

type LoadWorkflowRequest struct {
	Path string `json:"path"`
}

type LoadWorkflowResponse struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type CreateWorkflowInstanceRequest struct {
	WorkflowID string          `json:"workflow_id"`
	Context    json.RawMessage `json:"context"`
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

func NewHandler(st *store.Store, wake func()) http.Handler {
	h := &Handler{store: st, wake: wake, mux: http.NewServeMux()}
	h.routes()
	return h
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

func (h *Handler) routes() {
	h.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	h.mux.HandleFunc("POST /v1/workflows/load", h.loadWorkflow)
	h.mux.HandleFunc("POST /v1/workflow-instances", h.createWorkflowInstance)
	h.mux.HandleFunc("GET /v1/workflow-instances/{id}", h.getWorkflowInstance)
	h.mux.HandleFunc("POST /v1/workflow-instances/{id}/events", h.sendEvent)
	h.mux.HandleFunc("GET /v1/workflow-instances/{id}/logs", h.logs)
	h.mux.HandleFunc("POST /v1/workflow-instances/{id}/cancel", h.cancelWorkflowInstance)
}

func (h *Handler) loadWorkflow(w http.ResponseWriter, r *http.Request) {
	var req LoadWorkflowRequest
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	loaded, err := workflow.LoadDefinition(req.Path)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	name := loaded.Definition.Name
	if name == "" {
		name = loaded.Definition.ID
	}
	err = h.store.SaveWorkflowDefinition(r.Context(), store.WorkflowDefinitionRecord{
		ID:     loaded.Definition.ID,
		Name:   name,
		Source: loaded.Source,
		CWD:    loaded.DefaultCWD,
		Body:   string(loaded.Body),
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, LoadWorkflowResponse{ID: loaded.Definition.ID, Name: name})
}

func (h *Handler) createWorkflowInstance(w http.ResponseWriter, r *http.Request) {
	var req CreateWorkflowInstanceRequest
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	rec, err := h.store.GetWorkflowDefinition(r.Context(), req.WorkflowID)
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
		ID:         workflowInstanceID,
		WorkflowID: req.WorkflowID,
		Status:     store.WorkflowInstanceStatusPending,
		Context:    string(normalizedContext),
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
	writeJSON(w, http.StatusOK, snapshot)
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
	rec, err := h.store.GetWorkflowDefinition(r.Context(), snapshot.Instance.WorkflowID)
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
