package mcp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/blingmoon/agentflow/internal/api"
)

type APICall func(method, path string, in any, out any) error

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type toolCallParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

type toolResult struct {
	Content []toolContent `json:"content"`
	IsError bool          `json:"isError,omitempty"`
}

type toolContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

func Serve(in io.Reader, out io.Writer, call APICall) error {
	scanner := bufio.NewScanner(in)
	writer := bufio.NewWriter(out)
	defer writer.Flush()
	for scanner.Scan() {
		var req request
		if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
			continue
		}
		if req.ID == nil {
			continue
		}
		res := handle(req, call)
		data, err := json.Marshal(res)
		if err != nil {
			return err
		}
		if _, err := writer.Write(append(data, '\n')); err != nil {
			return err
		}
		if err := writer.Flush(); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func handle(req request, call APICall) response {
	switch req.Method {
	case "initialize":
		return ok(req, map[string]any{
			"protocolVersion": "2024-11-05",
			"capabilities": map[string]any{
				"tools": map[string]any{},
			},
			"serverInfo": map[string]any{"name": "agentflow", "version": "0.1.0"},
		})
	case "tools/list":
		return ok(req, map[string]any{"tools": tools()})
	case "tools/call":
		result, err := callTool(req.Params, call)
		if err != nil {
			return ok(req, toolResult{IsError: true, Content: []toolContent{{Type: "text", Text: err.Error()}}})
		}
		return ok(req, result)
	default:
		return fail(req, -32601, "method not found")
	}
}

func tools() []map[string]any {
	return []map[string]any{
		tool("workflow_load", "Load a YAML or JSON workflow definition", map[string]any{"path": schemaString("Workflow file path"), "content": schemaString("Inline workflow YAML or JSON"), "description": schemaString("Workflow version description")}),
		tool("workflow_create", "Create a workflow instance", map[string]any{"workflow_id": schemaString("Workflow ID"), "workflow_version": map[string]any{"type": "integer"}, "context": map[string]any{"type": "object"}}),
		tool("workflow_status", "Get workflow instance status", map[string]any{"id": schemaString("Workflow instance ID")}),
		tool("workflow_send_event", "Send an external event to a waiting node instance", map[string]any{"id": schemaString("Workflow instance ID"), "node_id": schemaString("Node ID"), "event": map[string]any{"type": "object"}}),
		tool("workflow_logs", "Get workflow instance logs", map[string]any{"id": schemaString("Workflow instance ID")}),
		tool("workflow_cancel", "Cancel a workflow instance", map[string]any{"id": schemaString("Workflow instance ID")}),
	}
}

func tool(name, description string, props map[string]any) map[string]any {
	required := make([]string, 0, len(props))
	for key := range props {
		if key != "context" && key != "event" && key != "content" && key != "description" && key != "path" && key != "workflow_version" {
			required = append(required, key)
		}
	}
	return map[string]any{
		"name":        name,
		"description": description,
		"inputSchema": map[string]any{
			"type":       "object",
			"properties": props,
			"required":   required,
		},
	}
}

func schemaString(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

func callTool(params json.RawMessage, call APICall) (toolResult, error) {
	var p toolCallParams
	if err := json.Unmarshal(params, &p); err != nil {
		return toolResult{}, err
	}
	var data any
	switch p.Name {
	case "workflow_load":
		var args struct {
			Path        string `json:"path"`
			Content     string `json:"content"`
			Description string `json:"description"`
		}
		if err := json.Unmarshal(p.Arguments, &args); err != nil {
			return toolResult{}, err
		}
		var out api.LoadWorkflowResponse
		err := call(http.MethodPost, "/v1/workflows/load", api.LoadWorkflowRequest{Path: args.Path, Content: args.Content, Description: args.Description, Source: "mcp-inline.yaml"}, &out)
		data = out
		return textResult(data), err
	case "workflow_create":
		var args struct {
			WorkflowID      string          `json:"workflow_id"`
			WorkflowVersion int             `json:"workflow_version"`
			Context         json.RawMessage `json:"context"`
		}
		if err := json.Unmarshal(p.Arguments, &args); err != nil {
			return toolResult{}, err
		}
		var out api.CreateWorkflowInstanceResponse
		err := call(http.MethodPost, "/v1/workflow-instances", api.CreateWorkflowInstanceRequest{WorkflowID: args.WorkflowID, WorkflowVersion: args.WorkflowVersion, Context: args.Context}, &out)
		data = out
		return textResult(data), err
	case "workflow_status":
		var args struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(p.Arguments, &args); err != nil {
			return toolResult{}, err
		}
		var out any
		err := call(http.MethodGet, "/v1/workflow-instances/"+args.ID, nil, &out)
		data = out
		return textResult(data), err
	case "workflow_send_event":
		var args struct {
			ID     string          `json:"id"`
			NodeID string          `json:"node_id"`
			Event  json.RawMessage `json:"event"`
		}
		if err := json.Unmarshal(p.Arguments, &args); err != nil {
			return toolResult{}, err
		}
		var out any
		err := call(http.MethodPost, "/v1/workflow-instances/"+args.ID+"/events", api.SendEventRequest{NodeID: args.NodeID, Event: args.Event}, &out)
		data = out
		return textResult(data), err
	case "workflow_logs":
		var args struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(p.Arguments, &args); err != nil {
			return toolResult{}, err
		}
		var out any
		err := call(http.MethodGet, "/v1/workflow-instances/"+args.ID+"/logs", nil, &out)
		data = out
		return textResult(data), err
	case "workflow_cancel":
		var args struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(p.Arguments, &args); err != nil {
			return toolResult{}, err
		}
		var out api.CancelWorkflowInstanceResponse
		err := call(http.MethodPost, "/v1/workflow-instances/"+args.ID+"/cancel", nil, &out)
		data = out
		return textResult(data), err
	default:
		return toolResult{}, fmt.Errorf("unknown tool %q", p.Name)
	}
}

func textResult(value any) toolResult {
	data, _ := json.MarshalIndent(value, "", "  ")
	return toolResult{Content: []toolContent{{Type: "text", Text: string(data)}}}
}

func ok(req request, result any) response {
	return response{JSONRPC: "2.0", ID: req.ID, Result: result}
}

func fail(req request, code int, message string) response {
	return response{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: code, Message: message}}
}
