#!/usr/bin/env bash
# Convenience: build (if needed) and run daemon, with a friendly summary.
set -eu

cd "$(dirname "$0")/.."

if [[ ! -x bin/bridge-daemon ]]; then
  echo "==> binary missing, building first"
  ./scripts/build.sh
fi

# Pretty-print connection info before starting
IPS=$(ifconfig | awk '/inet / && $2 != "127.0.0.1" {print $2}' | head -3 | tr '\n' ' ')
PORT=7823
if [[ -f "$HOME/.config/iphone-cli-bridge/state.json" ]]; then
  PORT=$(python3 -c "import json; print(json.load(open('$HOME/.config/iphone-cli-bridge/state.json')).get('port', 7823))" 2>/dev/null || echo 7823)
fi

echo ""
echo "=========================================================="
echo "  Claude Bed daemon"
echo "=========================================================="
echo "  On iPhone Safari (same Wi-Fi):"
for IP in $IPS; do
  echo "    https://${IP}:${PORT}/"
done
echo ""
echo "  To pair: run in another terminal:"
echo "    curl -sk https://localhost:${PORT}/pair/json"
echo "  and paste the JSON into the PWA's Pair page."
echo "=========================================================="
echo ""

exec ./bin/bridge-daemon
