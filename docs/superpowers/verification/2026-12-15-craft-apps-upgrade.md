# Craft apps and agent-browser upgrade: WordCraft 0.21.0, PhotoCraft 0.24.6, agent-browser 0.45.1

Date: 2026-12-15. After the weekly security issue (#374), the operator asked to check that the
Craft apps and the other MCP servers, agent-browser included, are up to date ("controlla che le
craft App e gli altri Mcp siano aggiornati anche agent browser"), in parallel with the CI run, and
to measure FilmCraft's H.264 export in the browser before moving it ("FilmCraft resta fermo [...]
finché non ne misuriamo l'export H.264 nel browser"). Run in a cloud dev container: Docker started
by hand, headless Chromium, rust 1.97.0. It follows `2026-12-04-craft-apps-upgrade.md`.

**Verdict: WordCraft moves to v0.21.0, PhotoCraft to v0.24.6 and agent-browser to 0.45.1. FilmCraft
stays held at v0.17.1: v0.21.1's H.264 export fails in the browser, measured.**

| Component | From | To | Notes |
|---|---|---|---|
| WordCraft | v0.20.0 | **v0.21.0** | official zip and CLI; adds `agent_folders` (read) |
| PhotoCraft | v0.23.1 | **v0.24.6** | CLI and web build; patch rebased; 26 tools to 20 |
| agent-browser | 0.38.2 | **0.45.1** | binary now in a per-platform npm package; 29 tools to 36 |
| GridCraft, PdfCraft, DeckCraft | | unchanged | already the latest release |
| FilmCraft | v0.17.1 | unchanged (held) | latest v0.21.1, H.264 export broken in wasm |
| whatsapp-mcp, aura-pim-mcp, ArcadeDB | | unchanged | at the fork's latest tag or HEAD, ArcadeDB 26.12.1 |
| Gofer | 0.27.0-aura.9 | pending aura.11 | fork aligned with upstream; the tag is the operator's |

## Hashes

Every zip and tarball matches its release's `SHA256SUMS.txt` and the digest computed over the
download: WordCraft web zip `56bb1f19…1b3f`, CLI x86_64 `c2528a92…5dde7`, aarch64 `ccc5fe7b…3b0be`;
PhotoCraft CLI x86_64 `b4fe2594…27859`, aarch64 `329099cd…44e7f`. agent-browser has no sums file:
each tarball matches the registry's `dist.integrity` (main `a53242fc…0526`, x64-gnu `1ef2edd9…f7a6`,
arm64-gnu `1d344358…00a0`), and the Dockerfile also pins the extracted binary. The sandbox's
install step was run as a script for both architectures: it fetched, checked and installed an ELF
x86-64 and an ELF aarch64 binary plus the LICENSE.

## Tool surfaces

Each `tools/list` was recaptured from the new CLI over stdio and the diff read tool by tool.

- **WordCraft:** `agent_folders` added and classified as a read; nothing removed.
- **PhotoCraft:** `agent_folders` added (read); the headless server no longer lists `control_call`
  and the five `ui_*` tools, so its `hiddenTools` entry is gone; `doc_render_preview` became an
  alias of `render_preview` and left the table. No new write tool.
- **agent-browser:** seven tools added. The operator chose: `dialog_status` (read),
  `dialog_accept` and `dialog_dismiss` (reversible writes) are admitted with their arguments;
  `flow_list`, `flow_run`, `flow_save` and `flow_steps` are hidden, because `flow_run` sends a
  saved task's requests straight to the site with the session's cookies, past the per-call URL
  check. `TestEveryPinnedBrowserToolIsAdmittedOrHidden` now fails when a pinned tool is neither.
  New arguments on admitted tools (`click` button and modifiers, `select` by,
  `wait_for_selector` state, `observe`) stay outside the allowlist.

agent-browser 0.45.1 also ran locally against the container's Chromium with Aura's flags
(AutomationControlled off, encryption key, profile): `--version`, `open`, `get title`,
`snapshot -i`, `eval navigator.webdriver` (false) and `close` worked, and the profile persisted.

## FilmCraft v0.21.1: H.264 export in the browser

The official `filmcraft-web-0.21.1.zip` (sha256 `76ac2218…200854`, matches the sums) was served by
`spikes/craft-web/serve` and driven by a headless Chromium through the craft bridge: a clip was
imported and a sequence built, then `exportMedia` was asked for H.264 at CRF 23 and at 4000 kbps.
Both failed with `export failed: encode: invalid configuration: cannot build the 1-thread pool:
operation not supported on this platform`. GIF (391 B) and WAV (8044 B) exports of the same
sequence succeeded. The page reports `crossOriginIsolated` false and no threads, which is the
hosting FilmCraft documents (no COOP/COEP needed).

The cause is in craft-libs: `crates/video/src/h264/encode/mod.rs` builds a rayon pool on every
target, while the decoder guards its own with `cfg!(not(target_arch = "wasm32"))`. v0.21.0 and
v0.21.1 lock the same craft-video revision, and craft-libs `main` (2026-12-15) still lacks the
guard. The hold stays until a release carries it.

## Tests

`go test -race -count=1 ./internal/agent/mcptools/ ./internal/mcp/manager/ ./internal/skills/`
passes; `scripts/security_scan/craft_osv_test.sh` passes; the OSV scan of PhotoCraft's patched
lock gates nothing (zip 9.5.1 only in the wasm32 graph). The PhotoCraft patch applies to a fresh
v0.24.6 checkout without fuzz, and `cargo check -p photocraft-web --target wasm32-unknown-unknown`
passes on it. PhotoCraft v0.24.6 locks wasm-bindgen 0.2.130 and FilmCraft v0.17.1 0.2.129, so the
craft-web image now carries both and `build.sh` picks the one the app's lock names.

## PhotoCraft v0.24.6 web build, built and opened here

The first `publish-craft-web.yml` run on these inputs failed: v0.24.6's `index.html` builds with
the `heif` feature, trunk fetches only the default-feature graph and then runs cargo offline, so
`heic-rs` was never downloaded. `docker/craft-web/build.sh` now runs `cargo fetch --locked` first.
With that change `build.sh photocraft v0.24.6 3d66f4ef…` ran to the end here (25 min, rust 1.97.0,
trunk 0.21.14, wasm-bindgen 0.2.130, binaryen 123): an 86 MB wasm, 35 MB gzipped.

That build, served by `spikes/craft-web/serve` and driven by `drive.mjs` with the browser's
languages `it-IT,en-US`, sent `photocraft:ready` (version 0.24.6), opened `photo.png` from the
host, showed the Italian menus (File, Modifica, Immagine, Livello…), and on Ctrl+S delivered a
256×256 PNG (9823 bytes) to the host. The only 404 is `fonts/manifest.txt`, the optional
served-font list (`2026-10-29-craft-apps-upgrade.md`).

## What this does not prove

- The craft-web image itself (both apps, both platforms) was built by `publish-craft-web.yml`
  (run 49663757404 failed on `heic-rs`, run 49669240003 passed) as
  `aura-craft-web:3a4b5c671f6634e8@sha256:e1990b99…c6de`, which `docker/aura/Dockerfile` now pins;
  only PhotoCraft's `build.sh` ran here, and that image was not opened.
- The `aura-sandbox` image was not built here, and `scripts/sandbox_image_contract_test.sh` did not
  run.
- Nothing was driven on the lab VM: opening and saving in WordCraft and PhotoCraft from the
  cockpit, PhotoCraft's About dialog, and a browser session through the real agent (dialogs
  included) remain the operator's E2E.
- The release notes of WordCraft v0.21.0 and PhotoCraft v0.23.1 to v0.24.6 were not read; the
  changes were read from the tool lists, the source diff and the locks.
- The FilmCraft measurement covers v0.21.1 in headless Chromium without cross-origin isolation.
