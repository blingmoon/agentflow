package workflow

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type CommandExecutor struct{}

type CommandResult struct {
	Output string
}

func (CommandExecutor) Execute(ctx context.Context, node Node, workflowCWD string, contextJSON string) (CommandResult, error) {
	args, err := RenderArgs(node.Run.Args, contextJSON)
	if err != nil {
		return CommandResult{}, err
	}
	command, err := RenderTemplate(node.Run.Command, contextJSON)
	if err != nil {
		return CommandResult{}, err
	}
	cwd := node.CWD
	if cwd == "" {
		cwd = workflowCWD
	}
	if !filepath.IsAbs(cwd) {
		cwd = filepath.Join(workflowCWD, cwd)
	}
	runCtx, cancel := context.WithTimeout(ctx, 24*time.Hour)
	defer cancel()
	cmd := exec.CommandContext(runCtx, command, args...)
	cmd.Dir = filepath.Clean(cwd)
	// CombinedOutput captures stdout and stderr so logs remain useful without a separate stream table.
	output, err := cmd.CombinedOutput()
	return CommandResult{Output: strings.TrimSpace(string(output))}, err
}
