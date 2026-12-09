#!/usr/bin/env bash

set -Eeuo pipefail

# Resolve the project root.
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

BACKEND="$ROOT/backend"
INFRA="$ROOT/infrastructure"

# Load existing backend configuration.
set -a
source "$BACKEND/.env"
set +a

# Ensure we are targeting the expected local database.
if [[ "${DATABASE_URL:-}" != \
    postgres://codementor:*@127.0.0.1:5434/codementor_ai\?sslmode=disable ]]; then

    echo "FAIL: Unexpected DATABASE_URL configuration"
    exit 1
fi

# Create a unique temporary database name.
TEST_DB="codementor_verify_$(date +%s)_$$"

TEST_DATABASE_URL="${DATABASE_URL%/*}/${TEST_DB}?sslmode=disable"

COMPOSE=(
    docker compose
    --project-directory "$INFRA"
    --env-file "$INFRA/.env"
    -f "$INFRA/compose.yaml"
)

SCHEMA_TESTS=(
    verify_user_language_schema.sql
    verify_question_submission_schema.sql
    verify_review_progress_schema.sql
    verify_rag_schema.sql
    verify_github_schema.sql
)

# Ensure every required test file exists.
for file in "${SCHEMA_TESTS[@]}" verify_foundation_catalog.sql; do
    if [[ ! -s "$ROOT/scripts/$file" ]]; then
        echo "FAIL: Missing test file: $file"
        exit 1
    fi
done

# Cleanup only the temporary database.
cleanup() {
    local result=$?

    trap - EXIT

    echo ""
    echo "Cleaning up temporary database: $TEST_DB"

    if "${COMPOSE[@]}" exec -T postgres \
        dropdb -U codementor "$TEST_DB"; then

        echo "PASS: Temporary database removed"

    else
        echo "FAIL: Temporary database cleanup failed"

        if [[ "$result" -eq 0 ]]; then
            result=1
        fi
    fi

    exit "$result"
}

echo "========================================"
echo "CodeMentor AI — Database Verification"
echo "========================================"

echo ""
echo "[1/7] Creating isolated database"

"${COMPOSE[@]}" exec -T postgres \
    createdb \
    -U codementor \
    -T template0 \
    "$TEST_DB"

# Register cleanup only after successful creation.
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

echo "PASS: Temporary database created"

echo ""
echo "[2/7] Applying all migrations"

cd "$BACKEND"

DATABASE_URL="$TEST_DATABASE_URL" \
    go run ./cmd/migrate up

echo ""
echo "[3/7] Checking migration status"

DATABASE_URL="$TEST_DATABASE_URL" \
    go run ./cmd/migrate status

echo ""
echo "[4/7] Running database catalog tests"

"${COMPOSE[@]}" exec -T postgres \
    psql -X \
    -U codementor \
    -d "$TEST_DB" \
    -v ON_ERROR_STOP=1 \
    < "$ROOT/scripts/verify_foundation_catalog.sql"

echo ""
echo "[5/7] Running feature schema tests"

for file in "${SCHEMA_TESTS[@]}"; do

    echo ""
    echo "Testing: $file"

    "${COMPOSE[@]}" exec -T postgres \
        psql -X \
        -U codementor \
        -d "$TEST_DB" \
        -v ON_ERROR_STOP=1 \
        < "$ROOT/scripts/$file"

done

echo ""
echo "[6/7] Verifying migration idempotency"

DATABASE_URL="$TEST_DATABASE_URL" \
    go run ./cmd/migrate up

"${COMPOSE[@]}" exec -T postgres \
    psql -X \
    -U codementor \
    -d "$TEST_DB" \
    -v ON_ERROR_STOP=1 \
    < "$ROOT/scripts/verify_foundation_catalog.sql"

echo ""
echo "[7/7] Running backend regression tests"

go vet ./...

go build ./...

# Existing integration tests expect codementor_ai.
# Run them against the original development database.

CODEMENTOR_TEST_DATABASE_URL="$DATABASE_URL" \
    go test -v -count=1 ./...

echo ""
echo "========================================"
echo "ALL DATABASE VALIDATION CHECKS PASSED"
echo "========================================"
