#!/usr/bin/env sh
set -eu

ADDR="${AGENTFLOW_ADDR:-127.0.0.1:8947}"
DB="${AGENTFLOW_DB:-$HOME/.agentflow/agentflow.db}"
BIN="${AGENTFLOW_BIN:-}"

if [ -z "$BIN" ]; then
  if command -v agentflow >/dev/null 2>&1; then
    BIN="$(command -v agentflow)"
  else
    BIN="$HOME/.local/bin/agentflow"
  fi
fi

if [ ! -x "$BIN" ]; then
  echo "agentflow daemon install: executable not found: $BIN" >&2
  exit 1
fi

mkdir -p "$HOME/.agentflow"

case "$(uname -s)" in
  Darwin)
    plist="$HOME/Library/LaunchAgents/com.blingmoon.agentflow.plist"
    mkdir -p "$HOME/Library/LaunchAgents"
    cat > "$plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>com.blingmoon.agentflow</string>
  <key>ProgramArguments</key>
  <array>
    <string>$BIN</string>
    <string>daemon</string>
    <string>run</string>
    <string>--db</string>
    <string>$DB</string>
    <string>--addr</string>
    <string>$ADDR</string>
  </array>
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <true/>
  <key>StandardOutPath</key>
  <string>$HOME/.agentflow/agentflow.out.log</string>
  <key>StandardErrorPath</key>
  <string>$HOME/.agentflow/agentflow.err.log</string>
</dict>
</plist>
EOF
    launchctl bootout "gui/$(id -u)" "$plist" >/dev/null 2>&1 || true
    launchctl bootstrap "gui/$(id -u)" "$plist"
    launchctl kickstart -k "gui/$(id -u)/com.blingmoon.agentflow"
    echo "Installed and started macOS LaunchAgent: $plist"
    ;;
  Linux)
    service_dir="$HOME/.config/systemd/user"
    service="$service_dir/agentflow.service"
    mkdir -p "$service_dir"
    cat > "$service" <<EOF
[Unit]
Description=agentflow local daemon

[Service]
ExecStart=$BIN daemon run --db $DB --addr $ADDR
Restart=always
RestartSec=2

[Install]
WantedBy=default.target
EOF
    systemctl --user daemon-reload
    systemctl --user enable --now agentflow.service
    echo "Installed and started systemd user service: $service"
    ;;
  *)
    echo "Automatic daemon service install is only supported on macOS and Linux." >&2
    echo "Run manually: $BIN daemon run --db $DB --addr $ADDR" >&2
    exit 1
    ;;
esac

