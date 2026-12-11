#!/usr/bin/env bash
# preflight_hw had no test at all, which is how a memory floor that could never be met
# survived: nothing exercised the comparison, and no operator had yet installed onto a
# 16 GB box with install.sh (the reference appliance was provisioned by hand).
#
# install.sh is sourceable (its AURA_EXECUTED guard), so the hardware readers are stubbed
# here and preflight_hw is driven against known numbers instead of the host's.

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
scratch="$(mktemp -d)"
trap 'rm -rf "$scratch"' EXIT

# shellcheck source=/dev/null
source "$repo_root/scripts/install.sh"

INSTALL_DIR="${INSTALL_DIR:-/opt/aura}"

failures=0

# cpu_flags is the one reader that parses a file, so it runs for real on fixtures before it
# is stubbed: one line per logical CPU, an empty flags field kept as an empty line, and a
# file it cannot read reported as a failure, not as "no flags".
cat >"$scratch/cpuinfo" <<'EOF'
processor	: 0
flags		: fpu avx avx2 bmi1 bmi2 fma
bugs		: spectre_v1

processor	: 1
flags		: fpu fma4 avx

processor	: 2
flags		:
EOF
real_flags="$(cpu_flags "$scratch/cpuinfo")"
if [ "$real_flags" != "$(printf 'fpu avx avx2 bmi1 bmi2 fma\nfpu fma4 avx\n')" ] ||
  [ "$(cpu_flags "$scratch/cpuinfo" | wc -l)" != 3 ]; then
  echo "FAIL: cpu_flags read the fixture as: ${real_flags}" >&2
  failures=$((failures + 1))
fi
if cpu_flags "$scratch/absent" >/dev/null 2>&1; then
  echo "FAIL: cpu_flags succeeded on a missing file" >&2
  failures=$((failures + 1))
fi

STUB_CPUS=8
STUB_MEM_KIB=$((32 * 1024 * 1024))
STUB_DISK_KIB=$((60 * 1024 * 1024))
STUB_ARCH=x86_64
# The flags an x86-64-v3 CPU prints, among others; the lab VM's on 2026-12-10.
V3="fpu sse4_2 popcnt movbe avx f16c fma abm bmi1 avx2 bmi2"
STUB_FLAGS="$V3"

cpu_count() { echo "$STUB_CPUS"; }
ram_kib() { echo "$STUB_MEM_KIB"; }
disk_free_kib() { echo "$STUB_DISK_KIB"; }
cpu_arch() { echo "$STUB_ARCH"; }
# STUB_FLAGS=MISSING stands for a /proc/cpuinfo that cannot be read.
cpu_flags() {
  [ "$STUB_FLAGS" != MISSING ] || return 1
  printf '%s\n' "$STUB_FLAGS"
}

# preflight_hw exits 1 rather than returning, so it runs in a subshell; `if` exempts the
# call from set -e so a refusal is data instead of an abort. A third argument is a line the
# refusal must print.
expect() {
  local want="$1" label="$2" says="${3:-}" err="$scratch/err"
  local got=0
  if ( preflight_hw ) 2>"$err"; then got=0; else got=1; fi
  if [ "$got" != "$want" ]; then
    echo "FAIL: ${label}: expected $( [ "$want" = 0 ] && echo accept || echo refuse ), got $( [ "$got" = 0 ] && echo accept || echo refuse )" >&2
    sed 's/^/      /' "$err" >&2
    failures=$((failures + 1))
  elif [ -n "$says" ] && ! grep -qF -- "$says" "$err"; then
    echo "FAIL: ${label}: the output does not say: ${says}" >&2
    sed 's/^/      /' "$err" >&2
    failures=$((failures + 1))
  fi
}

# ArcadeDB's native image exits at boot on an amd64 CPU below x86-64-v3, so the installer
# refuses that CPU before anything is pulled.
V3_REFUSAL="Aura requires an x86-64-v3 CPU (AVX2, BMI1, BMI2, FMA, MOVBE, F16C, LZCNT)"
expect 0 "an x86-64-v3 CPU is accepted"
STUB_FLAGS="${V3/ avx2/}"
expect 1 "a CPU without avx2 is refused" "$V3_REFUSAL"
STUB_FLAGS="${V3/ abm/}"
expect 1 "a CPU without LZCNT (the kernel prints it as abm) is refused" "missing: abm"
# Whole names only: fma4 is AMD's older extension, not FMA3, and avx is not avx2.
STUB_FLAGS="fpu movbe avx f16c fma4 abm bmi1 bmi2"
expect 1 "fma4 and avx do not stand in for fma and avx2" "missing: avx2 fma"
# Every logical CPU must carry the set, so a stanza that lacks one is enough to refuse.
STUB_FLAGS="$(printf '%s\n%s\n' "$V3" "${V3/ bmi2/}")"
expect 1 "one CPU stanza without bmi2 is refused" "missing: bmi2"
# A readable file with nothing to read on amd64 is refused, not waved through.
STUB_FLAGS=""
expect 1 "an empty flags field is refused" "$V3_REFUSAL"
STUB_FLAGS=MISSING
expect 0 "no readable /proc/cpuinfo skips the CPU check" "skipping the x86-64-v3 check"
STUB_FLAGS=""
STUB_ARCH=aarch64
expect 0 "arm64 skips the CPU check (the native image's arm64 build needs ARMv8.0)"
STUB_ARCH=x86_64
STUB_FLAGS="$V3"

# The regression this file exists for. MemTotal on a 16 GB machine lands around 15.5 GiB
# once firmware, kernel and integrated-GPU reservations are taken out; against the old
# 16 GiB floor that machine was refused on every hardware, always.
STUB_MEM_KIB=$((16268000))
expect 0 "a real 16 GB machine (MemTotal 15.51 GiB) is accepted"

# The second regression, same shape as the first. The reference appliance -- a GEEKOM Mini
# Air12 with 16 GB -- reports 15610852 KiB, 117788 KiB UNDER the 15 GiB floor that replaced
# the 16 GiB one (measured 2026-09-04). Two floors in a row refused the box the appliance
# footprint was measured on.
STUB_MEM_KIB=$((15610852))
expect 0 "the reference GEEKOM Mini Air12 (MemTotal 14.89 GiB) is accepted"

STUB_MEM_KIB=$((14 * 1024 * 1024))
expect 0 "exactly at the 14 GiB floor is accepted"

STUB_MEM_KIB=$((14 * 1024 * 1024 - 1))
expect 1 "one KiB under the floor is refused"

# The floor still has to separate: an 8 GB box reports nowhere near 14 GiB.
STUB_MEM_KIB=$((8120000))
expect 1 "an 8 GB machine is refused"

STUB_MEM_KIB=$((32 * 1024 * 1024))

STUB_CPUS=4
expect 0 "exactly 4 cores is accepted"
STUB_CPUS=3
expect 1 "3 cores is refused"
STUB_CPUS=8

STUB_DISK_KIB=$((20 * 1024 * 1024))
expect 0 "exactly 20 GiB free disk is accepted"
STUB_DISK_KIB=$((20 * 1024 * 1024 - 1))
expect 1 "one KiB under the disk floor is refused"
STUB_DISK_KIB=$((60 * 1024 * 1024))

# The escape hatch must still open, or an operator who knowingly accepts an under-spec box
# has no way past a gate that is now measurably conservative.
STUB_CPUS=1
STUB_MEM_KIB=1
STUB_DISK_KIB=1
STUB_FLAGS="fpu"
AURA_INSTALL_SKIP_HW=1
expect 0 "AURA_INSTALL_SKIP_HW=1 waves through a box that fails every gate"

if [ "$failures" -ne 0 ]; then
  echo "FAIL: ${failures} preflight expectation(s) not met" >&2
  exit 1
fi
echo "ok: install.sh preflight_hw"
