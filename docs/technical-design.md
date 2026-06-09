# agentflow Technical Design

## Positioning

agentflow is a local workflow and async task manager for agent and MCP scenarios. It is an installable local daemon with a CLI and MCP entrypoint, not just a Go package. Its main job is to let agents create resumable multi-step workflows, inspect state, send external events, and read logs.

## MVP Scope

The first version supports:

- A local daemon with SQLite persistence.
- A CLI that talks to the daemon API.
- A local Web UI served by the daemon for status and instance inspection.
- A single-process goroutine scheduler with an in-daemon worker queue.
- YAML/JSON workflow definitions.
- Command nodes and external-event wait nodes.
- An MCP stdio server that exposes workflow tools through the daemon API.

The first version does not implement clusters, a child-process worker pool, a complex plugin system, scheduled jobs, or a general Temporal replacement.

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
- `GET /v1/workflows`
- `GET /v1/workflows/{id}/versions`
- `GET /v1/workflows/{id}/versions/{version}`
- `GET /v1/status`
- `POST /v1/workflow-instances`
- `GET /v1/workflow-instances`
- `GET /v1/workflow-instances/{id}`
- `POST /v1/workflow-instances/{id}/events`
- `GET /v1/workflow-instances/{id}/logs`
- `POST /v1/workflow-instances/{id}/cancel`
- `POST /v1/shutdown`
- `GET /ui`
- `GET /healthz`

## SQLite Schema

SQLite stores durable workflow state:

- `schema_migrations`: applied schema migrations.
- `workflow_types`: workflow ID and latest immutable version.
- `workflow_versions`: versioned workflow name, description, source path, default cwd, body, body hash, and creation time.
- `workflow_definitions`: latest-definition compatibility table retained during the versioning transition.
- `workflow_instances`: workflow instance ID, workflow ID, workflow version, status, context, timestamps, and error.
- `node_instances`: per-workflow-instance node state, timestamps, error, and output.
- `event_instances`: external events sent to a workflow instance and node instance.
- `workflow_logs`: workflow-instance and node-instance logs emitted by scheduler and command execution.

The daemon creates or upgrades the schema at startup. Migrations are recorded in `schema_migrations`; if a database has a newer schema than the binary supports, the daemon refuses to start. For file-backed SQLite databases, the store creates a backup before applying pending migrations. Pending and running work is recoverable because state changes are committed before scheduling continues.

Loading a changed workflow definition creates a new immutable version. Creating an instance without a version uses the latest version; creating with a version pins the instance to that historical body. Runtime execution always resolves definitions by `(workflow_id, workflow_version)`, so later loads do not change already-created instances.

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

Workflow dependencies are explicit. `needs` defines incoming edges. A node without `needs` is a root node, even if it appears after other nodes in the file. Declaration order is only a deterministic tie-breaker for choosing among currently ready nodes; it is not an implicit dependency. Validation rejects unknown dependencies, self-dependencies, and cycles.

The current scheduler holds a workflow-instance-level lock and continuously advances ready node instances until the workflow instance reaches a waiting point, a terminal status, a noop decision, an error, or the per-instance step safety limit. Nodes without `needs` are semantically independent, but node-level parallel execution requires a later node-instance scheduler.

`run.command` executes a local command. `wait_event: true` pauses until `instance event` or the MCP event tool sends an event for that node.

Conditional branches use node-level `if` expressions:

```yaml
id: release_gate_flow
nodes:
  - id: smoke_tests
    run:
      command: sh
      args: ["-c", "echo run smoke tests for: {{ workflow.version }}"]

  - id: approval
    needs: [smoke_tests]
    wait_event: true

  - id: deploy
    needs: [approval]
    if: events.approval.approved == true
    run:
      command: sh
      args: ["-c", "echo deploy {{ workflow.version }}"]

  - id: rollback_note
    needs: [approval]
    if: events.approval.approved != true
    run:
      command: sh
      args: ["-c", "echo keep {{ workflow.version }} unreleased"]
```

The first condition evaluator is intentionally small. It supports `==` and `!=` against workflow context paths, booleans, quoted strings, and numbers. `workflow.` is optional for context paths, so `workflow.events.approval.approved == true` and `events.approval.approved == true` are equivalent.

Condition false marks the node `skipped`. If a dependency is `failed`, `canceled`, or `blocked`, downstream nodes become `blocked`.

Template expressions currently support simple context lookups in the form `{{ workflow.key }}`.

## Scheduler Semantics

The scheduler runs inside the daemon as a set of goroutines. A tick loop scans all runnable workflow instances, tries to acquire an in-memory lock for each workflow instance ID, and enqueues only locked instances onto a bounded worker queue. Worker goroutines consume that queue and keep asking the workflow graph runtime for the next decision until the workflow instance reaches a waiting point, a terminal status, a noop decision, an error, or the per-instance step safety limit. Each state transition is persisted before the next decision is evaluated.

The workflow instance lock is daemon-local memory, not a SQLite lease. It prevents duplicate processing inside one daemon process, including when a command node runs for a long time. It does not protect against two daemon processes pointing at the same SQLite database. Multi-daemon safety requires a future persistent claim/lease mechanism in SQLite.

Scheduler decisions are:

- `run`: execute a command node instance.
- `wait`: put a wait_event node into durable waiting state until an event is received.
- `skip`: mark a conditional node skipped when its `if` expression is false.
- `block`: mark a node blocked when one of its dependencies cannot produce usable output.
- `complete`: finish the workflow instance once every node instance is terminal.

Workflow instance status becomes `succeeded` when all node instances finish as `succeeded` or `skipped`. It becomes `failed` if the terminal graph contains any `failed`, `canceled`, or `blocked` node instance.

On daemon startup, `running` node instances and workflow instances are moved back to runnable state before scheduling resumes. If daemon shutdown interrupts a running command, the scheduler marks that node instance and workflow instance back to `pending` so the next daemon can retry it. This is intentionally conservative: the MVP does not try to reconnect to a command that was running in a previous daemon process.

## Command Execution

Command nodes execute with `os/exec`. The working directory is resolved in this order:

1. Node-level `cwd`.
2. Workflow-level `cwd`.
3. The directory containing the loaded workflow file.

The MVP does not enforce a command allowlist. Future versions should add local token support, command allowlists, and cwd restrictions.

Command execution is at-least-once across daemon shutdown. A command interrupted by shutdown may be retried after restart, so workflow authors should avoid non-idempotent command nodes or make their commands safe to re-run.

## MCP Tools

`agentflow mcp serve` uses MCP stdio. It exposes:

- `workflow_load`
- `workflow_create`
- `workflow_status`
- `workflow_send_event`
- `workflow_logs`
- `workflow_cancel`

Each tool calls the local daemon API instead of accessing SQLite directly.

`workflow_load` accepts either a repository file path or inline workflow content. It can also carry an optional description that is stored with the created workflow version. `workflow_create` accepts an optional workflow version; if omitted, the daemon creates the instance from the latest loaded version.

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
