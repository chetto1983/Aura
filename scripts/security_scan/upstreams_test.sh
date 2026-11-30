#!/usr/bin/env bash
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
repo_root="$(cd "$here/../.." && pwd)"
fixtures="$(mktemp -d)"
trap 'rm -rf -- "$fixtures"' EXIT

fail() { echo "security-scan upstreams test: $*" >&2; exit 1; }

# A fake gh: logs every call and answers `gh api <path>` from $FAKE_GH_ANSWERS/<path with / as _>.
# A <name>.err file is printed to stderr with exit 1; no file at all is a 404, as for a repo that
# has no release. It drains stdin, as the real gh did inside the read loop: on 2026-11-30 the
# first lookup swallowed every row after it.
mkdir -p "$fixtures/bin" "$fixtures/answers"
cat >"$fixtures/bin/gh" <<'SH'
#!/usr/bin/env bash
cat >/dev/null
printf '%s\n' "$*" >>"$FAKE_GH_LOG"
key="$FAKE_GH_ANSWERS/${2//\//_}"
if [[ -f $key.err ]]; then cat "$key.err" >&2; exit 1; fi
if [[ -f $key ]]; then cat "$key"; exit 0; fi
echo "gh: Not Found (HTTP 404)" >&2
exit 1
SH
chmod +x "$fixtures/bin/gh"

answer() { printf '%s\n' "$2" >"$fixtures/answers/${1//\//_}"; }
watch() { : >"$fixtures/log"
  PATH="$fixtures/bin:$PATH" FAKE_GH_LOG="$fixtures/log" FAKE_GH_ANSWERS="$fixtures/answers" \
    bash "$here/upstreams.sh" "$1"; }
tsv() { printf '%b' "$1" >"$fixtures/watch.tsv"; }

old=1111111111111111111111111111111111111111
new=2222222222222222222222222222222222222222
answer repos/acme/fork-parent/commits/main "$old"
answer repos/acme/server/releases/latest v0.8.0

# unchanged: no output, exit 0, and each lookup asks for the field it compares.
tsv "# name\trepo\tkind\tref\treviewed\nparent\tacme/fork-parent\tcommit\tmain\t$old\nserver\tacme/server\trelease\t-\tv0.8.0\n"
out="$(watch "$fixtures/watch.tsv")" || fail "nothing moved, yet it exited $?: $out"
[[ -z $out ]] || fail "nothing moved, yet it printed: $out"
grep -qx 'api repos/acme/fork-parent/commits/main --jq .sha' "$fixtures/log" || fail "commit lookup: $(cat "$fixtures/log")"
grep -qx 'api repos/acme/server/releases/latest --jq .tag_name' "$fixtures/log" || fail "release lookup: $(cat "$fixtures/log")"

# moved commit: a compare link from the reviewed sha to the new head.
answer repos/acme/fork-parent/commits/main "$new"
if out="$(watch "$fixtures/watch.tsv")"; then fail "a moved commit exited 0: $out"; fi
grep -qF "| parent | $old | $new | https://github.com/acme/fork-parent/compare/$old...$new |" <<<"$out" ||
  fail "no compare row for the moved commit: $out"
grep -q '| server |' <<<"$out" && fail "the unchanged release got a row: $out"
answer repos/acme/fork-parent/commits/main "$old"

# moved release.
answer repos/acme/server/releases/latest v1.1.0
if out="$(watch "$fixtures/watch.tsv")"; then fail "a moved release exited 0: $out"; fi
grep -qF '| server | v0.8.0 | v1.1.0 | https://github.com/acme/server/compare/v0.8.0...v1.1.0 |' <<<"$out" ||
  fail "no compare row for the moved release: $out"
answer repos/acme/server/releases/latest v0.8.0

# lookup fails (rate limit, renamed repo, a repo with no release): an ERROR row, never "unchanged".
printf 'gh: API rate limit exceeded for installation (HTTP 403)\nsecond line\n' \
  >"$fixtures/answers/repos_acme_fork-parent_commits_main.err"
if out="$(watch "$fixtures/watch.tsv")"; then fail "a failed lookup exited 0: $out"; fi
grep -qF '| parent | ERROR | gh: API rate limit exceeded for installation (HTTP 403) | |' <<<"$out" ||
  fail "no ERROR row with the first stderr line: $out"
grep -q 'second line' <<<"$out" && fail "more than the first stderr line: $out"
rm "$fixtures/answers/repos_acme_fork-parent_commits_main.err"
tsv "norel\tacme/no-releases\trelease\t-\tv1.0.0\n"
if out="$(watch "$fixtures/watch.tsv")"; then fail "an upstream with no release exited 0: $out"; fi
grep -qF '| norel | ERROR | gh: Not Found (HTTP 404) | |' <<<"$out" || fail "no ERROR row for a 404: $out"

# gh exits 0 but answers nothing, or null: an ERROR row, not a move to "".
answer repos/acme/empty/commits/main ''
answer repos/acme/null/releases/latest null
tsv "empty\tacme/empty\tcommit\tmain\t$old\nnull\tacme/null\trelease\t-\tv1\n"
if out="$(watch "$fixtures/watch.tsv")"; then fail "an empty answer exited 0: $out"; fi
grep -q '^| empty | ERROR | ' <<<"$out" || fail "no ERROR row for an empty answer: $out"
grep -q '^| null | ERROR | ' <<<"$out" || fail "no ERROR row for a null answer: $out"

# empty TSV (comments and blank lines only): no output, exit 0, no lookup.
tsv "# nothing watched\n\n"
out="$(watch "$fixtures/watch.tsv")" || fail "an empty watch list exited $?: $out"
[[ -z $out ]] || fail "an empty watch list printed: $out"
[[ ! -s $fixtures/log ]] || fail "an empty watch list called gh: $(cat "$fixtures/log")"

# a 4-column row, an unknown kind and a short reviewed sha: ERROR rows naming the line.
tsv "# header\nfour\tacme/fork-parent\tcommit\tmain\nkind\tacme/fork-parent\ttag\tmain\t$old\nshort\tacme/fork-parent\tcommit\tmain\t1111111\n"
if out="$(watch "$fixtures/watch.tsv")"; then fail "malformed rows exited 0: $out"; fi
grep -qF '| four | ERROR | line 2: want 5 tab-separated columns, got 4 | |' <<<"$out" || fail "4-column row: $out"
grep -qF '| kind | ERROR | line 3: kind tag is neither commit nor release | |' <<<"$out" || fail "unknown kind: $out"
grep -qF '| short | ERROR | line 4: a commit row is reviewed at a full 40-hex sha, not 1111111 | |' <<<"$out" ||
  fail "short sha: $out"

# CRLF endings and a last row with no newline are read like any other row.
tsv "parent\tacme/fork-parent\tcommit\tmain\t$old\r\nserver\tacme/server\trelease\t-\tv0.8.0"
out="$(watch "$fixtures/watch.tsv")" || fail "CRLF or a missing final newline failed: $out"
[[ $(wc -l <"$fixtures/log") == 2 ]] || fail "not every row was looked up: $(cat "$fixtures/log")"

# a missing watch list is an error, not an empty one.
if out="$(watch "$fixtures/absent.tsv" 2>&1)"; then fail "a missing watch list exited 0: $out"; fi

# The checked-in list parses: every row is looked up, and none is malformed.
out="$(watch "$repo_root/.github/upstream-watch.tsv")" || true
rows="$(grep -cv '^[[:space:]]*\(#\|$\)' "$repo_root/.github/upstream-watch.tsv")"
[[ $(wc -l <"$fixtures/log") == "$rows" ]] || fail "want $rows lookups for .github/upstream-watch.tsv, got: $(cat "$fixtures/log")"
grep -q '| ERROR | line ' <<<"$out" && fail ".github/upstream-watch.tsv has a malformed row: $out"

echo "security-scan upstreams test: pass"
