#!/usr/bin/env bash
# Runs only inside explicitly selected v2 VM, as root. No firewall or network changes.
set -euo pipefail
[[ "$EUID" == 0 && "$(hostname -s)" == codementor-executor-v2 ]] || { echo 'Wrong VM or uid'; exit 1; }
STAGE="${1:?}"; ID="${2:?}"
[[ "$STAGE" =~ ^/home/ubuntu/codementor-private\.[a-zA-Z0-9]+$ && "$ID" =~ ^sha256:[a-f0-9]{64}$ ]] || exit 1
ROOT=/opt/codementor-v2-private; CONF=/etc/codementor-v2-private
UNIT=/etc/systemd/system/codementor-v2-private.service
for path in "$ROOT" "$CONF" "$UNIT"; do [[ ! -L "$path" ]] || exit 1; done
# Never overwrite a different installed service or code; no implicit update or restart.
for f in gateway.py worker.py lifecycle.py gateway_adapter.py images.lock.json private_gateway.py private_smoke.py; do
  [[ -f "$STAGE/$f" && ! -L "$STAGE/$f" ]] || exit 1
  [[ ! -e "$ROOT/$f" || ( ! -L "$ROOT/$f" && $(sha256sum "$ROOT/$f" | cut -d' ' -f1) == $(sha256sum "$STAGE/$f" | cut -d' ' -f1) ) ]] || { echo "Conflicting installed file: $f"; exit 1; }
done
[[ ! -e "$UNIT" ]] || cmp -s "$UNIT" "$STAGE/private_gateway.service" || { echo 'Conflicting installed unit'; exit 1; }
[[ "$(docker --host=unix:///var/run/docker.sock image inspect --format '{{.Id}}' "$ID")" == "$ID" ]] || exit 1
for path in "$ROOT" "$CONF"; do
  if [[ -e "$path" ]]; then [[ -d "$path" && "$(stat -c %u "$path")" == 0 && "$(stat -c %a "$path")" == 700 ]] || exit 1; fi
done
install -d -m 0700 -o root -g root "$ROOT" "$CONF"
for f in token cert.pem key.pem cache.env; do [[ ! -L "$CONF/$f" ]] || exit 1; done
EXPECTED="CODEMENTOR_V2_GO_CACHE_IMAGE_ID=$ID"
if [[ -e "$CONF/cache.env" ]]; then [[ "$(cat "$CONF/cache.env")" == "$EXPECTED" ]] || { echo 'Different candidate configured'; exit 1; }; fi
if [[ ! -e "$CONF/token" && ! -e "$CONF/cert.pem" && ! -e "$CONF/key.pem" ]]; then
  umask 077
  openssl rand -hex 32 > "$CONF/token"
  openssl req -x509 -newkey rsa:2048 -nodes -days 90 -subj '/CN=CodeMentor V2 private rehearsal' -addext 'subjectAltName=IP:127.0.0.1' -keyout "$CONF/key.pem" -out "$CONF/cert.pem" >/dev/null 2>&1
fi
for f in token cert.pem key.pem; do [[ -f "$CONF/$f" && "$(stat -c %u "$CONF/$f")" == 0 ]] || exit 1; chmod 0600 "$CONF/$f"; done
printf '%s\n' "$EXPECTED" > "$CONF/cache.env"; chmod 0600 "$CONF/cache.env"
for f in gateway.py worker.py lifecycle.py gateway_adapter.py images.lock.json private_gateway.py private_smoke.py; do install -m 0600 -o root -g root "$STAGE/$f" "$ROOT/$f"; done
install -m 0644 -o root -g root "$STAGE/private_gateway.service" "$UNIT"
systemd-analyze verify "$UNIT"
systemctl daemon-reload
# Start but do not enable on boot yet: smoke tests first.
systemctl start codementor-v2-private.service
