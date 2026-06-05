package store

import (
	"context"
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
		ID:     "flow",
		Name:   "Flow",
		Source: "flow.yaml",
		CWD:    t.TempDir(),
		Body:   "id: flow\nnodes:\n  - id: n1\n    wait_event: true\n",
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
