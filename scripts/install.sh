#!/usr/bin/env sh
set -eu

REPO="${AGENTFLOW_REPO:-blingmoon/agentflow}"
INSTALL_DIR="${INSTALL_DIR:-$HOME/.local/bin}"
VERSION="${VERSION:-latest}"

need() {
  if ! command -v "$1" >/dev/null 2>&1; then
    echo "agentflow install: missing required command: $1" >&2
    exit 1
  fi
}

detect_os() {
  case "$(uname -s)" in
    Darwin) echo "darwin" ;;
    Linux) echo "linux" ;;
    MINGW*|MSYS*|CYGWIN*) echo "windows" ;;
    *) echo "agentflow install: unsupported OS: $(uname -s)" >&2; exit 1 ;;
  esac
}

detect_arch() {
  case "$(uname -m)" in
    x86_64|amd64) echo "amd64" ;;
    arm64|aarch64) echo "arm64" ;;
    *) echo "agentflow install: unsupported architecture: $(uname -m)" >&2; exit 1 ;;
  esac
}

latest_version() {
  curl -fsSL "https://api.github.com/repos/$REPO/releases/latest" \
    | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' \
    | head -n 1
}

need curl
need tar
need sed

os="$(detect_os)"
arch="$(detect_arch)"

if [ "$VERSION" = "latest" ]; then
  VERSION="$(latest_version)"
fi

if [ -z "$VERSION" ]; then
  echo "agentflow install: could not resolve latest release version" >&2
  exit 1
fi

name="agentflow_${VERSION}_${os}_${arch}"
tmp="${TMPDIR:-/tmp}/agentflow-install.$$"
mkdir -p "$tmp"
trap 'rm -rf "$tmp"' EXIT

if [ "$os" = "windows" ]; then
  echo "agentflow install: Windows users should download ${name}.zip from GitHub Releases." >&2
  exit 1
fi

url="https://github.com/$REPO/releases/download/$VERSION/${name}.tar.gz"
echo "Downloading $url"
curl -fL "$url" -o "$tmp/agentflow.tar.gz"
tar -xzf "$tmp/agentflow.tar.gz" -C "$tmp"

mkdir -p "$INSTALL_DIR"
cp "$tmp/$name/agentflow" "$INSTALL_DIR/agentflow"
chmod +x "$INSTALL_DIR/agentflow"

echo "Installed agentflow to $INSTALL_DIR/agentflow"
case ":$PATH:" in
  *":$INSTALL_DIR:"*) ;;
  *) echo "Add this to PATH if needed: export PATH=\"$INSTALL_DIR:\$PATH\"" ;;
esac

