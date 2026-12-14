#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT/scripts/f13_ops"
python3 -B -m unittest -v test_remediate_images
python3 -B remediate_images.py "${1:?image review directory}" "${2:?Go cache report directory}"
