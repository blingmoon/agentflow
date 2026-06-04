# agentflow Technical Design

## Positioning

agentflow is a local workflow and async task manager for agent and MCP scenarios. It is an installable local daemon with a CLI and MCP entrypoint, not just a Go package. Its main job is to let agents create resumable multi-step workflows, inspect state, send external events, and read logs.

## MVP Scope

The first version supports:

- A local daemon with SQLite persistence.
- A CLI that talks to the daemon API.
- A single-process goroutine scheduler.
- YAML/JSON workflow definitions.
- Command nodes and external-event wait nodes.
- An MCP stdio server that exposes workflow tools through the daemon API.

The first version does not implement clusters, a child-process worker pool, a web UI, a complex plugin system, scheduled jobs, or a general Temporal replacement.

## Architecture

The runtime shape is:

```text
CLI / MCP
   -> local daemon API
      -> SQLite store
      -> scheduler
      -> workflow executor
```

The daemon owns scheduling and persistence. CLI and MCP commands do not write SQLite directly; they call the daemon API so all entrypoints share the same behavior.

## Local API

The default daemon API is local HTTP on `127.0.0.1:8947`. A Unix socket listener is available through a daemon option for local integrations that prefer sockets.

The MVP HTTP API includes:

- `POST /v1/workflows/load`
- `POST /v1/runs`
- `GET /v1/runs/{id}`
- `POST /v1/runs/{id}/events`
- `GET /v1/runs/{id}/logs`
- `POST /v1/runs/{id}/cancel`
- `GET /healthz`

## SQLite Schema

SQLite stores durable workflow state:

- `schema_version`: current schema version.
- `workflow_definitions`: workflow ID, name, source path, default cwd, and definition body.
- `workflow_runs`: run ID, workflow ID, status, context, timestamps, and error.
- `workflow_nodes`: per-run node state, timestamps, error, and output.
- `workflow_events`: external events sent to a run/node.
- `workflow_logs`: run/node logs emitted by scheduler and command execution.

The daemon creates or upgrades the schema at startup. Pending and running work is recoverable because state changes are committed before scheduling continues.

## Workflow DSL

Definitions may be YAML or JSON:

```yaml
id: research_flow
name: Research Flow
cwd: /optional/workdir
nodes:
  - id: search
    name: Search
    run:
      command: python
      args: ["scripts/search.py", "{{ workflow.query }}"]

  - id: summarize
    name: Summarize
    run:
      command: python
      args: ["scripts/summarize.py"]

  - id: review
    name: Review
    wait_event: true
```

Nodes run in declaration order for the MVP. `run.command` executes a local command. `wait_event: true` pauses until `run event` or the MCP event tool sends an event for that node.

Template expressions currently support simple context lookups in the form `{{ workflow.key }}`.

## Scheduler Semantics

The scheduler runs as a goroutine inside the daemon. It periodically claims runnable workflow runs, advances one node at a time, and persists every state transition.

On daemon startup, `running` nodes and runs are moved back to runnable state before scheduling resumes. This is intentionally conservative: the MVP does not try to reconnect to a command that was running in a previous daemon process.

## Command Execution

Command nodes execute with `os/exec`. The working directory is resolved in this order:

1. Node-level `cwd`.
2. Workflow-level `cwd`.
3. The directory containing the loaded workflow file.

The MVP does not enforce a command allowlist. Future versions should add local token support, command allowlists, and cwd restrictions.

## MCP Tools

`agentflow mcp serve` uses MCP stdio. It exposes:

- `workflow_load`
- `workflow_create`
- `workflow_status`
- `workflow_send_event`
- `workflow_logs`
- `workflow_cancel`

Each tool calls the local daemon API instead of accessing SQLite directly.

## Test Strategy

Tests cover:

- YAML/JSON parsing and validation.
- Template rendering.
- SQLite schema creation and CRUD.
- Scheduler state transitions for command and wait-event nodes.
- Daemon API integration with a temporary database.
- CLI smoke coverage with temporary files and directories.

## Roadmap

Expected future directions are tracked in [roadmap.md](roadmap.md). The roadmap is intentionally separate from the MVP design so future goals do not accidentally become current behavior guarantees.
