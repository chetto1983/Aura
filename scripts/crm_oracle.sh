#!/usr/bin/env bash
# crm_oracle.sh record | new | scenarios [prefix] | back
#
# record asks Relaticle, the team CRM in PHP, a fixed list of questions about a
# synthetic database and saves its answers, with the rows they came from, in
# internal/crm/testdata/relaticle/. The tests of the Go service that takes its place replay them
# (docs/superpowers/specs/2026-12-27-crm-go-design.md, section 9).
#
# new records only what an installation just born holds and shows (new.sql, answers/new), which
# record records too.
#
# scenarios records only the writes (scenarios/): short sequences of calls on the rows of the recording
# already there, each with its answers and the rows it changed. record records them too. With a prefix it
# records only the scenarios whose name begins so, and leaves every other file as it is.
#
# back checks that an installation can return to Relaticle. On one database and one bucket, with one
# application key, Relaticle, then the Go
# service (docker/aura-crm-go), then Relaticle again must each know the people the others met. Then,
# on the recorded rows, the Go service makes the calls of every scenario, and Relaticle must open,
# list and find by name each record written, tell its history, and answer what Go answers, but for
# the accepted differences (internal/crm/crmserver/way_back*_test.go). Then each opens the files the other
# attached, and Go's cleaning and Relaticle's app:purge-pending-uploads remove what was left pending.
# About twenty minutes. With AURA_CRM_ORACLE_SETTINGS=1 the scenarios of files and settings are
# then played the same way on the rows loaded again, about seven minutes more.
#
# Run by hand, never by CI: docker/aura-crm pins the image, so its answers do not change.
#
# It brings up, and removes when it ends:
#   - its own Postgres container on 127.0.0.1:5437 (scripts/lib/disposable_stack.sh);
#   - its own Garage, compose.yaml's image, on 127.0.0.1:3907, where Relaticle keeps the files;
#   - Relaticle, built from docker/aura-crm, on 127.0.0.1:8089, on both;
#   - a Docker network of its own between them.
# The recorder (internal/crm/oracle, build tag crm_oracle) is Go test code run here. It signs the
# tokens Aura would and publishes their key on port 9089, where the container reaches it through
# host.docker.internal: that works both from Docker Desktop and from a Linux daemon.
#
# It takes no address and no credential from its caller, so no live database can be its target.
# Needs loopback 3907, 5437, 8089 and 9089 free. A recording takes about thirteen minutes. The first three
# must not cross midnight in Rome or in UTC, nor 10:00 UTC, midnight in Kiritimati, where one person
# lives; the other ten are the scenarios', which run at any hour.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
# shellcheck source=scripts/lib/disposable_stack.sh
source scripts/lib/disposable_stack.sh

mode="${1:-}"
prefix="${2:-}"
if { [ "$#" -ne 1 ] && { [ "$#" -ne 2 ] || [ "$mode" != scenarios ]; }; } ||
  { [ "$mode" != record ] && [ "$mode" != new ] && [ "$mode" != scenarios ] && [ "$mode" != back ]; }; then
  echo "usage: $0 record|new|scenarios [prefix]|back" >&2
  exit 2
fi

DB=aura_crm_oracle
PG=aura-postgres-crm-oracle
CRM=aura-crm-oracle
GO_CRM=aura-crm-go-oracle
GARAGE=aura-garage-crm-oracle
NETWORK=aura-crm-oracle
IMAGE=aura-crm:oracle
GO_IMAGE=aura-crm-go:oracle
PG_PORT=5437
GARAGE_PORT=3907
CRM_PORT=8089
KEYS_PORT=9089
BASE_URL="http://127.0.0.1:$CRM_PORT"
ISSUER="http://127.0.0.1:$KEYS_PORT"
OUT="$PWD/internal/crm/testdata/relaticle"

# Also what a run killed before its trap left behind; only this script's own names.
remove_all() {
  docker rm -f -v "$CRM" "$GO_CRM" "$PG" "$GARAGE" >/dev/null 2>&1 || true
  docker network rm "$NETWORK" >/dev/null 2>&1 || true
  docker image rm "$IMAGE" "$GO_IMAGE" >/dev/null 2>&1 || true
}
remove_all
trap remove_all EXIT
for port in "$PG_PORT" "$GARAGE_PORT" "$CRM_PORT" "$KEYS_PORT"; do
  if (exec 3<>"/dev/tcp/127.0.0.1/$port") 2>/dev/null; then
    echo "FATAL: 127.0.0.1:$port is already in use" >&2
    exit 1
  fi
done

random_hex() { od -An -tx1 -N"$1" /dev/urandom | tr -d ' \n'; }
PG_PASSWORD="$(random_hex 16)"
BUCKET=aura-crm
BUCKET_KEY="GK$(random_hex 12)"
BUCKET_SECRET="$(random_hex 32)"

docker build -q -f docker/aura-crm/Dockerfile -t "$IMAGE" . >/dev/null
UPSTREAM="$(sed -nE 's/^FROM (.+)$/\1/p' docker/aura-crm/Dockerfile)"
OURS="$(git rev-parse HEAD:docker/aura-crm)"
if ! git diff --quiet HEAD -- docker/aura-crm; then OURS="$OURS, changed"; fi

disposable_stack_bring_up_local "$DB" "$PG_PASSWORD" "$PG" "$PG_PORT"
docker network create "$NETWORK" >/dev/null
docker network connect "$NETWORK" "$PG"

# The bucket and its key are made by Garage itself when it starts. The leading // is for Git Bash, which
# would make a Windows path of /garage.
GARAGE_IMAGE="$(sed -nE 's/^    image: \$\{AURA_GARAGE_IMAGE:-(dxflrs\/garage:[^}]+)\}$/\1/p' compose.yaml | head -1)"
docker run -d --name "$GARAGE" --network "$NETWORK" -p "127.0.0.1:$GARAGE_PORT:3900" \
  -v "$PWD/docker/garage/garage.ci.toml:/etc/garage.toml:ro" \
  -e GARAGE_RPC_SECRET="$(random_hex 32)" -e GARAGE_ADMIN_TOKEN="$(random_hex 16)" \
  -e GARAGE_DEFAULT_BUCKET="$BUCKET" -e GARAGE_DEFAULT_ACCESS_KEY="$BUCKET_KEY" -e GARAGE_DEFAULT_SECRET_KEY="$BUCKET_SECRET" \
  "$GARAGE_IMAGE" //garage server --single-node --default-bucket >/dev/null

# Both sign links with the installation's one key and keep files in the one bucket.
APP_KEY="base64:$(head -c 32 /dev/urandom | base64)"
BUCKET_ENV=(-e AWS_ENDPOINT="http://$GARAGE:3900" -e AWS_DEFAULT_REGION=garage
  -e AWS_BUCKET="$BUCKET" -e AWS_ACCESS_KEY_ID="$BUCKET_KEY" -e AWS_SECRET_ACCESS_KEY="$BUCKET_SECRET")

# compose.yaml's aura-crm settings.
docker run -d --name "$CRM" --network "$NETWORK" -p "127.0.0.1:$CRM_PORT:$CRM_PORT" \
  --add-host host.docker.internal:host-gateway \
  -e AUTORUN_ENABLED=true -e APP_ENV=production -e APP_LOCALE=it -e APP_URL="$BASE_URL" \
  -e CUSTOM_FIELDS_DEFAULT_CURRENCY=EUR -e RELATICLE_UPDATE_CHECK=false \
  -e APP_KEY="$APP_KEY" -e LOG_CHANNEL=stderr \
  -e NGINX_HTTP_PORT="$CRM_PORT" -e NGINX_LISTEN_IP_PROTOCOL=ipv4 \
  -e DB_CONNECTION=pgsql -e DB_HOST="$PG" -e DB_PORT=5432 -e DB_DATABASE="$DB" \
  -e DB_USERNAME=aura_migrate -e DB_PASSWORD="$PG_PASSWORD" \
  -e CACHE_STORE=database -e SESSION_DRIVER=database -e QUEUE_CONNECTION=database \
  -e BROADCAST_CONNECTION=log -e MAIL_MAILER=log \
  -e MEDIA_DISK=s3 -e AWS_USE_PATH_STYLE_ENDPOINT=true "${BUCKET_ENV[@]}" \
  -e AURA_CRM_ISSUER="$ISSUER" -e AURA_CRM_JWKS_URL="http://host.docker.internal:$KEYS_PORT/jwks" \
  -e AURA_CRM_AUDIENCES="$BASE_URL/mcp" "$IMAGE" >/dev/null
curl --retry 60 --retry-delay 2 --retry-connrefused --retry-all-errors -fsS -o /dev/null "$BASE_URL/up" 2>/dev/null \
  || { echo "FATAL: Relaticle never became healthy" >&2; docker logs "$CRM" --tail 40 >&2; exit 1; }

if [ "$mode" = back ]; then
  docker build -q -f docker/aura-crm-go/Dockerfile --build-arg "APT_WEEK=$(bash scripts/apt_week.sh)" -t "$GO_IMAGE" . >/dev/null
  docker create --name "$GO_CRM" --network "$NETWORK" -p "127.0.0.1:$CRM_PORT:8080" \
    --add-host host.docker.internal:host-gateway \
    -e AURA_CRM_DB_URL="postgres://aura_migrate@$PG:5432/$DB?sslmode=disable" -e AURA_CRM_DB_PASSWORD="$PG_PASSWORD" \
    -e AURA_CRM_ISSUER="$ISSUER" -e AURA_CRM_JWKS_URL="http://host.docker.internal:$KEYS_PORT/jwks" \
    -e AURA_CRM_AUDIENCES="$BASE_URL/mcp" -e AURA_CRM_BASE_URL="$BASE_URL" \
    -e AURA_CRM_APP_KEY="$APP_KEY" "${BUCKET_ENV[@]}" "$GO_IMAGE" >/dev/null
  AURA_CRM_ORACLE_BASE_URL="$BASE_URL" AURA_CRM_ORACLE_ISSUER="$ISSUER" AURA_CRM_ORACLE_LISTEN="0.0.0.0:$KEYS_PORT" \
    AURA_CRM_ORACLE_CONTAINER="$CRM" AURA_CRM_ORACLE_GO_CONTAINER="$GO_CRM" \
    AURA_CRM_ORACLE_S3_ENDPOINT="http://127.0.0.1:$GARAGE_PORT" \
    AURA_CRM_ORACLE_S3_ACCESS_KEY="$BUCKET_KEY" AURA_CRM_ORACLE_S3_SECRET_KEY="$BUCKET_SECRET" \
    AURA_CRM_ORACLE_DB_URL="postgres://aura_migrate:$PG_PASSWORD@127.0.0.1:$PG_PORT/$DB?sslmode=disable" \
    go test -count=1 -timeout 50m -tags crm_oracle,db_integration -run '^TestTheWayBack$' -v ./internal/crm/crmserver/ \
    || { docker logs "$CRM" --tail 40 >&2; docker logs "$GO_CRM" --tail 40 >&2; exit 1; }
  docker image inspect -f 'image of the Go service: {{.Size}} bytes' "$GO_IMAGE"
  exit 0
fi

AURA_CRM_ORACLE_ONLY="$mode" AURA_CRM_ORACLE_PREFIX="$prefix" AURA_CRM_ORACLE_BASE_URL="$BASE_URL" AURA_CRM_ORACLE_ISSUER="$ISSUER" \
  AURA_CRM_ORACLE_LISTEN="0.0.0.0:$KEYS_PORT" AURA_CRM_ORACLE_OUT="$OUT" \
  AURA_CRM_ORACLE_S3_ENDPOINT="http://127.0.0.1:$GARAGE_PORT" \
  AURA_CRM_ORACLE_S3_ACCESS_KEY="$BUCKET_KEY" AURA_CRM_ORACLE_S3_SECRET_KEY="$BUCKET_SECRET" \
  AURA_CRM_ORACLE_IMAGE="$UPSTREAM with docker/aura-crm at tree $OURS" \
  AURA_CRM_ORACLE_DB_URL="postgres://aura_migrate:$PG_PASSWORD@127.0.0.1:$PG_PORT/$DB?sslmode=disable" \
  go test -count=1 -timeout 70m -tags crm_oracle -run '^TestRecord$' -v ./internal/crm/oracle/ \
  || { docker logs "$CRM" --tail 40 >&2; exit 1; }
