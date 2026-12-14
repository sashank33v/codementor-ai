#!/usr/bin/env bash
set -euo pipefail
HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "${1:?Supply CodeMentor repository path}" && pwd)"
shift
python3 -B "$HERE/apply_batch.py" "$ROOT"
cd "$ROOT/scripts/f13_release"
python3 -B -m unittest -v test_final_batch
python3 -B run.py "$ROOT" "$@"
