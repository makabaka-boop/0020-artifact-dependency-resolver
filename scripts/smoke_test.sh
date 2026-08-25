#!/usr/bin/env bash
#
# smoke_test.sh - end-to-end smoke test for the artifact repository service.
#
# Starts a throwaway PostgreSQL container and the Go service, then exercises:
#   GET /healthz, POST /artifacts (idempotent), GET download (sha256 verify),
#   POST /resolve (cycle detection). Cleans up processes and temp data via trap.
#
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$SCRIPT_DIR"

PORT="${SMOKE_PORT:-18080}"
DB_PORT="${SMOKE_DB_PORT:-15432}"
PG_PASSWORD="${SMOKE_PG_PASSWORD:-artifact}"
DATA_DIR="$(mktemp -d)"
BINARY="$(mktemp -d)/server"

DB_CONTAINER="artifact-smoke-db-$$"
APP_PID=""

cleanup() {
  set +e
  if [[ -n "$APP_PID" ]] && kill -0 "$APP_PID" 2>/dev/null; then
    kill "$APP_PID" 2>/dev/null
    wait "$APP_PID" 2>/dev/null
  fi
  docker rm -f "$DB_CONTAINER" >/dev/null 2>&1
  rm -rf "$DATA_DIR" "$(dirname "$BINARY")"
}
trap cleanup EXIT INT TERM

echo "==> Building server binary"
go build -o "$BINARY" ./cmd/server

echo "==> Starting PostgreSQL container ($DB_CONTAINER)"
docker run -d --name "$DB_CONTAINER" \
  -e POSTGRES_USER=artifact \
  -e POSTGRES_PASSWORD="$PG_PASSWORD" \
  -e POSTGRES_DB=artifact \
  -p "${DB_PORT}:5432" \
  postgres:16-alpine >/dev/null

# Wait for postgres to accept connections.
for i in $(seq 1 30); do
  if docker exec "$DB_CONTAINER" pg_isready -U artifact -d artifact >/dev/null 2>&1; then
    break
  fi
  sleep 1
done

DATABASE_URL="postgres://artifact:${PG_PASSWORD}@localhost:${DB_PORT}/artifact?sslmode=disable"
export DATABASE_URL

echo "==> Starting service on :$PORT"
STORAGE_DIR="$DATA_DIR" PORT="$PORT" "$BINARY" >"$DATA_DIR/server.log" 2>&1 &
APP_PID=$!

BASE="http://localhost:${PORT}"

# Wait for healthz to succeed.
for i in $(seq 1 30); do
  if curl -fsS "$BASE/healthz" >/dev/null 2>&1; then
    break
  fi
  sleep 1
done

echo "==> GET /healthz"
HEALTH="$(curl -fsS "$BASE/healthz")"
echo "    response: $HEALTH"

echo "==> POST /artifacts (first upload)"
PAYLOAD="hello-artifact-$$"
SHA="$(printf '%s' "$PAYLOAD" | shasum -a 256 | awk '{print $1}')"
printf '%s' "$PAYLOAD" >"$DATA_DIR/file.bin"

STATUS="$(curl -sS -o "$DATA_DIR/resp1.json" -w '%{http_code}' \
  -F "name=demo" -F "version=1.0.0" -F "sha256=$SHA" \
  -F "file=@$DATA_DIR/file.bin" "$BASE/artifacts")"
echo "    status: $STATUS (expect 201)"
[[ "$STATUS" == "201" ]]

echo "==> POST /artifacts (idempotent re-upload)"
STATUS="$(curl -sS -o "$DATA_DIR/resp2.json" -w '%{http_code}' \
  -F "name=demo" -F "version=1.0.0" -F "sha256=$SHA" \
  -F "file=@$DATA_DIR/file.bin" "$BASE/artifacts")"
echo "    status: $STATUS (expect 200)"
[[ "$STATUS" == "200" ]]

echo "==> GET /artifacts/demo/versions"
curl -fsS "$BASE/artifacts/demo/versions" | tee "$DATA_DIR/versions.json"

echo "==> GET /artifacts/demo/1.0.0/download and verify sha256"
curl -fsS "$BASE/artifacts/demo/1.0.0/download" -o "$DATA_DIR/down.bin"
DOWN_SHA="$(shasum -a 256 "$DATA_DIR/down.bin" | awk '{print $1}')"
echo "    downloaded sha256: $DOWN_SHA (expect $SHA)"
[[ "$DOWN_SHA" == "$SHA" ]]

echo "==> POST /resolve (linear dependency order)"
# Upload a linear chain: a -> b -> c.
curl -fsS -o /dev/null -F "name=c" -F "version=1.0.0" -F "sha256=$SHA" \
  -F "file=@$DATA_DIR/file.bin" "$BASE/artifacts"
curl -fsS -o /dev/null -F "name=b" -F "version=1.0.0" -F "sha256=$SHA" \
  -F "file=@$DATA_DIR/file.bin" \
  -F 'dependencies=[{"name":"c","version":"1.0.0"}]' "$BASE/artifacts"
curl -fsS -o /dev/null -F "name=a" -F "version=1.0.0" -F "sha256=$SHA" \
  -F "file=@$DATA_DIR/file.bin" \
  -F 'dependencies=[{"name":"b","version":"1.0.0"}]' "$BASE/artifacts"

RESOLVE_STATUS="$(curl -sS -o "$DATA_DIR/resolve.json" -w '%{http_code}' \
  -H 'Content-Type: application/json' \
  -d '{"artifacts":[{"name":"a","version":"1.0.0"}]}' "$BASE/resolve")"
echo "    linear resolve status: $RESOLVE_STATUS (expect 200)"
[[ "$RESOLVE_STATUS" == "200" ]]
echo "    order: $(cat "$DATA_DIR/resolve.json")"

echo "==> Inject cycle a -> b -> c -> a, then resolve (expect 409)"
docker exec "$DB_CONTAINER" psql -U artifact -d artifact -c \
  "INSERT INTO dependencies (artifact_id, dependency_name, dependency_version)
   SELECT id, 'a', '1.0.0' FROM artifacts WHERE name = 'c' AND version = '1.0.0';" >/dev/null

RESOLVE_STATUS="$(curl -sS -o "$DATA_DIR/resolve_cycle.json" -w '%{http_code}' \
  -H 'Content-Type: application/json' \
  -d '{"artifacts":[{"name":"a","version":"1.0.0"}]}' "$BASE/resolve")"
echo "    cycle resolve status: $RESOLVE_STATUS (expect 409)"
[[ "$RESOLVE_STATUS" == "409" ]]
echo "==> POST /resolve (cycle detection via injected edge)"
echo "    body: $(cat "$DATA_DIR/resolve_cycle.json")"

echo "==> GET /artifacts/demo (metadata endpoint)"
curl -fsS "$BASE/artifacts/demo" | tee "$DATA_DIR/meta.json"
echo ""

echo "==> GET /audit (audit listing endpoint)"
curl -fsS "$BASE/audit" | tee "$DATA_DIR/audit.json"
echo ""

echo "==> GET /metrics (prometheus exposition)"
curl -fsS "$BASE/metrics" | head -n 5

echo "==> GET /healthz/details (health details endpoint)"
curl -fsS "$BASE/healthz/details" | tee "$DATA_DIR/health_details.json"
echo ""

echo "==> POST /artifacts (chunked upload)"
CHUNK_PAYLOAD="chunked-binary-$$"
CHUNK_SHA="$(printf '%s' "$CHUNK_PAYLOAD" | shasum -a 256 | awk '{print $1}')"
CHUNK_SIZE="$(printf '%s' "$CHUNK_PAYLOAD" | wc -c | tr -d ' ')"
printf '%s' "$CHUNK_PAYLOAD" >"$DATA_DIR/chunk.bin"

CHUNK_START="$(curl -sS -o "$DATA_DIR/chunk_start.json" -w '%{http_code}' \
  -H 'Content-Type: application/json' \
  -d "{\"sha256\":\"$CHUNK_SHA\",\"total_size\":$CHUNK_SIZE,\"chunk_count\":1}" \
  "$BASE/artifacts/chunky/1.0.0/chunks")"
echo "    chunk start status: $CHUNK_START (expect 201)"
[[ "$CHUNK_START" == "201" ]]

CHUNK_PUT="$(curl -sS -o "$DATA_DIR/chunk_put.json" -w '%{http_code}' \
  -X PUT --data-binary "@$DATA_DIR/chunk.bin" \
  "$BASE/artifacts/chunky/1.0.0/chunks/0")"
echo "    chunk put status: $CHUNK_PUT (expect 200)"
[[ "$CHUNK_PUT" == "200" ]]

CHUNK_COMPLETE="$(curl -sS -o "$DATA_DIR/chunk_complete.json" -w '%{http_code}' \
  -X POST "$BASE/artifacts/chunky/1.0.0/complete")"
echo "    chunk complete status: $CHUNK_COMPLETE (expect 201)"
[[ "$CHUNK_COMPLETE" == "201" ]]

echo "==> GET /artifacts (storage directory index)"
curl -fsS "$BASE/artifacts" | tee "$DATA_DIR/index.json"
echo ""

echo "==> SMOKE TEST PASSED"
