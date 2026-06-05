#!/usr/bin/env sh
set -eu

REPO_RAW="${AGENTFLOW_RAW_URL:-https://raw.githubusercontent.com/blingmoon/agentflow/main}"
AGENT="${AGENTFLOW_AGENT:-claude-code}"
INSTALL_DAEMON="${AGENTFLOW_INSTALL_DAEMON:-1}"
SCRIPT_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" 2>/dev/null && pwd || pwd)"
LOCAL_MODE=0
if [ -f "$SCRIPT_DIR/install-all.sh" ]; then
  LOCAL_MODE=1
fi

run_local_or_remote() {
  script="$1"
  shift
  local_path="$SCRIPT_DIR/$script"
  if [ "$LOCAL_MODE" = "1" ] && [ -f "$local_path" ]; then
    sh "$local_path" "$@"
  else
    tmp="${TMPDIR:-/tmp}/agentflow-$script.$$"
    curl -fsSL "$REPO_RAW/scripts/$script" -o "$tmp"
    sh "$tmp" "$@"
    rm -f "$tmp"
  fi
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --agent)
      AGENT="$2"
      shift 2
      ;;
    --no-daemon)
      INSTALL_DAEMON=0
      shift
      ;;
    --addr)
      AGENTFLOW_ADDR="$2"
      export AGENTFLOW_ADDR
      shift 2
      ;;
    *)
      echo "Usage: $0 [--agent claude-code|codex|cursor|openclaw|hermes|all] [--addr 127.0.0.1:8947] [--no-daemon]" >&2
      exit 2
      ;;
  esac
done

run_local_or_remote install.sh

if [ "$INSTALL_DAEMON" = "1" ]; then
  run_local_or_remote install-daemon.sh
fi

run_local_or_remote install-mcp.sh "$AGENT"

if [ "$AGENT" = "codex" ] || [ "$AGENT" = "all" ]; then
  run_local_or_remote install-codex-skill.sh
fi

echo "agentflow full install complete. Start a new agent session and check MCP server '${AGENTFLOW_MCP_NAME:-agentflow}'."
