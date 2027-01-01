#!/usr/bin/env bash
# Preparación y revisión de una actualización de BIOS (ASUS ROG STRIX B850-A). NO flashea nada:
# el flasheo lo haces tú desde la BIOS (EZ Flash 3). Plan completo: Agentes/Planes/ en la bóveda.
#
#   sudo contrib/omarchy/bios/bios-update.sh prep   # antes: prueba la frase LUKS, snapshots y respaldos
#        contrib/omarchy/bios/bios-update.sh post   # después: qué comprobar, sin root
#
# prep: (1) comprueba que la FRASE del disco funciona (tras el flasheo el TPM2 pedirá la frase: es la única
# forma de entrar hasta volver a sellar), (2) snapshot de root (important) y de home, (3) respaldos de lo que
# el BIOS puede borrar (orden de arranque EFI, rEFInd, limine.conf, estado de LUKS).
set -euo pipefail

CMD=${1:-}
say() { printf '\033[1m==> %s\033[0m\n' "$*"; }
warn() { printf '\033[33m!! %s\033[0m\n' "$*"; }
die() { printf '\033[31mERROR: %s\033[0m\n' "$*" >&2; exit 1; }

dmi() { cat "/sys/class/dmi/id/$1" 2>/dev/null || echo "?"; }

case "$CMD" in
prep)
  [[ $EUID -eq 0 ]] || die "ejecútalo con sudo: sudo $0 prep"
  command -v snapper >/dev/null || die "snapper no está instalado"
  command -v cryptsetup >/dev/null || die "cryptsetup no está instalado"
  if pgrep -x pacman >/dev/null || [[ -e /var/lib/pacman/db.lck ]]; then die "pacman está en uso: espera a que termine"; fi

  STAMP=$(date +%Y%m%d-%H%M%S)
  OUT=/var/lib/omarchy/bios-prep/$STAMP
  mkdir -p "$OUT" && chmod 700 /var/lib/omarchy/bios-prep "$OUT"
  say "BIOS instalada: $(dmi bios_version) ($(dmi bios_date)) en $(dmi board_name). Respaldos en $OUT"

  # 1) la frase de LUKS: sin ella no se vuelve a entrar tras el flasheo
  DEV=$(cryptsetup status root 2>/dev/null | awk '/device:/ {print $2}')
  [[ -n $DEV ]] || die "no encuentro el dispositivo LUKS de 'root'"
  say "Prueba la frase del disco ($DEV). Escríbela; no se guarda ni se muestra:"
  cryptsetup open --test-passphrase "$DEV" || die "la frase NO funciona: no sigas hasta tenerla (o resellar sería imposible)"
  say "La frase del disco funciona."
  cryptsetup luksDump "$DEV" >"$OUT/luksdump.txt"
  if grep -q 'systemd-tpm2' "$OUT/luksdump.txt"; then
    say "Hay una llave sellada en el TPM2 (token systemd-tpm2): tras el BIOS dejará de abrir sola y pedirá la frase."
  else
    warn "No veo token systemd-tpm2: el disco ya pide la frase en cada arranque."
  fi

  # 2) snapshots (los arrancables desde Limine); sin 'cleanup' para no borrar otros
  say "Snapshots de snapper"
  RN=$(snapper -c root create -p -d "claude $(date +%F): antes de actualizar el BIOS" -u important=yes) || die "no se pudo crear el snapshot de root: no sigo"
  say "  root #$RN (important)"
  if snapper list-configs 2>/dev/null | grep -qw home; then
    HN=$(snapper -c home create -p -d "claude $(date +%F): antes de actualizar el BIOS") || warn "no se pudo crear el snapshot de home"
    say "  home #${HN:-?}"
  fi

  # 3) lo que un BIOS nuevo puede tocar: NVRAM (orden de arranque), rEFInd, Limine
  say "Respaldos"
  efibootmgr -v >"$OUT/efibootmgr.txt" 2>&1 || warn "efibootmgr falló"
  [[ -f /boot/limine.conf ]] && cp -a /boot/limine.conf "$OUT/"
  [[ -d /boot/EFI/refind ]] && tar -czf "$OUT/refind-esp.tar.gz" -C /boot/EFI refind
  cp -a /etc/limine-entry-tool.d "$OUT/" 2>/dev/null || true
  uname -r >"$OUT/kernel.txt"
  pacman -Q linux nvidia-open-dkms limine mkinitcpio >"$OUT/versions.txt" 2>&1 || true
  chmod -R go-rwx "$OUT"
  ls -la "$OUT"

  cat <<EOF

Listo. Siguiente (a mano):
  1. Descarga la BIOS de la página de soporte de ASUS a un USB FAT32 (en otro equipo o desde aquí).
  2. Ten a mano la frase del disco y un teclado de CABLE (el Bolt puede no funcionar dentro de la BIOS).
  3. Reinicia a la BIOS: systemctl reboot --firmware-setup  →  Advanced (F7)  →  Tool  →  ASUS EZ Flash 3.
  4. NO apagues ni reinicies durante el flasheo. Tras terminar, vuelve a poner los ajustes (ver el plan).
  5. En Linux: contrib/omarchy/bios/bios-update.sh post
Volver atrás si algo falla: snapshot root #$RN desde Limine (Tab/F2 sobre Omarchy en rEFInd).
EOF
  ;;

post)
  say "BIOS actual: $(dmi bios_version) ($(dmi bios_date))"
  say "Arranque (systemd-analyze):"
  systemd-analyze 2>/dev/null | head -2 || true
  say "¿El disco abrió solo con el TPM2? (si pidió la frase, hay que resellar)"
  if journalctl -b --no-pager 2>/dev/null | grep -qi 'TPM policy does not match'; then
    warn "SÍ pidió la frase (TPM policy does not match): ejecuta  sudo contrib/omarchy/boot/install.sh tpm2"
  else
    say "OK: sin 'TPM policy does not match' en este arranque"
  fi
  say "Orden de arranque EFI (rEFInd debe ir primero):"
  efibootmgr 2>/dev/null | sed -n '1,8p' || warn "efibootmgr necesita root: sudo efibootmgr"
  say "Bluetooth, servicios y drivers:"
  (rfkill list bluetooth 2>/dev/null | head -4; systemctl --failed --no-legend; hyprctl configerrors 2>/dev/null) || true
  [[ -x $HOME/.local/bin/omarchy-hwcheck ]] && "$HOME/.local/bin/omarchy-hwcheck" 2>&1 | tail -6 || true
  cat <<'EOF'

Ajustes de la BIOS que un flasheo suele reponer a valores de fábrica: revisa Memory Context Restore, Fast Boot,
CSM desactivado, ErP Ready (S4+S5), Bluetooth activo y la hora (ver references/bios-b850a.md de la skill).
Si la hora/NVRAM se perdió: contrib/omarchy/boot/install.sh refind.
EOF
  ;;

*)
  sed -n '2,11p' "$0" | sed 's/^# \{0,1\}//'
  exit 2
  ;;
esac
