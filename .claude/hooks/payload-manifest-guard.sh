#!/usr/bin/env bash
# PreToolUse guard (Bash and PowerShell tools): refuses a `git push` while HEAD carries a
# payload file whose bytes differ from HEAD's scripts/payload_manifest.txt.
#
# Why a Claude hook when lefthook's pre-push already runs payload_manifest_gate.sh: the
# lefthook gate only runs on the WSL push recipe and answers after the push started; this
# one answers before the command runs, from any shell. Forgotten on 2026-12-09 (Relaticle
# 3.15.1 bump, compose.yaml edited, manifest not regenerated).
#
# It reads HEAD, not the working tree: what is pushed is HEAD, and a peer's uncommitted
# compose.yaml must not block an unrelated push. It covers the forgotten-regeneration case
# only; a payload file newly added to install.sh is still the full gate's (lefthook, CI).
set -uo pipefail

command="$(jq -r '.tool_input.command // empty')"
if ! grep -Eq '(^|[^[:alnum:]_-])git([[:space:]]+-[^[:space:]]+([[:space:]]+[^-[:space:]][^[:space:]]*)?)*[[:space:]]+push([[:space:]]|$)' <<< "$command"; then
  exit 0
fi

repo_root="$(git -C "${CLAUDE_PROJECT_DIR:-.}" rev-parse --show-toplevel 2>/dev/null)" || exit 0
manifest="$(git -C "$repo_root" show HEAD:scripts/payload_manifest.txt 2>/dev/null)" || exit 0

stale=""
while read -r want rel; do
  if [ -z "$rel" ]; then continue; fi
  have="$(git -C "$repo_root" show "HEAD:$rel" 2>/dev/null | sha256sum | cut -d' ' -f1)"
  if [ "$have" != "$want" ]; then stale="$stale $rel"; fi
done <<< "$manifest"

if [ -z "$stale" ]; then exit 0; fi

cat >&2 <<EOF
BLOCKED: HEAD changes payload files without regenerating scripts/payload_manifest.txt:$stale
Fix: in WSL run 'make payload-manifest' (it refuses dirty payload files: commit them first),
then commit scripts/payload_manifest.txt, then push again.
EOF
exit 2
