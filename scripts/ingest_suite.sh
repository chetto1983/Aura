#!/usr/bin/env bash
# make ingest-test: the ingest suite against ArcadeDB, the embed sidecar and a DISPOSABLE Postgres.
#
# test_change_rows_integration.py reads aura.object_changes as aura_app, the role the ingest
# reads it with, so the suite needs a migrated Postgres. It gets its own container, never the
# compose one: `make db-migrate` there migrates the operator's live `aura` database with the
# URLs .env carries. The container joins aura_default so the test container reaches it by name,
# and it is removed on exit. All three AURA_DB_* URLs are exported before the migrate, because
# config.Load fills any unset one from .env, and .env points at the live database.
#
# With AURA_TEST_LEDGER_DIR set, pytest writes there the node ids it collects and its JUnit
# report (docs/superpowers/specs/2026-11-25-test-ledger-design.md §4.2); the container runs as
# root. docker run -v reads a relative source as a named volume, so the host path is made
# absolute. The image ships without pip (docker/aura-ingest/Dockerfile); ensurepip puts the
# bundled one back in this throwaway container, for pytest only.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
source scripts/lib/disposable_stack.sh

PGPW="$(read_secret POSTGRES_PASSWORD)"
if [ -z "$PGPW" ]; then
  echo "FATAL: POSTGRES_PASSWORD not found in env or .env" >&2
  exit 3
fi
DB="${AURA_INGEST_TEST_DB:-aura_ingest_test}"
CONTAINER="${AURA_INGEST_TEST_POSTGRES_CONTAINER:-aura-postgres-ingest-test}"

trap disposable_stack_teardown EXIT
disposable_stack_bring_up_local "$DB" "$PGPW" "$CONTAINER" "${AURA_INGEST_TEST_POSTGRES_PORT:-5435}"
docker network connect aura_default "$CONTAINER"
disposable_stack_export_env "$PGPW"
echo "==> migrating the disposable ingest test DB '$DB'"
go run ./cmd/aura db migrate

ledger=()
if [ -n "${AURA_TEST_LEDGER_DIR:-}" ]; then
  mkdir -p "$AURA_TEST_LEDGER_DIR"
  ledger=(-v "$(cd "$AURA_TEST_LEDGER_DIR" && pwd):/ledger" -e LEDGER=/ledger)
fi

docker run --rm --network aura_default --entrypoint sh "${ledger[@]}" \
  -v "$PWD/services/ingest:/app/ingest:ro" \
  -v "$PWD/scripts/fixtures/document_pipeline_e2e:/fx:ro" \
  -v "$PWD/scripts/fixtures/document_retrieval_eval:/eval:ro" \
  -e ARCADEDB_PASSWORD="$(read_secret ARCADEDB_PASSWORD)" \
  -e AURA_DB_URL="postgres://aura_app:${PGPW}@${CONTAINER}:5432/${DB}?sslmode=disable" \
  -e CI="${CI:-}" \
  -e ARCADE_HTTP=http://arcadedb:2480 \
  -e ARCADE_BOLT=bolt://arcadedb:7687 \
  -e AURA_EMBED_BASE_URL=http://aura-llama-embed:8081 \
  -e AURA_EMBED_TOKENIZER_URL=http://aura-llama-embed:8081 \
  -e AURA_EMBED_SPACE=es1-ingest-test \
  -e AURA_INGEST_IDENTITY_ID=00000000-0000-0000-0000-000000000001 \
  -e AURA_INGEST_S3_BUCKET=aura-ingest-test \
  -e AURA_INGEST_S3_ACCESS_KEY_ID=test \
  -e AURA_INGEST_S3_SECRET_ACCESS_KEY=test \
  aura-ingest:local -c 'python -m ensurepip >/dev/null && python -m pip install --quiet pytest && cd /app && \
    if [ -n "${LEDGER:-}" ]; then python -m pytest ingest/tests --collect-only -q >"$LEDGER/pytest-ingest.collected" && set -- "--junitxml=$LEDGER/pytest-ingest.xml"; fi && \
    python -m pytest ingest/tests -q "$@"' sh "$@"
