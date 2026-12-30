# Craft apps upgrade: WordCraft 0.22.0, DeckCraft 0.21.0, and the week's other pins

Date: 2026-12-27, on the development PC, the evening before the weekly scan. It follows
`2026-12-15-craft-apps-upgrade.md`. The lab VM came later the same evening.

**Verdict: WordCraft moves to v0.22.0 and DeckCraft to v0.21.0. Both open, edit and save a real file through
the bridge, and a tool outside the app reads the edit back.**

| Component | From | To | Notes |
|---|---|---|---|
| WordCraft | v0.21.0 | **v0.22.0** | official zip and CLI |
| DeckCraft | v0.20.0 | **v0.21.0** | official zip and CLI; 25 tools to 27 |
| pnpm | 12.30.1 | **12.31.0** | in the box; carries security fixes |
| OSV-Scanner | v2.8.0 | **v2.8.1** | the weekly scan's own tool |
| trunk | v0.22.2 | declined at v0.22.3 | reason in `.github/upstream-watch.tsv` |
| whatsmeow | a05cc9d4 | declined at 64f7de68 | regenerated protobufs only |
| sqlc | v1.31.1 | v1.32.0 | in its own commit, `c60386edc`: it rewrites every generated file |

## Hashes

The x86_64 tarballs and the web zips match their releases' `SHA256SUMS.txt`, checked over the downloads. The
aarch64 digests are copied from the same files, and those tarballs were not downloaded.

## Tool surfaces

`tools/list` was captured from each new CLI with no network and with the recipes' arguments.

- **WordCraft:** 19 tools before and after. One description changed, `insert_table`'s default style.
- **DeckCraft:** `agent_folders` and `list_presentations` are new, both declared read-only, and both classified as
  reads. `export` also writes `txt`, and `save_presentation` takes `.potx` and `.ppsx`. Nothing was removed.

## In the browser

`spikes/craft-web/` (`serve` through `internal/staticapp`, `drive.mjs`), driven with the PC's Chrome, headless, in a
profile of its own.

| App | File | Edit | Save | Read back |
|---|---|---|---|---|
| WordCraft 0.22.0 | `sample.docx` | text typed at the end of the last paragraph | `wordcraft:save`, `saveAs` false, 8,321 bytes | python-docx: three paragraphs, the last ends "Modificato da Aura." |
| DeckCraft 0.21.0 | `sample.pptx` | title | `deckcraft:save`, `saveAs` false, 15,311 bytes | python-pptx: two slides, title "Corpus di prova Aura modificato", every other text kept |

`dirty` went true at the edit and false after the save in both. No run logged a Content-Security-Policy violation. WordCraft
no longer opens the "Get the Missing Fonts" dialog on this file: the status bar says "1 font not installed".

## The weekly gate

`craft_osv.sh scan`, with OSV-Scanner 2.8.1 in `rust:1.97.0-bookworm`: every app `ok`, exit 0. Below the gate, three serde_json
advisories without a score are new in all six apps (RUSTSEC-2026-0649, -0650, -0659, fixed in 1.0.157). DeckCraft still locks
zip 3.0.0. Its source has 91 `ZipArchive::new` sites and calls neither `extract` nor `ZipStreamReader`, so the acceptances in
`.github/osv-scanner-craft.toml` hold.

## The box image

Built for amd64 with all of the pins above, then checked by `scripts/sandbox_image_contract_test.sh`: it passes, the start of
every app's MCP server and the offline pnpm build of a web page included. Trivy 0.77.0 finds nothing HIGH or CRITICAL with a
fix beyond the acceptances in `.trivyignore.yaml`.

## On the lab VM, from Aura's own pages

The same evening, 22:55 to 23:10, in the operator's Chrome. The box image and the web builds are the published ones of
`43814a0ef`; Aura itself ran a trial image with the next chat change. Files and chat carry `[aura-misura]`; no card was raised.

| Step | Word (WordCraft 0.22.0) | Presentazioni (DeckCraft 0.21.0) |
|---|---|---|
| Aura makes the file with the app and hands it over | title, two paragraphs, a 3x3 table | two slides |
| Opened from the chat, edited by hand, saved | "Allegato al messaggio" | "Allegato al messaggio" |
| Aura reads the edited copy back | the added sentence, word for word | the new title, word for word |
| Opened from Documenti, edited, saved | "Salvato nell'archivio" | "Salvato nell'archivio" |
| Page left and opened again | the edit is there, an unsaved one is not | the edit is there |

**Found, in WordCraft and not in Aura: the font box cannot be used on the web.** It stays on "Loading fonts…", disabled, in the
chat and in Documenti, and what is typed into it lands in the document. It is upstream's issue 10441, reported on 0.21.0 and
open on 2026-12-27, so this upgrade did not bring it. The web build starts a thread to list the fonts, and a browser has none.
Typing and saving work. The fix comes with an upstream release.

## What this does not establish

- **The skills.** Aura made one simple file with each app; no skill was measured against the new servers.
- **aarch64.** Not run.
- **Fidelity.** One simple file per app. Save As, complex documents and other languages were not driven.
