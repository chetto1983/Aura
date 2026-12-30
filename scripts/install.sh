#!/usr/bin/env bash
# Aura appliance installer. Intended usage (equivalent — the npx bin is a veneer
# over this script, see scripts/create-aura.mjs):
#   npx create-aura-appliance            (the npm installer, which carries this script)
#   curl -fsSL https://raw.githubusercontent.com/chetto1983/Aura/<ref>/scripts/install.sh | bash
#
# Without AURA_INSTALL_REF the install tracks master and defaults the image to
# the image home's :edge moving tag (published on every master push); --appliance then
# also enables the aura-image-update timer so the machine self-updates.
#
# Optional env:
#   AURA_INSTALL_REF=vX.Y.Z
#   AURA_IMAGE=ghcr.io/chetto1983/aura:vX.Y.Z
#   AURA_INSTALL_DIR=/opt/aura

set -euo pipefail

export MSYS_NO_PATHCONV=1
export MSYS2_ARG_CONV_EXCL='*'

# Sourced or executed, decided once because it is needed twice. The tests source this file
# to reach its functions: the argument loop below must not eat the SOURCING script's
# arguments, because a stray --help would call `exit 0` and a sourced exit is the CALLER's
# exit -- the test process would end early and green, having asserted nothing.
# The `:-$0` default is load-bearing, not decorative: under `set -u` (above) a bare
# `${BASH_SOURCE[0]}` aborts in the curl | bash case, where that variable is unset. That
# same unset-defaults-to-$0 behaviour is also why curl | bash still installs at all -- the
# comparison holds, AURA_EXECUTED=1, and the script runs.
if [ "${BASH_SOURCE[0]:-$0}" = "$0" ]; then AURA_EXECUTED=1; else AURA_EXECUTED=0; fi

APPLIANCE=0
TRUST_LOCAL_CA=0
INSTALL_DIR="${AURA_INSTALL_DIR:-}"
CONFIG_FILE=""
CFG_INSTALL_DIR=""; CFG_APPLIANCE=""

usage() {
  cat <<'EOF'
usage: install.sh [--appliance] [--trust-local-ca] [--dir PATH] [--config PATH]

  --appliance    install and enable the systemd aura.service unit
  --trust-local-ca  trust Caddy's local CA for the current desktop user
  --dir PATH     installation directory (default: /opt/aura on Linux)
  --config PATH  read answers from an absolute-path config file (see the spec)
EOF
}

if [ "$AURA_EXECUTED" = 1 ]; then
  while [ "$#" -gt 0 ]; do
    case "$1" in
      --appliance) APPLIANCE=1 ;;
      --trust-local-ca) TRUST_LOCAL_CA=1 ;;
      --dir)
        [ "$#" -ge 2 ] || { echo "FAIL: --dir requires a path" >&2; exit 2; }
        INSTALL_DIR="$2"
        shift
        ;;
      --config)
        [ "$#" -ge 2 ] || { echo "FAIL: --config requires a file" >&2; exit 2; }
        [ -z "$CONFIG_FILE" ] || { echo "FAIL: --config may only be supplied once" >&2; exit 2; }
        CONFIG_FILE="$2"
        shift
        ;;
      -h|--help)
        usage
        exit 0
        ;;
      *)
        echo "FAIL: unknown argument: $1" >&2
        usage >&2
        exit 2
        ;;
    esac
    shift
  done
fi

OS="$(uname -s)"
if [ -z "$INSTALL_DIR" ]; then
  if [ "$OS" = "Darwin" ]; then
    INSTALL_DIR="$HOME/.aura/appliance"
  else
    INSTALL_DIR="/opt/aura"
  fi
fi

RAW_REF="${AURA_INSTALL_REF:-master}"
RAW_BASE="${AURA_INSTALL_BASE_URL:-https://raw.githubusercontent.com/chetto1983/Aura/${RAW_REF}}"
IMAGE_TAG="${AURA_IMAGE_TAG:-${RAW_REF}}"
# A master install rides the continuous-delivery channel: every master push
# publishes ghcr.io/chetto1983/aura:edge (there is no :master image tag), and
# the aura-image-update timer keeps the appliance tracking it. Pinned installs
# (AURA_INSTALL_REF=vX.Y.Z) keep the exact-tag image and skip the timer.
if [ "$IMAGE_TAG" = "master" ]; then
  IMAGE_TAG="edge"
fi
DEFAULT_IMAGE="ghcr.io/chetto1983/aura:${IMAGE_TAG}"

need_sudo() {
  [ "$(id -u)" -ne 0 ]
}

as_root() {
  if need_sudo; then
    command -v sudo >/dev/null 2>&1 || {
      echo "FAIL: root privileges required; re-run as root or install sudo." >&2
      exit 1
    }
    sudo "$@"
  else
    "$@"
  fi
}

cpu_count() {
  if command -v getconf >/dev/null 2>&1; then
    getconf _NPROCESSORS_ONLN 2>/dev/null || true
  elif [ "$OS" = "Darwin" ]; then
    sysctl -n hw.ncpu 2>/dev/null || true
  fi
}

ram_kib() {
  if [ "$OS" = "Linux" ] && [ -r /proc/meminfo ]; then
    awk '/MemTotal:/ {print $2}' /proc/meminfo
  elif [ "$OS" = "Darwin" ]; then
    bytes="$(sysctl -n hw.memsize 2>/dev/null || echo 0)"
    echo $(( bytes / 1024 ))
  else
    echo 0
  fi
}

disk_free_kib() {
  probe="$1"
  while [ ! -e "$probe" ] && [ "$probe" != "/" ]; do
    probe="$(dirname "$probe")"
  done
  df -Pk "$probe" | awk 'NR==2 {print $4}'
}

cpu_arch() { uname -m; }

# One line per logical CPU: the "flags" field of /proc/cpuinfo, or of the file given, empty
# when the field is. A file it cannot read is a failure, not an empty set of flags.
cpu_flags() {
  [ -r "${1:-/proc/cpuinfo}" ] || return 1
  sed -n 's/^flags[[:space:]]*:[[:space:]]*//p' "${1:-/proc/cpuinfo}"
}

# ArcadeDB's native image is built for x86-64-v3 and exits at start on less (docs/native-image.md
# at 26.12.1, "CPU requirements"), so the CPU is refused here, not by a server that never boots.
# Every logical CPU must print every flag, by the kernel's names (arch/x86/include/asm/
# cpufeatures.h): LZCNT is "abm", CPUID 0x80000001 ECX bit 5. On amd64 an empty or flagless file
# is refused; arm64 needs only ARMv8.0, and macOS has no /proc/cpuinfo.
preflight_cpu() {
  case "$(cpu_arch)" in x86_64 | amd64) ;; *) return 0 ;; esac
  cpu_lines="$(cpu_flags)" || { echo "WARN: /proc/cpuinfo is not readable; skipping the x86-64-v3 check." >&2; return 0; }
  missing=""
  for flag in avx2 bmi1 bmi2 fma movbe f16c abm; do
    while IFS= read -r line; do
      case " $line " in *" $flag "*) ;; *) missing="$missing $flag" && break ;; esac
    done <<<"$cpu_lines"
  done
  [ -n "$missing" ] || return 0
  echo "FAIL: Aura requires an x86-64-v3 CPU (AVX2, BMI1, BMI2, FMA, MOVBE, F16C, LZCNT); missing:${missing}." >&2
  return 1
}

preflight_hw() {
  if [ "${AURA_INSTALL_SKIP_HW:-0}" = "1" ]; then
    echo "WARN: skipping hardware preflight because AURA_INSTALL_SKIP_HW=1" >&2
    return
  fi

  cpus="$(cpu_count)"
  cpus="${cpus:-0}"
  mem_kib="$(ram_kib)"
  free_kib="$(disk_free_kib "$INSTALL_DIR")"

  # 14 GiB, each step down forced by a measurement. ram_kib reports MemTotal, installed RAM
  # minus firmware, kernel and integrated-GPU reservations: 16 GiB refused every 16 GB box, and
  # 15 GiB the reference appliance itself (a GEEKOM Mini Air12 reports 15610852 KiB, measured
  # 2026-09-04). The default stack runs no local LLM, EmbeddingGemma-300M is its only model,
  # and it measured 7 GB with STT and TTS (2026-09-02). Do not raise this without a box that
  # fails at 14; lowering it needs a measurement under ingestion load, not at rest.
  hard_mem=$((14 * 1024 * 1024))
  warn_mem=$((32 * 1024 * 1024))
  hard_disk=$((20 * 1024 * 1024))
  warn_disk=$((50 * 1024 * 1024))

  failed=0
  preflight_cpu || failed=1
  if [ "$cpus" -lt 4 ]; then
    echo "FAIL: Aura requires at least 4 CPU cores; found ${cpus}." >&2
    failed=1
  fi
  if [ "$mem_kib" -lt "$hard_mem" ]; then
    echo "FAIL: Aura requires at least 14 GiB usable RAM; found $((mem_kib / 1024 / 1024)) GiB." >&2
    failed=1
  elif [ "$mem_kib" -lt "$warn_mem" ]; then
    echo "WARN: 32 GiB RAM is recommended; found $((mem_kib / 1024 / 1024)) GiB." >&2
  fi
  if [ "$free_kib" -lt "$hard_disk" ]; then
    echo "FAIL: Aura requires at least 20 GiB free disk; found $((free_kib / 1024 / 1024)) GiB." >&2
    failed=1
  elif [ "$free_kib" -lt "$warn_disk" ]; then
    echo "WARN: 50 GiB free disk is recommended; found $((free_kib / 1024 / 1024)) GiB." >&2
  fi

  if [ "$failed" -ne 0 ]; then
    exit 1
  fi
}

docker_ready() {
  command -v docker >/dev/null 2>&1 && docker compose version >/dev/null 2>&1
}

install_docker() {
  if docker_ready; then
    return
  fi

  echo "==> Docker not ready; attempting best-effort install"
  if [ "$OS" = "Linux" ]; then
    command -v curl >/dev/null 2>&1 || { echo "FAIL: curl is required to install Docker." >&2; exit 1; }
    tmp="$(mktemp)"
    curl -fsSL https://get.docker.com -o "$tmp" || {
      echo "FAIL: could not download https://get.docker.com" >&2
      exit 1
    }
    as_root sh "$tmp" || {
      echo "FAIL: Docker install failed. Install Docker Engine manually: https://docs.docker.com/engine/install/" >&2
      exit 1
    }
    rm -f "$tmp"
  elif [ "$OS" = "Darwin" ]; then
    command -v brew >/dev/null 2>&1 || {
      echo "FAIL: Docker Desktop is required on macOS. Install Homebrew or install Docker Desktop manually: https://docs.docker.com/desktop/setup/install/mac-install/" >&2
      exit 1
    }
    brew install --cask docker || {
      echo "FAIL: Docker Desktop install failed. Install manually: https://docs.docker.com/desktop/setup/install/mac-install/" >&2
      exit 1
    }
    echo "FAIL: start Docker Desktop, then re-run this installer." >&2
    exit 1
  else
    echo "FAIL: unsupported OS ${OS}. Install Docker manually: https://docs.docker.com/engine/install/" >&2
    exit 1
  fi

  docker_ready || {
    echo "FAIL: Docker is installed but 'docker compose' is not ready. Log out/in or start the Docker daemon, then re-run." >&2
    exit 1
  }
}

# The artifact (scripts/build_installer.sh) unpacks the payload beside this script and points
# AURA_PAYLOAD_DIR at it, so an appliance install fetches nothing: the files it used to pull, as
# root, from a MOVING git ref travel with the installer. Unset (a repo checkout, or curl | bash),
# the network branch runs, so both entry points share one implementation.
download_file() {
  src="$1"
  dst="$2"
  mkdir -p "$(dirname "$dst")"
  if [ -n "${AURA_PAYLOAD_DIR:-}" ]; then
    cp "$AURA_PAYLOAD_DIR/$src" "$dst" || {
      echo "FAIL: payload is missing ${src}" >&2
      exit 1
    }
  else
    curl -fsSL "${RAW_BASE}/${src}" -o "$dst" || {
      echo "FAIL: could not fetch ${RAW_BASE}/${src}" >&2
      exit 1
    }
  fi
  readable_by_sidecars "$dst"
}

# The payload is configuration, never a secret (.env holds those, 0600), read by the sidecars as
# their own non-root users (prometheus as nobody, grafana 472, tempo 10001). Under the npx umask
# a plain cp left every file 0600 and prometheus crash-looping on "permission denied"
# (2026-09-10), and cp over an existing file keeps its mode, so a re-run sets it. Only relative
# directories are walked: an absolute path would end at /tmp or / and strip their bits as root.
readable_by_sidecars() {
  chmod 0644 "$1"
  case "$1" in /*) return 0 ;; esac
  dir="$(dirname "$1")"
  while [ "$dir" != "." ]; do
    chmod 0755 "$dir"
    dir="$(dirname "$dir")"
  done
}

# INSTALL_DIR itself is set too: under the npx umask it was 0700 root, and the wizard's re-run
# probe, which reads compose.yaml as the login user, never saw an existing install (2026-10-14).
create_install_dirs() {
  as_root mkdir -p "$INSTALL_DIR" "$INSTALL_DIR/caddy" "$INSTALL_DIR/deploy" "$INSTALL_DIR/backups" \
    "$INSTALL_DIR/scripts" "$INSTALL_DIR/update" \
    "$INSTALL_DIR/observability/grafana/dashboards" \
    "$INSTALL_DIR/observability/grafana/provisioning/dashboards" \
    "$INSTALL_DIR/observability/grafana/provisioning/datasources" \
    "$INSTALL_DIR/observability/grafana/provisioning/alerting" \
    "$INSTALL_DIR/observability/grafana/provisioning/plugins" \
    "$INSTALL_DIR/observability/prometheus/rules" \
    "$INSTALL_DIR/observability/prometheus/tests" \
    "$INSTALL_DIR/observability/tempo"
  as_root chmod 0755 "$INSTALL_DIR"
  if need_sudo; then
    as_root chown -R "$(id -u):$(id -g)" "$INSTALL_DIR"
  fi
}

# The wizard hands its answers over in a file, never in argv, which is readable in the
# process table and lands in shell history. Values are base64 so a newline or a shell
# metacharacter in the install path cannot break the format. Format 2 carries
# infrastructure only: the model route and the OpenRouter key are chosen in the web setup.
parse_install_config() {
  path="$1"
  case "$path" in
    /*) ;;
    *) echo "FAIL: --config requires an absolute path" >&2; exit 2 ;;
  esac
  [ -f "$path" ] || { echo "FAIL: config not found: $path" >&2; exit 2; }
  head -n 1 "$path" | grep -qx 'format=2' || {
    echo "FAIL: unsupported config format in $path" >&2
    exit 2
  }
  # `IFS='=' read -r key value` looks equivalent but is not: bash drops a lone trailing
  # delimiter when reassembling the overflow into $value, which silently eats exactly the
  # single '=' padding byte base64 appends to any value whose length is 2 mod 3, and
  # corrupts it. A front-anchored split on the FIRST '=' only can't lose bytes after it.
  while IFS= read -r line || [ -n "$line" ]; do
    key="${line%%=*}"
    value="${line#*=}"
    case "$key" in
      install_dir_base64) CFG_INSTALL_DIR="$(config_decode "$value")" ;;
      appliance) CFG_APPLIANCE="$value" ;;
      # gVisor was retired on 2026-10-11 (prd.md §12). create-aura-appliance up to 0.2.10 writes
      # this key, but each version runs the installer it bundles, so this one meets it only in an
      # old config handed to it by hand: accepted, so that config still installs, and warned
      # about when true. It no longer implies --appliance, as --gvisor once did.
      gvisor)
        if [ "$value" = "true" ]; then
          echo "WARN: gVisor was retired on 2026-10-11; Aura installs on runc and ignores gvisor=true." >&2
        fi
        ;;
      # The format line is what buys forward compatibility -- a future wizard bumps it and
      # the check above refuses that loudly -- so within format=2 a key naming nothing
      # above can only be a typo or corruption.
      format|'') ;;
      '#'*) ;;
      *) echo "FAIL: unknown key '$key' in $path" >&2; exit 2 ;;
    esac
  done < "$path"

  # base64 keeps a newline from breaking THIS file's key=value format, but a decoded path
  # with a line break in it is never a real directory, and any value that reached
  # set_env_value would become a second .env line. This must run in the main shell, not
  # inside config_decode's command substitution above, because an exit there would only
  # kill that subshell.
  case "$CFG_INSTALL_DIR" in
    *$'\n'*|*$'\r'*)
      echo "FAIL: a config value contains a line break" >&2
      exit 2
      ;;
  esac
}

config_decode() {
  [ -n "$1" ] || { printf ''; return 0; }
  printf '%s' "$1" | base64 -d
}

install_systemd_unit() {
  [ "$APPLIANCE" -eq 1 ] || return 0
  if [ "$OS" != "Linux" ]; then
    echo "WARN: --appliance systemd autostart is Linux-only; skipping unit install." >&2
    return
  fi
  if [ "$INSTALL_DIR" != "/opt/aura" ]; then
    echo "FAIL: deploy/aura.service expects /opt/aura; use --dir /opt/aura for --appliance." >&2
    exit 1
  fi

  as_root cp deploy/aura.service /etc/systemd/system/aura.service
  # Edge appliances also get the self-update timer, so the machine keeps tracking the image
  # home without an operator; a version-pinned install deliberately does not.
  case "$(env_value AURA_IMAGE)" in
    *:edge)
      as_root install -m 0755 deploy/aura-image-update.sh /usr/local/sbin/aura-image-update.sh
      as_root cp deploy/aura-image-update.service /etc/systemd/system/aura-image-update.service
      as_root cp deploy/aura-image-update.timer /etc/systemd/system/aura-image-update.timer
      ;;
  esac
  as_root systemctl daemon-reload
  as_root systemctl enable --now aura.service
  case "$(env_value AURA_IMAGE)" in
    *:edge) as_root systemctl enable --now aura-image-update.timer ;;
  esac
}

trust_caddy_local_ca() {
  cert_dir="$(mktemp -d)"
  cert_path="$cert_dir/aura-caddy-root.crt"
  if ! docker cp aura-caddy:/data/caddy/pki/authorities/local/root.crt "$cert_path"; then
    rm -rf "$cert_dir"
    echo "FAIL: could not export Caddy's local CA from aura-caddy." >&2
    return 1
  fi

  if [ "$OS" = "Linux" ] && grep -qi microsoft /proc/sys/kernel/osrelease 2>/dev/null \
    && command -v powershell.exe >/dev/null 2>&1 && command -v wslpath >/dev/null 2>&1; then
    windows_cert_path="$(wslpath -w "$cert_path")"
    if ! powershell.exe -NoLogo -NoProfile -NonInteractive -Command \
      "\$result = Import-Certificate -FilePath '$windows_cert_path' -CertStoreLocation 'Cert:\CurrentUser\Root'; if (\$null -eq \$result) { exit 1 }"; then
      rm -rf "$cert_dir"
      echo "FAIL: Windows refused Caddy's local CA import." >&2
      return 1
    fi
  elif [ "$OS" = "Darwin" ]; then
    if ! security add-trusted-cert -r trustRoot -k "$HOME/Library/Keychains/login.keychain-db" "$cert_path"; then
      rm -rf "$cert_dir"
      echo "FAIL: macOS refused Caddy's local CA import." >&2
      return 1
    fi
  elif [ "$OS" = "Linux" ] && command -v update-ca-certificates >/dev/null 2>&1; then
    as_root install -m 0644 "$cert_path" /usr/local/share/ca-certificates/aura-caddy-local.crt
    as_root update-ca-certificates
  else
    echo "FAIL: automatic CA trust is unsupported on ${OS}; import ${cert_path} manually." >&2
    return 1
  fi

  rm -rf "$cert_dir"
  echo "==> Caddy's local CA is trusted; fully restart the browser before opening Aura"
}

host_for_summary() {
  if command -v hostname >/dev/null 2>&1; then
    if hostname -I >/dev/null 2>&1; then
      first_ip="$(hostname -I | awk '{print $1}')"
      [ -n "$first_ip" ] && { echo "$first_ip"; return; }
    fi
    hostname
  else
    echo "localhost"
  fi
}

# Sourcing this script defines its functions and stops here; executing it falls through and
# installs. The tests drive one function at a time, which is impossible while the file is
# imperative top-to-bottom.
if [ "$AURA_EXECUTED" = 0 ]; then
  # shellcheck source=scripts/install_env.sh
  source "$(dirname "${BASH_SOURCE[0]}")/install_env.sh"
  return 0
fi

# Parsed before any side effect (hardware checks, Docker, mkdir) so a bad --config fails
# fast instead of after a preflight the operator has no reason to have run at all.
if [ -n "$CONFIG_FILE" ]; then
  parse_install_config "$CONFIG_FILE"
  if [ -n "$CFG_INSTALL_DIR" ]; then INSTALL_DIR="$CFG_INSTALL_DIR"; fi
  if [ "$CFG_APPLIANCE" = "true" ]; then APPLIANCE=1; fi
fi

# The main sequence is minutes of docker layer identifiers scrolling past with nothing to
# say where it has got to -- roughly 7 GB of images come down before the stack starts. A
# percentage would be a lie: neither the pull sizes nor how long `compose up --wait` takes
# are known in advance. "Which phase, of how many" is true, costs one printf, and is what
# an operator watching an unfamiliar install actually needs.
STEP_TOTAL=10
STEP_INDEX=0
step() {
  STEP_INDEX=$((STEP_INDEX + 1))
  printf '\n==> [%s/%s] %s\n' "$STEP_INDEX" "$STEP_TOTAL" "$1"
}

step "Checking hardware"
preflight_hw
step "Installing Docker"
install_docker
step "Installing the Compose payload"

create_install_dirs

cd "$INSTALL_DIR"
download_file compose.yaml compose.yaml
download_file compose.cpu.yaml compose.cpu.yaml
download_file compose.vulkan.yaml compose.vulkan.yaml
download_file caddy/Caddyfile caddy/Caddyfile
# The other value compose.yaml's ${AURA_CADDYFILE:-Caddyfile} mount can take
# (AURA_CADDYFILE=Caddyfile.domain in .env) -- see the garage.toml/backup.json
# comment below for what an unshipped bind-mount source does to the container.
download_file caddy/Caddyfile.domain caddy/Caddyfile.domain
# compose bind-mounts these FILEs into containers that have no `profiles:` key
# and so always start; without either, Docker fabricates a directory at the
# mount source instead. garage crash-loops on "IO error: Is a directory"
# (measured 2026-08-31, clean-host E2E kill #3) -- loud. backup.json is quiet:
# it enables ArcadeDB's AutoBackupSchedulerPlugin for every mem_<uuid> database,
# so its absence just disables hourly memory backups while the healthcheck (which
# never checks backup state) stays green.
download_file docker/garage/garage.toml docker/garage/garage.toml
# The IPv4-only sibling ships too, and it has to: an appliance host is exactly where IPv6 is
# most likely to be off (ipv6.disable=1 is a common hardening step), and there garage.toml's
# "[::]" bind cannot work at all — Garage does not degrade, it panics and restart-loops. The
# escape hatch is AURA_GARAGE_CONFIG, and an escape hatch pointing at a file the installer
# never delivered is not an escape hatch. The payload manifest derives from these lines and
# only ever covers a compose variable's DEFAULT, so shipping the alternative is manual by
# construction — the gate says so about ${AURA_CADDYFILE} for the same reason.
download_file docker/garage/garage.ipv4.toml docker/garage/garage.ipv4.toml
download_file docker/arcadedb/backup.json docker/arcadedb/backup.json
download_file deploy/aura.service deploy/aura.service
download_file deploy/aura-image-update.sh deploy/aura-image-update.sh
download_file deploy/aura-image-update.service deploy/aura-image-update.service
download_file deploy/aura-image-update.timer deploy/aura-image-update.timer
download_file deploy/aura-update-consent.sh deploy/aura-update-consent.sh
download_file deploy/aura-image-home.sh deploy/aura-image-home.sh
download_file deploy/aura-health.sh deploy/aura-health.sh
download_file deploy/aura-crm-cutover.sh deploy/aura-crm-cutover.sh
download_file deploy/aura-update-request.path deploy/aura-update-request.path
download_file scripts/garage_bootstrap.sh scripts/garage_bootstrap.sh
download_file scripts/install_env.sh scripts/install_env.sh
download_file scripts/appliance_posture.sh scripts/appliance_posture.sh
download_file scripts/fetch_embedding_model.sh scripts/fetch_embedding_model.sh
download_file scripts/lib/pinned_fetch.sh scripts/lib/pinned_fetch.sh
download_file scripts/fetch_decide_model.sh scripts/fetch_decide_model.sh
download_file scripts/fetch_stt_model.sh scripts/fetch_stt_model.sh
download_file scripts/observability_sidecar_check.sh scripts/observability_sidecar_check.sh
download_file observability/grafana/provisioning/alerting/aura.yml observability/grafana/provisioning/alerting/aura.yml
download_file observability/grafana/provisioning/dashboards/aura.yml observability/grafana/provisioning/dashboards/aura.yml
download_file observability/grafana/provisioning/datasources/aura.yml observability/grafana/provisioning/datasources/aura.yml
download_file observability/grafana/provisioning/plugins/aura.yml observability/grafana/provisioning/plugins/aura.yml
download_file observability/grafana/dashboards/aura-agents.json observability/grafana/dashboards/aura-agents.json
download_file observability/grafana/dashboards/aura-data-retention.json observability/grafana/dashboards/aura-data-retention.json
download_file observability/grafana/dashboards/aura-overview.json observability/grafana/dashboards/aura-overview.json
download_file observability/grafana/dashboards/aura-tools-mcp.json observability/grafana/dashboards/aura-tools-mcp.json
download_file observability/prometheus/prometheus.yml observability/prometheus/prometheus.yml
download_file observability/prometheus/rules/aura-alerts.yml observability/prometheus/rules/aura-alerts.yml
download_file observability/prometheus/rules/aura-recording.yml observability/prometheus/rules/aura-recording.yml
download_file observability/prometheus/tests/aura-rules.test.yml observability/prometheus/tests/aura-rules.test.yml
download_file observability/tempo/tempo.yml observability/tempo/tempo.yml
chmod +x scripts/garage_bootstrap.sh scripts/fetch_embedding_model.sh scripts/fetch_decide_model.sh scripts/fetch_stt_model.sh scripts/observability_sidecar_check.sh deploy/aura-image-update.sh

# shellcheck source=scripts/install_env.sh
source scripts/install_env.sh
# shellcheck source=deploy/aura-health.sh
source deploy/aura-health.sh
# shellcheck source=deploy/aura-crm-cutover.sh
source deploy/aura-crm-cutover.sh
step "Writing the configuration"
write_env_if_missing
ensure_embed_backend_env

ensure_objectstore_public_endpoint

step "Downloading the Aura image"
aura_image="$(env_value AURA_IMAGE)"
if [ "${aura_image}" != "aura:local" ]; then
  docker pull "$aura_image"
fi

step "Downloading the sandbox images"
ensure_sandbox_image
step "Downloading the models"
ensure_embed_model
ensure_stt_model
ensure_decide_model
step "Starting the stack (this waits for every service to report healthy, then for Aura to be ready)"
docker compose pull aura-cloudflared
# A machine that still has the old CRM: the updater then removes what is left of it.
HEALTH_TIMEOUT_SECONDS=300
prepare_crm_cutover
stop_relaticle_helpers
docker compose up -d --wait --wait-timeout 300
wait_aura_ready 300
record_applied_update "$aura_image"
if [ "$TRUST_LOCAL_CA" -eq 1 ]; then
  trust_caddy_local_ca
fi
step "Verifying observability"
scripts/observability_sidecar_check.sh
step "Enabling autostart"
install_systemd_unit

host="$(host_for_summary)"

cat <<EOF

Aura is starting.

Cockpit (create the first user, then follow its first-run setup):
  https://${host}

Next steps:
  docker compose -f ${INSTALL_DIR}/compose.yaml ps
  docker compose -f ${INSTALL_DIR}/compose.yaml logs -f aura
  Import Caddy's local CA from the caddy-data volume on LAN clients if the browser warns.
  Enable Cloudflare in Settings > Remote access after completing the cockpit setup.
  A registered domain is required. No Cloudflare credential belongs in this installer or .env.
  Trusting the CA on this server does not establish trust in remote browsers.

Re-running preserves secrets and explicit settings; known-safe deployment defaults may be migrated.
EOF
