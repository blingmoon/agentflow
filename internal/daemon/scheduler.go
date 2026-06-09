package daemon

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/blingmoon/agentflow/internal/store"
	"github.com/blingmoon/agentflow/internal/workflow"
)

type Scheduler struct {
	store       *store.Store
	executor    commandExecutor
	notify      chan struct{}
	queue       chan store.WorkflowInstance
	locks       *instanceLocks
	workerCount int
	wg          sync.WaitGroup
}

type commandExecutor interface {
	Execute(context.Context, workflow.Node, string, string) (workflow.CommandResult, error)
}

type advanceOutcome int

const (
	advanceStop advanceOutcome = iota
	advanceContinue
)

const maxStepsPerInstance = 1000

func NewScheduler(st *store.Store) *Scheduler {
	return &Scheduler{
		store:       st,
		executor:    workflow.CommandExecutor{},
		notify:      make(chan struct{}, 1),
		queue:       make(chan store.WorkflowInstance, 64),
		locks:       newInstanceLocks(),
		workerCount: 4,
	}
}

func (s *Scheduler) Start(ctx context.Context) error {
	if err := s.store.RecoverInProgress(ctx); err != nil {
		return err
	}
	s.wg.Add(1)
	go s.loop(ctx)
	for i := 0; i < s.workerCount; i++ {
		s.wg.Add(1)
		go s.worker(ctx)
	}
	return nil
}

func (s *Scheduler) Wake() {
	select {
	case s.notify <- struct{}{}:
	default:
	}
}

func (s *Scheduler) Wait() {
	s.wg.Wait()
}

func (s *Scheduler) loop(ctx context.Context) {
	defer s.wg.Done()
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err := s.tick(ctx); err != nil {
			slog.Error("scheduler tick failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-s.notify:
		}
	}
}

func (s *Scheduler) tick(ctx context.Context) error {
	instances, err := s.store.ListRunnableWorkflowInstances(ctx, 0)
	if err != nil {
		return err
	}
	for _, instance := range instances {
		if !s.locks.TryLock(instance.ID) {
			continue
		}
		select {
		case s.queue <- instance:
		case <-ctx.Done():
			s.locks.Unlock(instance.ID)
			return ctx.Err()
		default:
			s.locks.Unlock(instance.ID)
			return nil
		}
	}
	return nil
}

func (s *Scheduler) worker(ctx context.Context) {
	defer s.wg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case instance := <-s.queue:
			s.advanceLockedWorkflowInstance(ctx, instance)
		}
	}
}

func (s *Scheduler) advanceLockedWorkflowInstance(ctx context.Context, instance store.WorkflowInstance) {
	defer s.locks.Unlock(instance.ID)
	reachedStepLimit := true
	for step := 0; step < maxStepsPerInstance; step++ {
		outcome, err := s.advanceWorkflowInstance(ctx, instance)
		if err != nil {
			_ = s.store.SetWorkflowInstanceStatus(ctx, instance.ID, store.WorkflowInstanceStatusFailed, err.Error())
			_ = s.store.AddLog(ctx, instance.ID, "", store.LogLevelError, err.Error())
			reachedStepLimit = false
			break
		}
		if outcome == advanceStop {
			reachedStepLimit = false
			break
		}
		if ctx.Err() != nil {
			reachedStepLimit = false
			break
		}
	}
	if reachedStepLimit && ctx.Err() == nil {
		s.Wake()
	}
}

func (s *Scheduler) advanceWorkflowInstance(ctx context.Context, instance store.WorkflowInstance) (advanceOutcome, error) {
	snapshot, err := s.store.GetWorkflowInstanceSnapshot(ctx, instance.ID)
	if err != nil {
		return advanceStop, err
	}
	instance = snapshot.Instance
	nodes := snapshot.Nodes
	if isTerminalWorkflowInstance(instance.Status) {
		return advanceStop, nil
	}
	rec, err := s.store.GetWorkflowDefinitionVersion(ctx, instance.WorkflowID, instance.WorkflowVersion)
	if err != nil {
		return advanceStop, err
	}
	def, err := workflow.DecodeStoredDefinition(rec)
	if err != nil {
		return advanceStop, err
	}
	if instance.Status == store.WorkflowInstanceStatusPending {
		if err := s.store.SetWorkflowInstanceStatus(ctx, instance.ID, store.WorkflowInstanceStatusRunning, ""); err != nil {
			return advanceStop, err
		}
		instance.Status = store.WorkflowInstanceStatusRunning
	}

	decision, err := workflow.NextNodeDecision(*def, nodes, instance.Context)
	if err != nil {
		return advanceStop, err
	}
	// The workflow package owns graph semantics; the scheduler only persists and executes
	// the returned action so CLI, MCP, and daemon behavior stay aligned.
	switch decision.Action {
	case workflow.NodeActionComplete:
		status := store.WorkflowInstanceStatusSucceeded
		message := ""
		if graphHasTerminalFailure(nodes) {
			status = store.WorkflowInstanceStatusFailed
			message = "workflow graph contains failed, canceled, or blocked nodes"
		}
		return advanceStop, s.store.SetWorkflowInstanceStatus(ctx, instance.ID, status, message)
	case workflow.NodeActionNoop:
		return advanceStop, nil
	case workflow.NodeActionSkip:
		return advanceContinue, s.skipNode(ctx, instance, decision)
	case workflow.NodeActionBlock:
		return advanceContinue, s.blockNode(ctx, instance, decision)
	case workflow.NodeActionWait:
		return s.advanceWaitEvent(ctx, instance, decision.Node, decision.State)
	case workflow.NodeActionRun:
		return advanceContinue, s.advanceCommand(ctx, instance, rec.CWD, decision.Node)
	default:
		return advanceStop, fmt.Errorf("unknown scheduler action %q", decision.Action)
	}
}

func (s *Scheduler) skipNode(ctx context.Context, instance store.WorkflowInstance, decision workflow.NodeDecision) error {
	if err := s.store.SetNodeInstanceStatus(ctx, instance.ID, decision.Node.ID, store.NodeInstanceStatusSkipped, "", decision.Reason); err != nil {
		return err
	}
	return s.store.AddLog(ctx, instance.ID, decision.Node.ID, store.LogLevelInfo, fmt.Sprintf("node skipped: %s", decision.Reason))
}

func (s *Scheduler) blockNode(ctx context.Context, instance store.WorkflowInstance, decision workflow.NodeDecision) error {
	if err := s.store.SetNodeInstanceStatus(ctx, instance.ID, decision.Node.ID, store.NodeInstanceStatusBlocked, "", decision.Reason); err != nil {
		return err
	}
	return s.store.AddLog(ctx, instance.ID, decision.Node.ID, store.LogLevelError, fmt.Sprintf("node blocked: %s", decision.Reason))
}

func (s *Scheduler) advanceWaitEvent(ctx context.Context, instance store.WorkflowInstance, node *workflow.Node, state *store.NodeInstance) (advanceOutcome, error) {
	event, ok, err := s.store.ConsumeEventInstance(ctx, instance.ID, node.ID)
	if err != nil {
		return advanceStop, err
	}
	if !ok {
		// Waiting is durable so a later external event can wake this node after daemon restart.
		if state.Status != store.NodeInstanceStatusWaiting {
			if err := s.store.SetNodeInstanceStatus(ctx, instance.ID, node.ID, store.NodeInstanceStatusWaiting, "", ""); err != nil {
				return advanceStop, err
			}
			if err := s.store.SetWorkflowInstanceStatus(ctx, instance.ID, store.WorkflowInstanceStatusWaiting, ""); err != nil {
				return advanceStop, err
			}
			return advanceStop, s.store.AddLog(ctx, instance.ID, node.ID, store.LogLevelInfo, "waiting for external event")
		}
		return advanceStop, s.store.SetWorkflowInstanceStatus(ctx, instance.ID, store.WorkflowInstanceStatusWaiting, "")
	}
	updatedContext, err := workflow.ContextWithEvent(instance.Context, node.ID, event.Body)
	if err != nil {
		return advanceStop, err
	}
	if err := s.store.UpdateWorkflowInstanceContext(ctx, instance.ID, updatedContext); err != nil {
		return advanceStop, err
	}
	if err := s.store.SetNodeInstanceStatus(ctx, instance.ID, node.ID, store.NodeInstanceStatusSucceeded, event.Body, ""); err != nil {
		return advanceStop, err
	}
	if err := s.store.SetWorkflowInstanceStatus(ctx, instance.ID, store.WorkflowInstanceStatusRunning, ""); err != nil {
		return advanceStop, err
	}
	return advanceContinue, s.store.AddLog(ctx, instance.ID, node.ID, store.LogLevelInfo, "external event received")
}

func (s *Scheduler) advanceCommand(ctx context.Context, instance store.WorkflowInstance, cwd string, node *workflow.Node) error {
	if err := s.store.SetNodeInstanceStatus(ctx, instance.ID, node.ID, store.NodeInstanceStatusRunning, "", ""); err != nil {
		return err
	}
	if err := s.store.AddLog(ctx, instance.ID, node.ID, store.LogLevelInfo, fmt.Sprintf("running command %q", node.Run.Command)); err != nil {
		return err
	}
	result, err := s.executor.Execute(ctx, *node, cwd, instance.Context)
	if err != nil {
		if ctx.Err() != nil {
			return s.markCommandInterruptedForRetry(instance.ID, node.ID)
		}
		if statusErr := s.store.SetNodeInstanceStatus(ctx, instance.ID, node.ID, store.NodeInstanceStatusFailed, result.Output, err.Error()); statusErr != nil {
			return statusErr
		}
		message := result.Output
		if message == "" {
			message = err.Error()
		}
		// Keep the workflow instance schedulable so DAG dependents can be marked blocked before it fails.
		return s.store.AddLog(ctx, instance.ID, node.ID, store.LogLevelError, message)
	}
	if err := s.store.SetNodeInstanceStatus(ctx, instance.ID, node.ID, store.NodeInstanceStatusSucceeded, result.Output, ""); err != nil {
		return err
	}
	if result.Output != "" {
		return s.store.AddLog(ctx, instance.ID, node.ID, store.LogLevelInfo, result.Output)
	}
	return s.store.AddLog(ctx, instance.ID, node.ID, store.LogLevelInfo, "command completed")
}

func (s *Scheduler) markCommandInterruptedForRetry(workflowInstanceID, nodeID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.store.SetNodeInstanceStatus(ctx, workflowInstanceID, nodeID, store.NodeInstanceStatusPending, "", ""); err != nil {
		return err
	}
	if err := s.store.SetWorkflowInstanceStatus(ctx, workflowInstanceID, store.WorkflowInstanceStatusPending, ""); err != nil {
		return err
	}
	return s.store.AddLog(ctx, workflowInstanceID, nodeID, store.LogLevelInfo, "command interrupted by daemon shutdown; node will retry")
}

func graphHasTerminalFailure(nodes []store.NodeInstance) bool {
	for _, node := range nodes {
		switch node.Status {
		case store.NodeInstanceStatusFailed, store.NodeInstanceStatusCanceled, store.NodeInstanceStatusBlocked:
			return true
		}
	}
	return false
}

func isTerminalWorkflowInstance(status string) bool {
	return status == store.WorkflowInstanceStatusSucceeded || status == store.WorkflowInstanceStatusFailed || status == store.WorkflowInstanceStatusCanceled
}
