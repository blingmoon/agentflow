#!/usr/bin/env sh
set -eu

CODEX_HOME="${CODEX_HOME:-$HOME/.codex}"
REPO_RAW="${AGENTFLOW_RAW_URL:-https://raw.githubusercontent.com/blingmoon/agentflow/main}"
SKILL_DIR="$CODEX_HOME/skills/agentflow"
SCRIPT_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" 2>/dev/null && pwd || pwd)"
SOURCE_DIR="$(CDPATH= cd -- "$SCRIPT_DIR/.." 2>/dev/null && pwd || pwd)/skills/agentflow"

mkdir -p "$CODEX_HOME/skills"
rm -rf "$SKILL_DIR"
mkdir -p "$SKILL_DIR"

if [ -f "$SCRIPT_DIR/install-codex-skill.sh" ] && [ -f "$SOURCE_DIR/SKILL.md" ]; then
  cp -R "$SOURCE_DIR"/. "$SKILL_DIR"/
else
  if ! command -v curl >/dev/null 2>&1; then
    echo "agentflow skill install: curl is required for remote installation" >&2
    exit 1
  fi
  curl -fsSL "$REPO_RAW/skills/agentflow/SKILL.md" -o "$SKILL_DIR/SKILL.md"
fi

echo "Installed Codex skill to $SKILL_DIR"
echo "Restart Codex or start a new session for the skill metadata to refresh."
