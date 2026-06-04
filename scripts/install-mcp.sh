#!/usr/bin/env sh
set -eu

AGENT="${1:-claude-code}"
ADDR="${AGENTFLOW_ADDR:-127.0.0.1:8947}"
NAME="${AGENTFLOW_MCP_NAME:-agentflow}"
BIN="${AGENTFLOW_BIN:-}"

if [ -z "$BIN" ]; then
  if command -v agentflow >/dev/null 2>&1; then
    BIN="$(command -v agentflow)"
  else
    BIN="$HOME/.local/bin/agentflow"
  fi
fi

if [ ! -x "$BIN" ]; then
  echo "agentflow MCP install: executable not found: $BIN" >&2
  echo "Install agentflow first or set AGENTFLOW_BIN=/absolute/path/to/agentflow." >&2
  exit 1
fi

json_array_args() {
  printf '["mcp","serve","--addr","%s"]' "$ADDR"
}

install_codex() {
  if ! command -v codex >/dev/null 2>&1; then
    echo "codex command not found; skipping Codex MCP install." >&2
    return 1
  fi
  codex mcp add "$NAME" -- "$BIN" mcp serve --addr "$ADDR"
}

install_claude_code() {
  if ! command -v claude >/dev/null 2>&1; then
    echo "claude command not found; skipping Claude Code MCP install." >&2
    return 1
  fi
  claude mcp add --scope user --transport stdio "$NAME" -- "$BIN" mcp serve --addr "$ADDR"
}

install_cursor() {
  if ! command -v node >/dev/null 2>&1; then
    echo "node command not found; cannot safely merge ~/.cursor/mcp.json." >&2
    echo "Manual Cursor config:" >&2
    printf '{"mcpServers":{"%s":{"command":"%s","args":%s}}}\n' "$NAME" "$BIN" "$(json_array_args)" >&2
    return 1
  fi
  AGENTFLOW_BIN_VALUE="$BIN" AGENTFLOW_ADDR_VALUE="$ADDR" AGENTFLOW_NAME_VALUE="$NAME" node <<'NODE'
const fs = require("fs");
const os = require("os");
const path = require("path");

const cfgPath = path.join(os.homedir(), ".cursor", "mcp.json");
fs.mkdirSync(path.dirname(cfgPath), { recursive: true });
let cfg = {};
if (fs.existsSync(cfgPath)) {
  cfg = JSON.parse(fs.readFileSync(cfgPath, "utf8"));
}
cfg.mcpServers = cfg.mcpServers || {};
cfg.mcpServers[process.env.AGENTFLOW_NAME_VALUE] = {
  command: process.env.AGENTFLOW_BIN_VALUE,
  args: ["mcp", "serve", "--addr", process.env.AGENTFLOW_ADDR_VALUE],
};
fs.writeFileSync(cfgPath, JSON.stringify(cfg, null, 2) + "\n");
console.log(`Installed Cursor MCP server in ${cfgPath}`);
NODE
}

install_openclaw() {
  if ! command -v openclaw >/dev/null 2>&1; then
    echo "openclaw command not found; skipping OpenClaw MCP install." >&2
    return 1
  fi
  json="$(printf '{"command":"%s","args":["mcp","serve","--addr","%s"]}' "$BIN" "$ADDR")"
  openclaw mcp set "$NAME" "$json"
}

install_hermes() {
  if ! command -v hermes >/dev/null 2>&1; then
    echo "hermes command not found; skipping Hermes MCP install." >&2
    return 1
  fi
  hermes mcp add "$NAME" --command "$BIN" --args mcp serve --addr "$ADDR"
}

case "$AGENT" in
  codex)
    install_codex
    ;;
  claude|claude-code)
    install_claude_code
    ;;
  cursor)
    install_cursor
    ;;
  openclaw)
    install_openclaw
    ;;
  hermes|herness)
    install_hermes
    ;;
  all)
    install_codex || true
    install_claude_code || true
    install_cursor || true
    install_openclaw || true
    install_hermes || true
    ;;
  *)
    echo "Usage: $0 [codex|claude-code|cursor|openclaw|hermes|all]" >&2
    exit 2
    ;;
esac

