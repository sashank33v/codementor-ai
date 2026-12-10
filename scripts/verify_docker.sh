#!/usr/bin/env bash

set -Eeuo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
INFRA="$ROOT/infrastructure"

GO_URL="http://127.0.0.1:8080"
AI_URL="http://127.0.0.1:8000"

CHECKS=0
MUTATED=0

dc() {
    docker compose \
        --project-name codementor-ai \
        --project-directory "$INFRA" \
        --env-file "$INFRA/.env" \
        -f "$INFRA/compose.yaml" "$@"
}

pass() {
    CHECKS=$((CHECKS + 1))
    echo "PASS [$CHECKS]: $*"
}

fail() {
    echo "FAIL: $*" >&2
    exit 1
}

container_id() {
    dc ps -a -q "$1"
}

health_status() {
    docker inspect \
        --format '{{.State.Health.Status}}' \
        "$(container_id "$1")"
}

runtime_identity() {
    docker inspect \
        --format '{{.Id}} {{.State.StartedAt}}' \
        "$(container_id "$1")"
}

wait_health() {
    local service="$1"
    local expected="$2"
    local deadline=$((SECONDS + 120))

    while (( SECONDS < deadline )); do
        if [[ "$(health_status "$service" 2>/dev/null || true)" == "$expected" ]]; then
            return 0
        fi

        sleep 2
    done

    return 1
}

wait_http() {
    local url="$1"
    local expected="$2"
    local deadline=$((SECONDS + 60))
    local actual

    while (( SECONDS < deadline )); do

        actual="$(curl -s -o /dev/null \
            -w '%{http_code}' \
            --max-time 5 "$url" || true)"

        if [[ "$actual" == "$expected" ]]; then
            pass "$url returned HTTP $expected"
            return 0
        fi

        sleep 2
    done

    fail "$url expected HTTP $expected, got $actual"
}

assert_health() {
    wait_health "$1" "$2" || fail "$1 did not become $2"
    pass "$1 container is $2"
}

database_volume() {
    docker inspect \
        --format '{{range .Mounts}}{{if eq .Destination "/var/lib/postgresql/data"}}{{.Name}}{{end}}{{end}}' \
        "$(container_id postgres)"
}

database_snapshot() {
    dc exec -T postgres \
        psql -X -qAt \
        -v ON_ERROR_STOP=1 \
        -U codementor \
        -d codementor_ai \
        -c "
            SELECT system_identifier
            FROM pg_control_system();

            SELECT md5(
                string_agg(
                    version_id::text || ':' ||
                    is_applied::text || ':' ||
                    tstamp::text,
                    ',' ORDER BY id
                )
            )
            FROM goose_db_version;
        "
}

check_log() {
    local service="$1"
    local since="$2"
    local message="$3"
    local logs

    logs="$(dc logs --since "$since" "$service" 2>&1)"

    grep -Fq "$message" <<< "$logs" ||
        fail "$service missing shutdown log: $message"

    pass "$service: $message"
}

cleanup() {
    local result=$?

    trap - EXIT

    if (( result != 0 && MUTATED == 1 )); then

        echo ""
        echo "Test failed. Attempting service recovery..."

        set +e

        if dc up -d --no-deps --no-recreate postgres &&
           wait_health postgres healthy &&
           dc up -d --no-deps --no-recreate ai-service &&
           wait_health ai-service healthy &&
           dc up -d --no-deps --no-recreate backend &&
           wait_health backend healthy; then

            echo "RECOVERY: All services restored"

        else
            echo "RECOVERY FAILED: Inspect docker compose ps -a"
        fi

    fi

    exit "$result"
}

trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM


echo "======================================"
echo "CodeMentor AI - Docker Verification"
echo "======================================"

[[ -f "$INFRA/.env" ]] ||
    fail "Infrastructure environment missing"

dc config --quiet

pass "Compose configuration valid"


# 1. Baseline verification

echo ""
echo "[1/7] Baseline verification"

assert_health postgres healthy
assert_health ai-service healthy
assert_health backend healthy

wait_http "$GO_URL/api/v1/health" 200
wait_http "$GO_URL/api/v1/ready" 200
wait_http "$AI_URL/health" 200
wait_http "$AI_URL/ready" 200

MIGRATE_STATUS="$(docker inspect \
    --format '{{.State.Status}}:{{.State.ExitCode}}' \
    "$(container_id migrate)")"

[[ "$MIGRATE_STATUS" == "exited:0" ]] ||
    fail "Migration job did not complete successfully"

pass "Migration container completed successfully"

VOLUME_BEFORE="$(database_volume)"

[[ "$VOLUME_BEFORE" == "codementor-ai_postgres_data" ]] ||
    fail "Unexpected PostgreSQL data volume"

pass "Expected PostgreSQL volume verified"

SNAPSHOT_BEFORE="$(database_snapshot)"

[[ -n "$SNAPSHOT_BEFORE" ]] ||
    fail "Database snapshot unavailable"

GO_BEFORE="$(runtime_identity backend)"
AI_BEFORE="$(runtime_identity ai-service)"

MUTATED=1


# 2. PostgreSQL failure

echo ""
echo "[2/7] PostgreSQL failure detection"

dc stop postgres

wait_http "$GO_URL/api/v1/health" 200
wait_http "$GO_URL/api/v1/ready" 503
wait_http "$AI_URL/health" 200
wait_http "$AI_URL/ready" 503

assert_health backend unhealthy
assert_health ai-service unhealthy


# 3. PostgreSQL recovery

echo ""
echo "[3/7] PostgreSQL automatic recovery"

dc start postgres

assert_health postgres healthy

wait_http "$GO_URL/api/v1/ready" 200
wait_http "$AI_URL/ready" 200

assert_health backend healthy
assert_health ai-service healthy

[[ "$(runtime_identity backend)" == "$GO_BEFORE" ]] ||
    fail "Go backend unexpectedly restarted"

[[ "$(runtime_identity ai-service)" == "$AI_BEFORE" ]] ||
    fail "Python AI unexpectedly restarted"

pass "Both applications recovered without restarting"


# 4. Python failure and graceful shutdown

echo ""
echo "[4/7] Python failure and graceful shutdown"

STOP_TIME="$(date -u +%Y-%m-%dT%H:%M:%SZ)"

dc stop ai-service

wait_http "$GO_URL/api/v1/health" 200
wait_http "$GO_URL/api/v1/ready" 503

assert_health backend unhealthy

check_log ai-service "$STOP_TIME" \
    "PostgreSQL connection pool closed"

check_log ai-service "$STOP_TIME" \
    "Application shutdown complete"

AI_EXIT="$(docker inspect \
    --format '{{.State.ExitCode}}' \
    "$(container_id ai-service)")"

[[ "$AI_EXIT" == "0" || "$AI_EXIT" == "143" ]] ||
    fail "Unexpected Python exit code: $AI_EXIT"

pass "Python graceful shutdown verified"


# 5. Python recovery

echo ""
echo "[5/7] Python automatic dependency recovery"

dc start ai-service

assert_health ai-service healthy

wait_http "$AI_URL/ready" 200
wait_http "$GO_URL/api/v1/ready" 200

assert_health backend healthy

[[ "$(runtime_identity backend)" == "$GO_BEFORE" ]] ||
    fail "Go backend unexpectedly restarted"

pass "Go recovered Python connectivity without restarting"


# 6. Go graceful shutdown and restart

echo ""
echo "[6/7] Go graceful shutdown"

STOP_TIME="$(date -u +%Y-%m-%dT%H:%M:%SZ)"

dc stop backend

check_log backend "$STOP_TIME" \
    "Shutdown signal received"

check_log backend "$STOP_TIME" \
    "HTTP server shutdown completed"

check_log backend "$STOP_TIME" \
    "AI service HTTP client closed"

check_log backend "$STOP_TIME" \
    "PostgreSQL connection pool closed"

GO_EXIT="$(docker inspect \
    --format '{{.State.ExitCode}}' \
    "$(container_id backend)")"

[[ "$GO_EXIT" == "0" ]] ||
    fail "Unexpected Go exit code: $GO_EXIT"

pass "Go container exited successfully"

dc start backend

assert_health backend healthy

wait_http "$GO_URL/api/v1/ready" 200


# 7. Database persistence after recreation

echo ""
echo "[7/7] PostgreSQL container recreation"

DB_BEFORE="$(container_id postgres)"

GO_BEFORE="$(runtime_identity backend)"
AI_BEFORE="$(runtime_identity ai-service)"

dc up -d --no-deps --force-recreate postgres

assert_health postgres healthy

DB_AFTER="$(container_id postgres)"

[[ "$DB_AFTER" != "$DB_BEFORE" ]] ||
    fail "PostgreSQL container was not recreated"

pass "PostgreSQL container successfully recreated"

[[ "$(database_volume)" == "$VOLUME_BEFORE" ]] ||
    fail "PostgreSQL volume changed"

pass "Original database volume preserved"

[[ "$(database_snapshot)" == "$SNAPSHOT_BEFORE" ]] ||
    fail "Database identity or migration history changed"

pass "Database identity and migration history preserved"

wait_http "$GO_URL/api/v1/ready" 200
wait_http "$AI_URL/ready" 200

assert_health backend healthy
assert_health ai-service healthy

[[ "$(runtime_identity backend)" == "$GO_BEFORE" ]] ||
    fail "Go backend unexpectedly restarted"

[[ "$(runtime_identity ai-service)" == "$AI_BEFORE" ]] ||
    fail "Python AI unexpectedly restarted"

pass "Applications recovered after database recreation"

wait_http "$GO_URL/api/v1/health" 200
wait_http "$AI_URL/health" 200

MUTATED=0

echo ""
echo "======================================"
echo "ALL DOCKER VALIDATION CHECKS PASSED"
echo "Total successful checks: $CHECKS"
echo "All application services are healthy"
echo "======================================"

dc ps -a
