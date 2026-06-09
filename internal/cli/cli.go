package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/blingmoon/agentflow/internal/api"
	"github.com/blingmoon/agentflow/internal/daemon"
	"github.com/blingmoon/agentflow/internal/mcp"
	"github.com/blingmoon/agentflow/internal/store"
)

func Run(args []string) error {
	if len(args) == 0 {
		printUsage()
		return errors.New("missing command")
	}
	switch args[0] {
	case "install":
		return runInstall(args[1:])
	case "run":
		return runForeground(args[1:])
	case "start":
		return runStart(args[1:])
	case "status":
		return runSystemStatus(args[1:])
	case "stop":
		return runStop(args[1:])
	case "update":
		return runUpdate(args[1:])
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
  agentflow install [--addr 127.0.0.1:8947] [--db ~/.agentflow/agentflow.db]
  agentflow run --db ~/.agentflow/agentflow.db [--addr 127.0.0.1:8947] [--unix-socket path]
  agentflow start
  agentflow status [--addr 127.0.0.1:8947]
  agentflow stop [--addr 127.0.0.1:8947]
  agentflow update [--version latest] [--repo blingmoon/agentflow]
  agentflow workflow load flow.yaml [--description text] [--addr 127.0.0.1:8947]
  agentflow workflow load --content 'id: flow ...' [--description text] [--addr 127.0.0.1:8947]
  agentflow workflow list [--addr 127.0.0.1:8947]
  agentflow workflow versions research_flow [--addr 127.0.0.1:8947]
  agentflow workflow show research_flow --version 2 [--addr 127.0.0.1:8947]
  agentflow instance create --workflow research_flow [--version 2] [--context '{"key":"value"}'|--context-file context.json] [--addr 127.0.0.1:8947]
  agentflow instance list [--addr 127.0.0.1:8947]
  agentflow instance status <id> [--addr 127.0.0.1:8947]
  agentflow instance event <id> --node review [--event '{"approved":true}'|--event-file event.json] [--addr 127.0.0.1:8947]
  agentflow instance logs <id> [--addr 127.0.0.1:8947]
  agentflow mcp serve [--addr 127.0.0.1:8947]`)
}

func runSystemStatus(args []string) error {
	rest, addrValue := extractStringFlag(args, "addr", defaultAddr)
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	addr := fs.String("addr", addrValue, "daemon address")
	if err := fs.Parse(rest); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("expected: agentflow status")
	}
	var out api.SystemStatusResponse
	if err := NewClient(*addr).Do("GET", "/v1/status", nil, &out); err != nil {
		return err
	}
	return printSystemStatus(*addr, out)
}

func printSystemStatus(addr string, status api.SystemStatusResponse) error {
	fmt.Fprintf(os.Stdout, "daemon: %s\n", status.Status)
	fmt.Fprintf(os.Stdout, "addr: %s\n", addr)
	fmt.Fprintf(os.Stdout, "schema_version: %d\n", status.Store.SchemaVersion)
	fmt.Fprintf(os.Stdout, "supported_schema_version: %d\n", status.Store.SupportedSchemaVersion)
	fmt.Fprintf(os.Stdout, "workflow_definitions: %d\n", status.Store.WorkflowDefinitions)
	fmt.Fprintf(os.Stdout, "workflow_instances: %d\n", status.Store.WorkflowInstances)
	fmt.Fprintf(os.Stdout, "runnable_instances: %d\n", status.Store.RunnableInstances)
	fmt.Fprintf(os.Stdout, "waiting_instances: %d\n", status.Store.WaitingInstances)
	fmt.Fprintln(os.Stdout, "instances_by_status:")
	for _, instanceStatus := range []string{
		store.WorkflowInstanceStatusPending,
		store.WorkflowInstanceStatusRunning,
		store.WorkflowInstanceStatusWaiting,
		store.WorkflowInstanceStatusSucceeded,
		store.WorkflowInstanceStatusFailed,
		store.WorkflowInstanceStatusCanceled,
	} {
		fmt.Fprintf(os.Stdout, "  %s: %d\n", instanceStatus, status.Store.InstancesByStatus[instanceStatus])
	}
	return nil
}

func runStop(args []string) error {
	rest, addrValue := extractStringFlag(args, "addr", defaultAddr)
	fs := flag.NewFlagSet("stop", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	addr := fs.String("addr", addrValue, "daemon address")
	if err := fs.Parse(rest); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("expected: agentflow stop")
	}
	if *addr == defaultAddr {
		if stopped, err := stopManagedService(); err != nil {
			fmt.Fprintf(os.Stderr, "agentflow: service stop failed, trying daemon API: %v\n", err)
		} else if stopped {
			fmt.Fprintln(os.Stdout, "agentflow stopped")
			return nil
		}
	}
	if err := NewClient(*addr).Do("POST", "/v1/shutdown", nil, nil); err != nil {
		return err
	}
	fmt.Fprintln(os.Stdout, "agentflow stopping")
	return nil
}

func stopManagedService() (bool, error) {
	switch runtime.GOOS {
	case "darwin":
		home, err := os.UserHomeDir()
		if err != nil {
			return false, err
		}
		plist := filepath.Join(home, "Library", "LaunchAgents", "com.blingmoon.agentflow.plist")
		if _, err := os.Stat(plist); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return false, nil
			}
			return false, err
		}
		cmd := exec.Command("launchctl", "bootout", fmt.Sprintf("gui/%d", os.Getuid()), plist)
		if out, err := cmd.CombinedOutput(); err != nil {
			return false, fmt.Errorf("%s: %s", err, strings.TrimSpace(string(out)))
		}
		return true, nil
	case "linux":
		if _, err := exec.LookPath("systemctl"); err != nil {
			return false, nil
		}
		cmd := exec.Command("systemctl", "--user", "stop", "agentflow.service")
		if out, err := cmd.CombinedOutput(); err != nil {
			return false, fmt.Errorf("%s: %s", err, strings.TrimSpace(string(out)))
		}
		return true, nil
	default:
		return false, nil
	}
}

func runUpdate(args []string) error {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	version := fs.String("version", "latest", "release version to install")
	repo := fs.String("repo", "blingmoon/agentflow", "GitHub repository")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("expected: agentflow update")
	}
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve current executable: %w", err)
	}
	installDir := filepath.Dir(exe)
	tmp, err := os.CreateTemp("", "agentflow-install-*.sh")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if err := tmp.Close(); err != nil {
		return err
	}
	defer os.Remove(tmpPath)

	url := "https://raw.githubusercontent.com/blingmoon/agentflow/main/scripts/install.sh"
	curl := exec.Command("curl", "-fsSL", url, "-o", tmpPath)
	curl.Stdout = os.Stdout
	curl.Stderr = os.Stderr
	if err := curl.Run(); err != nil {
		return fmt.Errorf("download installer: %w", err)
	}
	cmd := exec.Command("sh", tmpPath)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = append(os.Environ(),
		"INSTALL_DIR="+installDir,
		"VERSION="+*version,
		"AGENTFLOW_REPO="+*repo,
	)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("run installer: %w", err)
	}
	fmt.Fprintf(os.Stdout, "agentflow updated in %s\n", installDir)
	return nil
}

func runInstall(args []string) error {
	rest, addrValue := extractStringFlag(args, "addr", defaultAddr)
	rest, dbValue := extractStringFlag(rest, "db", "")
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	addr := fs.String("addr", addrValue, "local HTTP listen address")
	db := fs.String("db", dbValue, "sqlite database path")
	if err := fs.Parse(rest); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("expected: agentflow install")
	}
	path, err := installManagedService(*addr, *db)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stdout, "agentflow service installed: %s\n", path)
	return nil
}

func runStart(args []string) error {
	fs := flag.NewFlagSet("start", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("expected: agentflow start")
	}
	if err := startManagedService(); err != nil {
		return err
	}
	fmt.Fprintln(os.Stdout, "agentflow started")
	return nil
}

func installManagedService(addr, db string) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("resolve current executable: %w", err)
	}
	if db == "" {
		defaultDB, err := daemon.DefaultDBPath()
		if err != nil {
			return "", err
		}
		db = defaultDB
	}
	switch runtime.GOOS {
	case "darwin":
		return installLaunchAgent(exe, addr, db)
	case "linux":
		return installSystemdUserService(exe, addr, db)
	default:
		return "", fmt.Errorf("agentflow install is only supported for macOS LaunchAgent and Linux systemd user services; use agentflow run for foreground mode")
	}
}

func startManagedService() error {
	switch runtime.GOOS {
	case "darwin":
		return startLaunchAgent()
	case "linux":
		return startSystemdUserService()
	default:
		return fmt.Errorf("agentflow start is only supported for macOS LaunchAgent and Linux systemd user services; use agentflow run for foreground mode")
	}
}

func installLaunchAgent(exe, addr, db string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Join(home, ".agentflow"), 0o755); err != nil {
		return "", err
	}
	launchAgents := filepath.Join(home, "Library", "LaunchAgents")
	if err := os.MkdirAll(launchAgents, 0o755); err != nil {
		return "", err
	}
	plist := filepath.Join(launchAgents, "com.blingmoon.agentflow.plist")
	body := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>com.blingmoon.agentflow</string>
  <key>ProgramArguments</key>
  <array>
    <string>%s</string>
    <string>run</string>
    <string>--db</string>
    <string>%s</string>
    <string>--addr</string>
    <string>%s</string>
  </array>
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <true/>
  <key>StandardOutPath</key>
  <string>%s</string>
  <key>StandardErrorPath</key>
  <string>%s</string>
</dict>
</plist>
`, exe, db, addr, filepath.Join(home, ".agentflow", "agentflow.out.log"), filepath.Join(home, ".agentflow", "agentflow.err.log"))
	if err := os.WriteFile(plist, []byte(body), 0o644); err != nil {
		return "", err
	}
	return plist, nil
}

func startLaunchAgent() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	plist := filepath.Join(home, "Library", "LaunchAgents", "com.blingmoon.agentflow.plist")
	if _, err := os.Stat(plist); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return errors.New("agentflow service is not installed; run agentflow install first")
		}
		return err
	}
	_ = exec.Command("launchctl", "bootstrap", fmt.Sprintf("gui/%d", os.Getuid()), plist).Run()
	if out, err := exec.Command("launchctl", "kickstart", fmt.Sprintf("gui/%d/com.blingmoon.agentflow", os.Getuid())).CombinedOutput(); err != nil {
		return fmt.Errorf("launchctl kickstart: %s: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func installSystemdUserService(exe, addr, db string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if _, err := exec.LookPath("systemctl"); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Join(home, ".agentflow"), 0o755); err != nil {
		return "", err
	}
	serviceDir := filepath.Join(home, ".config", "systemd", "user")
	if err := os.MkdirAll(serviceDir, 0o755); err != nil {
		return "", err
	}
	service := filepath.Join(serviceDir, "agentflow.service")
	body := fmt.Sprintf(`[Unit]
Description=agentflow local daemon

[Service]
ExecStart=%s run --db %s --addr %s
Restart=always
RestartSec=2

[Install]
WantedBy=default.target
`, exe, db, addr)
	if err := os.WriteFile(service, []byte(body), 0o644); err != nil {
		return "", err
	}
	if out, err := exec.Command("systemctl", "--user", "daemon-reload").CombinedOutput(); err != nil {
		return "", fmt.Errorf("systemctl daemon-reload: %s: %s", err, strings.TrimSpace(string(out)))
	}
	if out, err := exec.Command("systemctl", "--user", "enable", "agentflow.service").CombinedOutput(); err != nil {
		return "", fmt.Errorf("systemctl enable: %s: %s", err, strings.TrimSpace(string(out)))
	}
	return service, nil
}

func startSystemdUserService() error {
	if _, err := exec.LookPath("systemctl"); err != nil {
		return err
	}
	if out, err := exec.Command("systemctl", "--user", "start", "agentflow.service").CombinedOutput(); err != nil {
		return fmt.Errorf("systemctl start: %s: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func runForeground(args []string) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	defaultDB, _ := daemon.DefaultDBPath()
	db := fs.String("db", defaultDB, "sqlite database path")
	addr := fs.String("addr", defaultAddr, "local HTTP listen address")
	unixSocket := fs.String("unix-socket", "", "optional Unix socket path")
	if err := fs.Parse(args); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	server, err := daemon.New(ctx, daemon.Config{DBPath: *db, Addr: *addr, UnixSocket: *unixSocket})
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "agentflow listening on %s\n", *addr)
	fmt.Fprintf(os.Stderr, "agentflow dashboard available at http://%s/ui\n", *addr)
	return server.Serve(ctx)
}

func runWorkflow(args []string) error {
	if len(args) == 0 {
		return errors.New("expected workflow subcommand")
	}
	switch args[0] {
	case "load":
		return runWorkflowLoad(args[1:])
	case "list":
		return runWorkflowList(args[1:])
	case "versions":
		return runWorkflowVersions(args[1:])
	case "show":
		return runWorkflowShow(args[1:])
	default:
		return fmt.Errorf("unknown workflow subcommand %q", args[0])
	}
}

func runWorkflowLoad(args []string) error {
	rest, addrValue := extractStringFlag(args, "addr", defaultAddr)
	fs := flag.NewFlagSet("workflow load", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	addr := fs.String("addr", addrValue, "daemon address")
	content := fs.String("content", "", "inline workflow YAML or JSON")
	description := fs.String("description", "", "workflow version description")
	if err := fs.Parse(rest); err != nil {
		return err
	}
	if fs.NArg() > 1 {
		return errors.New("expected: agentflow workflow load <file> or agentflow workflow load --content '<yaml>'")
	}
	if fs.NArg() == 1 && *content != "" {
		return errors.New("workflow file and --content cannot both be set")
	}
	req := api.LoadWorkflowRequest{}
	if *content != "" {
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		req.Content = *content
		req.Description = *description
		req.Source = "inline.yaml"
		req.CWD = cwd
	} else if fs.NArg() == 1 {
		req.Path = fs.Arg(0)
		req.Description = *description
	} else {
		return errors.New("workflow file or --content is required")
	}
	var out api.LoadWorkflowResponse
	err := NewClient(*addr).Do("POST", "/v1/workflows/load", req, &out)
	if err != nil {
		return err
	}
	return printJSON(out)
}

func runWorkflowList(args []string) error {
	rest, addrValue := extractStringFlag(args, "addr", defaultAddr)
	fs := flag.NewFlagSet("workflow list", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	addr := fs.String("addr", addrValue, "daemon address")
	if err := fs.Parse(rest); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("expected: agentflow workflow list")
	}
	var out api.ListWorkflowsResponse
	if err := NewClient(*addr).Do("GET", "/v1/workflows", nil, &out); err != nil {
		return err
	}
	return printJSON(out)
}

func runWorkflowVersions(args []string) error {
	rest, addrValue := extractStringFlag(args, "addr", defaultAddr)
	fs := flag.NewFlagSet("workflow versions", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	addr := fs.String("addr", addrValue, "daemon address")
	if err := fs.Parse(rest); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("expected: agentflow workflow versions <workflow_id>")
	}
	var out api.ListWorkflowVersionsResponse
	if err := NewClient(*addr).Do("GET", "/v1/workflows/"+fs.Arg(0)+"/versions", nil, &out); err != nil {
		return err
	}
	return printJSON(out)
}

func runWorkflowShow(args []string) error {
	rest, addrValue := extractStringFlag(args, "addr", defaultAddr)
	rest, versionValue := extractStringFlag(rest, "version", "")
	fs := flag.NewFlagSet("workflow show", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	addr := fs.String("addr", addrValue, "daemon address")
	version := fs.String("version", versionValue, "workflow version")
	if err := fs.Parse(rest); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("expected: agentflow workflow show <workflow_id> --version <version>")
	}
	if *version == "" {
		return errors.New("--version is required")
	}
	var out any
	if err := NewClient(*addr).Do("GET", "/v1/workflows/"+fs.Arg(0)+"/versions/"+*version, nil, &out); err != nil {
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
	case "list":
		return runInstanceList(args[1:])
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
	workflowVersion := fs.Int("version", 0, "workflow version; defaults to latest")
	contextValue := fs.String("context", "", "context JSON string, JSON file path, or - for stdin")
	contextFile := fs.String("context-file", "", "context JSON file")
	addr := fs.String("addr", addrValue, "daemon address")
	if err := fs.Parse(rest); err != nil {
		return err
	}
	if *workflowID == "" {
		return errors.New("--workflow is required")
	}
	contextBody, err := readJSONInput(*contextValue, *contextFile, []byte("{}"))
	if err != nil {
		return err
	}
	var out api.CreateWorkflowInstanceResponse
	err = NewClient(*addr).Do("POST", "/v1/workflow-instances", api.CreateWorkflowInstanceRequest{WorkflowID: *workflowID, WorkflowVersion: *workflowVersion, Context: contextBody}, &out)
	if err != nil {
		return err
	}
	return printJSON(out)
}

func runInstanceList(args []string) error {
	rest, addrValue := extractStringFlag(args, "addr", defaultAddr)
	fs := flag.NewFlagSet("instance list", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	addr := fs.String("addr", addrValue, "daemon address")
	if err := fs.Parse(rest); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("expected: agentflow instance list")
	}
	var out api.ListWorkflowInstancesResponse
	if err := NewClient(*addr).Do("GET", "/v1/workflow-instances", nil, &out); err != nil {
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
	eventValueFlag := fs.String("event", eventValue, "event JSON string, JSON file path, or - for stdin")
	eventFile := fs.String("event-file", "", "event JSON file")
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
	eventBody, err := readJSONInput(*eventValueFlag, *eventFile, []byte("{}"))
	if err != nil {
		return err
	}
	var out any
	err = NewClient(*addr).Do("POST", "/v1/workflow-instances/"+fs.Arg(0)+"/events", api.SendEventRequest{NodeID: *nodeID, Event: eventBody}, &out)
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

func readJSONInput(value, file string, defaultValue []byte) (json.RawMessage, error) {
	if value != "" && file != "" {
		return nil, errors.New("use either inline JSON or a JSON file, not both")
	}
	var body []byte
	var err error
	switch {
	case file != "":
		body, err = os.ReadFile(file)
	case value == "-":
		body, err = io.ReadAll(os.Stdin)
	case value != "":
		if json.Valid([]byte(value)) {
			body = []byte(value)
			break
		}
		// Preserve the earlier CLI behavior where --context/--event accepted a file path.
		body, err = os.ReadFile(value)
		if err != nil {
			return nil, fmt.Errorf("inline JSON is invalid and %q is not readable as a file: %w", value, err)
		}
	default:
		body = defaultValue
	}
	if err != nil {
		return nil, err
	}
	if !json.Valid(body) {
		return nil, errors.New("JSON input is invalid")
	}
	return json.RawMessage(body), nil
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
