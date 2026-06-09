# agentflow Roadmap

This document records the expected product direction for agentflow. It is a planning reference, not a compatibility promise.

## North Star

agentflow should become a local async workflow runtime for agents: durable, inspectable, event-driven, and easy to connect from multiple agent clients.

The project should stay focused on local agent workflows. It should not drift into a general Temporal replacement or a cloud orchestration platform.

## Completed Baseline

These capabilities are already part of the current baseline and should not be treated as future scope:

- Local daemon with CLI, HTTP API, MCP server, and local dashboard.
- Durable SQLite workflow instances, node state, logs, external events, and schema migrations.
- Versioned workflow definitions with descriptions, history listing, and pinned instance creation.
- DAG dependencies with `needs`, conditional branches with `if`, and explicit wait-event nodes.
- `agentflow install`, `start`, `run`, `stop`, `status`, and `update`.
- `workflow load`, `workflow list`, `workflow versions`, `workflow show`, `instance list`, `instance status`, `instance event`, and `instance logs`.
- Inline workflow, context, and event input for ad hoc CLI usage.
- Three executable examples with Mermaid flowcharts.
- Codex skill and MCP integration docs.

## Near-Term Goals

These are the next capabilities that make the current MVP more useful without changing the core architecture.

- Release and install flow:
  - Publish GitHub Releases from tags.
  - Verify `install.sh` and `install-all.sh` against real release assets.
  - Add uninstall scripts for daemon service, MCP config, and Codex skill.
- Daemon operations:
  - Show DB path, schema version, service mode, and scheduler health in `agentflow status`.
  - Improve `agentflow stop` for supported local service managers.
- Workflow usability:
  - Improve `workflow list`, `workflow show`, and `instance list` with compact table output.
  - Add workflow version diff and rollback-friendly inspection.
  - Add better validation errors for unknown template keys, duplicate IDs, and invalid node shapes.
- MCP quality:
  - Add structured output for tool results instead of text-only JSON.
  - Add workflow list/version tools so MCP clients do not need to infer existing workflow state from CLI output.
  - Keep Claude Code as the primary non-Codex MCP target.
- Runtime safety:
  - Add command timeout per node.
  - Add max output size and log truncation policy.
  - Add clearer error states for command not found, non-zero exit, invalid cwd, and canceled workflow instances.

## Agent-Native Workflow Features

These features define the product value beyond wrapping shell commands.

- Cross-agent continuity:
  - One agent can create a workflow instance, another can inspect it, send events, or continue it.
  - Workflow instances should be identifiable by stable IDs and human-readable names.
- Event-driven continuation:
  - `wait_event` should support typed event schemas.
  - Waiting nodes should expose expected input hints to agents.
  - Events should be queryable and auditable.
- Agent workflow templates:
  - Promote proven examples into reusable workflow templates for research, coding, review, and release tasks.
  - Allow agents to instantiate templates with context rather than generate YAML from scratch every time.
- Context evolution:
  - Support explicit context updates between nodes.
  - Preserve event payloads, command outputs, and selected artifacts in workflow instance context.
  - Keep context inspectable without requiring agents to parse raw logs.

## Mid-Term Goals

These require more design work but still fit the local-first positioning.

- Workflow graph:
  - Add richer branch expressions beyond the current `==` / `!=` context checks.
  - Add graph diagnostics for why a node is waiting, skipped, or blocked.
  - Support retry policy per node.
- Execution model:
  - Add persistent SQLite claim/lease fields so scheduling remains safe if two daemons point at the same DB.
  - Add a child-process worker pool while keeping single-node local deployment.
  - Add cancellation that terminates running commands.
  - Add concurrency limits per workflow and globally.
- Local API options:
  - Make Unix socket a first-class CLI/MCP connection option.
  - Add optional local auth token for HTTP.
  - Add API versioning once the client surface stabilizes.
- Security controls:
  - Add command allowlists.
  - Add cwd restrictions.
  - Add environment variable allowlists.
  - Add redaction for secrets in logs.
- Observability:
  - Add structured logs.
  - Add workflow instance timeline output.
  - Add exportable JSON diagnostics for bug reports.

## Longer-Term Goals

These are useful but should not distract from proving the core agent workflow value.

- Web UI:
  - Improve the local dashboard with search, filters, and compact version-aware tables.
  - Add richer workflow graph diagnostics and timeline views.
  - Add workflow version selectors and history views for workflow and instance pages.
- Scheduling:
  - Cron-like scheduled workflow instances.
  - Delayed event or delayed node execution.
- Rich node actions:
  - Built-in HTTP request action.
  - Built-in MCP tool call action.
  - File/artifact action.
  - Agent handoff action.
- Distribution:
  - Homebrew formula.
  - Signed macOS binaries.
  - Windows service install support.
  - Package manager integrations where demand is proven.

## Non-Goals

These are intentionally out of scope unless the project direction changes.

- Distributed cluster scheduling.
- Cloud-hosted managed agentflow service.
- Full Temporal/Cadence compatibility.
- Arbitrary plugin marketplace.
- Replacing CI systems.
- Replacing shell scripts for simple one-shot tasks.

## Validation Milestones

The roadmap should be validated through real workflows before adding broad platform features.

1. Research workflow:
   - Search or collect data.
   - Summarize.
   - Wait for human review.
   - Continue to produce a final report.
2. Coding workflow:
   - Run tests.
   - Capture failure logs.
   - Wait for agent or human decision.
   - Continue after event input.
3. Multi-agent workflow:
   - Codex creates a workflow instance.
   - Claude Code inspects it.
   - Another client sends the event.
   - Original agent reads final logs.

If these workflows do not feel materially better than restarting a conversation or running a shell script manually, the product direction should be reconsidered.
