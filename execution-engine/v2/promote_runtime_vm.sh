#!/usr/bin/env bash
set -euo pipefail
umask 077
[[ "$EUID" == 0 && $(hostname -s) == codementor-executor-v2 ]] || exit 1
STAGE=${1:?}; OLD=${2:?}; PY=${3:?}; JS=${4:?}
[[ "$STAGE" =~ ^/home/ubuntu/codementor-runtime-promote\.[A-Za-z0-9]+$ && "$OLD" =~ ^[a-f0-9]{64}$ && "$PY" =~ ^sha256:[a-f0-9]{64}$ && "$JS" =~ ^sha256:[a-f0-9]{64}$ ]] || exit 1
D=(docker --host unix:///var/run/docker.sock)
S=codementor-v2-private.service
ROOT=/opt/codementor-v2-private
DROP=/etc/systemd/system/$S.d
CONF=$DROP/50-minimal-runtime.conf
BACK=/var/backups/codementor-v2-runtime-before-minimal
systemctl is-active --quiet "$S"
for id in "$PY" "$JS"; do [[ $("${D[@]}" image inspect --format '{{.Id}} {{.Os}}/{{.Architecture}}' "$id") == "$id linux/amd64" ]] || exit 1; done
[[ $(sha256sum "$ROOT/lifecycle.py" | cut -d' ' -f1) == "$OLD" ]] || { echo 'Installed baseline differs; refusing update'; exit 1; }
[[ ! -e "$DROP" && ! -L "$DROP" && ! -e "$BACK" && ! -L "$BACK" ]] || { echo 'Existing override or backup; refusing update'; exit 1; }
[[ -z $("${D[@]}" ps -aq --filter label=codementor.executor=v2) ]] || { echo 'Existing jobs; abort'; exit 1; }
# Save prior file before making changes; never modify credentials or runtime lock.
install -d -m 0700 "$BACK"
install -m 0600 "$ROOT/lifecycle.py" "$BACK/lifecycle.py"
rollback(){
  code=$?; trap - EXIT
  if ((code!=0)); then
    echo 'Promotion failed; restoring prior private gateway'
    if systemctl stop "$S" && install -m 0600 "$BACK/lifecycle.py" "$ROOT/lifecycle.py" && rm -f -- "$CONF" && { rmdir "$DROP" 2>/dev/null || [[ ! -d "$DROP" ]]; } && systemctl daemon-reload && systemctl start "$S" && /usr/bin/python3 -B "$ROOT/private_smoke.py"; then
      echo 'PASS: prior gateway restored'; rm -f "$BACK/lifecycle.py"; rmdir "$BACK"
    else echo 'FAIL: rollback needs operator inspection'; fi
  fi
  exit "$code"
}
trap rollback EXIT
systemctl stop "$S"
[[ -z $("${D[@]}" ps -aq --filter label=codementor.executor=v2) ]] || exit 1
install -m 0600 "$STAGE/lifecycle.py" "$ROOT/lifecycle.py"
install -d -m 0755 "$DROP"
printf '[Service]\nEnvironment=CODEMENTOR_V2_PYTHON_IMAGE_ID=%s\nEnvironment=CODEMENTOR_V2_JAVASCRIPT_IMAGE_ID=%s\n' "$PY" "$JS" > "$CONF"
chmod 0644 "$CONF"
systemctl daemon-reload
systemctl start "$S"
/usr/bin/python3 -B "$ROOT/private_smoke.py"
# Confirm running gateway's effective environment, without printing any unrelated variables.
/usr/bin/python3 - "$PY" "$JS" <<'PY'
import subprocess,sys
from pathlib import Path
# The service's main PID is flock; its child inherits the same environment.
pid=int(subprocess.check_output(['systemctl','show','-p','MainPID','--value','codementor-v2-private.service']))
assert pid>0
items=Path(f'/proc/{pid}/environ').read_bytes().split(b'\0')
for lang,pin in zip(('PYTHON','JAVASCRIPT'),sys.argv[1:]):
    assert ('CODEMENTOR_V2_'+lang+'_IMAGE_ID='+pin).encode() in items
print('PASS: persistent service effective candidate pins')
PY
systemctl is-active --quiet "$S"
echo 'RUNTIME PROMOTION: PASS (private loopback only; public release blocked)'
echo "Prior lifecycle backup retained: $BACK"
