#!/bin/bash
# Frosted glass and soft corners for the bar's panels, like the dock. Colours keep following the theme; the corners
# apply to windows too. No root. `install.sh` adds it (idempotent), `install.sh --remove` takes it out.
set -eu
CONFIG=${XDG_CONFIG_HOME:-$HOME/.config}
TOML=$CONFIG/omarchy/shell.toml
LUA=$CONFIG/hypr/looknfeel.lua
[ -f "$LUA" ] || { echo "missing $LUA: is this Omarchy?" >&2; exit 1; }

drop() { if [ -f "$1" ]; then sed -i "/^$2 >>> omarchy-glass/,/^$2 <<< omarchy-glass/d" "$1"; fi; }
drop "$TOML" '#'
drop "$LUA" '--'

if [ "${1:-}" != --remove ]; then
  mkdir -p "$(dirname "$TOML")"
  if [ -f "$TOML" ] && grep -q '^\[popups\]' "$TOML"; then
    echo "$TOML already has a [popups] section: set background-alpha = 0.6 there" >&2
  else
    cat >>"$TOML" <<'TOML'
# >>> omarchy-glass: see-through bar panels; the colour still comes from the theme
[popups]
background-alpha = 0.6
# <<< omarchy-glass
TOML
  fi
  cat >>"$LUA" <<'LUA'
-- >>> omarchy-glass: blur behind the bar panels (their transparency is in ~/.config/omarchy/shell.toml)
require("default.hypr.glass")()
hl.layer_rule({
  match = { namespace = "^omarchy-keyboard-panel$" },
  blur = true,
  ignore_alpha = 0.3,
})
-- Soft corners like the dock's shelf. The panels copy the windows' rounding, so this rounds both.
hl.config({ decoration = { rounding = 10, rounding_power = 2 } })
-- <<< omarchy-glass
LUA
fi

if [ -n "${HYPRLAND_INSTANCE_SIGNATURE:-}" ]; then
  hyprctl reload >/dev/null
  hyprctl configerrors
fi
