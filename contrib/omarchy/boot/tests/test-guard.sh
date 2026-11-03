#!/usr/bin/env bash
# Prueba de la guardia con un efibootmgr simulado (estado en un archivo). Sin root, sin tocar la NVRAM.
set -euo pipefail
HERE=$(cd "$(dirname "$0")" && pwd)
GUARD=$HERE/../guard/refind-bootorder
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
export STATE_DIR=$T/state ESP=$T/esp EFIBOOTMGR=$T/efibootmgr REFIND_DISK=/dev/fake REFIND_PART=1
mkdir -p "$ESP/EFI/refind"; : >"$ESP/EFI/refind/refind_x64.efi"
cat >"$EFIBOOTMGR" <<'F'
#!/usr/bin/env bash
S=$(dirname "$0")/nvram
case ${1:-} in
--create) n=$(printf '%04X' $(( $(grep -c '^Boot[0-9A-F]\{4\}\*' "$S") )))
  echo "Boot$n* rEFInd	HD(1)/\\EFI\\refind\\refind_x64.efi" >>"$S"
  sed -i "s/^BootOrder: \(.*\)/BootOrder: $n,\1/" "$S" ;;
--bootorder) sed -i "s/^BootOrder: .*/BootOrder: $2/" "$S" ;;
*) cat "$S" ;;
esac
F
chmod +x "$EFIBOOTMGR"
ok=0; bad() { echo "FALLO: $*"; ok=1; }
order() { awk -F': ' '/^BootOrder/ {print $2}' "$T/nvram"; }

# 1. NVRAM reiniciada por la BIOS: solo Windows y UEFI OS
printf 'BootCurrent: 0001\nBootOrder: 0000,0001\nBoot0000* Windows Boot Manager\tHD(1)/\\EFI\\Microsoft\\Boot\\bootmgfw.efi\nBoot0001* UEFI OS\tHD(1)/\\EFI\\BOOT\\BOOTX64.EFI\n' >"$T/nvram"
"$GUARD" >/dev/null
grep -qi refind_x64 "$T/nvram" || bad "no recreó la entrada"
[[ $(order) == 0002,0000,0001 ]] || bad "orden tras recrear: $(order)"
grep -q 'borrado la entrada' "$STATE_DIR/repaired" || bad "sin marca de reparación"
[[ -s $STATE_DIR/efibootmgr.last ]] || bad "sin copia del estado"

# 2. Windows se pone primero: la guardia la devuelve y NO marca reparación
rm "$STATE_DIR/repaired"; sed -i 's/^BootOrder: .*/BootOrder: 0000,0002,0001/' "$T/nvram"
"$GUARD" >/dev/null
[[ $(order) == 0002,0000,0001 ]] || bad "no reordenó: $(order)"
[[ ! -e $STATE_DIR/repaired ]] || bad "marcó reparación por un simple reorden"

# 3. Ya correcto: no escribe nada
cp "$T/nvram" "$T/antes"; "$GUARD" >/dev/null; cmp -s "$T/nvram" "$T/antes" || bad "escribió sin necesidad"

# 4. Entrada borrada y rEFInd ausente del ESP: no inventa nada, avisa
printf 'BootOrder: 0000\nBoot0000* Windows\tHD(1)/\\EFI\\Microsoft\\Boot\\bootmgfw.efi\n' >"$T/nvram"; rm "$ESP/EFI/refind/refind_x64.efi"
"$GUARD" >/dev/null
grep -qi refind_x64 "$T/nvram" && bad "creó una entrada sin archivo"
grep -q 'tampoco está en el ESP' "$STATE_DIR/repaired" || bad "sin aviso de ESP vacío"

[[ $ok -eq 0 ]] && echo "OK: 4 escenarios de la guardia" || exit 1
