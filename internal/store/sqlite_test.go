package store

import (
	"context"
	"strings"
	"testing"
)

func TestStoreCreateWorkflowInstanceSnapshotAndLogs(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, t.TempDir()+"/agentflow.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	err = st.SaveWorkflowDefinition(ctx, WorkflowDefinitionRecord{
		ID:          "flow",
		Name:        "Flow",
		Description: "initial version",
		Source:      "flow.yaml",
		CWD:         t.TempDir(),
		Body:        "id: flow\nnodes:\n  - id: n1\n    wait_event: true\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	instance := WorkflowInstance{ID: "instance1", WorkflowID: "flow", Status: WorkflowInstanceStatusPending, Context: "{}"}
	nodes := []NodeInstance{{WorkflowInstanceID: "instance1", NodeID: "n1", Status: NodeInstanceStatusPending}}
	if err := st.CreateWorkflowInstance(ctx, instance, nodes); err != nil {
		t.Fatal(err)
	}
	if err := st.AddLog(ctx, "instance1", "n1", LogLevelInfo, "created"); err != nil {
		t.Fatal(err)
	}
	snapshot, err := st.GetWorkflowInstanceSnapshot(ctx, "instance1")
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Instance.ID != "instance1" || len(snapshot.Nodes) != 1 {
		t.Fatalf("unexpected snapshot: %#v", snapshot)
	}
	logs, err := st.ListLogs(ctx, "instance1")
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 1 || logs[0].Message != "created" {
		t.Fatalf("unexpected logs: %#v", logs)
	}
}

func TestStoreWorkflowDefinitionVersions(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, t.TempDir()+"/agentflow.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	first, err := st.SaveWorkflowDefinitionVersion(ctx, WorkflowDefinitionRecord{
		ID:          "flow",
		Name:        "Flow",
		Description: "initial version",
		Source:      "flow.yaml",
		CWD:         t.TempDir(),
		Body:        "id: flow\nnodes:\n  - id: v1\n    wait_event: true\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	if first.Record.Version != 1 || first.Unchanged {
		t.Fatalf("first save = %#v", first)
	}
	again, err := st.SaveWorkflowDefinitionVersion(ctx, WorkflowDefinitionRecord{
		ID:          "flow",
		Name:        "Flow",
		Description: "second version",
		Source:      "flow.yaml",
		CWD:         t.TempDir(),
		Body:        "id: flow\nnodes:\n  - id: v1\n    wait_event: true\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	if again.Record.Version != 1 || !again.Unchanged {
		t.Fatalf("second save = %#v", again)
	}
	second, err := st.SaveWorkflowDefinitionVersion(ctx, WorkflowDefinitionRecord{
		ID:          "flow",
		Name:        "Flow",
		Description: "second version",
		Source:      "flow.yaml",
		CWD:         t.TempDir(),
		Body:        "id: flow\nnodes:\n  - id: v2\n    wait_event: true\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	if second.Record.Version != 2 {
		t.Fatalf("new version = %#v", second)
	}
	versions, err := st.ListWorkflowDefinitionVersions(ctx, "flow")
	if err != nil {
		t.Fatal(err)
	}
	if len(versions) != 2 || versions[0].Version != 2 || versions[1].Version != 1 {
		t.Fatalf("versions = %#v", versions)
	}
	if versions[0].Description != "second version" || versions[1].Description != "initial version" {
		t.Fatalf("version descriptions = %#v", versions)
	}
	v1, err := st.GetWorkflowDefinitionVersion(ctx, "flow", 1)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(v1.Body, "v1") {
		t.Fatalf("v1 body = %q", v1.Body)
	}
}
