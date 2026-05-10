#!/usr/bin/env bash
# Build both binaries. Uses goproxy.cn if proxy.golang.org is unreachable.
set -eu

cd "$(dirname "$0")/.."

if [[ -z "${GOPROXY:-}" ]]; then
  # Probe default proxy quickly; fall back to goproxy.cn if it times out.
  if ! curl --connect-timeout 3 -sfI https://proxy.golang.org >/dev/null 2>&1; then
    echo "==> proxy.golang.org unreachable, using goproxy.cn"
    export GOPROXY="https://goproxy.cn,direct"
    export GOSUMDB="sum.golang.google.cn"
  fi
fi

mkdir -p bin
echo "==> build bridge-daemon"
go build -o bin/bridge-daemon ./cmd/bridge-daemon
echo "==> build wsprobe (debug tool)"
go build -o bin/wsprobe ./cmd/wsprobe

echo ""
echo "Built:"
ls -lh bin/
echo ""
echo "Next steps:"
echo "  1) start a session:   ./scripts/bed claude"
echo "  2) start daemon:       ./bin/bridge-daemon"
echo "  3) on iPhone Safari:   https://<your-mac-lan-ip>:7823/"
