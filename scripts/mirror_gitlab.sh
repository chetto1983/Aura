#!/usr/bin/env bash
# pre-push, last job: once the gates have passed on a push to origin (GitHub), force-push the
# same master to the GitLab copy. --no-verify because the gates just ran on this commit; the
# operator's rule (2026-12-18) is that the copy never runs them a second time.
#
# It runs before GitHub accepts the push, so a push GitHub then refuses leaves GitLab one
# commit ahead until the next push forces it back. The GitLab SSH key lives only in WSL: from
# anywhere else the copy is skipped with a warning, never the push itself.
#
#   bash scripts/mirror_gitlab.sh <remote name>
set -euo pipefail
[ "${1:-}" = origin ] || exit 0
if ! git push --force --no-verify gitlab master:master; then
  echo "mirror-gitlab: the GitLab copy was not updated; from WSL run: git push --force gitlab master:master" >&2
fi
