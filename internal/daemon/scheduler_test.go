package daemon

import (
	"context"
	"testing"
	"time"

	"github.com/blingmoon/agentflow/internal/store"
	"github.com/blingmoon/agentflow/internal/workflow"
)

func TestSchedulerCommandAndWaitEvent(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	st, err := store.Open(ctx, t.TempDir()+"/agentflow.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	body := `id: flow
nodes:
  - id: command
    run:
      command: sh
      args: ["-c", "echo {{ workflow.query }}"]
  - id: review
    wait_event: true
`
	if err := st.SaveWorkflowDefinition(ctx, store.WorkflowDefinitionRecord{ID: "flow", Name: "flow", Source: "flow.yaml", CWD: t.TempDir(), Body: body}); err != nil {
		t.Fatal(err)
	}
	def, err := workflow.ParseDefinition([]byte(body), "flow.yaml")
	if err != nil {
		t.Fatal(err)
	}
	run := store.WorkflowRun{ID: "run1", WorkflowID: "flow", Status: store.RunStatusPending, Context: `{"query":"agentflow"}`}
	if err := st.CreateRun(ctx, run, workflow.InitialNodes("run1", *def)); err != nil {
		t.Fatal(err)
	}
	scheduler := NewScheduler(st)
	if err := scheduler.Start(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		snapshot, err := st.GetRunSnapshot(ctx, "run1")
		return err == nil && snapshot.Run.Status == store.RunStatusWaiting
	})
	if err := st.AddEvent(ctx, "run1", "review", `{"approved":true}`); err != nil {
		t.Fatal(err)
	}
	if err := st.SetRunStatus(ctx, "run1", store.RunStatusRunning, ""); err != nil {
		t.Fatal(err)
	}
	scheduler.Wake()
	waitFor(t, func() bool {
		snapshot, err := st.GetRunSnapshot(ctx, "run1")
		return err == nil && snapshot.Run.Status == store.RunStatusSucceeded
	})
}

func waitFor(t *testing.T, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if check() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("condition was not met")
}
