# Weekly security scan, issue #354: rebuild weekly, fix what a rebuild cannot (2026-12-09)

**Status (2026-12-09):** decisions taken by the operator in chat. Plan:
`docs/superpowers/plans/2026-12-09-weekly-scan-354.md`.

## Intent

The weekly security scan has been red since 2026-11-30 (runs 47864977915, then 48266378160, which
was dispatched on 2026-12-09). Issue #354 asks for each finding to be fixed, or accepted with a
dated reason. The goal is a green Monday run that stays green without a person rebuilding images
by hand.

## What the fresh run measured (2026-12-09, run 48266378160, Trivy 0.76.2)

| Image | Findings | Source |
|---|---|---|
| aura, aura-sandbox, aura-egress, aura-ingest (Debian 12.15) | 10-11 HIGH each | glibc deb12u14, util-linux deb12u3, dbus: fixed upstream after the image's apt layer was built |
| aura, aura-sandbox | 22 and 44 HIGH | node-tar 7.5.22, bundled by npm: 21 advisories fixed only in tar 8.0.0-8.0.2, one in 7.5.24 |
| aura-arcadedb-mcp (Alpine 3.24.4) | 7 HIGH | busybox r31, libcrypto3/libssl3 3.5.9-r0 |
| aura-cloudflared (Debian 13.8) | 3 HIGH | libssl3t64, libc6 in the `cloudflare/cloudflared:2026.12.0` base |
| aura-crm (Debian 13.8) | 171 (2 CRITICAL) | dbus, glibc, linux-libc-dev |
| aura-pim-mcp, whatsapp-mcp (forks, pinned by release) | 2; 432 (9 CRITICAL) | glibc; ffmpeg 7.1.5, openssl 3.5.9, glibc |
| gofer | 21 | Go 1.27.1, x/crypto, x/net, x/text, go-jose, Alpine base |

Upstreams moved: adjutant (pim), whatsmeow, gofer, relaticle v3.15.1, and llama.cpp v0.8.0 → v1.1.1.

**The structural cause.** Aura's `:edge` images refresh their package layer once per ISO week
(`APT_WEEK`), and only on a push that changes code. The scan runs on Monday at 04:41 UTC and so
reads images built the week before. Any Debian or Alpine fix published since then shows as red.
Two rebuilds that ran during the week did not help, because the same week's apt layer stayed cached.

**npm.** npm 11.21.1, 11.21.3 and 12.2.3 (the newest) all bundle tar 7.5.22. This was measured by
unpacking each tarball. No npm release ships tar 8.

## Decisions (operator, 2026-12-09)

1. **Rebuild every Monday before the scan.** `publish-aura-edge.yml` and `publish-arcadedb-mcp.yml`
   get a cron. The appliance's updater then restarts aura once a week even when no code changed.
   The operator accepted that cost.
2. **node-tar: override, then measure.** npm's bundled tar is replaced with tar 8.x in the aura and
   sandbox images. If npm breaks, the findings are accepted in `.trivyignore.yaml` with a 90-day
   expiry instead.
3. **Gofer goes to its owner.** aura-16 took the image (aura.6), its pin and the `gofer-upstream` row.
4. **llama.cpp v1.1.1 is moved in this round**, not just acknowledged.
5. **Relaticle and aura-crm go to the CRM session** (aura-0e, by agreement on 2026-12-09), because
   it is editing `docker/aura-crm/**` for #355 and #356.

## Approaches considered

- **Scan timing.** Running the scan later than the builds was rejected: the images still age a
  week between pushes. A weekly rebuild was chosen over a daily one: one restart a week, and the
  scan's own week matches the apt week.
- **node-tar.**
  - Waiting for npm was rejected: there is no date.
  - Dropping npm from the aura image was rejected: the skills installer, JS snippets and
    npm-prepared MCP servers need it (`docker/aura/Dockerfile`).
  - An override is the smallest change. It is safe only if npm's use of tar survives the major:
    to be measured.
- **Forks.** A fork image changes only by a release, so the Monday cron cannot reach it. Each fork
  gets a release now. A recurring rebuild for the forks is out of scope (see "Left open").

## What already contains the harm (threat before defence)

- **The OS packages.** These are memory-safety and DoS issues in libraries aura's processes load.
  Nothing contains them but the fix.
- **node-tar.** npm extracts package tarballs. A malicious package already runs its install
  scripts, so a tar escape adds little for npm itself. But `npx skills add` and MCP preparation
  install what the model names, and the fix exists in tar 8. That is why the override is tried
  before an accept.

## LibreChat / Hermes

Not applicable: neither ships container images scanned like this. LibreChat's Dockerfile installs
npm from its Node base with no tar override. Nothing to take.

## Left open (not this round)

- **The forks.** pim-mcp and whatsapp-mcp still age between releases. The next Debian fix turns
  them red again until a release.
- **aura-cloudflared.** Its base is `cloudflare/cloudflared`, which cannot be upgraded in place. A
  fix needs an upstream release, or an accept if the newest release still carries the packages.
