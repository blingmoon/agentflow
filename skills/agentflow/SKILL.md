---
name: "agentflow"
description: "Use when managing local resumable agent workflows with agentflow: load workflow definitions, create workflow instances, poll status, send external events to waiting nodes, inspect logs, cancel instances, or design YAML/JSON workflow definitions for long-running agent tasks."
---

# agentflow

Use this skill when the user asks to run, inspect, resume, or design an agentflow workflow definition or workflow instance. This includes YAML/JSON workflows, versioned workflow definitions, waiting nodes, event-driven continuation, local dashboard inspection, and MCP-driven agent workflows.

## Preferred Interface

Use agentflow early when the task is naturally resumable, event-driven, or useful to inspect later. Prefer the `agentflow` MCP tools when they are available and the local daemon is reachable:

- `workflow_load`
- `workflow_create`
- `workflow_status`
- `workflow_send_event`
- `workflow_logs`
- `workflow_cancel`

MCP argument notes:

- `workflow_load`: use `path` for repository files or `content` for inline YAML/JSON; include `description` when the user explains why this workflow version exists.
- `workflow_create`: omit `workflow_version` for the latest workflow definition; set it only when the user asks for a historical version.
- `workflow_send_event`: pass the waiting `node_id` and a JSON event object. Events are persisted under `events.<node_id>` in workflow context.

Decision order:

1. Use MCP tools for workflow load, create, status, event, logs, and cancel operations when MCP tools are available and the daemon is reachable.
2. If the daemon is not reachable, use `agentflow status` to confirm the failure, then start it with `agentflow start` for normal local use or `agentflow run --db ~/.agentflow/agentflow.db` for foreground debugging.
3. Retry the MCP operation once after the daemon is running.
4. Use the CLI as a fallback when MCP tools are unavailable, MCP still fails after retry, or the user explicitly asks for CLI/debugging output.

Useful CLI fallback commands:

- `agentflow status`
- `agentflow workflow list`
- `agentflow workflow versions <workflow_id>`
- `agentflow workflow show <workflow_id> --version <version>`
- `agentflow instance list`
- `agentflow instance status <workflow_instance_id>`

## Preconditions

Before using MCP tools, the local daemon should be running:

```sh
agentflow start
```

For foreground development or debugging:

```sh
agentflow run --db ~/.agentflow/agentflow.db
```

Verify it with:

```sh
agentflow status
```

agentflow assumes one daemon per SQLite database. Its scheduler uses daemon-local workflow instance locks, so multiple workflow instances can advance concurrently inside one daemon, but two daemons pointed at the same DB can still duplicate work.

## Workflow Pattern

1. Load the workflow YAML/JSON with `workflow_load`, using either a path or inline content.
2. Create a workflow instance with `workflow_create` and a JSON context object.
3. Poll `workflow_status` until the workflow instance is `succeeded`, `failed`, `canceled`, or `waiting`.
4. If a node is waiting and the user has provided a valid event payload, use `workflow_send_event` with the waiting node ID.
5. Use `workflow_logs` when a workflow or node is `failed` or `blocked`, when a command node returns an error, or when a non-terminal state needs explanation before the next action.

Error handling:

- If `workflow_load` fails because a path is invalid or YAML/JSON is malformed, stop and report the validation error. Do not create an instance from a broken definition.
- If `workflow_create` fails because a workflow ID or requested workflow version does not exist, report that and ask whether to use the latest available version.
- If `workflow_status` fails because the daemon is unavailable, follow the decision order above and retry once.
- If an instance is `waiting` but no waiting node ID or event payload is available, ask the user for the missing information. Do not invent an event or continue polling indefinitely.
- If an instance is `failed`, `blocked`, or `canceled`, inspect logs and report the cause before taking another action.

Loaded workflow definitions are immutable versions. Creating by workflow ID uses the latest version unless a specific workflow version is provided by the tool/API. When loading a changed workflow, include a short description of why this version exists when the caller provides that context.

For one-off runs, prefer inline JSON when the user provides a short context or event object directly. Use files when the content already exists in the repository, must be reused, or is too large to keep readable inline. If a temporary file is needed, place it under `/tmp` and do not commit it. The CLI supports `--context '{"key":"value"}'`, `--event '{"approved":true}'`, `--context-file`, and `--event-file`.

The local dashboard is available at `http://127.0.0.1:8947/ui` and can show workflow instances, node DAG state, context, logs, and waiting event forms.

## Definition Guidance

Use command nodes for local execution and `wait_event: true` for human, agent, or callback input. Dependencies are explicit: a node without `needs` is a root node and does not wait for earlier nodes just because it appears later in the file. Use `needs` whenever a node must wait for another node.

```yaml
id: human_review_flow
nodes:
  - id: draft
    run:
      command: sh
      args: ["-c", "echo draft change: {{ workflow.change }}"]

  - id: review
    needs: [draft]
    wait_event: true
```

Template values use `{{ workflow.key }}` from the workflow instance context.

Use `needs` plus `if` for agent-visible branches. Event payloads sent to a wait node are stored under `events.<node_id>`.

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

Conditions currently support `==` and `!=` over context paths, booleans, quoted strings, and numbers. Conditional false means the node is `skipped`; dependency failure means downstream nodes become `blocked`.
