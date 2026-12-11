#!/usr/bin/env bash
# One contract for fresh packages, reinstalls and unattended appliance updates.
set -euo pipefail

env_file="${1:?usage: appliance_posture.sh ENV_FILE}"
[[ -f "$env_file" ]] || { echo 'FAIL: appliance configuration is missing' >&2; exit 1; }
temporary="$(mktemp "${env_file}.posture.XXXXXX")"
trap 'rm -f "$temporary"' EXIT

# Secrets a sidecar needs before it first starts, which an older appliance's .env lacks. The
# installer generates them; this gives them on the update that brings the sidecar, and never
# replaces one. Gofer seals its stored mail credentials with AURA_GOFER_SECRET_KEY: given none it
# keeps its own secret.key, which a key added later would silently outrank, locking those
# credentials out. AURA_GOFER_ADMIN_SECRET opens Gofer's instance routes, where Aura and the PIM
# hand over the provider apps and the PIM's accounts; without it those routes stay off. The team
# CRM needs its database role's password before `aura db migrate` creates the role, a Laravel
# key (32 bytes, base64:) before it encrypts anything, and its own Garage key before
# garage-bootstrap makes its files' bucket. The values reach awk through the environment, never the command line, and are never printed.
generated=''
generate() {
  local key="$1" value
  grep -qE "^${key}=." "$env_file" && return 0
  value="$("${@:2}")"
  generated+="${key}=${value}"$'\n'
}
laravel_key() { printf 'base64:%s' "$(openssl rand -base64 32)"; }
generate AURA_GOFER_SECRET_KEY openssl rand -hex 32
generate AURA_GOFER_ADMIN_SECRET openssl rand -hex 32
generate AURA_CRM_DB_PASSWORD openssl rand -hex 32
generate AURA_CRM_APP_KEY laravel_key
garage_key() { printf 'GK%s' "$(openssl rand -hex 12)"; }
generate AURA_CRM_OBJECTSTORE_ACCESS_KEY garage_key
generate AURA_CRM_OBJECTSTORE_SECRET_KEY openssl rand -hex 32

# Compose takes the last occurrence. Remove all duplicates of the owned keys,
# and preserve every other line without interpreting or logging secret values.
GENERATED="$generated" awk '
  { lines[NR] = $0 }
  /^AURA_PROFILE=/ {
    profile = substr($0, index($0, "=") + 1)
    gsub(/^[[:space:]\047\042]+|[[:space:]\047\042]+$/, "", profile)
  }
  END {
    if (profile == "" || profile == "dev" || profile == "local_trusted")
      profile = "single_user_hardened"
    if (profile != "single_user_hardened" && profile != "server_production") {
      print "FAIL: unknown AURA_PROFILE in appliance configuration" > "/dev/stderr"
      exit 2
    }
    owned["AURA_PROFILE"] = owned["AURA_MUSR_ISOLATION"] = 1
    count = split(ENVIRON["GENERATED"], assignments, "\n")
    for (i = 1; i <= count; i++)
      if (assignments[i] != "") owned[substr(assignments[i], 1, index(assignments[i], "=") - 1)] = 1
    for (i = 1; i <= NR; i++)
      if (!(substr(lines[i], 1, index(lines[i], "=") - 1) in owned))
        print lines[i]
    for (i = 1; i <= count; i++)
      if (assignments[i] != "") print assignments[i]
    print "AURA_PROFILE=" profile
    print "AURA_MUSR_ISOLATION=true"
  }
' "$env_file" > "$temporary"

if ! cmp -s "$env_file" "$temporary"; then
  chmod 600 "$temporary"
  mv -- "$temporary" "$env_file"
  echo 'appliance: strict runtime profile and identity isolation configured.'
fi
while IFS='=' read -r key _; do
  [[ -z "$key" ]] || echo "appliance: ${key} generated."
done <<<"$generated"
