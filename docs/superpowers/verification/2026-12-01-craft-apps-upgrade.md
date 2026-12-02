# Craft apps upgrade: four releases, PdfCraft one behind, FilmCraft still held

Date: 2026-12-01. The operator asked to check the Craft apps' upstream updates ("Controlla la
craft app se hanno aggiornamenti"), then to do the bump ("Ok"), with Docker ("Hai docker usalo"),
reading the code rather than probing ("guarda il codice"). Run in a cloud dev container: Docker
29.9.3 started by hand, headless Chromium with SwiftShader, rust 1.97.0.

**Verdict: GridCraft, WordCraft and DeckCraft move to their latest releases, and PdfCraft to
v0.22.0. Each one opens, edits and saves a real file through the bridge, and a tool outside the app
reads the saved file. PdfCraft v0.23.0 and v0.23.1 no longer send a save to the hosting page.
FilmCraft stays at v0.17.1: v0.21.0's web build still refuses every H.264 export. PhotoCraft has
only release candidates.**

| App | From | To | Latest upstream | Web build | MCP CLI |
|---|---|---|---|---|---|
| GridCraft | v0.19.1 | v0.20.0 | v0.20.0 (2026-11-29) | official zip | `gridcraft-0.20.0` |
| PdfCraft | v0.21.1 | **v0.22.0** | v0.23.1 (2026-12-01) | official zip | `pdfcraft-cli-0.22.0` |
| WordCraft | v0.18.1 | v0.19.1 | v0.19.1 (2026-11-25) | official zip | `wordcraft-0.19.1` |
| DeckCraft | v0.18.1 | v0.20.0 | v0.20.0 (2026-11-28) | official zip | `deckcraft-0.20.0` |
| PhotoCraft | v0.23.1 | v0.23.1 | v0.24.0-rc.2 (2026-11-25) | patched build, unchanged | unchanged |
| FilmCraft | v0.17.1 | **v0.17.1 (held)** | v0.21.0 (2026-11-28) | patched build, unchanged | unchanged |

Every new zip and tarball matches its release's `SHA256SUMS.txt`. The Dockerfiles carry those
digests for x86_64 and aarch64. The Craft image (`docker/aura-craft-web`) is unchanged because
PhotoCraft and FilmCraft do not move.

## Why PdfCraft stops at v0.22.0

From v0.23.0, a PDF the host opens cannot be saved back to the host.
- **v0.22.0 and earlier.** `apps/pdfcraft-web/src/main.rs` sets
  `app.host_save = Some(bridge.save_fn())`, so Save posts `pdfcraft:save`.
- **v0.23.0 and later.** That line is gone, and saves go through craft-platform's `BrowserFiles`
  with `.page_saves(craft_web_host::files::page_save)`.
- **The code path.** `page_save` is consulted only by `BrowserFiles::write`
  (craft-libs `crates/platform/src/browser_files.rs`, rev `c07d46d7`). The host's file arrives as
  `Intake::Bytes`, which is opened with no path (`crates/ui-egui/src/app/input.rs`:
  `open_bytes_with_focus(ctx, &name, None, …)`). Without a path, `start_save`
  (`crates/ui-egui/src/editing/save.rs`) calls `Files::save`. That opens `showSaveFilePicker`
  and never asks the page.
- **What a cockpit user would get.** A save that does not reach Aura's library. In a headed
  browser that is presumably the browser's own save dialog, to local disk. That last part is read
  from the code, not observed.
- **Measured on v0.23.1** in the harness: a page rotated in Organize pages and the app reported
  `pdfcraft:dirty` true, but no `pdfcraft:save` reached the host from Save pages, Ctrl+S or the
  toolbar's Save.
- **Not fixed upstream.** On main at `4cf59f81c` (2026-12-01), `save.rs`, `input.rs` and the web
  `main.rs` are unchanged since v0.23.1. At craft-libs `6afe03f5`, `BrowserFiles::save` still
  opens the picker without `page_save`. Reported upstream the same day as
  [storytold/pdfcraft#9005](https://github.com/storytold/pdfcraft/issues/9005). PdfCraft moves past
  v0.22.0 once a release closes it and the harness sees `pdfcraft:save` again.
- **The other three apps are not affected.** GridCraft, WordCraft and DeckCraft still post their
  saves themselves (`post_save` in their web crates, no `page_saves`).

v0.22.0 uses craft-web-host `fd5e2fef`, the same bridge revision as the four versions it
replaces. Its web packaging adds `Cross-Origin-Opener-Policy: same-origin` (pdfcraft #5091,
against reverse tabnabbing when PdfCraft is opened top-level). `internal/staticapp` does not send
it, and this bump does not add it:
- the upstream PR states that COOP has no effect inside an iframe, and Aura only frames the app
  (`frame-ancestors 'self'`);
- the harm it addresses needs another origin to open PdfCraft with `window.open`, which nothing in
  Aura does;
- the app-side half of that fix (links opened with `noopener,noreferrer`) is in the wasm.

## FilmCraft v0.21.0: the hold stays

- **The code.** v0.21.0 moves the H.264 encoder to craft-libs (`craft-video` at `a4db7995`,
  FilmCraft PR #4779). The workspace enables its `threads` feature for every target, wasm32
  included, and `h264::Encoder::new` still maps a failed `rayon::ThreadPoolBuilder::build()` to
  `InvalidConfig` with no wasm32 branch.
- **The measurement.** The official `filmcraft-web-0.21.0.zip`, unpacked as the aura Dockerfile
  unpacks the official zips, was driven in the harness:
  1. it announced `appVersion: "0.21.0"`;
  2. `importUrl` and `file.newSequence` succeeded (sequence 9);
  3. `file.exportMedia` with `format: "h264"` answered `encode: invalid configuration: cannot build
     the 1-thread pool: operation not supported on this platform`, both with `bitrateMode: "crf"`,
     `crf: 23` and with `bitrateKbps: 4000`.

  It is the same refusal as v0.19.0 to v0.20.1 (2026-11-20).

## The bridge, app by app

Harness `spikes/craft-web/` (`serve` through `internal/staticapp`, `drive.mjs`). The four official
web builds are the `/apps` of the aura Dockerfile's `craft-official` stage, built with Docker from
these pins (`docker buildx build --target craft-official`). No run logged a Content-Security-Policy
violation. The one console 404 is the host page's `favicon.ico`, as in the 2026-11-20 runs.

| App | Opened | Edited | Saved, checked outside the app |
|---|---|---|---|
| GridCraft 0.20.0 | `sample.xlsx` | "Modificato da Aura" typed in A11 | `sample.xlsx` (`saveAs: false`), openpyxl: A11 "Modificato da Aura", A1 and B6 kept |
| PdfCraft 0.22.0 | `Appunti.pdf` | Organize pages › rotate › Save pages, then Ctrl+S | `Appunti.pdf` twice, `pdfinfo` `Page 1 rot: 90` (0 before) |
| WordCraft 0.19.1 | `sample.docx` | text typed after the last paragraph | `sample.docx`, python-docx: 3 paragraphs as before, the last ends "Modificato da Aura.", the others kept |
| DeckCraft 0.20.0 | `sample.pptx` | title edited | `sample.pptx` (`saveAs: false`), python-pptx: 2 slides, title "Corpus di prova Aura modificato", the rest kept |

Each app announced its version in `<app>:ready` (`version: "1"`, `file: false`), reported
`dirty` true on the edit, and false after the save.
- **WordCraft 0.19.1 opens a new dialog.** On a document in a font it lacks (Aptos), it opens
  "Get the Missing Fonts" over the page, with a link to the publisher's download and a "Don't show
  this again" box. The harness closed it before editing. A cockpit user will meet it too.
- **GridCraft 0.20.0 sends exports through the bridge.** Its `save` now carries `export`, true for
  any output that is not a workbook (`apps/gridcraft-web/src/host_save.rs`). `CraftFrame.tsx`
  ignores the field, and a name other than the file's is stored beside the file. An export from
  the cockpit would therefore land in the library next to the workbook. That path was not driven.

## The MCP CLIs

- **`tools/list`, offline.** Each new CLI answered `initialize` and `tools/list` in a
  `python:3.12-slim-bookworm` container with `--network none`, with the recipes' arguments
  (`internal/mcp/manager/catalog_craft.go`). No server adds or removes a tool, so
  `bridge_risk_craft.go` is unchanged. `internal/agent/mcptools/testdata/craft/` holds the new
  lists:
  - **GridCraft:** `insert_chart` gains the chart type `stacked100Markers`;
  - **WordCraft:** `click` gains `alt`, `button`, `command` and `ctrl`, `key` gains `command` and
    `ctrl`, and `inspect_document` has a new description. `click` and `key` are desktop-only tools
    the bridge never offers (`craftHiddenTools`);
  - **PdfCraft 0.22.0 and DeckCraft 0.20.0:** byte-identical to the stored lists.
- **The table's tests.** `go test -race -run Craft ./internal/agent/mcptools/
  ./internal/mcp/...` passed, including `TestEveryVisibleCraftToolHasAnAction` and
  `TestCraftWritesAreReversibleWhateverTheServerDeclares`.
- **Previews.** `TestCraftPreviewNative` (`-tags craft_integration`, race) passed against a
  `python:3.12-slim-bookworm` box with no network and the six CLIs at the new pins (PhotoCraft
  0.23.1 and FilmCraft 0.17.1 as pinned). Nine formats rendered (table.csv, sample.docx,
  sample.xlsx, sample.pptx, synthetic.mp4, sample.pdf, photo.png, notes.md, letter.rtf), and both
  cancellation tests passed.

## The weekly gate

`scripts/security_scan/craft_osv.sh scan` was run locally over the new pins, as the weekly
workflow runs it: OSV-Scanner 2.7.0 checked against its release's checksum, rust 1.97.0.
- **The gate.** Every app is `ok`, with no fixable finding at CVSS 7.0 or more in a wasm32 graph,
  and exit 0. It lists PdfCraft v0.23.0 and v0.23.1, and FilmCraft v0.18.0 to v0.21.0, as newer
  releases.
- **zip 3.0.0 is now DeckCraft's alone.** GridCraft v0.20.0 locks zip 9.8.2, WordCraft v0.19.1
  9.1.0, PdfCraft v0.22.0 9.1.3. DeckCraft v0.20.0 still locks 3.0.0 for its engine, format,
  pptx and cli crates, beside 9.1.0. Its source at the tag calls neither `extract()` nor
  `ZipStreamReader` (84 `ZipArchive::new` sites).
  `.github/osv-scanner-craft.toml` now names DeckCraft only. The five acceptances and their
  `ignoreUntil` dates are unchanged.
- **Reported, below the gate:**
  - chrono's RUSTSEC-2026-0543 in all six;
  - rustybuzz's RUSTSEC-2026-0206 and ttf-parser's RUSTSEC-2026-0192 in DeckCraft and PhotoCraft;
  - url's RUSTSEC-2026-0592 (fixed in 2.5.9) in PdfCraft and FilmCraft;
  - curve25519-dalek's RUSTSEC-2026-0620 (fixed in 5.1.0) and rsa 0.10.0-rc.18's
    RUSTSEC-2023-0071 (5.9) in PdfCraft;
  - paste's RUSTSEC-2024-0436 in PhotoCraft.

## What this does not establish

- **The lab VM, the cockpit and the agent.** The E2E on the lab VM was not run: this container
  cannot reach it. Neither `aura serve` with the new builds nor `web/e2e/craft-live.spec.ts` ran.
  The bridge harness speaks `CraftFrame`'s protocol, and the CLIs were checked by `tools/list`
  and the native previews only. The skills were not re-measured against the new servers.
- **The images.** Only the aura Dockerfile's `craft-official` stage was built. Neither the full
  aura image nor the sandbox image was built here; CI's sandbox job is the build of record for
  `scripts/sandbox_image_contract_test.sh`.
- **aarch64.** The arm64 tarballs were checked against `SHA256SUMS.txt` only, not run.
- **PdfCraft v0.23.x in a headed browser.** The picker a user would see is read from the code; the
  harness only showed that no save reached the host.
- **Fidelity and other languages.** Round-trip fidelity of complex documents is not claimed, and
  only en-US was driven.
