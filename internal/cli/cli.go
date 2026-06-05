package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"

	"github.com/blingmoon/agentflow/internal/api"
	"github.com/blingmoon/agentflow/internal/daemon"
	"github.com/blingmoon/agentflow/internal/mcp"
)

func Run(args []string) error {
	if len(args) == 0 {
		printUsage()
		return errors.New("missing command")
	}
	switch args[0] {
	case "daemon":
		return runDaemon(args[1:])
	case "workflow":
		return runWorkflow(args[1:])
	case "instance":
		return runInstance(args[1:])
	case "mcp":
		return runMCP(args[1:])
	case "help", "-h", "--help":
		printUsage()
		return nil
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func PrintError(err error) {
	fmt.Fprintln(os.Stderr, "agentflow:", err)
}

func printUsage() {
	fmt.Fprintln(os.Stderr, `agentflow commands:
  agentflow daemon run --db ~/.agentflow/agentflow.db [--addr 127.0.0.1:8947] [--unix-socket path]
  agentflow workflow load flow.yaml [--addr 127.0.0.1:8947]
  agentflow instance create --workflow research_flow --context context.json [--addr 127.0.0.1:8947]
  agentflow instance status <id> [--addr 127.0.0.1:8947]
  agentflow instance event <id> --node review --event event.json [--addr 127.0.0.1:8947]
  agentflow instance logs <id> [--addr 127.0.0.1:8947]
  agentflow mcp serve [--addr 127.0.0.1:8947]`)
}

func runDaemon(args []string) error {
	if len(args) == 0 || args[0] != "run" {
		return errors.New("expected: agentflow daemon run")
	}
	fs := flag.NewFlagSet("daemon run", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	defaultDB, _ := daemon.DefaultDBPath()
	db := fs.String("db", defaultDB, "sqlite database path")
	addr := fs.String("addr", defaultAddr, "local HTTP listen address")
	unixSocket := fs.String("unix-socket", "", "optional Unix socket path")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	server, err := daemon.New(ctx, daemon.Config{DBPath: *db, Addr: *addr, UnixSocket: *unixSocket})
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "agentflow daemon listening on %s\n", *addr)
	return server.Serve(ctx)
}

func runWorkflow(args []string) error {
	if len(args) == 0 || args[0] != "load" {
		return errors.New("expected: agentflow workflow load <file>")
	}
	rest, addrValue := extractStringFlag(args[1:], "addr", defaultAddr)
	fs := flag.NewFlagSet("workflow load", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	addr := fs.String("addr", addrValue, "daemon address")
	if err := fs.Parse(rest); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("workflow file is required")
	}
	var out api.LoadWorkflowResponse
	err := NewClient(*addr).Do("POST", "/v1/workflows/load", api.LoadWorkflowRequest{Path: fs.Arg(0)}, &out)
	if err != nil {
		return err
	}
	return printJSON(out)
}

func runInstance(args []string) error {
	if len(args) == 0 {
		return errors.New("expected instance subcommand")
	}
	switch args[0] {
	case "create":
		return runCreate(args[1:])
	case "status":
		return runStatus(args[1:])
	case "event":
		return runEvent(args[1:])
	case "logs":
		return runLogs(args[1:])
	default:
		return fmt.Errorf("unknown instance subcommand %q", args[0])
	}
}

func runCreate(args []string) error {
	rest, addrValue := extractStringFlag(args, "addr", defaultAddr)
	fs := flag.NewFlagSet("instance create", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	workflowID := fs.String("workflow", "", "workflow id")
	contextPath := fs.String("context", "", "context JSON file")
	addr := fs.String("addr", addrValue, "daemon address")
	if err := fs.Parse(rest); err != nil {
		return err
	}
	if *workflowID == "" {
		return errors.New("--workflow is required")
	}
	contextBody := json.RawMessage(`{}`)
	if *contextPath != "" {
		body, err := os.ReadFile(*contextPath)
		if err != nil {
			return err
		}
		contextBody = body
	}
	var out api.CreateWorkflowInstanceResponse
	err := NewClient(*addr).Do("POST", "/v1/workflow-instances", api.CreateWorkflowInstanceRequest{WorkflowID: *workflowID, Context: contextBody}, &out)
	if err != nil {
		return err
	}
	return printJSON(out)
}

func runStatus(args []string) error {
	rest, addrValue := extractStringFlag(args, "addr", defaultAddr)
	fs := flag.NewFlagSet("instance status", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	addr := fs.String("addr", addrValue, "daemon address")
	if err := fs.Parse(rest); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("workflow instance id is required")
	}
	var out any
	if err := NewClient(*addr).Do("GET", "/v1/workflow-instances/"+fs.Arg(0), nil, &out); err != nil {
		return err
	}
	return printJSON(out)
}

func runEvent(args []string) error {
	rest, addrValue := extractStringFlag(args, "addr", defaultAddr)
	rest, nodeValue := extractStringFlag(rest, "node", "")
	rest, eventValue := extractStringFlag(rest, "event", "")
	fs := flag.NewFlagSet("instance event", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	nodeID := fs.String("node", nodeValue, "node id")
	eventPath := fs.String("event", eventValue, "event JSON file")
	addr := fs.String("addr", addrValue, "daemon address")
	if err := fs.Parse(rest); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("workflow instance id is required")
	}
	if *nodeID == "" {
		return errors.New("--node is required")
	}
	eventBody := json.RawMessage(`{}`)
	if *eventPath != "" {
		body, err := os.ReadFile(*eventPath)
		if err != nil {
			return err
		}
		eventBody = body
	}
	var out any
	err := NewClient(*addr).Do("POST", "/v1/workflow-instances/"+fs.Arg(0)+"/events", api.SendEventRequest{NodeID: *nodeID, Event: eventBody}, &out)
	if err != nil {
		return err
	}
	return printJSON(out)
}

func runLogs(args []string) error {
	rest, addrValue := extractStringFlag(args, "addr", defaultAddr)
	fs := flag.NewFlagSet("instance logs", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	addr := fs.String("addr", addrValue, "daemon address")
	if err := fs.Parse(rest); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("workflow instance id is required")
	}
	var out any
	if err := NewClient(*addr).Do("GET", "/v1/workflow-instances/"+fs.Arg(0)+"/logs", nil, &out); err != nil {
		return err
	}
	return printJSON(out)
}

func runMCP(args []string) error {
	if len(args) == 0 || args[0] != "serve" {
		return errors.New("expected: agentflow mcp serve")
	}
	fs := flag.NewFlagSet("mcp serve", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	addr := fs.String("addr", defaultAddr, "daemon address")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	return mcp.Serve(os.Stdin, os.Stdout, NewClient(*addr).Do)
}

func printJSON(value any) error {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

func extractStringFlag(args []string, name string, defaultValue string) ([]string, string) {
	long := "--" + name
	value := defaultValue
	rest := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == long && i+1 < len(args) {
			value = args[i+1]
			i++
			continue
		}
		if strings.HasPrefix(arg, long+"=") {
			value = strings.TrimPrefix(arg, long+"=")
			continue
		}
		rest = append(rest, arg)
	}
	return rest, value
}
