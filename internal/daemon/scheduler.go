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
	store    *store.Store
	executor workflow.CommandExecutor
	notify   chan struct{}
	wg       sync.WaitGroup
}

func NewScheduler(store *store.Store) *Scheduler {
	return &Scheduler{
		store:  store,
		notify: make(chan struct{}, 1),
	}
}

func (s *Scheduler) Start(ctx context.Context) error {
	if err := s.store.RecoverInProgress(ctx); err != nil {
		return err
	}
	s.wg.Add(1)
	go s.loop(ctx)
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
	runs, err := s.store.ListRunnableRuns(ctx, 10)
	if err != nil {
		return err
	}
	for _, run := range runs {
		if err := s.advanceRun(ctx, run); err != nil {
			_ = s.store.SetRunStatus(ctx, run.ID, store.RunStatusFailed, err.Error())
			_ = s.store.AddLog(ctx, run.ID, "", store.LogLevelError, err.Error())
		}
	}
	return nil
}

func (s *Scheduler) advanceRun(ctx context.Context, run store.WorkflowRun) error {
	rec, err := s.store.GetWorkflowDefinition(ctx, run.WorkflowID)
	if err != nil {
		return err
	}
	def, err := workflow.DecodeStoredDefinition(rec)
	if err != nil {
		return err
	}
	nodes, err := s.store.ListNodes(ctx, run.ID)
	if err != nil {
		return err
	}
	node, state, ok := workflow.NextPendingNode(*def, nodes)
	if !ok {
		return s.store.SetRunStatus(ctx, run.ID, store.RunStatusSucceeded, "")
	}
	if run.Status == store.RunStatusPending {
		if err := s.store.SetRunStatus(ctx, run.ID, store.RunStatusRunning, ""); err != nil {
			return err
		}
	}
	if node.WaitEvent {
		return s.advanceWaitEvent(ctx, run, node, state)
	}
	return s.advanceCommand(ctx, run, rec.CWD, node)
}

func (s *Scheduler) advanceWaitEvent(ctx context.Context, run store.WorkflowRun, node *workflow.Node, state *store.WorkflowNode) error {
	event, ok, err := s.store.ConsumeEvent(ctx, run.ID, node.ID)
	if err != nil {
		return err
	}
	if !ok {
		// Waiting is durable so a later external event can wake this node after daemon restart.
		if state.Status != store.NodeStatusWaiting {
			if err := s.store.SetNodeStatus(ctx, run.ID, node.ID, store.NodeStatusWaiting, "", ""); err != nil {
				return err
			}
			if err := s.store.SetRunStatus(ctx, run.ID, store.RunStatusWaiting, ""); err != nil {
				return err
			}
			return s.store.AddLog(ctx, run.ID, node.ID, store.LogLevelInfo, "waiting for external event")
		}
		return s.store.SetRunStatus(ctx, run.ID, store.RunStatusWaiting, "")
	}
	updatedContext, err := workflow.ContextWithEvent(run.Context, node.ID, event.Body)
	if err != nil {
		return err
	}
	if err := s.store.UpdateRunContext(ctx, run.ID, updatedContext); err != nil {
		return err
	}
	if err := s.store.SetNodeStatus(ctx, run.ID, node.ID, store.NodeStatusSucceeded, event.Body, ""); err != nil {
		return err
	}
	if err := s.store.SetRunStatus(ctx, run.ID, store.RunStatusRunning, ""); err != nil {
		return err
	}
	return s.store.AddLog(ctx, run.ID, node.ID, store.LogLevelInfo, "external event received")
}

func (s *Scheduler) advanceCommand(ctx context.Context, run store.WorkflowRun, cwd string, node *workflow.Node) error {
	if err := s.store.SetNodeStatus(ctx, run.ID, node.ID, store.NodeStatusRunning, "", ""); err != nil {
		return err
	}
	if err := s.store.AddLog(ctx, run.ID, node.ID, store.LogLevelInfo, fmt.Sprintf("running command %q", node.Run.Command)); err != nil {
		return err
	}
	result, err := s.executor.Execute(ctx, *node, cwd, run.Context)
	if err != nil {
		_ = s.store.SetNodeStatus(ctx, run.ID, node.ID, store.NodeStatusFailed, result.Output, err.Error())
		_ = s.store.AddLog(ctx, run.ID, node.ID, store.LogLevelError, result.Output)
		return fmt.Errorf("node %s failed: %w", node.ID, err)
	}
	if err := s.store.SetNodeStatus(ctx, run.ID, node.ID, store.NodeStatusSucceeded, result.Output, ""); err != nil {
		return err
	}
	if result.Output != "" {
		return s.store.AddLog(ctx, run.ID, node.ID, store.LogLevelInfo, result.Output)
	}
	return s.store.AddLog(ctx, run.ID, node.ID, store.LogLevelInfo, "command completed")
}
