#!/usr/bin/env bash
# Turns fsync and full_page_writes off on the compose Postgres of a GitHub Actions job, whose
# data ends with the runner. The database tests make and drop a database each, and waiting for
# the disk is most of their time. Run it after `make db-up`.
set -euo pipefail

# Anywhere else aura-postgres is the live deployment, which a crash would then corrupt.
if [ "${GITHUB_ACTIONS:-}" != "true" ]; then
  echo "FATAL: ci_postgres_no_durability.sh runs only in GitHub Actions" >&2
  exit 4
fi

psql_admin() {
  docker exec aura-postgres psql -v ON_ERROR_STOP=1 -U "${POSTGRES_USER:-aura}" -d postgres "$@"
}

psql_admin -c "ALTER SYSTEM SET fsync = off"
psql_admin -c "ALTER SYSTEM SET full_page_writes = off"
psql_admin -c "SELECT pg_reload_conf()"

# pg_reload_conf only signals the server, so the settings are read until they have changed.
for attempt in 1 2 3 4 5 6 7 8 9 10; do
  settings=$(psql_admin -tAc "SELECT string_agg(name || '=' || setting, ' ' ORDER BY name)
    FROM pg_settings WHERE name IN ('fsync', 'full_page_writes')")
  if [ "$settings" = "fsync=off full_page_writes=off" ]; then
    echo "$settings"
    exit 0
  fi
  [ "$attempt" -eq 10 ] || sleep 0.5
done
echo "FATAL: Postgres still reports $settings" >&2
exit 1
