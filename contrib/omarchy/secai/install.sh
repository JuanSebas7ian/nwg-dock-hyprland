#!/bin/bash
# Install (or --remove) the local security agent: Rust watcher, Go agent, bar widget. No root.
set -eu
HERE=$(cd "$(dirname "$0")" && pwd)
ROOT=$HERE/..
UNITS=${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user
PLUGIN=juansebas7ian.security
if [ "${1:-}" = --remove ]; then
  systemctl --user disable --now omarchy-secwatch.service 2>/dev/null || true
  omarchy plugin disable $PLUGIN 2>/dev/null || true
  rm -rf "$HOME/.config/omarchy/plugins/$PLUGIN"
  rm -f "$HOME"/.local/bin/omarchy-{secai,secwatch} "$UNITS/omarchy-secwatch.service"
  systemctl --user daemon-reload
  exit 0
fi
mkdir -p "$HOME/.local/bin" "$UNITS"
(cd "$ROOT/go" && go test ./internal/secagent && go build -o "$HOME/.local/bin/omarchy-secai.new" ./cmd/omarchy-secai)
mv "$HOME/.local/bin/omarchy-secai.new" "$HOME/.local/bin/omarchy-secai"
(cd "$ROOT/rust" && cargo test -q -p omarchy-secwatch && cargo build -q --release -p omarchy-secwatch)
install -m755 "$ROOT/rust/target/release/omarchy-secwatch" "$HOME/.local/bin/omarchy-secwatch"
# the first version used a timer
systemctl --user disable --now omarchy-secai.timer 2>/dev/null || true
rm -f "$UNITS"/omarchy-secai.{service,timer}
cp "$HERE/omarchy-secwatch.service" "$UNITS/"
systemctl --user daemon-reload
systemctl --user enable omarchy-secwatch.service
systemctl --user restart omarchy-secwatch.service
mkdir -p "$HOME/.config/omarchy/plugins"
cp -r "$ROOT/bar/plugins/$PLUGIN" "$HOME/.config/omarchy/plugins/"
omarchy-shell -q shell rescanPlugins || true
grep -q "\"$PLUGIN\"" "$HOME/.config/omarchy/shell.json" || { sleep 2; omarchy plugin enable $PLUGIN && omarchy bar move $PLUGIN --after omarchy.weather; }
