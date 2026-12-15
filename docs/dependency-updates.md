# Dependency updates: what watches each pin

Every version Aura pins is watched by one of three things: a Dependabot entry
(`.github/dependabot.yml`), the upstream job of the weekly security scan
(`.github/upstream-watch.tsv`, `scripts/security_scan/upstreams.sh`), or the manual checklist
below, read at each release cut. Design:
[2026-11-30-sidecar-update-tracking](superpowers/specs/2026-11-30-sidecar-update-tracking-design.md).

A pin in none of the three goes stale in silence. SearXNG did, from 2026-10-24 to 2026-11-29.

## Watchers

| Pin | Where | Watched by |
|---|---|---|
| Go modules | `go.mod` | Dependabot `gomod` |
| Web and installer npm packages | `web/`, `packages/create-aura/` | Dependabot `npm` |
| aura-ingest and box Python packages | `docker/aura-ingest/requirements.txt`, `docker/aura-sandbox/requirements.txt` | Dependabot `pip` |
| GitHub Actions | `.github/workflows/` | Dependabot `github-actions` |
| Dockerfile bases, uv included (a named `FROM … AS uv` stage) | `docker/{aura,aura-sandbox,aura-egress,aura-ingest,arcadedb-mcp,caddy,cloudflared}` | Dependabot `docker`, majors ignored |
| SearXNG (`latest@sha256`), Postgres (`N.N-alpine@sha256`, minors), ArcadeDB, Garage (minors), kokoro, docker-socket-proxy, Prometheus, Tempo, Grafana, aura-stt | `compose.yaml` | Dependabot `docker-compose`, one PR each |
| llama.cpp server builds | compose files, `.github/compose.ci-cache.yaml`, `ci.yml` | scan row `llama.cpp` |
| aura-pim-mcp | `compose.yaml` (fork commit sha), `ci.yml`, `scripts/{mcp_live_integration,pim_mail_e2e,pim_tls_mail_up}.sh`, `.claude/skills/aura-model-in-the-loop/pim_up.sh`, `docker/aura/PROVENANCE.md`: `TestThePIMImageIsPinnedEverywhere` names the scripts | scan row `pim-upstream` (the fork's parent); the fork's own Dependabot for its dependencies |
| whatsapp-mcp | `compose.yaml` (fork release `X.Y.Z@sha256`), `ci.yml`, `scripts/mcp_live_integration.sh` | Dependabot `docker-compose`, which moves compose alone: `TestTheWhatsAppImageIsPinnedEverywhere` names the other two files; scan rows `whatsapp-upstream` and `whatsmeow` |
| Postgres majors | `compose.yaml` | by hand: a major is a `pg_upgrade` of the volume |
| Garage majors | `compose.yaml`, `docker/aura/Dockerfile` | by hand: a major can need a layout or metadata migration, and both files move together |
| Craft web build base | `docker/aura-craft-web` | by hand, when the Craft image is republished (`TestCraftWebImagePinMatchesItsInputs`) |
| The rest | see the checklist | release cut |

Three Dependabot PRs need more than compose moved, and a test says which. A `dependabot/*` branch
is never pushed to: close the PR and move compose.yaml and the other files in one commit on master
(CLAUDE.md, the Dependabot rule).
- **Garage:** `FROM dxflrs/garage:… AS garagebin` in `docker/aura/Dockerfile`
  (`TestGarageBootstrapCLIMatchesTheServerPin`).
- **WhatsApp:** the pin in `.github/workflows/ci.yml` (two jobs) and
  `scripts/mcp_live_integration.sh` (`TestTheWhatsAppImageIsPinnedEverywhere`).
- **A SearXNG digest PR:** re-check `searxng/settings.yml` against the new image.

## Manual checklist, at each release cut

For each row, look up the newest release, and move the pin in every file listed when it is behind.

| Tool | Pin | Files | Newest |
|---|---|---|---|
| npm | 11.21.1 | `docker/aura/Dockerfile`, `docker/aura-sandbox/Dockerfile` | `npm view npm version`; when its bundled tar is 8.0.2 or later, drop the node-tar entries in `.trivyignore.yaml` |
| NodeSource | `setup_24.x` | both Dockerfiles above | the Node LTS line |
| pnpm | 12.15.0 | `docker/aura-sandbox/Dockerfile` | `npm view pnpm version`; check the tar it bundles against the node-tar entries in `.trivyignore.yaml`, which were measured on npm only |
| parcel (+ `@parcel/config-default`, `parcel-resolver-tspaths`, `html-inline`) | 2.16.4 | `docker/aura-sandbox/Dockerfile` | `npm view parcel version` |
| agent-browser | 0.45.1, main tarball, per-arch `@agent-browser/cli-linux-<arch>-gnu` tarball and binary sha256 | `docker/aura-sandbox/Dockerfile` | `npm view agent-browser version` |
| landrun | v0.1.17 | `docker/aura-sandbox/Dockerfile` (twice) | `gh api repos/zouuup/landrun/releases/latest` |
| golangci-lint | v2.14.0 | `Makefile`, `.github/workflows/ci.yml`, `.gitlab-ci.yml` | `gh api repos/golangci/golangci-lint/releases/latest` |
| sqlc | v1.31.1 | `Makefile`, `.github/workflows/ci.yml` | `gh api repos/sqlc-dev/sqlc/releases/latest` |
| govulncheck | v1.6.0 | `Makefile`, `.github/workflows/{ci,production-readiness,security-scan}.yml`, `.gitlab-ci.yml` | `go list -m -versions golang.org/x/vuln` |
| Go directive | 1.27.4 | `go.mod`, `.gitlab-ci.yml` (`golang:1.27.4-bookworm`) | go.dev/dl |
| Trivy | `aquasec/trivy` digest | `.github/workflows/security-scan.yml` `TRIVY_IMAGE` | the signature check in that file's comment |

## Moving llama.cpp

The scan's `llama.cpp` row goes red when `releases/latest` moves past the reviewed tag. The
`bNNNN` builds are prereleases, which that endpoint skips.

1. Pick the release, and check that GHCR has its `server-vX.Y.Z`, `server-cuda-vX.Y.Z` and
   `server-vulkan-vX.Y.Z` images. Upstream does not publish them for every release. An anonymous
   manifest lookup on 2026-12-09 found them for v0.5.0, v1.1.0 and v1.1.1, and none for v0.6.0
   through v1.0.0. The pin is the release tag with its index digest:
   `docker buildx imagetools inspect ghcr.io/ggml-org/llama.cpp:<tag>` prints the `Digest:` to
   pin as `<tag>@sha256:<digest>`. If a release has no such image, its `bNNNN` build is the
   fallback, and `TestThirdPartyImagesArePinnedWhereTheUpdaterDeliversThem` has to accept that
   shape again.
2. Measure before moving anything (method: `docs/superpowers/verification/2026-12-09-weekly-scan-354.md`,
   Task 5). Compare the old and new builds on CPU and on CUDA, with the live sidecar's GGUF and
   arguments. The gate is prd.md §17, 2026-12-09:
   - CPU: cosine minimum ≥ 0.9995, top-1 100%, recall unchanged;
   - CUDA: cosine median ≥ 0.9996, top-1 100%;
   - the API, unchanged on both builds:
     - tokenization of the 146 inputs;
     - the `/v1/models` fields `AttestLocal` keys on (`data[0].id`, `n_embd`, `n_params`,
       `size`, `ftype`);
     - the `/props` key diff;
     - the oversize input's status and error;
     - a `/v1/systemone` answer that `decide`'s decoder parses.

   Below the gate, stop: a re-embed sweep is the operator's decision.
3. Move every reference, the CUDA, Vulkan and CPU variants alike:
   - `compose.yaml` (4), `compose.cpu.yaml` (2), `compose.vulkan.yaml` (2),
     `.github/compose.ci-cache.yaml` (2);
   - `.github/workflows/ci.yml` (7);
   - the `internal/decide/decide.go` header, which cites the server README of the release.

   `TestThirdPartyImagesArePinnedWhereTheUpdaterDeliversThem` fails while any compose or ci.yml
   reference names another version or digest of the same variant, sits on another file's
   variant, or shares its digest with another variant. No test reads the `decide.go` header.
4. Commit, then `make payload-manifest` and commit the manifest.
5. Bump the row's `reviewed` in `.github/upstream-watch.tsv` to the release tag.

A reviewed move that is not taken (a major with a breaking change, say) is acknowledged the
same way: bump `reviewed` in a commit that says why.

## The forks

`chetto1983/aura-pim-mcp` and `chetto1983/whatsapp-mcp` carry their own
`.github/dependabot.yml`. On a fork, GitHub runs version updates only after the owner turns
them on in the fork's settings: that switch is the operator's, and was turned on for both on
2026-11-30. An upstream commit reaches a fork only by a reviewed merge, which is what the scan's
`pim-upstream`, `whatsapp-upstream` and `whatsmeow` rows ask for; after the review, bump the row.
