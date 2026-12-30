#!/usr/bin/env bash
# The mcp_live_integration tier (internal/webauth/mcp_resources_live_integration_test.go):
# the two first-party MCP resource servers behind a real `aura serve` as their OAuth issuer,
# each proving that one subject's token never reaches another subject's data, and the team CRM
# (mcp_crm_live_integration_test.go), proving that each subject is signed in as its own person.
#
# It brings up, on the host network, what the tier talks to and nothing else:
#   - its own Postgres container on 127.0.0.1:5434 (scripts/lib/disposable_stack.sh,
#     disposable_stack_bring_up_local) holding the throwaway database, migrated by the binary
#     under test;
#   - its own ArcadeDB container on 127.0.0.1:2490, at the image compose.yaml pins;
#   - `aura serve` on 127.0.0.1:9080, built from this tree: the issuer whose JWKS every sidecar
#     verifies against, sharing the throwaway database's authula schema with the tier's minter;
#   - the memory MCP (cmd/arcadedb-mcp) on 8096, built from this tree, on that ArcadeDB;
#   - the published WhatsApp MCP on 8092 (bridge on 8094), its store a fresh directory of this
#     run, bind-mounted so the tier can seed each tenant's SQLite;
#   - the team CRM on 8098 (PHP-FPM on 9000 inside it), built from docker/aura-crm, on the database
#     aura_crm that the run's `aura db migrate` creates in the throwaway Postgres.
#
# AURA_CRM_LIVE_SERVER=go puts on 8098 the CRM service in Go, built from docker/aura-crm-go, on the
# same empty database, and runs most of the CRM's scenarios (see the -run at the end):
# the WhatsApp and memory servers are not started, the run without it covers them.
# Then it runs the tier and removes all of it: Postgres and ArcadeDB run with --rm, which takes their
# anonymous volumes with them; the WhatsApp and CRM containers go by docker rm -f -v, and the
# temporary directory with the bind-mounted store.
#
# What it reaches outside that: the Docker daemon (it pulls and runs the images above), the
# loopback ports above, and the caller's embedding sidecar, which is stateless: it embeds text
# and keeps nothing. It reads the GGUF in AURA_EMBED_MODEL_DIR.
# What it writes outside its own temporary directory: the caller's Go build and module caches
# (go build and go test run as the caller; only aura serve, the memory MCP and the migration run
# under env -i with HOME in that directory) and the Docker daemon's image store.
#
# What it cannot reach:
#   - another Postgres or ArcadeDB: it never takes a database address from its caller, so no
#     live database can be targeted, and a caller DSN naming `aura` is refused before anything
#     starts;
#   - .env, or anything else in the caller's environment: aura serve and the memory MCP run
#     under `env -i` with an explicit allowlist, from a directory with no .env, on credentials
#     the run generates;
#   - Telegram: aura serve runs with --only=cli, which keeps its one channel off even if a
#     settings row held a token.
#
# The caller provides only the embedding sidecar: AURA_EMBED_BASE_URL, AURA_EMBED_MODEL_DIR
# (holding the GGUF a strict boot hashes), AURA_EMBED_REVISION and AURA_EMBED_FINGERPRINT.
# ci.yml's mcp-live-integration-test job is the reference caller.
# Needs loopback 2490, 5434, 8092, 8094, 8096, 8098, 9000 and 9080 free.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
# shellcheck source=scripts/lib/disposable_stack.sh
source scripts/lib/disposable_stack.sh

# A caller that exports a DSN naming the live database expects the tier to use it: refuse that
# loudly instead of ignoring it.
for dsn in "${AURA_DB_URL:-}" "${AURA_AUTHULA_DSN:-}"; do
  [ -n "$dsn" ] || continue
  name="${dsn##*/}"
  disposable_stack_guard_name "${name%%\?*}"
done
DB="${AURA_MCP_LIVE_DB:-aura_mcp_live}"
disposable_stack_guard_name "$DB"

: "${AURA_EMBED_BASE_URL:?}" "${AURA_EMBED_MODEL_DIR:?}" "${AURA_EMBED_REVISION:?}" "${AURA_EMBED_FINGERPRINT:?}"

PG_PORT=5434
ARCADE_PORT=2490
PG_CONTAINER=aura-postgres-mcp-live
ARCADE=aura-arcadedb-mcp-live
WHATSAPP=aura-whatsapp-mcp-live
CRM=aura-crm-mcp-live
CRM_SERVER="${AURA_CRM_LIVE_SERVER:-relaticle}"
case "$CRM_SERVER" in relaticle | go) ;; *)
  echo "FATAL: AURA_CRM_LIVE_SERVER is '$CRM_SERVER', want go or nothing" >&2
  exit 2
  ;;
esac
# What a previous run killed before its trap ran left behind would hold the ports below. Only this
# script's own names are removed.
docker rm -f -v "$PG_CONTAINER" "$ARCADE" "$WHATSAPP" "$CRM" >/dev/null 2>&1 || true
for port in "$ARCADE_PORT" "$PG_PORT" 8092 8094 8096 8098 9000 9080; do
  if (exec 3<>"/dev/tcp/127.0.0.1/$port") 2>/dev/null; then
    echo "FATAL: 127.0.0.1:$port is already in use" >&2
    exit 1
  fi
done

ARCADE_IMAGE="$(sed -nE 's/^    image: (arcadedata\/arcadedb:[^[:space:]]+)$/\1/p' compose.yaml | head -1)"
[ -n "$ARCADE_IMAGE" ] || { echo "FATAL: no arcadedb image in compose.yaml" >&2; exit 1; }
WHATSAPP_IMAGE="${AURA_WHATSAPP_MCP_DEV_IMAGE:-ghcr.io/chetto1983/whatsapp-mcp:0.4.0@sha256:812d495ed32bebe0e43c680336ffedb7e9ee0801cc486ab649767c4e5444833a}"
CRM_IMAGE=aura-crm:mcp-live
if [ "$CRM_SERVER" = go ]; then CRM_IMAGE=aura-crm-go:mcp-live; fi
random_hex() { od -An -tx1 -N"$1" /dev/urandom | tr -d ' \n'; }
# A pulled image has a registry digest; a locally built override (AURA_WHATSAPP_MCP_DEV_IMAGE) has none,
# and indexing its empty RepoDigests is a template error: report its image ID instead.
image_identity() {
  docker image inspect "$1" --format '{{if .RepoDigests}}{{index .RepoDigests 0}}{{else}}{{.Id}}{{end}}'
}
PG_PASSWORD="$(random_hex 16)"
ARCADE_PASSWORD="$(random_hex 16)"
ARCADEDB_URL="http://127.0.0.1:$ARCADE_PORT"
# A fresh authula schema is self-consistent with any 64-hex secret, and the tenant secret only
# derives the memory databases this run's ArcadeDB holds.
AUTHULA_SECRET="$(random_hex 32)"
TENANT_SECRET="$(random_hex 32)"
BRIDGE_TOKEN="$(random_hex 16)"
CRM_DB_PASSWORD="$(random_hex 16)"
WORK="$(mktemp -d)"
STORE="$WORK/whatsapp-store"
SERVE_PID=""
MEMORY_PID=""

# Best effort, step by step: under the inherited `set -e` one failing step would skip the rest,
# the disposable Postgres container among them.
teardown() {
  set +e
  for pid in "$MEMORY_PID" "$SERVE_PID"; do
    [ -n "$pid" ] && kill "$pid" 2>/dev/null
  done
  wait 2>/dev/null
  # The WhatsApp image writes the store as root; empty it, dotfiles included, from inside.
  [ "$CRM_SERVER" = go ] || docker exec "$WHATSAPP" find /app/whatsapp-bridge/store -mindepth 1 -delete >/dev/null 2>&1
  docker rm -f -v "$WHATSAPP" "$CRM" "$ARCADE" >/dev/null 2>&1
  rm -rf "$WORK"
  disposable_stack_teardown
}
trap teardown EXIT

disposable_stack_bring_up_local "$DB" "$PG_PASSWORD" "$PG_CONTAINER" "$PG_PORT"
disposable_stack_export_env "$PG_PASSWORD"

# compose.yaml runs the native image, which takes its settings as trailing -D arguments; the
# empty brackets after the database name are load-bearing (see the arcadedb service there).
docker run -d --rm --name "$ARCADE" -p "127.0.0.1:$ARCADE_PORT:2480" --memory 3g "$ARCADE_IMAGE" \
  "-Darcadedb.server.rootPassword=$ARCADE_PASSWORD" "-Darcadedb.server.defaultDatabases=aura_memory[]" >/dev/null

go build -o "$WORK/aura" ./cmd/aura
if [ "$CRM_SERVER" = go ]; then
  docker build -q -f docker/aura-crm-go/Dockerfile --build-arg "APT_WEEK=$(bash scripts/apt_week.sh)" -t "$CRM_IMAGE" . >/dev/null
else
  docker build -q -f docker/aura-crm/Dockerfile -t "$CRM_IMAGE" . >/dev/null
  go build -o "$WORK/arcadedb-mcp" ./cmd/arcadedb-mcp
fi
mkdir -p "$WORK/run" "$WORK/skills" "$STORE"

curl --retry 60 --retry-delay 2 --retry-connrefused --retry-all-errors -fsS -o /dev/null \
  "$ARCADEDB_URL/api/v1/ready" || { echo "FATAL: the run's ArcadeDB never became ready" >&2; docker logs "$ARCADE" --tail 40; exit 1; }

base_env=(HOME="$WORK" PATH="$PATH" TMPDIR="$WORK")
if [ -n "${DOCKER_HOST:-}" ]; then base_env+=(DOCKER_HOST="$DOCKER_HOST"); fi
db_env=(AURA_DB_URL="$AURA_DB_URL" AURA_DB_MIGRATE_URL="$AURA_DB_MIGRATE_URL" AURA_AUTHULA_SECRET="$AUTHULA_SECRET")
arcade_env=(ARCADEDB_URL="$ARCADEDB_URL" ARCADEDB_ADMIN_USER=root ARCADEDB_ADMIN_PASSWORD="$ARCADE_PASSWORD"
  AURA_ARCADEDB_TENANT_SECRET="$TENANT_SECRET")
embed_env=(AURA_EMBED_BASE_URL="$AURA_EMBED_BASE_URL" AURA_EMBED_DIMENSIONS="${AURA_EMBED_DIMENSIONS:-768}"
  AURA_EMBED_MODEL_DIR="$AURA_EMBED_MODEL_DIR" AURA_EMBED_REVISION="$AURA_EMBED_REVISION"
  AURA_EMBED_FINGERPRINT="$AURA_EMBED_FINGERPRINT")
# The strict profile an appliance runs, with the model-in-the-loop skill's dummies
# (.claude/skills/aura-model-in-the-loop/env.e2e.sh): no model is called, and the object store
# keys are ones a strict boot accepts.
serve_env=(AURA_PROFILE=single_user_hardened AURA_TIMEZONE=Europe/Rome
  # Any free port: nothing reads this run's metrics, and 9464 is often another serve's.
  AURA_METRICS_BIND=127.0.0.1:0
  AURA_LLM_PROVIDER=llamacpp AURA_LLM_MODEL=no-model AURA_LLM_BASE_URL=http://127.0.0.1:18484/v1
  AURA_OBJECTSTORE_BACKEND=filesystem-dev AURA_OBJECTSTORE_ACCESS_KEY=GKe2e0000000000000000000ab
  AURA_OBJECTSTORE_SECRET_KEY=e2e-not-a-sample-secret-0000000000000000000000000000000000000000
  GARAGE_RPC_SECRET=e2e00000000000000000000000000000000000000000000000000000000000d4
  AURA_RUN_DIR="$WORK/run" AURA_SKILL_EXPORT_DIR="$WORK/skills")

(cd "$WORK" && exec env -i "${base_env[@]}" "${db_env[@]}" AURA_DB_BOOTSTRAP_URL="$AURA_DB_BOOTSTRAP_URL" \
  POSTGRES_PASSWORD="$PG_PASSWORD" AURA_CRM_DB_PASSWORD="$CRM_DB_PASSWORD" ./aura db migrate) >"$WORK/migrate.log" 2>&1 \
  || { tail -n 40 "$WORK/migrate.log" >&2; exit 1; }

dump_logs() {
  tail -n 60 "$WORK/serve.log" "$WORK/memory.log" 2>/dev/null || true
  docker logs "$WHATSAPP" --tail 40 2>&1 || true
  docker logs "$CRM" --tail 40 2>&1 || true
}

(cd "$WORK" && exec env -i "${base_env[@]}" "${db_env[@]}" "${arcade_env[@]}" "${embed_env[@]}" "${serve_env[@]}" \
  ./aura serve --only=cli) >"$WORK/serve.log" 2>&1 &
SERVE_PID=$!
for _ in $(seq 1 90); do
  kill -0 "$SERVE_PID" 2>/dev/null || break
  curl -fs -o /dev/null http://127.0.0.1:9080/healthz && break
  sleep 2
done
curl -fs -o /dev/null http://127.0.0.1:9080/healthz || { echo "FATAL: aura serve never answered /healthz" >&2; dump_logs; exit 1; }

# The memory and WhatsApp servers, which the Go run of the CRM does not need.
start_other_servers() {
(cd "$WORK" && exec env -i "${base_env[@]}" "${db_env[@]}" "${arcade_env[@]}" "${embed_env[@]}" \
  ARCADEDB_DATABASE=aura_memory ARCADEDB_USER=root ARCADEDB_PASSWORD="$ARCADE_PASSWORD" \
  MCP_OAUTH_ISSUER=http://127.0.0.1:9080 MCP_OAUTH_JWKS_URL=http://127.0.0.1:9080/oauth/jwks \
  MCP_OAUTH_RESOURCE=http://127.0.0.1:8096/mcp,http://127.0.0.1:8096/mcp/ MCP_OAUTH_SCOPE=mcp:tools \
  AURA_ARCADEDB_MCP_HOST=127.0.0.1 AURA_ARCADEDB_MCP_PORT=8096 ./arcadedb-mcp) >"$WORK/memory.log" 2>&1 &
MEMORY_PID=$!

docker run -d --name "$WHATSAPP" --network host \
  -e WHATSAPP_BRIDGE_TOKEN="$BRIDGE_TOKEN" \
  -e MCP_OAUTH_ISSUER=http://127.0.0.1:9080 \
  -e MCP_OAUTH_JWKS_URL=http://127.0.0.1:9080/oauth/jwks \
  -e MCP_OAUTH_RESOURCE=http://127.0.0.1:8092/mcp/ \
  -e WHATSAPP_MCP_PORT=8092 -e WHATSAPP_GATEWAY_PORT=8094 -e WHATSAPP_API_URL=http://127.0.0.1:8094/api \
  -v "$STORE:/app/whatsapp-bridge/store" "$WHATSAPP_IMAGE" >/dev/null
}

# compose.yaml's aura-crm settings, on the host network: the APP_URL host is the one Laravel trusts.
start_relaticle() {
docker run -d --name "$CRM" --network host \
  -e AUTORUN_ENABLED=true -e APP_ENV=production -e APP_LOCALE=it -e APP_URL=http://127.0.0.1:8098 \
  -e CUSTOM_FIELDS_DEFAULT_CURRENCY=EUR -e RELATICLE_UPDATE_CHECK=false \
  -e APP_KEY="base64:$(head -c 32 /dev/urandom | base64)" -e LOG_CHANNEL=stderr \
  -e NGINX_HTTP_PORT=8098 -e NGINX_LISTEN_IP_PROTOCOL=ipv4 \
  -e DB_CONNECTION=pgsql -e DB_HOST=127.0.0.1 -e DB_PORT="$PG_PORT" -e DB_DATABASE=aura_crm \
  -e DB_USERNAME=aura_crm -e DB_PASSWORD="$CRM_DB_PASSWORD" \
  -e CACHE_STORE=database -e SESSION_DRIVER=database -e QUEUE_CONNECTION=database \
  -e BROADCAST_CONNECTION=log -e MAIL_MAILER=log \
  -e AURA_CRM_ISSUER=http://127.0.0.1:9080 -e AURA_CRM_JWKS_URL=http://127.0.0.1:9080/oauth/jwks \
  -e AURA_CRM_AUDIENCES=http://127.0.0.1:8098/mcp "$CRM_IMAGE" >/dev/null
}

start_go_crm() {
  docker run -d --name "$CRM" --network host \
    -e AURA_CRM_LISTEN=127.0.0.1:8098 -e AURA_CRM_BASE_URL=http://127.0.0.1:8098 \
    -e AURA_CRM_DB_URL="postgres://aura_crm@127.0.0.1:$PG_PORT/aura_crm?sslmode=disable" \
    -e AURA_CRM_DB_PASSWORD="$CRM_DB_PASSWORD" \
    -e AURA_CRM_ISSUER=http://127.0.0.1:9080 -e AURA_CRM_JWKS_URL=http://127.0.0.1:9080/oauth/jwks \
    -e AURA_CRM_AUDIENCES=http://127.0.0.1:8098/mcp "$CRM_IMAGE" >/dev/null
}

if [ "$CRM_SERVER" = go ]; then
  start_go_crm
  endpoints=(http://127.0.0.1:8098/health)
else
  start_other_servers
  start_relaticle
  endpoints=(http://127.0.0.1:8096/health http://127.0.0.1:8094/healthz http://127.0.0.1:8098/up)
fi
for endpoint in "${endpoints[@]}"; do
  curl --retry 40 --retry-delay 2 --retry-connrefused --retry-all-errors -fsS -o /dev/null "$endpoint" \
    || { echo "FATAL: $endpoint never became healthy" >&2; dump_logs; exit 1; }
done

if [ "$CRM_SERVER" != go ]; then
# The image runs as root, so a tenant's first request creates its SQLite as root:root below
# the bind mount, where the tier (the runner user) must seed it. Create both tenants first,
# then open the store to either side -- the whatsapp-integration-test job does the same.
for tenant in d1111111-1111-4111-8111-111111111111 d2222222-2222-4222-8222-222222222222; do
  curl -fsS -o /dev/null -H "Authorization: Bearer $BRIDGE_TOKEN" -H "X-Tenant-ID: $tenant" \
    http://127.0.0.1:8094/api/status
done
docker exec "$WHATSAPP" chmod -R a+rwX /app/whatsapp-bridge/store
fi

if [ "$CRM_SERVER" = go ]; then
  ledger=mcp-live-crm-go
  # All of TestCRMLive*; the pinned tool list is Relaticle's less the two tools that the spec
  # drops. This run has no bucket: no scenario attaches a file. go test passes a -run that
  # matches nothing, so each of these is looked for in the output afterwards.
  scenarios=(
    TestCRMLiveSignsEachIdentityIntoTheTeam/the_image_serves_the_pinned_tools
    TestCRMLiveSignsEachIdentityIntoTheTeam/a_token_that_names_nobody_is_refused
    TestCRMLiveSignsEachIdentityIntoTheTeam/racing_first_calls_make_one_person
    TestCRMLiveSignsEachIdentityIntoTheTeam/two_people_write_the_same_records
    TestCRMLiveSignsEachIdentityIntoTheTeam/each_call_seats_the_role_Aura_sends
    "TestCRMLiveSignsEachIdentityIntoTheTeam/an_administrator's_field,_hidden,_shown_and_deleted"
    TestCRMLiveSignsEachIdentityIntoTheTeam/a_currency_field_offers_the_currencies_in_use
    "TestCRMLiveSignsEachIdentityIntoTheTeam/a_record's_history_tells_the_agent_from_a_click"
    TestCRMLiveSpeaksItalian/the_schema_names_fields_and_stages_in_Italian
    TestCRMLiveSpeaksItalian/a_validation_error_is_Italian
    TestCRMLiveSpeaksItalian/a_task_set_to_Completata_is_done
  )
  parents="$(printf '%s\n' "${scenarios[@]%%/*}" | sort -u | paste -sd'|')"
  subtests="$(printf '%s\n' "${scenarios[@]#*/}" | paste -sd'|')"
  tests="^($parents)\$/^($subtests)\$"
  served="CRM $(image_identity "$CRM_IMAGE") (Go),"
else
  ledger=mcp-live
  scenarios=()
  tests='TestMCPResourcesLiveCrossSubjectIsolation|TestCRMLive'
  served="WhatsApp $(image_identity "$WHATSAPP_IMAGE"), CRM $(image_identity "$CRM_IMAGE"),"
fi
echo "==> $served" \
  "database $DB on 127.0.0.1:$PG_PORT, ArcadeDB $ARCADE_IMAGE on $ARCADEDB_URL"
AURA_CRM_LIVE_SERVER="$CRM_SERVER" AURA_AUTHULA_DSN="$AURA_DB_URL" AURA_AUTHULA_SECRET="$AUTHULA_SECRET" \
  AURA_WHATSAPP_STORE_ROOT="$STORE" WHATSAPP_BRIDGE_TOKEN="$BRIDGE_TOKEN" \
  ARCADEDB_URL="$ARCADEDB_URL" ARCADEDB_ADMIN_USER=root ARCADEDB_ADMIN_PASSWORD="$ARCADE_PASSWORD" \
  AURA_CRM_DB_URL="postgres://aura_crm:$CRM_DB_PASSWORD@127.0.0.1:$PG_PORT/aura_crm?sslmode=disable" \
  bash scripts/go_test_ledger.sh "$ledger" -race -count=1 -tags mcp_live_integration \
  -run "$tests" -v ./internal/webauth/ | tee "$WORK/tests.log" \
  || { dump_logs; exit 1; }
for scenario in "${scenarios[@]}"; do
  grep -qF -- "--- PASS: $scenario (" "$WORK/tests.log" \
    || { echo "FATAL: the scenario $scenario did not run and pass" >&2; exit 1; }
done
