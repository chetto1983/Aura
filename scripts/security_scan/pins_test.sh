#!/usr/bin/env bash
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
repo_root="$(cd "$here/../.." && pwd)"
root="$(mktemp -d)"
trap 'rm -rf -- "$root"' EXIT

fail() { echo "security-scan pins test: $*" >&2; exit 1; }
pins() { bash "$here/pins.sh" "$root/watch.tsv" "$root"; }
tsv() { printf '%b' "$1" >"$root/watch.tsv"; }

mkdir -p "$root/docker/box" "$root/.github/workflows"
cat >"$root/docker/box/Dockerfile" <<'EOF'
FROM golang:1.27.5-bookworm AS build
RUN go install github.com/acme/sandboxer/cmd/sandboxer@v0.1.17
RUN npm install -g pnpm@12.15.0 && pnpm add -D bundler@2.16.4
RUN curl -fsSL -o /tmp/b.tgz https://registry.npmjs.org/browser/-/browser-0.45.1.tgz
RUN curl -fsSL -o /tmp/t.tgz "https://github.com/acme/trunk/releases/download/v0.21.14/trunk-$arch.tar.gz"
RUN set -e; \
    craft gridcraft 0.20.0 gridcraft-0.20.0; \
    craft deckcraft 0.21.0 deckcraft-0.21.0; \
    /craft-web/build.sh photocraft v0.24.6 3d66f4ef /apps
RUN npm install -g "npm@${NPM_VERSION}"
EOF
cat >"$root/Makefile" <<'EOF'
tools:
	go install github.com/acme/mutator/cmd/mutator@v0.0.0-20251226130216-48d0401f00fb
	python3 -m pip install --user --quiet linter==0.17.1
EOF
cat >"$root/.github/workflows/ci.yml" <<'EOF'
env:
  SCANNER_IMAGE: acme/scanner:0.76.2@sha256:8f6bb947
  OWN_IMAGE: ghcr.io/chetto1983/whatsapp-mcp:0.3.4@sha256:ec274bf8
jobs:
  a:
    container:
      image: python:3.12-slim-bookworm
    steps:
      - uses: actions/setup-node@v6.1.0
EOF

box=docker/box/Dockerfile
full="sandboxer\tgithub.com/acme/sandboxer\tgo\t-\tv0.1.17\t$box\t-
pnpm\tpnpm\tnpm\t-\t12.15.0\t$box\t-
bundler\tbundler\tnpm\t-\t2.16.4\t$box\t-
browser\tbrowser\tnpm\t-\t0.45.1\t$box\t-
trunk\tacme/trunk\trelease\t-\tv0.21.14\t$box\t-
gridcraft\tstorytold/gridcraft\trelease\t-\tv0.20.0\t$box\t-
deckcraft\tstorytold/deckcraft\trelease\t-\tv0.21.0\t$box\t-
photocraft\tstorytold/photocraft\trelease\t-\tv0.24.6\t$box\t-
mutator\tacme/mutator\tcommit\tmaster\t48d0401f00fbfb9502adc2c5138497ad8ccfafb9\tMakefile\t-
linter\tlinter\tpypi\t-\t0.17.1\tMakefile\t-
scanner\tacme/scanner\trelease\t-\tv0.76.2\t.github/workflows/ci.yml\t-
unwatched\tacme/other\trelease\t-\tv9.9.9\t-\t-\n"

# every pin claimed: silent, exit 0. FROM and `uses:` are Dependabot's, a $ variable is a pin
# elsewhere, an image of ghcr.io/chetto1983 is Aura's own fork, python:3.12 is no full x.y.z tag.
tsv "# header\n$full"
out="$(pins)" || fail "every pin is watched, yet it exited $?: $out"
[[ -z $out ]] || fail "every pin is watched, yet it printed: $out"

# each kind of pin, unclaimed, is one finding naming the file, the line and the version.
expect_unwatched() { # row-name file:line version
  tsv "$(grep -v "^$1	" <<<"$(printf '%b' "$full")")\n"
  if out="$(pins)"; then fail "dropping the $1 row exited 0: $out"; fi
  grep -qxF "$2: $3 is pinned, and no row of watch.tsv watches it" <<<"$out" || fail "no finding for $1: $out"
}
expect_unwatched sandboxer "$box:2" v0.1.17
expect_unwatched pnpm "$box:3" 12.15.0
expect_unwatched bundler "$box:3" 2.16.4
expect_unwatched browser "$box:4" 0.45.1
expect_unwatched trunk "$box:5" v0.21.14
expect_unwatched gridcraft "$box:7" 0.20.0
expect_unwatched photocraft "$box:9" v0.24.6
expect_unwatched mutator Makefile:2 v0.0.0-20251226130216-48d0401f00fb
expect_unwatched linter Makefile:3 0.17.1
expect_unwatched scanner .github/workflows/ci.yml:2 0.76.2

# a row whose files no longer hold its version (a bump that missed the row, or the row that
# missed the bump), and a row naming a file that does not exist.
tsv "$(printf '%b' "$full" | sed 's/\t0.45.1\t/\t0.46.0\t/')\nghost\tacme/ghost\trelease\t-\tv1.0.0\tdocker/ghost/Dockerfile\t-\n"
if out="$(pins)"; then fail "stale rows exited 0: $out"; fi
grep -qxF "browser: $box does not pin 0.46.0, the reviewed version" <<<"$out" || fail "stale row: $out"
grep -qxF "$box:4: 0.45.1 is pinned, and no row of watch.tsv watches it" <<<"$out" || fail "the pin the stale row left: $out"
grep -qxF 'ghost: docker/ghost/Dockerfile does not exist' <<<"$out" || fail "missing file: $out"

# two tools on one version: a gridcraft bump that missed its row, or a row bumped without its pin,
# is not taken for deckcraft's 0.21.0, though the file holds that version.
cp "$root/$box" "$root/box.orig"
tsv "$full"
sed -i 's/craft gridcraft 0.20.0 gridcraft-0.20.0/craft gridcraft 0.21.0 gridcraft-0.21.0/' "$root/$box"
if out="$(pins)"; then fail "a gridcraft pin bumped alone exited 0: $out"; fi
grep -qxF "$box:7: 0.21.0 is pinned, and no row of watch.tsv watches it" <<<"$out" || fail "pin bumped alone: $out"
cp "$root/box.orig" "$root/$box"
tsv "$(printf '%b' "$full" | sed 's/\tv0.20.0\t/\tv0.21.0\t/')\n"
if out="$(pins)"; then fail "a gridcraft row bumped alone exited 0: $out"; fi
grep -qxF "$box:7: 0.20.0 is pinned, and no row of watch.tsv watches it" <<<"$out" || fail "row bumped alone: $out"

# a missing watch list is an error.
if out="$(bash "$here/pins.sh" "$root/absent.tsv" "$root" 2>&1)"; then fail "a missing watch list exited 0: $out"; fi

# The checked-in list watches every pin of this repository, and each row matches its files.
out="$(bash "$here/pins.sh" "$repo_root/.github/upstream-watch.tsv" "$repo_root")" ||
  fail "this repository pins what .github/upstream-watch.tsv does not watch:
$out"

echo "security-scan pins test: pass"
