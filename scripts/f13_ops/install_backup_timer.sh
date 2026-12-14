#!/usr/bin/env bash
# Explicit opt-in only. Does not enable login linger or start production services.
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
PYTHON="$(command -v python3)"
[[ "$ROOT" =~ ^/[a-zA-Z0-9_./-]+$ && "$PYTHON" =~ ^/[a-zA-Z0-9_./-]+$ ]] || { echo 'Unsupported path characters'; exit 1; }
DIR="$HOME/.config/systemd/user"
mkdir -p "$DIR"
SERVICE="$DIR/codementor-f13-staging-backup.service"
TIMER="$DIR/codementor-f13-staging-backup.timer"
S=$(printf '[Unit]\nDescription=CodeMentor isolated staging backup and restore verification\n[Service]\nType=oneshot\nUMask=0077\nTimeoutStartSec=20min\nExecStart=%s %s/scripts/f13_ops/ops.py backup\n' "$PYTHON" "$ROOT")
T=$(printf '[Unit]\nDescription=Daily isolated CodeMentor staging backup\n[Timer]\nOnCalendar=daily\nPersistent=true\n[Install]\nWantedBy=timers.target\n')
for path in "$SERVICE" "$TIMER"; do [[ ! -L "$path" ]] || { echo 'Refusing symlink'; exit 1; }; done
[[ ! -e "$SERVICE" || "$(cat "$SERVICE")" == "$S" ]] || { echo 'Existing different service; abort'; exit 1; }
[[ ! -e "$TIMER" || "$(cat "$TIMER")" == "$T" ]] || { echo 'Existing different timer; abort'; exit 1; }
printf '%s\n' "$S" > "$SERVICE"
printf '%s\n' "$T" > "$TIMER"
systemctl --user daemon-reload
systemctl --user enable --now codementor-f13-staging-backup.timer
systemctl --user list-timers codementor-f13-staging-backup.timer --no-pager
