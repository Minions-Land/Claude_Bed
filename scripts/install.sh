#!/usr/bin/env bash
# install.sh — Install Claude Bed as a login-time Launch Agent.
set -eu

REPO="$(cd "$(dirname "$0")/.." && pwd)"
LABEL=com.minionsland.claude-bed
LAUNCH_DIR="$HOME/Library/LaunchAgents"
BIN_DST="$HOME/.local/bin"
LOG_PATH="$HOME/Library/Logs/${LABEL}.log"
PLIST="$LAUNCH_DIR/${LABEL}.plist"

echo "==> pre-checks"
command -v tmux >/dev/null || { echo "missing tmux. brew install tmux" >&2; exit 1; }

echo "==> build"
mkdir -p "$REPO/bin" "$BIN_DST" "$LAUNCH_DIR" "$(dirname "$LOG_PATH")"
"$REPO/scripts/build.sh"

echo "==> install binaries into $BIN_DST"
install -m 0755 "$REPO/scripts/bed"          "$BIN_DST/bed"
install -m 0755 "$REPO/bin/bridge-daemon"    "$BIN_DST/bridge-daemon"
install -m 0755 "$REPO/bin/wsprobe"          "$BIN_DST/wsprobe"

echo "==> install launch agent"
sed -e "s|__DAEMON_PATH__|$BIN_DST/bridge-daemon|g" \
    -e "s|__LOG_PATH__|$LOG_PATH|g" \
    -e "s|__REPO__|$REPO|g" \
    "$REPO/scripts/${LABEL}.plist" > "$PLIST"

launchctl unload "$PLIST" 2>/dev/null || true
launchctl load   "$PLIST"

echo ""
echo "Installed:"
echo "  bed            → $BIN_DST/bed         (make sure $BIN_DST is in PATH)"
echo "  bridge-daemon  → $BIN_DST/bridge-daemon"
echo "  launch agent   → $PLIST"
echo "  logs           → $LOG_PATH"
echo ""
echo "daemon is now running (and will restart on login)."
echo ""
echo "Next: generate a pairing payload:"
echo "    curl -sk https://localhost:7823/pair/json"
echo "Then on iPhone Safari: https://bridge.local:7823/  (or your Mac's LAN IP)"
