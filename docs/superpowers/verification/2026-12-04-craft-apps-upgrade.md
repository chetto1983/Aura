# Craft apps upgrade: PdfCraft 0.23.2 saves to the host again, WordCraft 0.20.0

Date: 2026-12-04. The operator asked to check the Craft apps for updates again ("Controlla adesso
se craft App hanno aggiornato"), then to bump them through a PR and merge it ("Sì procedi con PR
e merge"). Run in a cloud dev container: Docker 29.9.3 started by hand, headless Chromium with
SwiftShader, rust 1.97.0. It follows
`docs/superpowers/verification/2026-12-01-craft-apps-upgrade.md`.

**Verdict: PdfCraft moves from v0.22.0 to v0.23.2, which delivers a save to the hosting page again,
and WordCraft from v0.19.1 to v0.20.0. Both open, edit and save a real file through the bridge,
and a tool outside the app reads it back. GridCraft and DeckCraft have no newer release, PhotoCraft
only release candidates, and FilmCraft stays held at v0.17.1.**

| App | From | To | Released | Web build | MCP CLI |
|---|---|---|---|---|---|
| PdfCraft | v0.22.0 | **v0.23.2** | 2026-12-02 | official zip | `pdfcraft-cli-0.23.2` |
| WordCraft | v0.19.1 | **v0.20.0** | 2026-12-04 | official zip | `wordcraft-0.20.0` |
| GridCraft | v0.20.0 | unchanged | | latest | |
| DeckCraft | v0.20.0 | unchanged | | latest | |
| PhotoCraft | v0.23.1 | unchanged | | only v0.24.0-rc.1 and rc.2 | |
| FilmCraft | v0.17.1 | unchanged (held) | | no release after v0.21.0 | |

Every new zip and tarball matches its release's `SHA256SUMS.txt`. The Dockerfiles carry those
digests for x86_64 and aarch64, cross-checked against the sums after the edit. The Craft image
(`docker/aura-craft-web`) is unchanged.

## PdfCraft v0.23.2 restores the host save

**The code.** v0.23.2 (hotfix PR #8927) carries two commits of 2026-12-01:
- **`24702af7e` "Restore saves to the embedding web page".** It puts
  `app.host_save = Some(bridge.save_fn())` back in `apps/pdfcraft-web/src/main.rs`.
  `start_save` (`crates/ui-egui/src/editing/save.rs`) now tries a new `save_to_host` before the
  browser's picker: with a bridge connected, the bytes go to `host_save`, with `saveAs` true
  for any target but `InPlace`.
- **`2624b9b9d` "Keep host copy saves from marking the open document saved".**

That is the path whose absence held PdfCraft at v0.22.0
([storytold/pdfcraft#9005](https://github.com/storytold/pdfcraft/issues/9005)). The issue was
still open, with no comment, when this file was written.

**Measured in the harness.** `Appunti.pdf` was opened by the host, and page 1 was rotated in
Organize pages.

| Save by | Messages | Saved file |
|---|---|---|
| Ctrl+S | one `pdfcraft:save` `{name: "Appunti.pdf", saveAs: false}`, 955 bytes; `dirty` true, then false | `pdfinfo` `Page 1 rot: 90` (0 before) |
| Save pages | one `pdfcraft:save` `{name: "Appunti.pdf", saveAs: false}`, 955 bytes; `dirty` true, then false | `pdfinfo` `Page 1 rot: 90` |

Its web packaging's `_headers` are unchanged since v0.22.0. The
`Cross-Origin-Opener-Policy: same-origin` they ask for is still not sent, for the reasons the
2026-12-01 file gives.

## WordCraft v0.20.0

- **The bridge.** v0.20.0 (997 commits after v0.19.1) still posts its saves itself
  (`post_save` in its web crate, no `page_saves`). It uses craft-web-host `5299d8d9`, where v0.19.1
  used `93dac78c`. wasm-bindgen is still 0.2.129. Its `_headers` are unchanged.
- **Measured in the harness.** `sample.docx` opened, and the "Get the Missing Fonts" dialog came
  up as in v0.19.1, at a new place on the page; the harness closed it. Text typed after the last
  paragraph raised `dirty` true. Ctrl+S sent one `wordcraft:save`
  `{name: "sample.docx", saveAs: false}` of 8,320 bytes, then `dirty` false. python-docx read 3
  paragraphs as before, the last ending "Modificato da Aura.", the others unchanged.

## The builds

The aura Dockerfile's `craft-official` stage was built with Docker from these pins
(`docker buildx build --target craft-official`, 39 s). Docker Hub refused anonymous pulls with 429,
so `alpine:3.24` came from `mirror.gcr.io/library/alpine:3.24`, tagged locally. Its `/apps` is what
the harness served. No run logged a Content-Security-Policy violation.

## The MCP CLIs

- **WordCraft's server now needs its roots.** From v0.20.0, `wordcraft-cli mcp` without
  `--automation-read-root` and `--automation-write-root` refuses to start ("give both
  --automation-read-root DIR and --automation-write-root DIR"). The recipe in
  `internal/mcp/manager/catalog_craft.go` always passes both, so the mount is unaffected.
  `scripts/sandbox_image_contract_test.sh`, though, started every server as a bare `<app>-cli mcp`.
  On this PR's first CI run the sandbox job failed there: "FAIL: wordcraft-cli mcp did not
  initialize". The contract now starts each server with its recipe's arguments, as its comment
  says it does. Reproduced in a no-network box with the six pinned CLIs: the old loop fails on
  wordcraft, the new one initializes all six.
- **`tools/list`, offline.** Each new CLI answered `initialize` and `tools/list` in a
  `python:3.12-slim-bookworm` container with `--network none`, with the recipes' arguments. No tool
  was added or removed, so `bridge_risk_craft.go` is unchanged.
  - **PdfCraft:** `doc_open`'s description now says that `warnings` lists the errors of the form's
    scripts on open. `internal/agent/mcptools/testdata/craft/pdfcraft.json` takes the new list.
  - **WordCraft:** byte-identical to the stored list.
- **The table's tests.** `go test -race ./internal/agent/mcptools/` passed.
- **Previews.** `TestCraftPreviewNative` (`-tags craft_integration`, race) passed against a
  no-network `python:3.12-slim-bookworm` box with the six CLIs at the pins of this change: nine
  formats rendered, and both cancellation tests passed.

## The weekly gate

`scripts/security_scan/craft_osv.sh scan` was run locally over the new pins (OSV-Scanner 2.7.0
checked against its release's checksum, rust 1.97.0).
- **The gate.** Every app is `ok`, with no fixable finding at CVSS 7.0 or more in a wasm32 graph,
  and exit 0. The only newer releases it lists are FilmCraft's v0.18.0 to v0.21.0.
- **zip 3.0.0 comes back in WordCraft, outside the gate.** WordCraft v0.20.0 locks it again, but
  only `wordcraft-validate` depends on it, and only `wordcraft-cli` depends on that.
  `wordcraft-validate` is not reachable from `wordcraft-web` in the lockfile. That crate
  (`crates/validate`) calls neither `extract()` nor `ZipStreamReader` (34 `ZipArchive::new`
  sites). `.github/osv-scanner-craft.toml` records this. Its acceptances and their
  `ignoreUntil` dates are unchanged.
- **PdfCraft v0.23.2.** It locks zip 9.1.3. Against v0.22.0 it no longer reports url's
  RUSTSEC-2026-0592 or curve25519-dalek's RUSTSEC-2026-0620. It still reports rsa
  0.10.0-rc.18, now also as GHSA-c38w-74pg-36hr (5.9, fixed in 0.10.0).
- **Reported elsewhere, below the gate:**
  - chrono's RUSTSEC-2026-0543 in all six;
  - rustybuzz's RUSTSEC-2026-0206 and ttf-parser's RUSTSEC-2026-0192 in DeckCraft and PhotoCraft;
  - url's RUSTSEC-2026-0592 in FilmCraft;
  - paste's RUSTSEC-2024-0436 in PhotoCraft.

## What this does not establish

- **The lab VM, the cockpit and the agent.** The lab VM E2E was not run: this container cannot
  reach it. Neither `aura serve` nor `web/e2e/craft-live.spec.ts` ran, and the skills were not
  re-measured against the new servers.
- **The images.** Only the `craft-official` stage was built, not the full aura image or the
  sandbox image. CI's sandbox job is the build of record.
- **aarch64.** The arm64 tarballs were checked against `SHA256SUMS.txt` only, not run.
- **PdfCraft's other save targets.** Save As and Save a Copy through the host were not driven, so
  their `saveAs: true` and the copy path of `2624b9b9d` are read from the code only.
- **Fidelity and other languages.** Round-trip fidelity of complex documents is not claimed, and
  only en-US was driven.
