package workflow

import (
	"encoding/json"
	"fmt"

	"github.com/blingmoon/agentflow/internal/store"
)

func DecodeStoredDefinition(rec store.WorkflowDefinitionRecord) (*Definition, error) {
	return ParseDefinition([]byte(rec.Body), rec.Source)
}

func InitialNodeInstances(workflowInstanceID string, def Definition) []store.NodeInstance {
	nodes := make([]store.NodeInstance, len(def.Nodes))
	for i, node := range def.Nodes {
		nodes[i] = store.NodeInstance{
			WorkflowInstanceID: workflowInstanceID,
			NodeID:             node.ID,
			Status:             store.NodeInstanceStatusPending,
		}
	}
	return nodes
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
