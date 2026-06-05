---
name: "agentflow"
description: "Use when managing local resumable agent workflows with agentflow: load workflow definitions, create runs, poll status, send external events to waiting nodes, inspect logs, cancel runs, or design YAML/JSON workflow definitions for long-running agent tasks."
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

## Preconditions

Before using MCP tools, the local daemon should be running:

```sh
agentflow daemon run --db ~/.agentflow/agentflow.db
```

If the daemon is installed as a user service, verify it with:

```sh
curl http://127.0.0.1:8947/healthz
```

## Workflow Pattern

1. Load the workflow YAML/JSON with `workflow_load`.
2. Create a run with `workflow_create` and a JSON context object.
3. Poll `workflow_status` until the run is `succeeded`, `failed`, `canceled`, or `waiting`.
4. If a node is waiting, use `workflow_send_event` with the waiting node ID.
5. Use `workflow_logs` whenever status is unclear or a node fails.

## Definition Guidance

Keep MVP workflows linear and explicit. Use command nodes for local execution and `wait_event: true` for human, agent, or callback input.

```yaml
id: review_flow
nodes:
  - id: draft
    run:
      command: sh
      args: ["-c", "echo Draft topic: {{ workflow.topic }}"]

  - id: review
    wait_event: true
```

Template values use `{{ workflow.key }}` from the run context.

