package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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

	req := httptest.NewRequest(http.MethodGet, "/v1/workflows", nil)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("status code %d body %s", res.Code, res.Body.String())
	}
	var workflows ListWorkflowsResponse
	if err := json.Unmarshal(res.Body.Bytes(), &workflows); err != nil {
		t.Fatal(err)
	}
	if len(workflows.Workflows) != 1 || workflows.Workflows[0].ID != "flow" {
		t.Fatalf("workflows = %#v", workflows.Workflows)
	}

	body := postJSON(t, handler, "/v1/workflow-instances", CreateWorkflowInstanceRequest{WorkflowID: "flow", Context: json.RawMessage(`{"query":"x"}`)}, http.StatusAccepted)
	var created CreateWorkflowInstanceResponse
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodGet, "/v1/workflow-instances/"+created.ID, nil)
	res = httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("status code %d body %s", res.Code, res.Body.String())
	}
	var detail WorkflowInstanceDetailResponse
	if err := json.Unmarshal(res.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Instance.ID != created.ID {
		t.Fatalf("instance id = %q", detail.Instance.ID)
	}
	if detail.Definition.ID != "flow" {
		t.Fatalf("definition id = %q", detail.Definition.ID)
	}
	if len(detail.Nodes) != 1 || detail.Nodes[0].NodeID != "review" {
		t.Fatalf("nodes = %#v", detail.Nodes)
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/workflow-instances", nil)
	res = httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("status code %d body %s", res.Code, res.Body.String())
	}
	var listed ListWorkflowInstancesResponse
	if err := json.Unmarshal(res.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Instances) != 1 || listed.Instances[0].ID != created.ID {
		t.Fatalf("instances = %#v", listed.Instances)
	}
}

func TestHandlerLoadsInlineWorkflowContent(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir()+"/agentflow.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	handler := NewHandler(st, func() {})

	postJSON(t, handler, "/v1/workflows/load", LoadWorkflowRequest{
		Content: `id: inline_flow
nodes:
  - id: hello
    run:
      command: sh
      args: ["-c", "echo inline"]
`,
		Source: "inline.yaml",
		CWD:    t.TempDir(),
	}, http.StatusOK)

	body := postJSON(t, handler, "/v1/workflow-instances", CreateWorkflowInstanceRequest{WorkflowID: "inline_flow", Context: json.RawMessage(`{}`)}, http.StatusAccepted)
	var created CreateWorkflowInstanceResponse
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	if created.ID == "" {
		t.Fatal("instance id is empty")
	}
}

func TestHandlerKeepsInstancePinnedToWorkflowVersion(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir()+"/agentflow.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	handler := NewHandler(st, func() {})

	postJSON(t, handler, "/v1/workflows/load", LoadWorkflowRequest{
		Content: `id: versioned_flow
nodes:
  - id: v1_node
    wait_event: true
`,
		Description: "first version",
		Source:      "inline.yaml",
		CWD:         t.TempDir(),
	}, http.StatusOK)
	body := postJSON(t, handler, "/v1/workflow-instances", CreateWorkflowInstanceRequest{WorkflowID: "versioned_flow", Context: json.RawMessage(`{}`)}, http.StatusAccepted)
	var created CreateWorkflowInstanceResponse
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	postJSON(t, handler, "/v1/workflows/load", LoadWorkflowRequest{
		Content: `id: versioned_flow
nodes:
  - id: v2_node
    wait_event: true
`,
		Description: "second version",
		Source:      "inline.yaml",
		CWD:         t.TempDir(),
	}, http.StatusOK)

	req := httptest.NewRequest(http.MethodGet, "/v1/workflow-instances/"+created.ID, nil)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("status code %d body %s", res.Code, res.Body.String())
	}
	var detail WorkflowInstanceDetailResponse
	if err := json.Unmarshal(res.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Instance.WorkflowVersion != 1 || detail.Version != 1 {
		t.Fatalf("detail version = %#v", detail)
	}
	if len(detail.Definition.Nodes) != 1 || detail.Definition.Nodes[0].ID != "v1_node" {
		t.Fatalf("definition nodes = %#v", detail.Definition.Nodes)
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/workflows/versioned_flow/versions", nil)
	res = httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("status code %d body %s", res.Code, res.Body.String())
	}
	var versions ListWorkflowVersionsResponse
	if err := json.Unmarshal(res.Body.Bytes(), &versions); err != nil {
		t.Fatal(err)
	}
	if len(versions.Versions) != 2 {
		t.Fatalf("versions = %#v", versions.Versions)
	}
	if versions.Versions[0].Description != "second version" || versions.Versions[1].Description != "first version" {
		t.Fatalf("version descriptions = %#v", versions.Versions)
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

func TestHandlerSystemStatus(t *testing.T) {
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
	body := postJSON(t, handler, "/v1/workflow-instances", CreateWorkflowInstanceRequest{WorkflowID: "flow", Context: json.RawMessage(`{}`)}, http.StatusAccepted)
	var created CreateWorkflowInstanceResponse
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	if err := st.SetWorkflowInstanceStatus(ctx, created.ID, store.WorkflowInstanceStatusWaiting, ""); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/v1/status", nil)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("status code %d body %s", res.Code, res.Body.String())
	}
	var status SystemStatusResponse
	if err := json.Unmarshal(res.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if status.Status != "ok" {
		t.Fatalf("status = %q", status.Status)
	}
	if status.Store.WorkflowDefinitions != 1 {
		t.Fatalf("workflow definitions = %d", status.Store.WorkflowDefinitions)
	}
	if status.Store.WorkflowInstances != 1 {
		t.Fatalf("workflow instances = %d", status.Store.WorkflowInstances)
	}
	if status.Store.WaitingInstances != 1 {
		t.Fatalf("waiting instances = %d", status.Store.WaitingInstances)
	}
	if status.Store.InstancesByStatus[store.WorkflowInstanceStatusWaiting] != 1 {
		t.Fatalf("waiting status count = %d", status.Store.InstancesByStatus[store.WorkflowInstanceStatusWaiting])
	}
}

func TestHandlerDashboardUI(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir()+"/agentflow.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	handler := NewHandler(st, func() {})

	req := httptest.NewRequest(http.MethodGet, "/ui", nil)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("status code %d body %s", res.Code, res.Body.String())
	}
	if got := res.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Fatalf("content type = %q", got)
	}
	body := res.Body.String()
	if !strings.Contains(body, "agentflow") {
		t.Fatalf("dashboard body does not include title")
	}
	if !strings.Contains(body, "/v1/status") {
		t.Fatalf("dashboard body does not fetch status API")
	}

	for _, asset := range []struct {
		path string
		want string
	}{
		{path: "/ui/style.css", want: ".metric-value"},
		{path: "/ui/app.js", want: `/v1/status`},
		{path: "/ui/app.js", want: `/v1/workflow-instances`},
	} {
		req := httptest.NewRequest(http.MethodGet, asset.path, nil)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != http.StatusOK {
			t.Fatalf("%s status code %d body %s", asset.path, res.Code, res.Body.String())
		}
		if !strings.Contains(res.Body.String(), asset.want) {
			t.Fatalf("%s does not include %q", asset.path, asset.want)
		}
	}
}

func TestHandlerRootRedirectsToDashboardUI(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir()+"/agentflow.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	handler := NewHandler(st, func() {})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusFound {
		t.Fatalf("status code %d body %s", res.Code, res.Body.String())
	}
	if got := res.Header().Get("Location"); got != "/ui" {
		t.Fatalf("location = %q", got)
	}
}

func TestHandlerShutdownRequiresDaemonHookAndLoopback(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir()+"/agentflow.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	handler := NewHandler(st, func() {})
	req := httptest.NewRequest(http.MethodPost, "/v1/shutdown", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusNotFound {
		t.Fatalf("status code %d body %s", res.Code, res.Body.String())
	}

	called := false
	handler = NewHandlerWithShutdown(st, func() {}, func() { called = true })
	req = httptest.NewRequest(http.MethodPost, "/v1/shutdown", nil)
	req.RemoteAddr = "198.51.100.1:1234"
	res = httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusForbidden {
		t.Fatalf("status code %d body %s", res.Code, res.Body.String())
	}
	if called {
		t.Fatal("shutdown hook called for non-loopback client")
	}

	req = httptest.NewRequest(http.MethodPost, "/v1/shutdown", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	res = httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusAccepted {
		t.Fatalf("status code %d body %s", res.Code, res.Body.String())
	}
	if !called {
		t.Fatal("shutdown hook was not called")
	}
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
