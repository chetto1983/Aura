# Installations update from releases only

Operator, 2026-12-31: "gli aggiornamenti saranno solo più di release, non più edge", done before the week of real use, because
that week needs a version that stands still. **Status: written, waiting for the operator's approval.** Nothing here is built.

Facts read in the repository on 2026-12-31 at `1949d4fba`; "to measure" marks what the first task must prove on a real host.

## What a person gets

- An installation changes only when a version comes out, and the notice says which one ("È pronta la versione 1.4") with what
  is new, instead of a commit's short hash.
- Nothing else changes: the same dialog, "Aggiorna subito" or tonight, the same rules for who may press it.
- An installation on `edge` today moves over by itself, with its next update.

## How it is today

- `aura-image-update.timer` pulls the images named in `.env` every five minutes and compares image ids. It has no idea of a version.
  The files of an installation (compose, updater, Caddyfile) travel inside the `aura` image, so the two always move together.
- The installer names `:edge` for Aura's own eight images, and installs the timer only for `:edge`.
- `release.yml` publishes **one** of the eight, `aura:vX.Y.Z`. An installation asked for a tag would not start: the other seven have
  no such tag.
- The last release is v1.2.0 (2026-10-25). Every `edge` installation is far ahead of it, and an older Aura refuses a newer
  database: v1.2.0 must never be offered to anybody.

## Approaches

| | How | For | Against |
|---|---|---|---|
| **A. A tag that moves with each release** (chosen) | A release publishes the eight images as `vX.Y.Z` and then moves the tag `release` on them, `aura` last. Installations follow `:release` as they follow `:edge` now | The updater keeps its logic; no version to compare, no request to GitHub | One more moving tag. A re-run of an old release must not move it back |
| B. The updater asks GitHub for the last release | It writes the exact `vX.Y.Z` in `.env` | Everything is explicit, an installation can stay on a version | New code on every host: the question, its failures, GitHub's 60 requests an hour, the order of eight images |
| C. Promote the images a push already built | A release only adds tags to `master-<sha>` | Minutes instead of about an hour; the very bytes that were tried | A commit may have no image of its own (pushes of documents only, builds skipped by the next one), so it must build anyway |

C can be added to A later, as a shortcut for the images that exist.

**LibreChat** (`1587bdc62`) has no notice at all: whoever runs it launches an update script. **Hermes** (`19c95cd160`) has channels, and
its `stable` follows GitHub's last release, says so in the terminal and refuses a step back its data would not survive. Taken from Hermes: releases
as the default, and the refusal to go back. Left: several channels to choose from. **Muse** runs on its maker's servers and has no
such thing to show.

## Design

### A release holds the whole of Aura

- `release.yml` publishes `aura`, `aura-caddy`, `aura-ingest`, `aura-crm`, `aura-sandbox`, `aura-egress`, `aura-cloudflared` and
  `aura-arcadedb-mcp` as `vX.Y.Z`, from the tagged commit.
- Only when all eight are there, and only for the highest version that is not a pre-release, it moves `release` on each, `aura` last.
- The images carry their version in the standard label `org.opencontainers.image.version`, which `aura version` and the dialog show.
- The gates before a tag stay as they are: green checks on that commit, production readiness, a section in the CHANGELOG.

### An installation follows it

- The installer's default is `release`, with the files of the same release. Installing a precise `vX.Y.Z` stays possible and never
  updates by itself, as today.
- The updater repoints Aura's own `:edge` names in `.env` to `:release`, once, and only when all eight new images are already on the
  host: never half of them. A name written by hand is left alone.
- **It never goes back.** The image says which database it knows (the number of its last migration, in a label). If the host's
  database is newer, the update is not offered and the log says why. Measured on 2026-12-19: otherwise the migration stops with an error and
  the cockpit answers 502, with no way back but the database's copy.
- The status the cockpit reads gains the version and the CHANGELOG's text for it.

### `edge` after the move

- Order: one last `edge` carries the updater that makes the move, and waits until all eight `release` images are on the host. Then
  `edge` is frozen. Then the release is cut **at that commit or after it**. The other way round, the last `edge` would be newer than
  the release and moving over would be a step back, which the database's number does not show when no migration is new.
- The frozen `edge` stays published: a host switched off for weeks finds it and moves over, and so does an installer already in
  people's hands.
- After that `publish-aura-edge.yml` no longer runs on a push. Its build cache, which the checks and the release read, needs another
  writer: to settle in the plan by measuring what a cold build costs.
- The weekly vulnerability scan reads `release`, what people run. Today the Monday rebuild also carries the system's fixes to
  everybody; afterwards a fix needs a release, so a scan that finds a serious one with a fix available calls for a patch release.

### The lab VM

It follows `release` like any other. `scripts/lab_vm_deploy.sh` puts the work in progress there, as it does now, and nothing
replaces it until the next release, except a restart of the machine, which can wipe a lab image as it does today. It is also the host where each release is taken first.

## The operator's to decide

1. **Who says "release".** Proposed: Claude prepares it (CHANGELOG, checks, readiness) and tags it on the operator's word.
2. **The number of the first one.** Proposed: v1.3.0. The CHANGELOG has had a `v1.3.0 — 2026-12-07` section never published, which would be completed
   with what came after it.

## Acceptance

1. A clean host installed with the default command comes up on `release`, eight images of the same version.
2. A host on today's `edge` receives the last `edge`, moves over by itself, and its data is all there.
3. A push to master changes nothing on either of them.
4. A second release is offered with its number and its news, in Italian and in English, and is applied from the dialog.
5. A host whose database is newer than the release is not offered it.
6. An update interrupted half way ends well at the next round.

## Not proven, and risks

- That a host with a `vX.Y.Z` name fails to start today is read from the files, not seen.
- How many installations exist, and whether one still takes images from GitLab.
- Most images exist for amd64 only, as today.
- A fix reaches people after the checks, the readiness run and about an hour of build, not within minutes of a push.
- No way back from an update, as today, other than the database's copy.
