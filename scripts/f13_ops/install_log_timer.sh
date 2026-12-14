#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
[[ "$ROOT" =~ ^/[a-zA-Z0-9_./-]+$ ]] || exit 1
DIR="$HOME/.config/systemd/user"; mkdir -p "$DIR"
SERVICE="$DIR/codementor-f13-log-shipper.service"; TIMER="$DIR/codementor-f13-log-shipper.timer"
S=$(printf '[Unit]\nDescription=CodeMentor staging sanitized log collector\n[Service]\nType=oneshot\nUMask=0077\nTimeoutStartSec=90s\nExecStart=/usr/bin/python3 -B %s/scripts/f13_ops/log_shipper.py\n' "$ROOT")
T=$(printf '[Unit]\nDescription=Poll CodeMentor staging logs every 15 seconds\n[Timer]\nOnActiveSec=2s\nOnUnitInactiveSec=15s\nAccuracySec=1s\n[Install]\nWantedBy=timers.target\n')
for p in "$SERVICE" "$TIMER"; do [[ ! -L "$p" ]] || exit 1; done
[[ ! -e "$SERVICE" || "$(cat "$SERVICE")" == "$S" ]] || { echo 'Conflicting service'; exit 1; }
[[ ! -e "$TIMER" || "$(cat "$TIMER")" == "$T" ]] || { echo 'Conflicting timer'; exit 1; }
printf '%s\n' "$S" > "$SERVICE"; printf '%s\n' "$T" > "$TIMER"
systemctl --user daemon-reload
systemctl --user enable --now codementor-f13-log-shipper.timer
