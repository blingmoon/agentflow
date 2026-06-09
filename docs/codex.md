# Codex Integration

agentflow works best with Codex through three layers:

1. MCP for agent tool calls.
2. CLI for local debugging and operations.
3. Skill instructions so Codex knows when and how to use agentflow.

## Install The Binary

Use the full installer:

```sh
curl -fsSL https://raw.githubusercontent.com/blingmoon/agentflow/main/scripts/install-all.sh | sh -s -- --agent codex
```

Or install only the prebuilt binary:

```sh
curl -fsSL https://raw.githubusercontent.com/blingmoon/agentflow/main/scripts/install.sh | sh
```

Make sure `agentflow` is on `PATH`:

```sh
agentflow --help
```

## Start agentflow

Install or refresh the background service:

```sh
agentflow install
```

Start the background service:

```sh
agentflow start
```

For a foreground test:

```sh
agentflow run --db ~/.agentflow/agentflow.db
```

The default API address is `127.0.0.1:8947`.

## Add The MCP Server To Codex

```sh
codex mcp add agentflow -- agentflow mcp serve --addr 127.0.0.1:8947
```

Start a new Codex session after adding the MCP server.

## Install The Codex Skill

Remote install:

```sh
curl -fsSL https://raw.githubusercontent.com/blingmoon/agentflow/main/scripts/install-codex-skill.sh | sh
```

From a cloned checkout:

```sh
./scripts/install-codex-skill.sh
```

Manual install:

```sh
mkdir -p ~/.codex/skills
cp -R skills/agentflow ~/.codex/skills/agentflow
```

Restart Codex or start a new session after installing the skill.

## Test Prompt

After the daemon, MCP server, and skill are installed, open a new Codex session and ask:

```text
Use agentflow to load examples/human_review_flow.yaml,
create human_review_flow with context {"change":"Codex MCP test"},
wait for the review node, send {"approved":true}, then show status and logs.
```
