---
name: "agentflow"
description: "Use when managing local resumable agent workflows with agentflow: load workflow definitions, create workflow instances, poll status, send external events to waiting nodes, inspect logs, cancel instances, or design YAML/JSON workflow definitions for long-running agent tasks."
---

# agentflow

Use this skill when the user wants a local resumable workflow or async task managed by agentflow.

## Preferred Interface

Prefer the `agentflow` MCP tools when they are available:

- `workflow_load`
- `workflow_create`
- `workflow_status`
- `workflow_send_event`
- `workflow_logs`
- `workflow_cancel`

Use the CLI as a fallback for debugging or when MCP tools are unavailable.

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
4. If a node is waiting, use `workflow_send_event` with the waiting node ID.
5. Use `workflow_logs` whenever status is unclear or a node fails.

Loaded workflow definitions are immutable versions. Creating by workflow ID uses the latest version unless a specific workflow version is provided by the tool/API. When loading a changed workflow, include a short description of why this version exists when the caller provides that context.

For quick ad hoc runs, prefer inline JSON instead of creating tiny temporary files. The CLI supports `--context '{"key":"value"}'`, `--event '{"approved":true}'`, `--context-file`, and `--event-file`.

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
