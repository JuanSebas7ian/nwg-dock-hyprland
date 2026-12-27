#!/bin/bash
# Fake HOME, hyprctl, notify-send, pacman and /proc: nothing real is touched.
cd "$(dirname "$0")"; bin=$PWD/omarchy-lastgood
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
mkdir -p "$T/bin" "$T/.config/hypr" "$T/proc/7"
export HOME=$T PATH=$T/bin:$PATH PROC=$T/proc LASTGOOD_TICK=1 LASTGOOD_STABLE=2
unset XDG_CONFIG_HOME XDG_STATE_HOME
cat >"$T/bin/hyprctl" <<'S'
#!/bin/bash
case $1 in
instances) echo "[{\"instance\":\"$(cat $HOME/sig)\",\"pid\":7,\"time\":1}]" ;;
reload) echo r >>$HOME/reloads ;;
version) [ ! -e $HOME/dead ] ;;
configerrors) cat $HOME/errors 2>/dev/null ;;
esac
S
printf '#!/bin/sh\necho "$@" >>"$HOME/notes"\n' >"$T/bin/notify-send"
printf '#!/bin/sh\necho "hyprland $(cat $HOME/ver)"\n' >"$T/bin/pacman"
chmod +x "$T"/bin/*; echo 1 >"$T/ver"
fail=0; check() { if eval "$2"; then echo "ok   $1"; else echo "FAIL $1"; fail=1; fi; }
conf=$T/.config/hypr/hyprland.lua; g=$T/.local/state/omarchy-lastgood
normal() { printf 'Hyprland\0' >"$T/proc/7/cmdline"; }
crashed() { printf 'Hyprland\0--safe-mode\0' >"$T/proc/7/cmdline"; echo "$1" >"$T/sig"; }
run() { timeout "$1" "$bin" watch >>"$T/log" 2>&1; }

echo good >"$conf"; "$bin" mark 2>/dev/null
check "mark saves the config" '[ "$(cat $g/good/1/config/hyprland.lua)" = good ]'
echo bad >"$conf"; normal; echo a >"$T/sig"; run 1
check "no crash, no rollback" '[ "$(cat $conf)" = bad ]'
crashed b; run 1
check "crash restores the good config" '[ "$(cat $conf)" = good ]'
echo untried >"$conf"; touch -d "-1 hour" "$conf"; run 4
check "a recovered safe-mode session never marks" '[ "$(cat $g/good/1/config/hyprland.lua)" = good ]'
echo good >"$conf"
check "replaced config is kept" 'grep -qr bad $g/replaced'
check "asks to log out, never claims a reload" '[ ! -e $T/reloads ] && grep -q "log out" $T/notes && grep -q "last good" $T/notes'
echo mine >"$conf"; run 1
check "same instance handled once" '[ "$(cat $conf)" = mine ]'
n=$(cat "$T/notes" | wc -l); crashed c; run 1
check "second crash stays in safe mode" '[ "$(cat $conf)" = mine ] && grep -q "Staying in safe mode" $T/notes'
touch -d "-1 hour" "$conf"; run 4
check "safe mode never marks" '[ "$(cat $g/good/1/config/hyprland.lua)" = good ]'
normal; echo d >"$T/sig"; echo oops >"$T/errors"; run 4
check "config errors never marked" '[ "$(cat $g/good/1/config/hyprland.lua)" = good ]'
rm "$T/errors"; run 5
check "stable config becomes the good one" '[ "$(cat $g/good/1/config/hyprland.lua)" = mine ] && [ "$(cat $g/good/2/config/hyprland.lua)" = good ]'
echo newer >"$conf"; run 2
check "a config being edited is not marked" '[ "$(cat $g/good/1/config/hyprland.lua)" = mine ]'
: >"$g/crashes"; echo 2 >"$T/ver"; crashed e; run 1
check "warns about a Hyprland update" 'grep -q "updated (1 → 2)" $T/notes'
touch "$T/dead"; normal; timeout 5 "$bin" watch 2>/dev/null; check "exits when Hyprland is gone" '[ $? = 1 ]'
exit $fail
