#!/bin/bash
# Install (or --remove) the crash diagnosis agent. No root.
set -eu
HERE=$(cd "$(dirname "$0")" && pwd)
BIN=$HOME/.local/bin/omarchy-crashai
UNITS=${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user
if [ "${1:-}" = --remove ]; then
  systemctl --user disable --now omarchy-crashai.timer 2>/dev/null || true
  rm -f "$BIN" "$UNITS"/omarchy-crashai.{service,timer}
  systemctl --user daemon-reload
  exit 0
fi
(cd "$HERE/../go" && go test ./internal/crashagent ./cmd/omarchy-crashai && go build -o "$BIN.new" ./cmd/omarchy-crashai)
mv "$BIN.new" "$BIN"
mkdir -p "$UNITS"
cp "$HERE"/omarchy-crashai.{service,timer} "$UNITS/"
systemctl --user daemon-reload
systemctl --user enable --now omarchy-crashai.timer
