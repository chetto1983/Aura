#!/usr/bin/env bash
# How the updater (deploy/aura-image-update.sh) and the installer (scripts/install.sh) wait for
# the stack. Both source it from INSTALL_DIR/deploy, where the payload installs it; a tick that
# replaces it re-executes the updater.
#
# Docker's health of a service is whatever its compose healthcheck says. For aura that is
# liveness only (compose.yaml), so an outage elsewhere never restarts it. The bootstrap gate --
# migrated, and reaching Postgres, memory and the sandbox -- is /readyz, which wait_aura_ready
# polls.

service_is_healthy() {
  local container_id state health
  container_id="$(docker compose ps -q "$1")"
  [[ -n "${container_id}" ]] || return 1
  state="$(docker inspect --format '{{.State.Status}}' "${container_id}")"
  health="$(docker inspect --format '{{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}}' "${container_id}")"
  [[ "${state}" == 'running' && ("${health}" == 'healthy' || "${health}" == 'none') ]]
}

# Ends the updater's tick when the service is not healthy within HEALTH_TIMEOUT_SECONDS.
wait_healthy() {
  local svc="$1" deadline=$((SECONDS + HEALTH_TIMEOUT_SECONDS))
  until service_is_healthy "${svc}"; do
    if ((SECONDS >= deadline)); then
      echo "${svc} did not become healthy within ${HEALTH_TIMEOUT_SECONDS}s" >&2
      docker compose ps "${svc}" >&2
      exit 1
    fi
    sleep 2
  done
}

# Returns 0 once aura's /readyz answers 2xx (curl -f fails on any HTTP error), 1 when it has not
# within $1 seconds. Asked from inside the container, where /readyz is served to loopback only.
# A docker exec that fails, as while aura restarts, counts as not ready yet; the last poll falls
# on the deadline, so the wait outlasts it by one poll's 3 s at most.
wait_aura_ready() {
  local timeout="${1:-}" deadline remaining err
  # No leading zero: bash reads 08 as an invalid octal number.
  [[ "${timeout}" =~ ^(0|[1-9][0-9]*)$ ]] || {
    echo "wait_aura_ready: the timeout must be whole seconds, got '${timeout}'" >&2
    return 1
  }
  deadline=$((SECONDS + timeout))
  echo "aura: waiting up to ${timeout}s for /readyz."
  until err="$(docker exec aura curl -fsS --max-time 3 http://127.0.0.1:9080/readyz 2>&1 >/dev/null)"; do
    remaining=$((deadline - SECONDS))
    if ((remaining <= 0)); then
      echo "aura did not answer /readyz within ${timeout}s: ${err##*$'\n'}" >&2
      return 1
    fi
    sleep "$((remaining < 5 ? remaining : 5))"
  done
  echo "aura: /readyz answered ready."
}
