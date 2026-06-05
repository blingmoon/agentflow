package workflow

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/blingmoon/agentflow/internal/store"
)

type NodeDecision struct {
	Node   *Node
	State  *store.NodeInstance
	Action string
	Reason string
}

const (
	NodeActionRun      = "run"
	NodeActionWait     = "wait"
	NodeActionSkip     = "skip"
	NodeActionBlock    = "block"
	NodeActionNoop     = "noop"
	NodeActionComplete = "complete"
)

func Dependencies(def Definition) map[string][]string {
	deps := map[string][]string{}
	for _, node := range def.Nodes {
		// Dependencies are explicit only. A node without needs is a root node, even
		// when it appears after other nodes in the definition.
		deps[node.ID] = append([]string(nil), node.Needs...)
	}
	return deps
}

func ValidateAcyclic(def Definition) error {
	deps := Dependencies(def)
	visiting := map[string]bool{}
	visited := map[string]bool{}
	var visit func(string) error
	visit = func(id string) error {
		if visiting[id] {
			return fmt.Errorf("workflow graph contains a cycle at node %q", id)
		}
		if visited[id] {
			return nil
		}
		visiting[id] = true
		for _, dep := range deps[id] {
			if err := visit(dep); err != nil {
				return err
			}
		}
		visiting[id] = false
		visited[id] = true
		return nil
	}
	for _, node := range def.Nodes {
		if err := visit(node.ID); err != nil {
			return err
		}
	}
	return nil
}

func NextNodeDecision(def Definition, states []store.NodeInstance, contextJSON string) (NodeDecision, error) {
	byID := map[string]*store.NodeInstance{}
	for i := range states {
		byID[states[i].NodeID] = &states[i]
	}
	deps := Dependencies(def)
	// Declaration order is only a deterministic tie-breaker among currently ready nodes.
	for i := range def.Nodes {
		node := &def.Nodes[i]
		state, ok := byID[node.ID]
		if !ok {
			continue
		}
		switch state.Status {
		case store.NodeInstanceStatusSucceeded, store.NodeInstanceStatusSkipped, store.NodeInstanceStatusBlocked, store.NodeInstanceStatusFailed, store.NodeInstanceStatusCanceled, store.NodeInstanceStatusRunning:
			continue
		}
		blocked := false
		ready := true
		for _, depID := range deps[node.ID] {
			dep, ok := byID[depID]
			if !ok {
				ready = false
				break
			}
			switch dep.Status {
			case store.NodeInstanceStatusSucceeded, store.NodeInstanceStatusSkipped:
			case store.NodeInstanceStatusFailed, store.NodeInstanceStatusCanceled, store.NodeInstanceStatusBlocked:
				blocked = true
			default:
				ready = false
			}
		}
		if blocked {
			return NodeDecision{Node: node, State: state, Action: NodeActionBlock, Reason: "dependency failed, canceled, or blocked"}, nil
		}
		if !ready {
			continue
		}
		if strings.TrimSpace(node.If) != "" {
			ok, err := EvaluateCondition(node.If, contextJSON)
			if err != nil {
				return NodeDecision{}, fmt.Errorf("node %s if condition failed: %w", node.ID, err)
			}
			if !ok {
				return NodeDecision{Node: node, State: state, Action: NodeActionSkip, Reason: "condition evaluated false"}, nil
			}
		}
		if node.WaitEvent {
			return NodeDecision{Node: node, State: state, Action: NodeActionWait}, nil
		}
		return NodeDecision{Node: node, State: state, Action: NodeActionRun}, nil
	}
	if allNodesTerminal(states) {
		return NodeDecision{Action: NodeActionComplete}, nil
	}
	return NodeDecision{Action: NodeActionNoop}, nil
}

func EvaluateCondition(expr string, contextJSON string) (bool, error) {
	op := ""
	if strings.Contains(expr, "==") {
		op = "=="
	} else if strings.Contains(expr, "!=") {
		op = "!="
	} else {
		return false, fmt.Errorf("unsupported condition %q", expr)
	}
	parts := strings.SplitN(expr, op, 2)
	if len(parts) != 2 {
		return false, fmt.Errorf("invalid condition %q", expr)
	}
	left := strings.TrimSpace(parts[0])
	rightRaw := strings.TrimSpace(parts[1])
	right, err := parseLiteral(rightRaw)
	if err != nil {
		return false, err
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(contextJSON), &data); err != nil {
		return false, err
	}
	left = strings.TrimPrefix(left, "workflow.")
	value, ok := lookup(data, strings.Split(left, "."))
	if !ok {
		value = nil
	}
	equal := fmt.Sprint(value) == fmt.Sprint(right)
	switch rv := right.(type) {
	case bool:
		if lv, ok := value.(bool); ok {
			equal = lv == rv
		}
	case float64:
		if lv, ok := value.(float64); ok {
			equal = lv == rv
		}
	}
	if op == "!=" {
		return !equal, nil
	}
	return equal, nil
}

func parseLiteral(value string) (any, error) {
	if value == "true" {
		return true, nil
	}
	if value == "false" {
		return false, nil
	}
	if strings.HasPrefix(value, `"`) && strings.HasSuffix(value, `"`) {
		return strings.Trim(value, `"`), nil
	}
	if n, err := strconv.ParseFloat(value, 64); err == nil {
		return n, nil
	}
	return strings.Trim(value, `"`), nil
}

func allNodesTerminal(states []store.NodeInstance) bool {
	if len(states) == 0 {
		return false
	}
	for _, state := range states {
		switch state.Status {
		case store.NodeInstanceStatusSucceeded, store.NodeInstanceStatusSkipped, store.NodeInstanceStatusBlocked, store.NodeInstanceStatusFailed, store.NodeInstanceStatusCanceled:
		default:
			return false
		}
	}
	return true
}
