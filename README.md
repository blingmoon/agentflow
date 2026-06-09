# agentflow

## When You Need agentflow

Use agentflow when an agent task should survive beyond one chat turn or one process:

- You need to pause a workflow until a human, CLI, webhook, or another agent sends an event.
- You want a local durable DAG for multi-step agent work, backed by SQLite instead of chat history.
- You need to inspect what is running, waiting, failed, or already completed.
- You want the same workflow runtime available from CLI, a local dashboard, and MCP tools.

agentflow is a local workflow and async task manager for agent and MCP scenarios. It runs as a local daemon, stores durable workflow state in SQLite, and exposes CLI, Web UI, HTTP, and MCP entrypoints for resumable multi-step tasks.

Workflow definitions are versioned. Loading a changed definition creates a new immutable version, while existing workflow instances continue to use the version they were created with.

## Non-Goals

agentflow is intentionally small and local-first:

- It is not a cloud platform or hosted control plane.
- It is not a general Temporal replacement.
- It is not a chat UI.
- It is not trying to be a multi-tenant workflow service.
- It is not optimized for massive distributed worker fleets.

The MVP is intentionally local-first:

- Single-machine daemon.
- SQLite persistence.
- Single-process goroutine scheduler with a daemon-local worker queue.
- YAML/JSON workflow definitions.
- Command nodes and external-event wait nodes.
- CLI and MCP tools sharing the same daemon API.

## Examples

The repository includes three executable examples in [examples](examples):

- Research brief flow: a durable collect -> summarize -> archive pipeline.
- Human review flow: draft work, pause at `wait_event`, then continue after approval.
- Release gate flow: run checks, wait for approval, then conditionally deploy or hold release.

Each example has a Mermaid flowchart and CLI commands in [examples/README.md](examples/README.md).

## Install

One-command install for Claude Code users:

```sh
curl -fsSL https://raw.githubusercontent.com/blingmoon/agentflow/main/scripts/install-all.sh | sh
```

That installs the latest prebuilt `agentflow` binary, starts the local daemon when the OS supports user services, and registers the MCP server for Claude Code.

Install the latest prebuilt binary:

```sh
curl -fsSL https://raw.githubusercontent.com/blingmoon/agentflow/main/scripts/install.sh | sh
```

The installer downloads from GitHub Releases and installs to `~/.local/bin` by default. Override the install directory with:

```sh
curl -fsSL https://raw.githubusercontent.com/blingmoon/agentflow/main/scripts/install.sh | INSTALL_DIR=/usr/local/bin sh
```

Update an existing install:

```sh
agentflow stop
agentflow update
```

`agentflow update` installs the selected release into the directory containing the current `agentflow` executable. Use `--version` to pin a release:

```sh
agentflow update --version v0.1.0
```

You can also download a prebuilt archive manually from the GitHub Releases page:

```text
https://github.com/blingmoon/agentflow/releases
```

Choose the archive for your OS and CPU:

- `agentflow_<version>_darwin_amd64.tar.gz`
- `agentflow_<version>_darwin_arm64.tar.gz`
- `agentflow_<version>_linux_amd64.tar.gz`
- `agentflow_<version>_linux_arm64.tar.gz`
- `agentflow_<version>_windows_amd64.zip`
- `agentflow_<version>_windows_arm64.zip`

macOS/Linux:

```sh
tar -xzf agentflow_<version>_<os>_<arch>.tar.gz
sudo mv agentflow_<version>_<os>_<arch>/agentflow /usr/local/bin/
agentflow --help
```

Windows PowerShell:

```powershell
Expand-Archive .\agentflow_<version>_windows_amd64.zip
.\agentflow_<version>_windows_amd64\agentflow.exe --help
```

Checksums are published as `checksums.txt` in each release.

## Codex Setup

Quick setup:

```sh
curl -fsSL https://raw.githubusercontent.com/blingmoon/agentflow/main/scripts/install-all.sh | sh -s -- --agent codex
```

Add agentflow as a Codex MCP server:

```sh
codex mcp add agentflow -- agentflow mcp serve --addr 127.0.0.1:8947
```

Install the Codex skill:

```sh
curl -fsSL https://raw.githubusercontent.com/blingmoon/agentflow/main/scripts/install-codex-skill.sh | sh
```

Or from a cloned checkout:

```sh
./scripts/install-codex-skill.sh
```

See [docs/codex.md](docs/codex.md) for the full Codex setup flow.

## Other Agent Setup

agentflow can install its MCP server into several clients:

```sh
# Claude Code, default and recommended
curl -fsSL https://raw.githubusercontent.com/blingmoon/agentflow/main/scripts/install-all.sh | sh

# Codex
curl -fsSL https://raw.githubusercontent.com/blingmoon/agentflow/main/scripts/install-all.sh | sh -s -- --agent codex

# Cursor
curl -fsSL https://raw.githubusercontent.com/blingmoon/agentflow/main/scripts/install-all.sh | sh -s -- --agent cursor

# OpenClaw
curl -fsSL https://raw.githubusercontent.com/blingmoon/agentflow/main/scripts/install-all.sh | sh -s -- --agent openclaw

# Hermes Agent
curl -fsSL https://raw.githubusercontent.com/blingmoon/agentflow/main/scripts/install-all.sh | sh -s -- --agent hermes
```

See [docs/agent-integrations.md](docs/agent-integrations.md) for client-specific details.

## Install From Source

Source installation is mainly for developers and requires Go 1.23+:

```sh
go install github.com/blingmoon/agentflow/cmd/agentflow@latest
```

For local development inside this repository:

```sh
go run ./cmd/agentflow --help
```

## Start agentflow

Install or refresh the background service:

```sh
agentflow install
```

Start the installed macOS LaunchAgent or Linux systemd user service:

```sh
agentflow start
```

For a foreground development run:

```sh
agentflow run --db ~/.agentflow/agentflow.db
```

agentflow listens on `127.0.0.1:8947` by default.

Check daemon status and basic runtime counts:

```sh
agentflow status
```

Open the local dashboard:

```text
http://127.0.0.1:8947/ui
```

Stop the daemon:

```sh
agentflow stop
```

When agentflow was installed as a macOS LaunchAgent or Linux systemd user service, `agentflow stop` stops that managed service. For a manually started daemon on another address, pass the address explicitly:

```sh
agentflow stop --addr 127.0.0.1:18952
```

The scheduler can advance different workflow instances concurrently inside one daemon process. It uses an in-memory workflow-instance lock before enqueueing work, so a long command in one instance does not block unrelated instances. This lock is not shared across daemon processes; running multiple daemons against the same SQLite database can still duplicate work.

Optional flags:

```sh
agentflow run \
  --db ~/.agentflow/agentflow.db \
  --addr 127.0.0.1:8947 \
  --unix-socket ~/.agentflow/agentflow.sock
```

## Workflow Definition

Workflow definitions can be YAML or JSON. Dependencies are explicit: a node without `needs` is a root node. Declaration order is only a deterministic tie-breaker for the current scheduler, not an implicit dependency. Cycles are rejected during load.

```yaml
id: research_flow
name: Research Flow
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

Template expressions currently support simple context lookups such as `{{ workflow.query }}`.

DAG and conditional branches use `needs` and `if`:

```yaml
id: release_gate_flow
name: Release Gate Flow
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

Conditions currently support `==` and `!=` against context paths, including event payloads saved under `events.<node_id>`. A skipped conditional node has status `skipped`; a node whose dependency failed, was canceled, or was blocked has status `blocked`.

Within one workflow instance, the current scheduler holds the instance lock and keeps advancing ready nodes until the instance reaches a waiting point, terminal status, noop decision, error, or safety step limit. Nodes without `needs` are semantically independent, but node-level parallel execution is a later runtime enhancement.

## CLI Usage

Load a workflow:

```sh
agentflow workflow load flow.yaml --description "initial research workflow"
agentflow workflow load --content 'id: quick_flow
nodes:
  - id: hello
    run:
      command: sh
      args: ["-c", "echo hello"]' --description "quick inline test"
```

List loaded workflows:

```sh
agentflow workflow list
agentflow workflow versions research_brief_flow
agentflow workflow show research_brief_flow --version 1
```

`workflow versions` includes each immutable version's description, source, body hash, and creation time.

Create a workflow instance:

```sh
agentflow instance create --workflow research_brief_flow --context '{"topic":"agent workflow visibility","audience":"maintainers"}'
agentflow instance create --workflow research_brief_flow --version 1 --context '{"topic":"older version","audience":"maintainers"}'
agentflow instance create --workflow research_brief_flow --context-file context.json
```

List workflow instances:

```sh
agentflow instance list
```

Check instance status:

```sh
agentflow instance status <id>
```

Send an external event to a waiting node:

```sh
agentflow instance event <id> --node review --event '{"approved":true}'
agentflow instance event <id> --node review --event-file event.json
```

Read instance logs:

```sh
agentflow instance logs <id>
```

## MCP

Start the MCP stdio server:

```sh
agentflow mcp serve
```

The MCP server exposes:

- `workflow_load`
- `workflow_create`
- `workflow_status`
- `workflow_send_event`
- `workflow_logs`
- `workflow_cancel`

MCP tools call the local daemon API. Start `agentflow start` before using them, or use `agentflow run` for a foreground development session.
`workflow_load` accepts either a path or inline workflow content plus an optional description. `workflow_create` uses the latest workflow version by default and can create from a specific version when provided.

## Development

Create a release by pushing a version tag:

```sh
git tag v0.1.0
git push origin v0.1.0
```

GitHub Actions will build release archives for macOS, Linux, and Windows on amd64 and arm64.

Run tests:

```sh
go test ./...
```

The technical design is documented in [docs/technical-design.md](docs/technical-design.md).
Expected future directions are tracked in [docs/roadmap.md](docs/roadmap.md).
