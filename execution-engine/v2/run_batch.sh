#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
VM=codementor-executor-v2
cd "$ROOT"
python3 -B -m unittest -v test_worker test_lifecycle
python3 -B verify_environment.py
(cd "$ROOT/../../backend" && go test -count=1 ./internal/clients/execution ./internal/execution)
# No env files, mounts, old VM or database are touched.
stage="$(multipass exec "$VM" -- mktemp -d /home/ubuntu/codementor-v2-test.XXXXXXXX)"
[[ "$stage" =~ ^/home/ubuntu/codementor-v2-test\.[a-zA-Z0-9]+$ ]] || exit 1
trap 'multipass exec "$VM" -- rm -rf -- "$stage"' EXIT
for file in images.lock.json worker.py lifecycle.py gateway_adapter.py verify_live.py; do
    multipass transfer "$ROOT/$file" "$VM:$stage/$file"
done
multipass transfer "$ROOT/../gateway.py" "$VM:$stage/gateway.py"
# Only trusted repository files execute as VM root to access the local Docker daemon.
# No public service, credentials, or Docker socket mount inside user jobs.
multipass exec "$VM" -- sudo flock -n /run/lock/codementor-v2-poc.lock python3 -B "$stage/verify_live.py"
echo 'V2 BATCH CHECKS PASSED'
