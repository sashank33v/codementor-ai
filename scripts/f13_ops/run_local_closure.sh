#!/usr/bin/env bash
set -uo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT" || exit 1
IMAGE_REPORT="${1:?Existing image review directory required}"
GO_REPORT="${2:?Existing Go cache report directory required}"
FAILED=()
step(){ local label="$1"; shift; printf '\n=== %s ===\n' "$label"; if "$@"; then echo "PASS: $label"; else FAILED+=("$label"); echo "BLOCKED/FAIL: $label"; fi; }
step image_triage /usr/bin/python3 -B scripts/f13_ops/triage_images.py "$IMAGE_REPORT"
step log_tests bash -c 'cd scripts/f13_ops && /usr/bin/python3 -B -m unittest -v test_log_shipper'
step log_timer bash scripts/f13_ops/install_log_timer.sh
step backup_timer env PATH=/usr/bin:/bin bash scripts/f13_ops/install_backup_timer.sh
step scheduled_checks /usr/bin/python3 -B scripts/f13_ops/verify_scheduled.py
step private_gateway bash execution-engine/v2/run_private_gateway.sh "$GO_REPORT"
printf '\nLOCAL CLOSURE RESULT: %s\n' "${FAILED[*]:-PASS}"
echo 'PUBLIC RELEASE: BLOCKED — remaining image findings, backend cutover and production E2E not cleared'
((${#FAILED[@]}==0))
