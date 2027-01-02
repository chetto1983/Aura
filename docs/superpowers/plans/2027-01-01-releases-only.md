# Installations update from releases only — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** an installation changes only when a version comes out, and its notice says which one and what is new in a person's words.

**Architecture:** a release publishes the eight images under its number and then moves the tag `release`, `aura` last. The host's updater already knows how to repoint `.env` at images it holds (`deploy/aura-image-home.sh`, the registry move of October): the same code moves `:edge` to `:release`. The version and its news travel in the `aura` image, and the updater hands them to the cockpit through the status it already writes.

**Tech Stack:** GitHub Actions with Buildx and GoReleaser, bash and systemd on the host, Go (`internal/hostupdate`, `internal/agui`), React 19 for the dialog.

**Spec:** `docs/superpowers/specs/2026-12-31-releases-only-design.md`, approved by the operator on 2027-01-01.

## Global Constraints

- **The eight images:** `aura`, `aura-caddy`, `aura-ingest`, `aura-crm`, `aura-sandbox`, `aura-egress`, `aura-cloudflared`, `aura-arcadedb-mcp`.
- **`release` moves only** for the highest version that is not a pre-release, only when all eight `vX.Y.Z` exist, and on `aura` last.
- **Never half a move:** a host goes from `:edge` to `:release` with all its keys at once, and only with the eight images already on it. A name written by hand is left alone.
- **v1.2.0 is never offered or installed by default.** It is GitHub's latest release until v1.3.0 is out.
- **Nobody is stranded:** a host that cannot move says why in the cockpit.
- **Tags and releases are public and cannot be taken back quietly:** Claude prepares, the operator says "release", pre-releases included.
- `deploy/aura-image-update.sh` is at its 600-line limit: new code goes in the libraries it sources. Those also run under an older updater until the next install (header of `aura-update-consent.sh`): every new name has a default there or is asked for with `declare -F`.
- A change to a payload file regenerates the manifest, and the three strict stub tests of the updater (`aura_image_update_test.sh`, `aura_update_consent_test.sh`, `aura_image_home_test.sh`) change with it.
- **Checks:** the bash tests in WSL, Go targeted by `-run` with `-race`, web tests from Windows on the touched files. Lab VM after each task that reaches a host.
- **Push:** once at the end of Task 4, then Task 5's order. **Models:** `opus` for Tasks 1, 2 and 4, their reviews and the final review; `sonnet` for Task 3.

## Review Focus

1. **A host off for weeks wakes on a frozen `edge`:** it takes the last `edge`, then moves over, with no hand on it. Task 2.
2. **A host short of disk:** it keeps running, and the cockpit says how much room is missing. Today it would only be written in the log. Task 2.
3. **The release fails at the sixth image:** `release` has not moved, a re-run ends it, and no host saw anything. Task 1.
4. **A restart of the machine in the middle of the move:** `compose up` at boot finds names that are all old or all new. Task 2.
5. **A version with no news written, or a text with markup:** the tag is refused before the build; the dialog shows text, never HTML. Tasks 1 and 3.

## Decisions taken while writing this plan

- **The news are not the CHANGELOG** (the spec said so). Its v1.3.0 section is 218 lines about 1,980 commits. A release has `docs/releases/vX.Y.Z.it.md` and `.en.md`, at most 12 lines each, for the person who presses "Aggiorna". The CHANGELOG stays the text of the GitHub release.
- **The guard against going back compares two labels,** the last migration known to the running image and to the offered one (`dev.aura.schema`). No question to the database: a host that is ready runs on the schema of its own image. An image without the label counts as 0 and never blocks. What it does not cover: a restart of the machine pulls whatever `release` names, as today. `release` never moves back, so only a host with a hand-made build can meet it.
- **One build for both channels:** the steps of `publish-aura-edge.yml` become a workflow called with a tag. The release calls it for seven images, GoReleaser keeps building `aura` for amd64 and arm64, and `publish-arcadedb-mcp.yml` joins them.
- **The layer cache gets its writer where the image is already built:** the CI job that builds `aura` on every push writes `buildcache` on master. The other seven are written by a weekly run with no tag. Checked by timing in Task 4.
- **The installer finds the version through GitHub's redirect** of `/releases/latest`, not its API, which allows 60 questions an hour. Below v1.3.0 it stays on `edge`; that branch is deleted after the cut.
- **Muse, LibreChat, Hermes:** in the spec. No new screen is drawn: two lines of a dialog that exists change.

## File structure

- New: `.github/workflows/publish-images.yml` (called), `scripts/release_channel.py` (may this tag move `release`?) with its test, `deploy/aura-channel.sh` (the move and the guard, sourced by `aura-image-home.sh`), `docs/releases/`.
- Changed: `release.yml`, `.goreleaser.yaml`, `publish-aura-edge.yml`, `publish-arcadedb-mcp.yml`, `ci.yml` (cache), `security-scan.yml`, `docker/aura/Dockerfile`, `deploy/aura-image-home.sh`, `deploy/aura-update-consent.sh`, `scripts/install.sh`, `scripts/install_env.sh`, `packages/create-aura`, `internal/hostupdate/status.go`, `internal/agui/system_update_api.go`, `web/src/update/*`, `web/src/health/*`, `web/src/shell/RuntimeStatusChip.tsx`.

---

### Task 1: A release holds the whole of Aura

**Interfaces, produces:** images `vX.Y.Z` with the labels `org.opencontainers.image.version`, `.revision` and, on `aura`, `dev.aura.schema=<last migration number>`; the files `/usr/share/aura/release/{it,en}.md` in `aura`; `release_channel.py --tag vX.Y.Z --tags-from <file>` exits 0 when the tag may move `release`, 3 when it may not, 1 on a fault.

- [ ] **Step 1: Failing tests.** `release_channel_test.py`: the highest stable version moves it; `v1.3.0-rc1` does not; `v1.3.1` published after `v1.4.0` does not; a re-run of the highest does; `v1.10.0` is above `v1.9.0`; a malformed tag is a fault. `distribution_artifacts_test.go`: the release builds or copies each of the eight, moves `aura` last, and moves nothing before every image exists; the schema label equals the last file of `internal/db/migrations`; a tag with no news in either language, or more than 12 lines, fails the gate before any build.
- [ ] **Step 2: Implement.** Steps of the edge workflow into the called one; `release.yml` runs gate, GoReleaser, the seven, then the move. The release job's own gates stay as they are.
- [ ] **Step 3: Prove it without a public tag.** Run the called workflow by hand from a branch with the tag `rehearsal-<sha>`, and the move's job on the tag `rehearsal`. Expected: eight images with equal revision, `release` still absent, `edge` untouched. Write down the times, cold and warm. Delete the rehearsal tags after Task 2.
- [ ] **Step 4: Commit** "Publish the whole of Aura with each release".

### Task 2: An installation follows releases

**Interfaces, consumes:** the labels of Task 1. **Produces**, in `deploy/aura-channel.sh`: `channel_keys_to_move` ("KEY TARGET" lines, like `image_keys_elsewhere`), `offer_goes_back <running image> <offered image>`, `CHANNEL_NOTICE` (written as `notice` with the CRM's).

- [ ] **Step 1: Failing tests,** in `scripts/aura_channel_test.sh`, with the stubs of `aura_image_home_test.sh`. No `aura:release` in the registry: one question, nothing downloaded, no wait. Seven of eight on the host: nothing moves. Eight: an update is pending, and the apply rewrites every `:edge` key in one `sed`, then goes on with the new payload. A key pinned by hand stays. A host with a key missing (`ensure_edge_sidecar_env`) gets it on its own channel's tag. Too little disk: nothing moves, the notice says how many GB are missing, the host stays healthy. Offered schema 205 on a host at 206: not pending, the log and the notice say why; no label: offered. A tick killed before and after the `sed`. An old updater with the new libraries reaches its next install.
- [ ] **Step 2: Failing tests of the installer.** Default on a clean host: eight `:release` keys, `always`, the timer on, files of the same version. Latest release below v1.3.0: `edge`, as today. `AURA_INSTALL_REF=v1.3.0`: eight `:v1.3.0` keys and no timer; today only `aura` has such a tag. GitHub not answering: it stops with a sentence, and installs nothing by half.
- [ ] **Step 3: Implement, run, commit** "Follow releases, and move an edge host over by itself".
- [ ] **Step 4: Live, lab VM.** A registry on the VM holds the rehearsal images as `edge` and then as `release`; `IMAGE_HOME` and `IMAGE_HOMES` are changed by hand in the installed copy and put back. The host moves from the cockpit's button; conversations, documents, memory and the WhatsApp link are there after it. The same with the machine restarted in the middle. The free disk needed, measured: the 12 GiB of the registry move were for images that shared no layer.

### Task 3: The notice says the version and what is new

**Interfaces, produces:** status keys `running_version`, `available_version` (`^(v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?)?$`), files `update/news.it.md` and `update/news.en.md` (at most 4 KB, written by the updater from the offered image); `GET /api/system/update` gains `running_version`, `available_version`, `news` in the person's language.

- [ ] **Step 1: Failing tests.** Go: both versions read, a malformed one refused, a status from an older updater read as before, news over 4 KB cut at a line, an unreadable file is no news. Web: title "È pronta la versione 1.4" / "Version 1.4 is ready", the news under it as text, the commit only under "Dettagli tecnici"; without a version the dialog is today's.
- [ ] **Step 1b: The status window says it too** (operator, 2027-01-02, on a screenshot that read "Build dev", "Indirizzo bind 0.0.0.0:9080": "anche qui andrà cambiato").
  `RuntimeHealthPanel` shows three things, in this order: how Aura is, one line for liveness and readiness together ("Funziona", "Funziona in parte" with its reasons as
  today, "Non risponde"); "Versione 1.4"; when it was last checked. Title "Stato di Aura" / "Aura's status", and the chip says the same words. Commit, address and build date go under "Dettagli
  tecnici", closed. An image with no version says "Versione di prova" / "Test build", never `dev`. The reasons lose their jargon too ("sandbox", "scheduler", "schema del database",
  "build"). Tests: each of the three states, a version, no version, the details closed at first; the accessible name of the chip.
- [ ] **Step 2: Implement, run, commit** "Say which version is ready and what is new in it". A last part `.0` is not shown.
- [ ] **Step 3: Live,** lab VM with the rehearsal images: the dialog in the operator's Chrome and on the phone, in Italian and in English. Would it be sold like this?

### Task 4: A push reaches nobody

- [ ] **Step 1: Failing tests** in `distribution_artifacts_test.go`: no workflow moves `edge` on a push or on a schedule; the scan names `release`; `buildcache` of each image has one writer.
- [ ] **Step 2: Implement.** `publish-aura-edge.yml` runs by hand only, for the last `edge`. The cache as decided above. The scan reads `release`, and its report asks for a patch release when a serious fix exists. README, `docs/deployment/`, `packages/create-aura/README.md` and the comments that say "every master push" say what is true.
- [ ] **Step 3: Measure** a cold and a warm build of the eight, and the CI job before and after it writes the cache. If a warm release takes over an hour, stop and bring the figures.
- [ ] **Step 4: Commit** "Stop publishing edge on every push". Final review of Tasks 1-4, push, CI green. **From this push no fix reaches an installation by itself:** Task 5 follows at once.

### Task 5: The last edge and v1.3.0

- [ ] **Step 1: Prepare.** The CHANGELOG's v1.3.0 takes in what is under "Unreleased", with the new date. The news in two languages, read by the operator. Production readiness on the commit.
- [ ] **Step 2: The last `edge`** by hand, from the commit that will be tagged. The lab VM takes it. Look at how many hosts took it, if the registry tells.
- [ ] **Step 3: The operator says "release".** Tag `v1.3.0` on that same commit. Expected: eight images, `release` on them, a GitHub release.
- [ ] **Step 4: Live.** The lab VM moves over by itself, nothing touched but the button. A clean host installed with the default command: eight images of one version, sign-in, a chat, a file, a mail. A push to master afterwards: an hour later both are where they were.
- [ ] **Step 5: Close.** Delete the installer's branch for releases below v1.3.0. Verification file, PRD §17, roadmap. Owed, with the first patch release of the week of use: the spec's acceptance 4, a second version offered with its news and applied from the dialog.
