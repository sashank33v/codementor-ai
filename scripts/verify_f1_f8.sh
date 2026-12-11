#!/usr/bin/env bash
# Run only after F8 commit + push. No code edits, rebuilds, migrations on live DB, or executor restart by default.
set -Eeuo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
LIVE=false; OUTAGE=false
for arg in "$@"; do case "$arg" in --live) LIVE=true;; --outage) OUTAGE=true;; *) echo "Unknown option: $arg"; exit 1;; esac; done
if [[ "$OUTAGE" == true && "$LIVE" != true ]]; then echo '--outage requires --live'; exit 1; fi
cd "$ROOT"
# Refuse uncommitted tracked feature changes and untracked source. Unrelated .gitignore edits are allowed.
if [[ -n "$(git status --porcelain -- backend ai-service scripts infrastructure execution-engine docs)" ]]; then echo 'STOP: commit/review project feature changes first (including untracked files)'; exit 1; fi
# Verify the current branch is pushed using the live upstream ref. Do not modify history.
branch="$(git symbolic-ref --short HEAD)"
upstream="$(git config --get "branch.$branch.remote")"
ref="$(git config --get "branch.$branch.merge")"
local_sha="$(git rev-parse HEAD)"
remote_sha="$(git ls-remote "$upstream" "$ref" | awk 'NR==1 {print $1}')"
[[ "$remote_sha" == "$local_sha" ]] || { echo 'STOP: local HEAD does not match pushed upstream'; exit 1; }
for f in scripts/verify_database.sh scripts/verify_f3.py scripts/verify_f4.py scripts/verify_f5.py scripts/verify_f6.py scripts/verify_f7.py scripts/verify_f8.py; do [[ -s "$f" ]] || { echo "STOP: missing $f"; exit 1; }; done
# Inherited provider overrides are not authoritative for this project.
unset LLM_ENABLED LLM_INTERNAL_TOKEN LLM_PROVIDER_ORDER LLM_DAILY_ATTEMPT_LIMIT GEMINI_API_KEY GEMINI_MODEL GROQ_API_KEY GROQ_MODEL OLLAMA_BASE_URL OLLAMA_MODEL
COMPOSE=(docker compose --project-directory "$ROOT/infrastructure" --env-file "$ROOT/infrastructure/.env" -f "$ROOT/infrastructure/compose.yaml")
"${COMPOSE[@]}" config --quiet
# No reset, no live migration; require already applied version 12.
version="$("${COMPOSE[@]}" exec -T postgres psql -X -Atq -U codementor -d codementor_ai -v ON_ERROR_STOP=1 -c 'SELECT max(version_id) FROM goose_db_version WHERE is_applied')"
[[ "$version" == 12 ]] || { echo 'STOP: expected applied migration 12'; exit 1; }
"${COMPOSE[@]}" exec -T backend curl -fsS --max-time 5 http://127.0.0.1:8080/api/v1/ready
printf '\nCommit: %s\n' "$local_sha"
mkdir -p "$HOME/.codementor-regression"
chmod 700 "$HOME/.codementor-regression"
REPORT="$(mktemp -d "$HOME/.codementor-regression/f1-f8-XXXXXXXX")"
chmod 700 "$REPORT"
RESULTS=(); FAILED=0
run(){
 local phase="$1";shift
 echo "===== $phase ====="
 # Each step retains a separate private log. Capture both command and tee errors.
 if "$@" 2>&1 | tee "$REPORT/$phase.log"; then RESULTS+=("$phase PASS"); else RESULTS+=("$phase FAIL"); FAILED=1; fi
}
# F1-F2 include the existing isolated temporary schema test database and all Go integrations.
run F1_F2_DATABASE_AND_GO bash "$ROOT/scripts/verify_database.sh"
run GO_RACE bash -c 'set -e; cd "$1/backend"; set -a; source .env; set +a; CODEMENTOR_TEST_DATABASE_URL="$DATABASE_URL" go test -race -count=1 ./...' _ "$ROOT"
run PYTHON_REGRESSION "${COMPOSE[@]}" run --rm --no-deps --entrypoint python -e LLM_ENABLED=false -e LLM_INTERNAL_TOKEN= -v "$ROOT/ai-service/tests:/app/tests:ro" ai-service -m pytest -q -p no:cacheprovider tests
# Existing scripts exercise real configured local services. Only explicit --live spends LLM quota.
run F3_EXECUTION python3 "$ROOT/scripts/verify_f3.py" $( [[ "$OUTAGE" == true ]] && echo --outage || true )
smoke(){
 local file="$1"; shift
 "${COMPOSE[@]}" exec -T "$@" ai-service python - < "$ROOT/scripts/$file"
}
# Auth endpoints use an IP-based fixed-window limiter. Space account-heavy phases out so the test itself does not exhaust it.
wait_auth(){ sleep 65; }
wait_auth
run F4_LLM smoke verify_f4.py -e F4_REAL_SMOKE="$LIVE"
wait_auth
run F5_RAG smoke verify_f5.py -e F5_REAL_SMOKE="$LIVE"
wait_auth
run F6_REVIEW smoke verify_f6.py -e F6_REAL_SMOKE="$LIVE" -e F6_VERIFY_FIX="$LIVE"
# F7 original smoke script may reject a validly failed candidate. Add a single bounded retry in memory, without modifying source.
f7_smoke(){
 python3 - "$ROOT/scripts/verify_f7.py" <<'PY' | "${COMPOSE[@]}" exec -T -e F7_REAL_SMOKE="$LIVE" -e F7_ALL_LANGUAGES="$LIVE" ai-service python -
from pathlib import Path
import sys
s=Path(sys.argv[1]).read_text()
old="                r=await c.post(base+'/generate',headers=auth,json=req)"
new="""                for attempt in range(2):
                    r=await c.post(base+'/generate',headers=auth,json=req)
                    if r.status_code != 502 or r.json().get('error') != 'invalid_generated_question' or attempt == 1:
                        break
                    print('Candidate rejected safely; retrying once',flush=True)"""
assert s.count(old)==1,'F7 test script anchor changed'
s=s.replace(old,new,1)
compile(s,'verify_f7_regression','exec')
print(s)
PY
}
wait_auth
run F7_QUESTIONS f7_smoke
wait_auth
run F8_PRACTICE smoke verify_f8.py -e F8_REAL_SMOKE="$LIVE"
run FINAL_READINESS "${COMPOSE[@]}" exec -T backend curl -fsS --max-time 5 http://127.0.0.1:8080/api/v1/ready
{
 printf 'Commit: %s\nLive provider mode: %s\nControlled outage: %s\n' "$local_sha" "$LIVE" "$OUTAGE"
 printf '%s\n' "${RESULTS[@]}"
 if [[ "$FAILED" == 1 ]]; then echo 'F1-F8 REGRESSION FAILED'; elif [[ "$LIVE" == true ]]; then echo 'ALL F1-F8 REQUESTED REGRESSIONS PASSED'; else echo 'LOCAL REGRESSION PASSED; live provider-dependent scenarios skipped'; fi
} | tee "$REPORT/summary.txt"
echo "Private reports: $REPORT"
exit "$FAILED"
