# agentflow

agentflow is a local workflow and async task manager for agent and MCP scenarios. It runs as a local daemon, stores durable workflow state in SQLite, and exposes both CLI and MCP entrypoints for resumable multi-step tasks.

The MVP is intentionally local-first:

- Single-machine daemon.
- SQLite persistence.
- Single-process goroutine scheduler.
- YAML/JSON workflow definitions.
- Command nodes and external-event wait nodes.
- CLI and MCP tools sharing the same daemon API.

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

## Start The Daemon

```sh
agentflow daemon run --db ~/.agentflow/agentflow.db
```

The daemon listens on `127.0.0.1:8947` by default.

Optional flags:

```sh
agentflow daemon run \
  --db ~/.agentflow/agentflow.db \
  --addr 127.0.0.1:8947 \
  --unix-socket ~/.agentflow/agentflow.sock
```

## Workflow Definition

Workflow definitions can be YAML or JSON. The MVP runs nodes in declaration order.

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

## CLI Usage

Load a workflow:

```sh
agentflow workflow load flow.yaml
```

Create a run:

```sh
agentflow run create --workflow research_flow --context context.json
```

Check status:

```sh
agentflow run status <id>
```

Send an external event to a waiting node:

```sh
agentflow run event <id> --node review --event event.json
```

Read logs:

```sh
agentflow run logs <id>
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

MCP tools call the local daemon API. Start `agentflow daemon run` before using them.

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
