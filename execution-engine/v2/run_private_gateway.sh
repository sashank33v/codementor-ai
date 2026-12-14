#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
VM=codementor-executor-v2
REPORT="$(cd "${1:?Supply existing Go cache report}" && pwd)"
ID=$(python3 - "$REPORT" <<'PY'
import json,re,sys
from pathlib import Path
p=Path(sys.argv[1]); id=(p/'image-id.txt').read_text().strip(); d=json.loads((p/'scan.json').read_text())
if not re.fullmatch(r'sha256:[a-f0-9]{64}',id): raise SystemExit('Invalid ID')
if not d.get('Results') or any(v.get('Severity') in ('HIGH','CRITICAL') for r in d['Results'] for v in r.get('Vulnerabilities') or []): raise SystemExit('Go scan gate blocked')
if d.get('Metadata',{}).get('ImageID') != id: raise SystemExit('Go scan identity missing or mismatch')
if 'GO CACHE INTEGRATION:' not in (p/'integration.log').read_text() or '"status": "PASS"' not in (p/'integration.log').read_text(): raise SystemExit('Cache integration report missing')
print(id)
PY
)
STAGE=$(multipass exec "$VM" -- mktemp -d /home/ubuntu/codementor-private.XXXXXXXX)
[[ "$STAGE" =~ ^/home/ubuntu/codementor-private\.[a-zA-Z0-9]+$ ]] || exit 1
trap 'multipass exec "$VM" -- rm -rf -- "$STAGE"' EXIT
for f in worker.py lifecycle.py gateway_adapter.py images.lock.json private_gateway.py private_smoke.py private_gateway.service install_private_vm.sh; do
  multipass transfer "$ROOT/$f" "$VM:$STAGE/$f"
done
multipass transfer "$ROOT/../gateway.py" "$VM:$STAGE/gateway.py"
multipass exec "$VM" -- sudo bash "$STAGE/install_private_vm.sh" "$STAGE" "$ID"
# If smoke fails, stop our private service; never stop the old executor or Docker.
if ! multipass exec "$VM" -- sudo /usr/bin/python3 -B /opt/codementor-v2-private/private_smoke.py; then
  multipass exec "$VM" -- sudo systemctl stop codementor-v2-private.service || true; exit 1
fi
multipass exec "$VM" -- sudo systemctl restart codementor-v2-private.service
if ! multipass exec "$VM" -- sudo /usr/bin/python3 -B /opt/codementor-v2-private/private_smoke.py; then
  multipass exec "$VM" -- sudo systemctl stop codementor-v2-private.service || true; exit 1
fi
multipass exec "$VM" -- sudo systemctl enable codementor-v2-private.service
multipass exec "$VM" -- sudo systemctl is-active codementor-v2-private.service
printf '%s\n' 'PRIVATE GATEWAY PASSED (VM loopback synthetic jobs only; public release blocked)'
