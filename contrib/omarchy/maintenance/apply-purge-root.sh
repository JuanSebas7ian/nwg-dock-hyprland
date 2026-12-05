#!/usr/bin/env bash
# Root part of the auto-purge (run with sudo): coredump and journal caps.
# Undo: sudo rm /etc/systemd/coredump.conf.d/claude-limit.conf /etc/systemd/journald.conf.d/claude-limit.conf
set -euo pipefail
install -d /etc/systemd/coredump.conf.d /etc/systemd/journald.conf.d
cat >/etc/systemd/coredump.conf.d/claude-limit.conf <<'C'
[Coredump]
MaxUse=500M
KeepFree=5G
C
cat >/etc/systemd/journald.conf.d/claude-limit.conf <<'C'
[Journal]
SystemMaxUse=500M
C
systemctl restart systemd-journald
journalctl --vacuum-size=500M
echo "ok"
