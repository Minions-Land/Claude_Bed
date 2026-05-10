#!/usr/bin/env bash
# uninstall.sh — Remove the Launch Agent and binaries installed by install.sh.
# Leaves ~/.config/iphone-cli-bridge and Keychain entries alone.
set -eu

LABEL=com.minionsland.claude-bed
PLIST="$HOME/Library/LaunchAgents/${LABEL}.plist"
BIN_DST="$HOME/.local/bin"

launchctl unload "$PLIST" 2>/dev/null || true
rm -f "$PLIST"
rm -f "$BIN_DST/bridge-daemon" "$BIN_DST/bed" "$BIN_DST/wsprobe"
echo "Uninstalled. Config in ~/.config/iphone-cli-bridge is preserved."
