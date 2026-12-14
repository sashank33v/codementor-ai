#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT"
(cd backend && go test -count=1 ./cmd/api ./internal/clients/execution ./internal/execution)
# Rebuild and validate staging using existing private credentials; never touches development DB.
python3 -B scripts/f13_staging.py
python3 -B scripts/f13_ops/ops.py all
