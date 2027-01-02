#!/usr/bin/env bash
# Prints the content hash of the aura-tts image's inputs: the tag publish-aura-tts.yml pushes.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
git ls-files -z docker/aura-tts services/tts ':!services/tts/tests' | LC_ALL=C sort -z |
  xargs -0 sha256sum | sha256sum | cut -c1-16
