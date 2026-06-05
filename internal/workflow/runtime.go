package workflow

import (
	"encoding/json"
	"fmt"

	"github.com/blingmoon/agentflow/internal/store"
)

func DecodeStoredDefinition(rec store.WorkflowDefinitionRecord) (*Definition, error) {
	return ParseDefinition([]byte(rec.Body), rec.Source)
}

func InitialNodes(runID string, def Definition) []store.WorkflowNode {
	nodes := make([]store.WorkflowNode, len(def.Nodes))
	for i, node := range def.Nodes {
		nodes[i] = store.WorkflowNode{
			RunID:  runID,
			NodeID: node.ID,
			Status: store.NodeStatusPending,
		}
	}
	return nodes
}

func NextPendingNode(def Definition, states []store.WorkflowNode) (*Node, *store.WorkflowNode, bool) {
	byID := map[string]store.WorkflowNode{}
	for _, state := range states {
		byID[state.NodeID] = state
	}
	for i := range def.Nodes {
		node := &def.Nodes[i]
		state, ok := byID[node.ID]
		if !ok {
			continue
		}
		if state.Status == store.NodeStatusPending || state.Status == store.NodeStatusWaiting {
			return node, &state, true
		}
		if state.Status == store.NodeStatusFailed || state.Status == store.NodeStatusCanceled {
			return nil, nil, false
		}
	}
	return nil, nil, false
}

func ContextWithEvent(contextJSON string, nodeID string, eventBody string) (string, error) {
	var ctx map[string]any
	if err := json.Unmarshal([]byte(contextJSON), &ctx); err != nil {
		return "", err
	}
	events, _ := ctx["events"].(map[string]any)
	if events == nil {
		events = map[string]any{}
		ctx["events"] = events
	}
	var eventValue any
	if err := json.Unmarshal([]byte(eventBody), &eventValue); err != nil {
		eventValue = eventBody
	}
	events[nodeID] = eventValue
	body, err := json.Marshal(ctx)
	if err != nil {
		return "", fmt.Errorf("marshal event context: %w", err)
	}
	return string(body), nil
}
