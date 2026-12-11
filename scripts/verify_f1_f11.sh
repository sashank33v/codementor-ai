#!/usr/bin/env bash
# Full backend regression. GitHub remote writes are NEVER performed by this suite.
set -Eeuo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
LIVE=false; OUTAGE=false; PRECOMMIT=false
for arg in "$@"; do case "$arg" in --live) LIVE=true;; --outage) OUTAGE=true;; --precommit) PRECOMMIT=true;; *) echo "Unknown option: $arg"; exit 1;; esac; done
if [[ "$OUTAGE" == true && "$LIVE" != true ]]; then echo '--outage requires --live'; exit 1; fi
cd "$ROOT"
branch="$(git symbolic-ref --short HEAD)"
upstream="$(git config --get "branch.$branch.remote")"
ref="$(git config --get "branch.$branch.merge")"
local_sha="$(git rev-parse HEAD)"
remote_sha="$(git ls-remote "$upstream" "$ref" | awk 'NR==1 {print $1}')"
[[ "$remote_sha" == "$local_sha" ]] || { echo 'STOP: base HEAD does not match pushed upstream'; exit 1; }
if [[ "$PRECOMMIT" == false && -n "$(git status --porcelain -- backend ai-service scripts infrastructure execution-engine docs)" ]]; then echo 'STOP: use --precommit explicitly for uncommitted F11 changes'; exit 1; fi
if [[ "$PRECOMMIT" == true ]]; then echo 'PRE-COMMIT MODE: validating current working tree'; git status --short; fi
fingerprint(){ git ls-files -co --exclude-standard -z -- backend ai-service scripts infrastructure execution-engine docs | sort -zu | xargs -0 -r sha256sum | sha256sum | awk '{print $1}'; }
source_hash="$(fingerprint)"
for f in scripts/verify_database.sh scripts/verify_f{3,4,5,6,7,8,9,10,11}.py; do [[ -s "$f" ]] || { echo "STOP: missing $f"; exit 1; }; done
unset LLM_ENABLED LLM_INTERNAL_TOKEN LLM_PROVIDER_ORDER LLM_DAILY_ATTEMPT_LIMIT GEMINI_API_KEY GEMINI_MODEL GROQ_API_KEY GROQ_MODEL OLLAMA_BASE_URL OLLAMA_MODEL GITHUB_TOKEN_KEY
COMPOSE=(docker compose --project-directory "$ROOT/infrastructure" --env-file "$ROOT/infrastructure/.env" -f "$ROOT/infrastructure/compose.yaml")
"${COMPOSE[@]}" config --quiet
version="$("${COMPOSE[@]}" exec -T postgres psql -X -Atq -U codementor -d codementor_ai -v ON_ERROR_STOP=1 -c 'SELECT max(version_id) FROM goose_db_version WHERE is_applied')"
[[ "$version" == 14 ]] || { echo 'STOP: expected applied migration 14'; exit 1; }
"${COMPOSE[@]}" exec -T backend curl -fsS --max-time 5 http://127.0.0.1:8080/api/v1/ready
printf '\nBase commit: %s\nSource fingerprint: %s\n' "$local_sha" "$source_hash"
umask 077; mkdir -p "$HOME/.codementor-regression"; chmod 700 "$HOME/.codementor-regression"
REPORT="$(mktemp -d "$HOME/.codementor-regression/f1-f11-XXXXXXXX")"
RESULTS=(); FAILED=0
run(){ local phase="$1";shift; echo "===== $phase ====="; if "$@" 2>&1 | tee "$REPORT/$phase.log"; then RESULTS+=("$phase PASS"); else RESULTS+=("$phase FAIL"); FAILED=1; fi; }
smoke(){ local file="$1"; shift; "${COMPOSE[@]}" exec -T "$@" ai-service python - < "$ROOT/scripts/$file"; }
wait_auth(){ sleep 65; }
run F1_F2_DATABASE_AND_GO bash "$ROOT/scripts/verify_database.sh"
run GO_RACE bash -c 'set -e; cd "$1/backend"; set -a; source .env; set +a; CODEMENTOR_TEST_DATABASE_URL="$DATABASE_URL" go test -race -count=1 ./...' _ "$ROOT"
run PYTHON_REGRESSION "${COMPOSE[@]}" run --rm --no-deps --entrypoint python -e LLM_ENABLED=false -e LLM_INTERNAL_TOKEN= -v "$ROOT/ai-service/tests:/app/tests:ro" ai-service -m pytest -q -p no:cacheprovider tests
run F3_EXECUTION python3 "$ROOT/scripts/verify_f3.py" $( [[ "$OUTAGE" == true ]] && echo --outage || true )
wait_auth
run F4_LLM smoke verify_f4.py -e F4_REAL_SMOKE="$LIVE"
wait_auth
run F5_RAG smoke verify_f5.py -e F5_REAL_SMOKE="$LIVE"
wait_auth
run F6_REVIEW smoke verify_f6.py -e F6_REAL_SMOKE="$LIVE" -e F6_VERIFY_FIX="$LIVE"
wait_auth
run F7_QUESTIONS smoke verify_f7.py -e F7_REAL_SMOKE="$LIVE" -e F7_ALL_LANGUAGES="$LIVE"
wait_auth
run F8_PRACTICE smoke verify_f8.py -e F8_REAL_SMOKE="$LIVE"
wait_auth
run F9_MENTOR smoke verify_f9.py -e F9_REAL_SMOKE="$LIVE"
wait_auth
run F10_PROGRESS smoke verify_f10.py
wait_auth
run F11_GITHUB_LOCAL_HTTP smoke verify_f11.py
run FINAL_READINESS "${COMPOSE[@]}" exec -T backend curl -fsS --max-time 5 http://127.0.0.1:8080/api/v1/ready
if [[ "$(fingerprint)" != "$source_hash" || "$(git rev-parse HEAD)" != "$local_sha" ]]; then echo 'FAIL: working tree or base commit changed during test'; FAILED=1; fi
{
 printf 'Base commit: %s\nSource fingerprint: %s\nLive provider mode: %s\nControlled outage: %s\nGitHub upstream: mocked writes and actual local API only; separate interactive upstream check required\n' "$local_sha" "$source_hash" "$LIVE" "$OUTAGE"
 printf '%s\n' "${RESULTS[@]}"
 if [[ "$FAILED" == 1 ]]; then echo 'F1-F11 REGRESSION FAILED'; elif [[ "$LIVE" == true ]]; then echo 'ALL F1-F11 REQUESTED REGRESSIONS PASSED'; else echo 'LOCAL REGRESSION PASSED; live provider-dependent scenarios skipped'; fi
} | tee "$REPORT/summary.txt"
echo "Private reports: $REPORT"
exit "$FAILED"
