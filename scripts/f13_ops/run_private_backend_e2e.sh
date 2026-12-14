#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT"
(cd scripts/f13_ops && python3 -B -m unittest -v test_private_backend_e2e)
(cd backend && env -u DATABASE_URL -u CODEMENTOR_TEST_DATABASE_URL GOTOOLCHAIN=go1.26.12 go test -count=1 ./cmd/api -run '^TestF13ListenAddress$')
python3 -B scripts/f13_ops/private_backend_e2e.py
echo 'PUBLIC RELEASE: BLOCKED — image remediation, deployment and full application E2E not cleared'
