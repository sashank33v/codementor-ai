#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
VM=codementor-executor-v2
REPORT="$(cd "${1:?Supply the existing Go cache scan report directory}" && pwd)"
ID=$(python3 - "$REPORT" <<'PY'
import json,re,sys
from pathlib import Path
p=Path(sys.argv[1]); identity=(p/'image-id.txt').read_text().strip()
if not re.fullmatch(r'sha256:[0-9a-f]{64}',identity): raise SystemExit('Invalid image ID')
d=json.loads((p/'scan.json').read_text()); results=d.get('Results')
if not results or any(v.get('Severity') in ('HIGH','CRITICAL') for r in results for v in r.get('Vulnerabilities') or []):
    raise SystemExit('Candidate scan gate blocked')
metadata=d.get('Metadata') or {}
if metadata.get('ImageID') and metadata['ImageID']!=identity: raise SystemExit('Scan image mismatch')
print(identity)
PY
)
cd "$ROOT"
env -u CODEMENTOR_V2_GO_CACHE_IMAGE_ID python3 -B -m unittest -v test_worker test_lifecycle test_go_cache
# Candidate already loaded by the successful probe. No image pulls or changes to the lock.
actual="$(multipass exec "$VM" -- sudo docker --host=unix:///var/run/docker.sock image inspect --format '{{.Id}}' "$ID")"
[[ "$actual" == "$ID" ]] || { echo 'Candidate not found in VM; no fallback'; exit 1; }
stage="$(multipass exec "$VM" -- mktemp -d /home/ubuntu/codementor-cache-integration.XXXXXXXX)"
[[ "$stage" =~ ^/home/ubuntu/codementor-cache-integration\.[a-zA-Z0-9]+$ ]] || exit 1
trap 'multipass exec "$VM" -- rm -rf -- "$stage"' EXIT
for f in worker.py lifecycle.py images.lock.json gateway_adapter.py verify_live.py verify_go_cache.py; do
  multipass transfer "$ROOT/$f" "$VM:$stage/$f"
done
multipass transfer "$ROOT/../gateway.py" "$VM:$stage/gateway.py"
multipass exec "$VM" -- sudo flock -n /run/lock/codementor-v2-poc.lock env "CODEMENTOR_V2_GO_CACHE_IMAGE_ID=$ID" python3 -B "$stage/verify_go_cache.py" | tee "$REPORT/integration.log"
echo 'GO CACHE INTEGRATION BATCH PASSED'
