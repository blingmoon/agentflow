# Agent Integrations

agentflow exposes a local stdio MCP server:

```sh
agentflow mcp serve --addr 127.0.0.1:8947
```

The MCP server expects the local daemon to be running:

```sh
agentflow daemon run --db ~/.agentflow/agentflow.db
```

## Full Install

Claude Code is the default target:

```sh
curl -fsSL https://raw.githubusercontent.com/blingmoon/agentflow/main/scripts/install-all.sh | sh
```

Choose another target:

```sh
curl -fsSL https://raw.githubusercontent.com/blingmoon/agentflow/main/scripts/install-all.sh | sh -s -- --agent cursor
```

Supported values:

- `claude-code`
- `codex`
- `cursor`
- `openclaw`
- `hermes`
- `all`

## Claude Code

Claude Code supports local stdio MCP servers through `claude mcp add`:

```sh
claude mcp add --scope user --transport stdio agentflow -- agentflow mcp serve --addr 127.0.0.1:8947
```

Verify:

```sh
claude mcp list
claude mcp get agentflow
```

Inside Claude Code, use `/mcp` to inspect the connected server.

## Codex

Codex stores MCP configuration in `~/.codex/config.toml` or project `.codex/config.toml`.

```sh
codex mcp add agentflow -- agentflow mcp serve --addr 127.0.0.1:8947
```

The Codex skill can also be installed:

```sh
curl -fsSL https://raw.githubusercontent.com/blingmoon/agentflow/main/scripts/install-codex-skill.sh | sh
```

## Cursor

Cursor reads MCP configuration from `~/.cursor/mcp.json` for global servers, or `.cursor/mcp.json` for project servers.

```json
{
  "mcpServers": {
    "agentflow": {
      "command": "agentflow",
      "args": ["mcp", "serve", "--addr", "127.0.0.1:8947"]
    }
  }
}
```

The installer updates `~/.cursor/mcp.json` when Node.js is available.

## OpenClaw

OpenClaw manages outgoing MCP server definitions with `openclaw mcp set`:

```sh
openclaw mcp set agentflow '{"command":"agentflow","args":["mcp","serve","--addr","127.0.0.1:8947"]}'
```

## Hermes Agent

Hermes Agent supports stdio MCP servers through `hermes mcp add`:

```sh
hermes mcp add agentflow --command agentflow --args mcp serve --addr 127.0.0.1:8947
```

Equivalent `~/.hermes/config.yaml` shape:

```yaml
mcp_servers:
  agentflow:
    command: "agentflow"
    args: ["mcp", "serve", "--addr", "127.0.0.1:8947"]
```

## Notes

- Claude Code is the primary supported non-Codex target.
- Cursor global config merge requires Node.js in the installer; otherwise copy the JSON snippet manually.
- Daemon service install is automated for macOS LaunchAgent and Linux systemd user services.
