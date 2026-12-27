#!/bin/bash
# install.sh [--remove]
set -eu
here=$(cd "$(dirname "$0")" && pwd)
unit=$HOME/.config/systemd/user/omarchy-lastgood.service
if [ "${1:-}" = --remove ]; then
  systemctl --user disable --now omarchy-lastgood.service || true
  rm -f "$unit" "$HOME/.local/bin/omarchy-lastgood"
  systemctl --user daemon-reload
  exit
fi
install -Dm755 "$here/omarchy-lastgood" "$HOME/.local/bin/omarchy-lastgood"
install -Dm644 "$here/omarchy-lastgood.service" "$unit"
"$HOME/.local/bin/omarchy-lastgood" mark
systemctl --user daemon-reload
systemctl --user enable --now omarchy-lastgood.service
