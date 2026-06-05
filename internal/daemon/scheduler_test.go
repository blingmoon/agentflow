package daemon

import (
	"context"
	"sync"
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
	instance := store.WorkflowInstance{ID: "instance1", WorkflowID: "flow", Status: store.WorkflowInstanceStatusPending, Context: `{"query":"agentflow"}`}
	if err := st.CreateWorkflowInstance(ctx, instance, workflow.InitialNodeInstances("instance1", *def)); err != nil {
		t.Fatal(err)
	}
	scheduler := NewScheduler(st)
	if err := scheduler.Start(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		snapshot, err := st.GetWorkflowInstanceSnapshot(ctx, "instance1")
		return err == nil && snapshot.Instance.Status == store.WorkflowInstanceStatusWaiting
	})
	if err := st.AddEventInstance(ctx, "instance1", "review", `{"approved":true}`); err != nil {
		t.Fatal(err)
	}
	if err := st.SetWorkflowInstanceStatus(ctx, "instance1", store.WorkflowInstanceStatusRunning, ""); err != nil {
		t.Fatal(err)
	}
	scheduler.Wake()
	waitFor(t, func() bool {
		snapshot, err := st.GetWorkflowInstanceSnapshot(ctx, "instance1")
		return err == nil && snapshot.Instance.Status == store.WorkflowInstanceStatusSucceeded
	})
}

func TestSchedulerDAGConditionBranch(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	st, err := store.Open(ctx, t.TempDir()+"/agentflow.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	body := `id: branch_flow
nodes:
  - id: draft
    run:
      command: sh
      args: ["-c", "echo draft"]
  - id: review
    needs: [draft]
    wait_event: true
  - id: publish
    needs: [review]
    if: events.review.approved == true
    run:
      command: sh
      args: ["-c", "echo publish"]
  - id: revise
    needs: [review]
    if: events.review.approved != true
    run:
      command: sh
      args: ["-c", "echo revise"]
`
	if err := st.SaveWorkflowDefinition(ctx, store.WorkflowDefinitionRecord{ID: "branch_flow", Name: "branch_flow", Source: "branch.yaml", CWD: t.TempDir(), Body: body}); err != nil {
		t.Fatal(err)
	}
	def, err := workflow.ParseDefinition([]byte(body), "branch.yaml")
	if err != nil {
		t.Fatal(err)
	}
	instance := store.WorkflowInstance{ID: "instance_branch", WorkflowID: "branch_flow", Status: store.WorkflowInstanceStatusPending, Context: `{}`}
	if err := st.CreateWorkflowInstance(ctx, instance, workflow.InitialNodeInstances("instance_branch", *def)); err != nil {
		t.Fatal(err)
	}

	scheduler := NewScheduler(st)
	if err := scheduler.Start(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		snapshot, err := st.GetWorkflowInstanceSnapshot(ctx, "instance_branch")
		return err == nil && snapshot.Instance.Status == store.WorkflowInstanceStatusWaiting && nodeStatus(snapshot.Nodes, "review") == store.NodeInstanceStatusWaiting
	})
	if err := st.AddEventInstance(ctx, "instance_branch", "review", `{"approved":true}`); err != nil {
		t.Fatal(err)
	}
	if err := st.SetWorkflowInstanceStatus(ctx, "instance_branch", store.WorkflowInstanceStatusRunning, ""); err != nil {
		t.Fatal(err)
	}
	scheduler.Wake()
	waitFor(t, func() bool {
		snapshot, err := st.GetWorkflowInstanceSnapshot(ctx, "instance_branch")
		if err != nil || snapshot.Instance.Status != store.WorkflowInstanceStatusSucceeded {
			return false
		}
		return nodeStatus(snapshot.Nodes, "publish") == store.NodeInstanceStatusSucceeded &&
			nodeStatus(snapshot.Nodes, "revise") == store.NodeInstanceStatusSkipped
	})
}

func TestSchedulerBlocksDependentsAfterFailedDependency(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	st, err := store.Open(ctx, t.TempDir()+"/agentflow.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	body := `id: failed_dependency_flow
nodes:
  - id: fail
    run:
      command: sh
      args: ["-c", "exit 7"]
  - id: downstream
    needs: [fail]
    run:
      command: sh
      args: ["-c", "echo should not run"]
`
	if err := st.SaveWorkflowDefinition(ctx, store.WorkflowDefinitionRecord{ID: "failed_dependency_flow", Name: "failed_dependency_flow", Source: "failed.yaml", CWD: t.TempDir(), Body: body}); err != nil {
		t.Fatal(err)
	}
	def, err := workflow.ParseDefinition([]byte(body), "failed.yaml")
	if err != nil {
		t.Fatal(err)
	}
	instance := store.WorkflowInstance{ID: "instance_failed_dependency", WorkflowID: "failed_dependency_flow", Status: store.WorkflowInstanceStatusPending, Context: `{}`}
	if err := st.CreateWorkflowInstance(ctx, instance, workflow.InitialNodeInstances("instance_failed_dependency", *def)); err != nil {
		t.Fatal(err)
	}

	scheduler := NewScheduler(st)
	if err := scheduler.Start(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		snapshot, err := st.GetWorkflowInstanceSnapshot(ctx, "instance_failed_dependency")
		if err != nil || snapshot.Instance.Status != store.WorkflowInstanceStatusFailed {
			return false
		}
		return nodeStatus(snapshot.Nodes, "fail") == store.NodeInstanceStatusFailed &&
			nodeStatus(snapshot.Nodes, "downstream") == store.NodeInstanceStatusBlocked
	})
}

func TestSchedulerDoesNotBlockIndependentNodeAfterPreviousFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	st, err := store.Open(ctx, t.TempDir()+"/agentflow.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	body := `id: independent_failure_flow
nodes:
  - id: fail
    run:
      command: sh
      args: ["-c", "exit 7"]
  - id: independent
    run:
      command: sh
      args: ["-c", "echo still runs"]
`
	if err := st.SaveWorkflowDefinition(ctx, store.WorkflowDefinitionRecord{ID: "independent_failure_flow", Name: "independent_failure_flow", Source: "independent.yaml", CWD: t.TempDir(), Body: body}); err != nil {
		t.Fatal(err)
	}
	def, err := workflow.ParseDefinition([]byte(body), "independent.yaml")
	if err != nil {
		t.Fatal(err)
	}
	instance := store.WorkflowInstance{ID: "instance_independent_failure", WorkflowID: "independent_failure_flow", Status: store.WorkflowInstanceStatusPending, Context: `{}`}
	if err := st.CreateWorkflowInstance(ctx, instance, workflow.InitialNodeInstances("instance_independent_failure", *def)); err != nil {
		t.Fatal(err)
	}

	scheduler := NewScheduler(st)
	if err := scheduler.Start(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		snapshot, err := st.GetWorkflowInstanceSnapshot(ctx, "instance_independent_failure")
		if err != nil || snapshot.Instance.Status != store.WorkflowInstanceStatusFailed {
			return false
		}
		return nodeStatus(snapshot.Nodes, "fail") == store.NodeInstanceStatusFailed &&
			nodeStatus(snapshot.Nodes, "independent") == store.NodeInstanceStatusSucceeded
	})
}

func TestSchedulerAdvancesInstanceUntilTerminalInOneLock(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir()+"/agentflow.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	body := `id: straight_flow
nodes:
  - id: one
    run:
      command: test
  - id: two
    needs: [one]
    run:
      command: test
  - id: three
    needs: [two]
    run:
      command: test
`
	if err := st.SaveWorkflowDefinition(ctx, store.WorkflowDefinitionRecord{ID: "straight_flow", Name: "straight_flow", Source: "straight.yaml", CWD: t.TempDir(), Body: body}); err != nil {
		t.Fatal(err)
	}
	def, err := workflow.ParseDefinition([]byte(body), "straight.yaml")
	if err != nil {
		t.Fatal(err)
	}
	instance := store.WorkflowInstance{ID: "instance_straight", WorkflowID: "straight_flow", Status: store.WorkflowInstanceStatusPending, Context: `{}`}
	if err := st.CreateWorkflowInstance(ctx, instance, workflow.InitialNodeInstances("instance_straight", *def)); err != nil {
		t.Fatal(err)
	}

	scheduler := NewScheduler(st)
	scheduler.executor = staticExecutor{}
	scheduler.advanceLockedWorkflowInstance(ctx, instance)

	snapshot, err := st.GetWorkflowInstanceSnapshot(ctx, "instance_straight")
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Instance.Status != store.WorkflowInstanceStatusSucceeded {
		t.Fatalf("expected succeeded, got %s", snapshot.Instance.Status)
	}
	for _, id := range []string{"one", "two", "three"} {
		if got := nodeStatus(snapshot.Nodes, id); got != store.NodeInstanceStatusSucceeded {
			t.Fatalf("expected %s succeeded, got %s", id, got)
		}
	}
}

func TestSchedulerLongCommandDoesNotBlockOtherInstances(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	st, err := store.Open(ctx, t.TempDir()+"/agentflow.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	slowBody := `id: slow_flow
nodes:
  - id: slow
    run:
      command: test
`
	fastBody := `id: fast_flow
nodes:
  - id: fast
    run:
      command: test
`
	for _, rec := range []store.WorkflowDefinitionRecord{
		{ID: "slow_flow", Name: "slow_flow", Source: "slow.yaml", CWD: t.TempDir(), Body: slowBody},
		{ID: "fast_flow", Name: "fast_flow", Source: "fast.yaml", CWD: t.TempDir(), Body: fastBody},
	} {
		if err := st.SaveWorkflowDefinition(ctx, rec); err != nil {
			t.Fatal(err)
		}
	}
	slowDef, err := workflow.ParseDefinition([]byte(slowBody), "slow.yaml")
	if err != nil {
		t.Fatal(err)
	}
	fastDef, err := workflow.ParseDefinition([]byte(fastBody), "fast.yaml")
	if err != nil {
		t.Fatal(err)
	}
	slow := store.WorkflowInstance{ID: "instance_slow", WorkflowID: "slow_flow", Status: store.WorkflowInstanceStatusPending, Context: `{}`}
	fast := store.WorkflowInstance{ID: "instance_fast", WorkflowID: "fast_flow", Status: store.WorkflowInstanceStatusPending, Context: `{}`}
	if err := st.CreateWorkflowInstance(ctx, slow, workflow.InitialNodeInstances("instance_slow", *slowDef)); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateWorkflowInstance(ctx, fast, workflow.InitialNodeInstances("instance_fast", *fastDef)); err != nil {
		t.Fatal(err)
	}

	exec := &blockingExecutor{slowStarted: make(chan struct{}), releaseSlow: make(chan struct{})}
	scheduler := NewScheduler(st)
	scheduler.executor = exec
	if err := scheduler.Start(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		select {
		case <-exec.slowStarted:
			return true
		default:
			return false
		}
	})
	waitFor(t, func() bool {
		snapshot, err := st.GetWorkflowInstanceSnapshot(ctx, "instance_fast")
		return err == nil && snapshot.Instance.Status == store.WorkflowInstanceStatusSucceeded
	})
	close(exec.releaseSlow)
	waitFor(t, func() bool {
		snapshot, err := st.GetWorkflowInstanceSnapshot(ctx, "instance_slow")
		return err == nil && snapshot.Instance.Status == store.WorkflowInstanceStatusSucceeded
	})
}

func TestSchedulerRetriesCommandInterruptedByShutdown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	st, err := store.Open(ctx, t.TempDir()+"/agentflow.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	body := `id: retry_flow
nodes:
  - id: interrupted
    run:
      command: test
`
	if err := st.SaveWorkflowDefinition(ctx, store.WorkflowDefinitionRecord{ID: "retry_flow", Name: "retry_flow", Source: "retry.yaml", CWD: t.TempDir(), Body: body}); err != nil {
		t.Fatal(err)
	}
	def, err := workflow.ParseDefinition([]byte(body), "retry.yaml")
	if err != nil {
		t.Fatal(err)
	}
	instance := store.WorkflowInstance{ID: "instance_retry", WorkflowID: "retry_flow", Status: store.WorkflowInstanceStatusPending, Context: `{}`}
	if err := st.CreateWorkflowInstance(ctx, instance, workflow.InitialNodeInstances("instance_retry", *def)); err != nil {
		t.Fatal(err)
	}

	exec := &cancelExecutor{started: make(chan struct{})}
	scheduler := NewScheduler(st)
	scheduler.executor = exec
	done := make(chan struct{})
	go func() {
		scheduler.advanceLockedWorkflowInstance(ctx, instance)
		close(done)
	}()
	waitFor(t, func() bool {
		select {
		case <-exec.started:
			return true
		default:
			return false
		}
	})
	cancel()
	waitFor(t, func() bool {
		select {
		case <-done:
			return true
		default:
			return false
		}
	})

	snapshot, err := st.GetWorkflowInstanceSnapshot(context.Background(), "instance_retry")
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Instance.Status != store.WorkflowInstanceStatusPending {
		t.Fatalf("expected workflow instance pending, got %s", snapshot.Instance.Status)
	}
	if got := nodeStatus(snapshot.Nodes, "interrupted"); got != store.NodeInstanceStatusPending {
		t.Fatalf("expected interrupted node pending, got %s", got)
	}
}

type blockingExecutor struct {
	once        sync.Once
	slowStarted chan struct{}
	releaseSlow chan struct{}
}

type cancelExecutor struct {
	once    sync.Once
	started chan struct{}
}

type staticExecutor struct{}

func (staticExecutor) Execute(ctx context.Context, node workflow.Node, workflowCWD string, contextJSON string) (workflow.CommandResult, error) {
	return workflow.CommandResult{Output: node.ID}, nil
}

func (e *cancelExecutor) Execute(ctx context.Context, node workflow.Node, workflowCWD string, contextJSON string) (workflow.CommandResult, error) {
	e.once.Do(func() { close(e.started) })
	<-ctx.Done()
	return workflow.CommandResult{}, ctx.Err()
}

func (e *blockingExecutor) Execute(ctx context.Context, node workflow.Node, workflowCWD string, contextJSON string) (workflow.CommandResult, error) {
	if node.ID == "slow" {
		e.once.Do(func() { close(e.slowStarted) })
		select {
		case <-ctx.Done():
			return workflow.CommandResult{}, ctx.Err()
		case <-e.releaseSlow:
		}
	}
	return workflow.CommandResult{Output: node.ID}, nil
}

func nodeStatus(nodes []store.NodeInstance, id string) string {
	for _, node := range nodes {
		if node.NodeID == id {
			return node.Status
		}
	}
	return ""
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
