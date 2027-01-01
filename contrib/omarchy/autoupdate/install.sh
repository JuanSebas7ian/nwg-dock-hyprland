#!/usr/bin/env bash
# Instala (o quita) el ayudante de actualización automática de bajo riesgo. Necesita root. Queda APAGADO:
# se enciende desde el widget Hardware › Drivers (pide la contraseña) o con `sudo omarchy-autoupdate enable`.
#   sudo contrib/omarchy/autoupdate/install.sh [--remove | --check]
set -euo pipefail
HERE=$(cd "$(dirname "$0")" && pwd)
DEST=/usr/local/lib/omarchy/omarchy-autoupdate

case "${1:-}" in
--check)
  [[ -x $DEST ]] && cmp -s "$HERE/omarchy-autoupdate" "$DEST" && echo "ayudante: al día" || echo "ayudante: falta o difiere"
  systemctl is-enabled omarchy-autoupdate.timer 2>&1 | sed 's/^/temporizador: /'
  grep -s '^MODE=' /etc/omarchy/autoupdate.conf || echo "MODE: (sin archivo = apagado)"
  exit 0
  ;;
--remove)
  [[ $EUID -eq 0 ]] || { echo "usa sudo" >&2; exit 1; }
  systemctl disable --now omarchy-autoupdate.timer 2>/dev/null || true
  rm -f /etc/systemd/system/omarchy-autoupdate.{service,timer} "$DEST" /etc/omarchy/autoupdate.conf
  systemctl daemon-reload
  echo "quitado (se conserva /var/lib/omarchy/autoupdate con el último estado)"
  exit 0
  ;;
"") ;;
*) echo "uso: $0 [--remove|--check]" >&2; exit 2 ;;
esac

[[ $EUID -eq 0 ]] || { echo "usa sudo: sudo $0" >&2; exit 1; }
for c in jq checkupdates snapper; do
  command -v "$c" >/dev/null || { echo "falta $c (jq, pacman-contrib o snapper)" >&2; exit 1; }
done
[[ -x /usr/local/lib/omarchy/omarchy-compat ]] ||
  echo "AVISO: falta /usr/local/lib/omarchy/omarchy-compat (contrib/omarchy/drivers/install.sh --hook-only); sin él no instalará nada" >&2

bash -n "$HERE/omarchy-autoupdate"
install -d -m 755 /usr/local/lib/omarchy /etc/omarchy /var/lib/omarchy/autoupdate
install -m 755 -o root -g root "$HERE/omarchy-autoupdate" "$DEST"
install -m 644 "$HERE/systemd/omarchy-autoupdate.service" "$HERE/systemd/omarchy-autoupdate.timer" /etc/systemd/system/
if [[ ! -f /etc/omarchy/autoupdate.conf ]]; then
  cat >/etc/omarchy/autoupdate.conf <<'CONF'
# MODE=off  → todo pasa por tu aprobación (omarchy update)
# MODE=safe → instala solo cuando TODOS los pendientes son de bajo riesgo
MODE=off
# MAX_PACKAGES=40
# MIN_FREE_GB=8
# EXTRA_EXCLUDE=nombre1|nombre2     (paquetes extra que siempre esperan tu aprobación)
CONF
  chmod 644 /etc/omarchy/autoupdate.conf
fi
systemctl daemon-reload
systemctl enable --now omarchy-autoupdate.timer
echo "Instalado. Modo actual: $(grep '^MODE=' /etc/omarchy/autoupdate.conf). Simulación: sudo $DEST run --dry-run"
