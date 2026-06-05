package store

import (
	"context"
	"testing"
)

func TestStoreCreateRunSnapshotAndLogs(t *testing.T) {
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
	run := WorkflowRun{ID: "run1", WorkflowID: "flow", Status: RunStatusPending, Context: "{}"}
	nodes := []WorkflowNode{{RunID: "run1", NodeID: "n1", Status: NodeStatusPending}}
	if err := st.CreateRun(ctx, run, nodes); err != nil {
		t.Fatal(err)
	}
	if err := st.AddLog(ctx, "run1", "n1", LogLevelInfo, "created"); err != nil {
		t.Fatal(err)
	}
	snapshot, err := st.GetRunSnapshot(ctx, "run1")
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Run.ID != "run1" || len(snapshot.Nodes) != 1 {
		t.Fatalf("unexpected snapshot: %#v", snapshot)
	}
	logs, err := st.ListLogs(ctx, "run1")
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 1 || logs[0].Message != "created" {
		t.Fatalf("unexpected logs: %#v", logs)
	}
}
