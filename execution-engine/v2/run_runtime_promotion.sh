#!/usr/bin/env bash
set -euo pipefail
umask 077
ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
REPORT=$(cd "${1:?minimal runtime report required}" && pwd)
VM=codementor-executor-v2
mapfile -t IDS < <(python3 - "$REPORT" <<'PY'
import json,re,sys
from pathlib import Path
p=Path(sys.argv[1])
log=(p/'runtime-compatibility.log').read_text()
assert 'RUNTIME COMPATIBILITY: PASS' in log and 'PASS: original private gateway restored and verified' in log
for lang in ('python','javascript'):
    i=(p/(lang+'.image-id.txt')).read_text().strip(); d=json.loads((p/(lang+'.json')).read_text())
    assert re.fullmatch(r'sha256:[0-9a-f]{64}',i) and d['Metadata']['ImageID']==i and d['Results']
    assert not any(v['Severity'] in ('HIGH','CRITICAL') for r in d['Results'] for v in r.get('Vulnerabilities') or [])
    print(i)
PY
)
[[ ${#IDS[@]} == 2 ]] || { echo 'Scan or compatibility evidence rejected'; exit 1; }
cd "$ROOT"
env -u CODEMENTOR_V2_PYTHON_IMAGE_ID -u CODEMENTOR_V2_JAVASCRIPT_IMAGE_ID -u CODEMENTOR_V2_GO_CACHE_IMAGE_ID python3 -B -m unittest -v test_worker test_lifecycle test_go_cache test_runtime_pins
OLD=$(git show HEAD:execution-engine/v2/lifecycle.py | sha256sum | cut -d' ' -f1)
STAGE=$(multipass exec "$VM" -- mktemp -d /home/ubuntu/codementor-runtime-promote.XXXXXXXX)
[[ "$STAGE" =~ ^/home/ubuntu/codementor-runtime-promote\.[A-Za-z0-9]+$ ]] || exit 1
trap 'multipass exec "$VM" -- rm -rf -- "$STAGE"' EXIT
for f in lifecycle.py promote_runtime_vm.sh; do multipass transfer "$ROOT/$f" "$VM:$STAGE/$f"; done
multipass exec "$VM" -- sudo bash "$STAGE/promote_runtime_vm.sh" "$STAGE" "$OLD" "${IDS[@]}" | tee "$REPORT/runtime-promotion.log"
