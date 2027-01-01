#!/usr/bin/env bash
# Pruebas de omarchy-autoupdate con pacman, checkupdates, snapper y la comprobación de compatibilidad simulados.
# No toca el sistema ni necesita root:  contrib/omarchy/autoupdate/tests/test.sh
# shellcheck disable=SC2016,SC2034,SC2119,SC2120  # las condiciones se evalúan a propósito desde cadenas
set -uo pipefail

HERE=$(cd "$(dirname "$0")" && pwd)
SCRIPT=$HERE/../omarchy-autoupdate
T=$(mktemp -d)
trap 'rm -rf "$T"' EXIT
mkdir -p "$T/bin" "$T/state"

# ---- simulacros (leen su comportamiento de archivos en $T) -------------------------------------------------
cat >"$T/bin/checkupdates" <<'EOF'
#!/bin/bash
[[ -f $T/cu.rc ]] && rc=$(cat "$T/cu.rc") || rc=0
[[ $rc == 0 ]] && cat "$T/updates.txt"
exit "$rc"
EOF
cat >"$T/bin/pacman" <<'EOF'
#!/bin/bash
echo "ENV=${OMARCHY_UPDATE_PACMAN:-} ARGS=$*" >>"$T/pacman.calls"
[[ -f $T/pacman.rc ]] && exit "$(cat "$T/pacman.rc")" || exit 0
EOF
cat >"$T/bin/snapper" <<'EOF'
#!/bin/bash
[[ -f $T/snapper.fail ]] && exit 1
echo 42
EOF
cat >"$T/bin/pgrep" <<'EOF'
#!/bin/bash
[[ -f $T/pgrep.match && " $* " == *" -x $(cat "$T/pgrep.match") "* ]] && exit 0
exit 1
EOF
cat >"$T/bin/systemctl" <<'EOF'
#!/bin/bash
[[ -f $T/failed.units ]] && cat "$T/failed.units"
exit 0
EOF
cat >"$T/compat" <<'EOF'
#!/bin/bash
[[ -f $T/compat.rc ]] && exit "$(cat "$T/compat.rc")" || exit 0
EOF
chmod +x "$T"/bin/* "$T/compat"
export T PATH="$T/bin:$PATH"
export AU_CONF="$T/autoupdate.conf" AU_STATE_DIR="$T/state" AU_COMPAT="$T/compat" AU_PACMAN_LOCK="$T/db.lck"

pass=0
fail=0
ok() { pass=$((pass + 1)); printf '  ok   %s\n' "$1"; }
bad() { fail=$((fail + 1)); printf '  FAIL %s\n' "$1"; }
check() { if eval "$2"; then ok "$1"; else bad "$1 ($2)"; fi; }

reset() {
  rm -rf "$T/state" "$T"/*.rc "$T"/pacman.calls "$T"/snapper.fail "$T"/pgrep.match "$T"/failed.units "$T"/db.lck
  mkdir -p "$T/state"
  printf 'MODE=safe\n' >"$AU_CONF"
  printf 'htop 3.3.0-1 -> 3.4.0-1\nfirefox 130-1 -> 131-1\n' >"$T/updates.txt"
}
st() { jq -r ".$1" "$T/state/status.json" 2>/dev/null; }
pacman_called() { [[ -s $T/pacman.calls ]]; }
# shellcheck disable=SC2119,SC2120
run() { "$SCRIPT" run "$@" >/dev/null 2>&1; }

echo "== modos =="
reset; printf 'MODE=off\n' >"$AU_CONF"; run
check "MODE=off no instala y lo dice" '[[ $(st result) == off ]] && ! pacman_called'
reset; rm -f "$AU_CONF"; run
check "sin archivo de configuración = apagado" '[[ $(st result) == off ]] && ! pacman_called'
reset; printf 'MODE=lo-que-sea\n' >"$AU_CONF"; run
check "un MODE inválido se trata como apagado" '[[ $(st result) == off ]] && ! pacman_called'

echo "== camino feliz =="
reset; run
check "paquetes de bajo riesgo: se instalan" '[[ $(st result) == applied ]] && pacman_called'
check "usa OMARCHY_UPDATE_PACMAN=1 y -Syu --noconfirm" 'grep -q "ENV=1 ARGS=-Syu --noconfirm" "$T/pacman.calls"'
check "guarda el snapshot previo" '[[ $(st snapshot) == 42 ]]'
check "lista los paquetes instalados" '[[ $(st "packages|length") == 2 ]]'
reset; echo 2 >"$T/cu.rc"; run
check "sin pendientes: result none y no instala" '[[ $(st result) == none ]] && ! pacman_called'

echo "== riesgo: todo o nada =="
for pkgs in "linux 7.3.6-1 -> 7.3.7-1" "linux-headers 1-1 -> 2-1" "nvidia-open-dkms 1-1 -> 2-1" "nvidia-utils 1-1 -> 2-1" \
  "cuda 1-1 -> 2-1" "linux-firmware 1-1 -> 2-1" "amd-ucode 1-1 -> 2-1" "mkinitcpio 1-1 -> 2-1" "limine 1-1 -> 2-1" \
  "systemd 1-1 -> 2-1" "systemd-libs 1-1 -> 2-1" "glibc 1-1 -> 2-1" "pacman 1-1 -> 2-1" "omarchy 4.6-1 -> 4.7-1" \
  "omarchy-nvim 1-1 -> 2-1" "hyprland 1-1 -> 2-1" "quickshell 1-1 -> 2-1" "mesa 1-1 -> 2-1" "lib32-mesa 1-1 -> 2-1" \
  "xpadneo-dkms 1-1 -> 2-1" "openssl 1-1 -> 2-1" "sudo 1-1 -> 2-1" "docker 1-1 -> 2-1" "ollama-cuda 1-1 -> 2-1" \
  "bluez 1-1 -> 2-1" "pipewire 1-1 -> 2-1" "python 3.14-1 -> 3.15-1" "cryptsetup 1-1 -> 2-1" "btrfs-progs 1-1 -> 2-1"; do
  reset
  printf 'htop 1-1 -> 2-1\n%s\n' "$pkgs" >"$T/updates.txt"
  run
  name=${pkgs%% *}
  check "con '$name' entre los pendientes no instala NADA" '[[ $(st result) == needs-approval ]] && ! pacman_called && [[ $(st "needsApproval|index(\"'"$name"'\")") != null ]]'
done
reset; printf 'htop 1-1 -> 2-1\npython-numpy 1-1 -> 2-1\nlib32-gtk3 1-1 -> 2-1\nclaude-code 2.1.346-1 -> 2.1.347-1\n' >"$T/updates.txt"; run
check "python-numpy, lib32-gtk3 y claude-code NO son delicados" '[[ $(st result) == applied ]]'
reset; printf 'MODE=safe\nEXTRA_EXCLUDE=htop\n' >"$AU_CONF"; run
check "EXTRA_EXCLUDE del archivo de root añade exclusiones" '[[ $(st result) == needs-approval ]] && ! pacman_called'
reset; printf 'MODE=safe\nMAX_PACKAGES=1\n' >"$AU_CONF"; run
check "más paquetes que MAX_PACKAGES: pide aprobación" '[[ $(st result) == needs-approval ]] && ! pacman_called'

echo "== comprobaciones previas =="
reset; echo 1 >"$T/compat.rc"; run
check "compat con avisos (código 1): no instala solo" '[[ $(st result) == needs-approval ]] && ! pacman_called'
reset; echo 2 >"$T/compat.rc"; run
check "compat bloqueado (código 2): no instala" '[[ $(st result) == needs-approval ]] && ! pacman_called'
reset; echo 3 >"$T/compat.rc"; run
check "compat no evaluable (código 3): no instala" '[[ $(st result) == needs-approval ]] && ! pacman_called'
reset; AU_COMPAT="$T/no-existe" run
check "sin la herramienta de compat: no instala" '[[ $(st result) == skipped ]] && ! pacman_called'
reset; touch "$T/snapper.fail"; run
check "si el snapshot falla, no instala" '[[ $(st result) == failed ]] && ! pacman_called'
reset; echo 1 >"$T/cu.rc"; run
check "sin red (checkupdates falla): omite sin alarmar" '[[ $(st result) == skipped ]] && ! pacman_called'
reset; touch "$T/db.lck"; run
check "db.lck presente: no toca nada" '[[ $(st result) == skipped ]] && ! pacman_called'
for proc in pacman yay makepkg; do
  reset; echo "$proc" >"$T/pgrep.match"; run
  check "con $proc en marcha: espera" '[[ $(st result) == skipped ]] && ! pacman_called'
done

echo "== fallos =="
reset; echo 1 >"$T/pacman.rc"; run
check "pacman falla: result failed con el snapshot para volver atrás" '[[ $(st result) == failed && $(st snapshot) == 42 ]]'
run
check "tras fallar no reintenta en 24 h" '[[ $(st result) == failed ]] && [[ $(wc -l <"$T/pacman.calls") == 1 ]]'
reset; printf 'a\nb\n' >"$T/failed.units"
# antes 2 fallidas (el simulacro devuelve lo mismo antes y después): sin servicios nuevos
run
check "servicios fallidos iguales antes y después: applied" '[[ $(st result) == applied ]]'

echo "== simulación, estado y modo =="
reset; run; before=$(cat "$T/state/status.json")
out=$("$SCRIPT" run --dry-run 2>/dev/null); rm -f "$T/pacman.calls"
check "--dry-run imprime result dry-run" '[[ $(jq -r .result <<<"$out") == dry-run ]]'
check "--dry-run no pisa el estado real ni instala" '[[ $(cat "$T/state/status.json") == "$before" ]] && ! pacman_called'
reset; printf 'MODE=off\n' >"$AU_CONF"; out=$("$SCRIPT" run --dry-run 2>/dev/null)
check "--dry-run funciona aunque esté apagado" '[[ $(jq -r .result <<<"$out") == dry-run ]]'
reset; "$SCRIPT" enable >/dev/null; check "enable escribe MODE=safe" 'grep -qx "MODE=safe" "$AU_CONF"'
"$SCRIPT" disable >/dev/null; check "disable escribe MODE=off" 'grep -qx "MODE=off" "$AU_CONF"'
"$SCRIPT" enable >/dev/null; "$SCRIPT" enable >/dev/null; check "enable es idempotente (una sola línea MODE)" '[[ $(grep -c "^MODE=" "$AU_CONF") == 1 ]]'
reset; rm -rf "$T/state"; check "status sin ejecuciones previas da JSON válido" 'jq -e .result <<<"$("$SCRIPT" status)" >/dev/null'
reset; run
check "status.json es legible por todos (lo lee el vigilante del usuario)" '[[ $(stat -c %a "$T/state/status.json") == 644 ]]'

echo
echo "pasaron $pass, fallaron $fail"
((fail == 0))
