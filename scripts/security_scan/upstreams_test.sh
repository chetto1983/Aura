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
# A fake curl for the registries: logs `curl <url>` and answers from the same directory, keyed by
# the URL with every / ? = and : as _. It drains stdin like the fake gh.
cat >"$fixtures/bin/curl" <<'SH'
#!/usr/bin/env bash
cat >/dev/null
url=${!#}
printf 'curl %s\n' "$url" >>"$FAKE_GH_LOG"
key="$FAKE_GH_ANSWERS/$(tr '/?=:' '____' <<<"$url")"
if [[ -f $key.err ]]; then cat "$key.err" >&2; exit 22; fi
if [[ -f $key ]]; then cat "$key"; exit 0; fi
echo "curl: (22) The requested URL returned error: 404" >&2
exit 22
SH
chmod +x "$fixtures/bin/gh" "$fixtures/bin/curl"

answer() { printf '%s\n' "$2" >"$fixtures/answers/${1//\//_}"; }
url_key() { printf '%s/%s' "$fixtures/answers" "$(tr '/?=:' '____' <<<"$1")"; }
answer_url() { printf '%s\n' "$2" >"$(url_key "$1")"; }
watch() { : >"$fixtures/log"
  PATH="$fixtures/bin:$PATH" FAKE_GH_LOG="$fixtures/log" FAKE_GH_ANSWERS="$fixtures/answers" \
    bash "$here/upstreams.sh" "$1"; }
tsv() { printf '%b' "$1" >"$fixtures/watch.tsv"; }

old=1111111111111111111111111111111111111111
new=2222222222222222222222222222222222222222
answer repos/acme/fork-parent/commits/main "$old"
answer repos/acme/server/releases/latest v0.8.0

# unchanged: no output, exit 0, and each lookup asks for the field it compares.
tsv "# name\trepo\tkind\tref\treviewed\tfiles\tdeclined\nparent\tacme/fork-parent\tcommit\tmain\t$old\t-\t-\nserver\tacme/server\trelease\t-\tv0.8.0\tMakefile\t-\n"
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

# declined: a move reviewed and not taken stays quiet while upstream stays on it, and turns red,
# naming both versions, when upstream moves past it.
cp "$fixtures/watch.tsv" "$fixtures/watch.orig"
answer repos/acme/server/releases/latest v1.1.0
tsv "server\tacme/server\trelease\t-\tv0.8.0\tMakefile\tv1.1.0\n"
out="$(watch "$fixtures/watch.tsv")" || fail "a declined release exited $?: $out"
[[ -z $out ]] || fail "a declined release printed: $out"
answer repos/acme/server/releases/latest v1.2.0
if out="$(watch "$fixtures/watch.tsv")"; then fail "a move past the declined release exited 0: $out"; fi
grep -qF '| server | v0.8.0, declined v1.1.0 | v1.2.0 | https://github.com/acme/server/compare/v0.8.0...v1.2.0 |' <<<"$out" ||
  fail "no row for a move past the declined release: $out"
answer repos/acme/server/releases/latest v0.8.0
mv "$fixtures/watch.orig" "$fixtures/watch.tsv"

# lookup fails (rate limit, renamed repo, a repo with no release): an ERROR row, never "unchanged".
printf 'gh: API rate limit exceeded for installation (HTTP 403)\nsecond line\n' \
  >"$fixtures/answers/repos_acme_fork-parent_commits_main.err"
if out="$(watch "$fixtures/watch.tsv")"; then fail "a failed lookup exited 0: $out"; fi
grep -qF '| parent | ERROR | gh: API rate limit exceeded for installation (HTTP 403) | |' <<<"$out" ||
  fail "no ERROR row with the first stderr line: $out"
grep -q 'second line' <<<"$out" && fail "more than the first stderr line: $out"
rm "$fixtures/answers/repos_acme_fork-parent_commits_main.err"
tsv "norel\tacme/no-releases\trelease\t-\tv1.0.0\t-\t-\n"
if out="$(watch "$fixtures/watch.tsv")"; then fail "an upstream with no release exited 0: $out"; fi
grep -qF '| norel | ERROR | gh: Not Found (HTTP 404) | |' <<<"$out" || fail "no ERROR row for a 404: $out"

# gh exits 0 but answers nothing, or null: an ERROR row, not a move to "".
answer repos/acme/empty/commits/main ''
answer repos/acme/null/releases/latest null
tsv "empty\tacme/empty\tcommit\tmain\t$old\t-\t-\nnull\tacme/null\trelease\t-\tv1\t-\t-\n"
if out="$(watch "$fixtures/watch.tsv")"; then fail "an empty answer exited 0: $out"; fi
grep -q '^| empty | ERROR | ' <<<"$out" || fail "no ERROR row for an empty answer: $out"
grep -q '^| null | ERROR | ' <<<"$out" || fail "no ERROR row for a null answer: $out"

# the registries: npm's latest dist-tag, PyPI's latest release, the Go proxy's @latest and the
# newest Go release, each compared with the reviewed version; a pinned row is never looked up.
answer_url https://registry.npmjs.org/tool/latest '{"name":"tool","version":"1.2.3"}'
answer_url https://pypi.org/pypi/linter/json '{"info":{"version":"0.5.0"}}'
answer_url https://proxy.golang.org/example.com/cli/@latest '{"Version":"v0.9.0","Time":"2026-12-01T00:00:00Z"}'
answer_url 'https://go.dev/dl/?mode=json' '[{"version":"go1.30.2","stable":true},{"version":"go1.29.9","stable":true}]'
tsv "npm\ttool\tnpm\t-\t1.2.3\t-\t-\npypi\tlinter\tpypi\t-\t0.5.0\t-\t-\ngo\texample.com/cli\tgo\t-\tv0.9.0\t-\t-\ngolang\tgolang/go\tgolang\t-\t1.30.2\t-\t-\nheld\tacme/held\tpinned\t-\t0.1.0\tMakefile\t-\n"
out="$(watch "$fixtures/watch.tsv")" || fail "no registry row moved, yet it exited $?: $out"
[[ -z $out ]] || fail "no registry row moved, yet it printed: $out"
grep -qx 'curl https://registry.npmjs.org/tool/latest' "$fixtures/log" || fail "npm lookup: $(cat "$fixtures/log")"
grep -qx 'curl https://pypi.org/pypi/linter/json' "$fixtures/log" || fail "pypi lookup: $(cat "$fixtures/log")"
grep -qx 'curl https://proxy.golang.org/example.com/cli/@latest' "$fixtures/log" || fail "go lookup: $(cat "$fixtures/log")"
grep -qxF 'curl https://go.dev/dl/?mode=json' "$fixtures/log" || fail "golang lookup: $(cat "$fixtures/log")"
grep -q 'held' "$fixtures/log" && fail "a pinned row was looked up: $(cat "$fixtures/log")"
[[ $(wc -l <"$fixtures/log") == 4 ]] || fail "want 4 lookups: $(cat "$fixtures/log")"
answer_url https://registry.npmjs.org/tool/latest '{"name":"tool","version":"2.0.0"}'
answer_url https://pypi.org/pypi/linter/json '{"info":{"version":"0.6.1"}}'
answer_url https://proxy.golang.org/example.com/cli/@latest '{"Version":"v1.0.0"}'
answer_url 'https://go.dev/dl/?mode=json' '[{"version":"go1.30.3","stable":true}]'
if out="$(watch "$fixtures/watch.tsv")"; then fail "moved registry rows exited 0: $out"; fi
grep -qF '| npm | 1.2.3 | 2.0.0 | https://www.npmjs.com/package/tool?activeTab=versions |' <<<"$out" || fail "npm row: $out"
grep -qF '| pypi | 0.5.0 | 0.6.1 | https://pypi.org/project/linter/#history |' <<<"$out" || fail "pypi row: $out"
grep -qF '| go | v0.9.0 | v1.0.0 | https://pkg.go.dev/example.com/cli?tab=versions |' <<<"$out" || fail "go row: $out"
grep -qF '| golang | 1.30.2 | 1.30.3 | https://go.dev/doc/devel/release |' <<<"$out" || fail "golang row: $out"
grep -q '| held |' <<<"$out" && fail "a pinned row got a row: $out"

# a registry that fails, answers no version, or answers what jq cannot read: an ERROR row.
printf 'curl: (6) Could not resolve host: registry.npmjs.org\n' >"$(url_key https://registry.npmjs.org/tool/latest).err"
answer_url https://pypi.org/pypi/linter/json '{"info":{}}'
answer_url https://proxy.golang.org/example.com/cli/@latest 'not json'
if out="$(watch "$fixtures/watch.tsv")"; then fail "failed registry lookups exited 0: $out"; fi
grep -qF '| npm | ERROR | curl: (6) Could not resolve host: registry.npmjs.org | |' <<<"$out" || fail "curl failure: $out"
grep -qF '| pypi | ERROR | the pypi lookup of linter answered nothing | |' <<<"$out" || fail "no version: $out"
grep -q '^| go | ERROR | ' <<<"$out" || fail "an answer jq cannot read: $out"

# empty TSV (comments and blank lines only): no output, exit 0, no lookup.
tsv "# nothing watched\n\n"
out="$(watch "$fixtures/watch.tsv")" || fail "an empty watch list exited $?: $out"
[[ -z $out ]] || fail "an empty watch list printed: $out"
[[ ! -s $fixtures/log ]] || fail "an empty watch list called gh: $(cat "$fixtures/log")"

# a 6-column row (the list before `declined`), an unknown kind and a short reviewed sha: ERROR rows
# naming the line.
tsv "# header\nsix\tacme/fork-parent\tcommit\tmain\t$old\t-\nkind\tacme/fork-parent\ttag\tmain\t$old\t-\t-\nshort\tacme/fork-parent\tcommit\tmain\t1111111\t-\t-\n"
if out="$(watch "$fixtures/watch.tsv")"; then fail "malformed rows exited 0: $out"; fi
grep -qF '| six | ERROR | line 2: want 7 tab-separated columns, got 6 | |' <<<"$out" || fail "6-column row: $out"
grep -qF '| kind | ERROR | line 3: kind tag is not commit, release, npm, pypi, go, golang or pinned | |' <<<"$out" ||
  fail "unknown kind: $out"
grep -qF '| short | ERROR | line 4: a commit row is reviewed at a full 40-hex sha, not 1111111 | |' <<<"$out" ||
  fail "short sha: $out"

# CRLF endings and a last row with no newline are read like any other row.
tsv "parent\tacme/fork-parent\tcommit\tmain\t$old\t-\t-\r\nserver\tacme/server\trelease\t-\tv0.8.0\tMakefile\t-"
out="$(watch "$fixtures/watch.tsv")" || fail "CRLF or a missing final newline failed: $out"
[[ $(wc -l <"$fixtures/log") == 2 ]] || fail "not every row was looked up: $(cat "$fixtures/log")"

# a missing watch list is an error, not an empty one.
if out="$(watch "$fixtures/absent.tsv" 2>&1)"; then fail "a missing watch list exited 0: $out"; fi

# The checked-in list parses: every row but a pinned one is looked up, and none is malformed.
out="$(watch "$repo_root/.github/upstream-watch.tsv")" || true
rows="$(grep -v '^[[:space:]]*\(#\|$\)' "$repo_root/.github/upstream-watch.tsv" | awk -F'\t' '$3 != "pinned"' | wc -l)"
[[ $(wc -l <"$fixtures/log") == "$rows" ]] || fail "want $rows lookups for .github/upstream-watch.tsv, got: $(cat "$fixtures/log")"
grep -q '| ERROR | line ' <<<"$out" && fail ".github/upstream-watch.tsv has a malformed row: $out"

echo "security-scan upstreams test: pass"
