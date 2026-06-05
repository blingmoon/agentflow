package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/blingmoon/agentflow/internal/store"
)

func TestHandlerLoadCreateStatusLogs(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir()+"/agentflow.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	workflowPath := filepath.Join(t.TempDir(), "flow.yaml")
	err = os.WriteFile(workflowPath, []byte(`id: flow
nodes:
  - id: review
    wait_event: true
`), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(st, func() {})
	postJSON(t, handler, "/v1/workflows/load", LoadWorkflowRequest{Path: workflowPath}, http.StatusOK)
	body := postJSON(t, handler, "/v1/workflow-instances", CreateWorkflowInstanceRequest{WorkflowID: "flow", Context: json.RawMessage(`{"query":"x"}`)}, http.StatusAccepted)
	var created CreateWorkflowInstanceResponse
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/v1/workflow-instances/"+created.ID, nil)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("status code %d body %s", res.Code, res.Body.String())
	}
}

func TestHandlerRejectsInvalidEventsAndMissingCancel(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir()+"/agentflow.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	workflowPath := filepath.Join(t.TempDir(), "flow.yaml")
	err = os.WriteFile(workflowPath, []byte(`id: flow
nodes:
  - id: command
    run:
      command: sh
      args: ["-c", "echo ok"]
  - id: review
    wait_event: true
`), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(st, func() {})
	postJSON(t, handler, "/v1/workflows/load", LoadWorkflowRequest{Path: workflowPath}, http.StatusOK)
	body := postJSON(t, handler, "/v1/workflow-instances", CreateWorkflowInstanceRequest{WorkflowID: "flow", Context: json.RawMessage(`{}`)}, http.StatusAccepted)
	var created CreateWorkflowInstanceResponse
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}

	postJSON(t, handler, "/v1/workflow-instances/"+created.ID+"/events", SendEventRequest{NodeID: "command", Event: json.RawMessage(`{}`)}, http.StatusBadRequest)
	postJSON(t, handler, "/v1/workflow-instances/missing/cancel", nil, http.StatusNotFound)

	if err := st.SetWorkflowInstanceStatus(ctx, created.ID, store.WorkflowInstanceStatusSucceeded, ""); err != nil {
		t.Fatal(err)
	}
	postJSON(t, handler, "/v1/workflow-instances/"+created.ID+"/events", SendEventRequest{NodeID: "review", Event: json.RawMessage(`{}`)}, http.StatusConflict)
}

func postJSON(t *testing.T, handler http.Handler, path string, value any, want int) []byte {
	t.Helper()
	var body []byte
	if value != nil {
		var err error
		body, err = json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != want {
		t.Fatalf("status code %d body %s", res.Code, res.Body.String())
	}
	return res.Body.Bytes()
}
