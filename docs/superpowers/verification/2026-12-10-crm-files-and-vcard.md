# The CRM's files and a contact's vCard: live checks

Plan: `docs/superpowers/plans/2026-12-10-crm-files-and-vcard.md`. Spec:
`docs/superpowers/specs/2026-12-10-crm-files-and-vcard-design.md`. The measurement this plan stands on
is prd.md §13, 2026-12-10 ("Files in the CRM, measured before any design").

## Task 1: a file in a note opens from the cockpit (2026-12-10)

**Stack.** A cloud container, not the lab VM:
- `aura serve` built from this branch (parent `8ccf872c3`), on the disposable `aura_e2e` database;
- Relaticle 3.15.1 with Aura's overlay at `127.0.0.1:8098`, `MEDIA_DISK` on Garage;
- the cockpit bundle built with Node 24.24.0.

The browser was Playwright's Chromium at 1440×900, signed in as Carla (a member).

**Data.** The two notes below were written as Carla over Relaticle's MCP with measurement tokens, each
with its own uploaded file (`upload-file`, base64):
- `[aura-misura] Allegati` holds a 193-byte PDF and a 123-byte PNG;
- `[aura-misura] Solo PDF` holds a second PDF.

A file is claimed by one record only: the second note could not reuse the first note's PDF, and
Relaticle answered "Questo file non è disponibile per Testo".

| Check | Result |
|---|---|
| `GET /api/crm/notes/<id>` through the daemon | the body carries no `127.0.0.1:8098`; it carries 2 links on `/api/crm/media/<uuid>?expires=…&amp;signature=…` |
| The note in the person's panel | `offerta misura.pdf` and `🖼 misura.png` are links on `http://127.0.0.1:9080/api/crm/media/…` |
| Opening the PDF link with the session | 200, `application/pdf`, `attachment; filename="[aura-misura] offerta misura.pdf"`, CSP `default-src 'none'; style-src 'unsafe-inline'; sandbox`, 193 bytes, `%PDF-1.4` |
| Opening the image link | 200, `image/png`, `inline`, the same CSP, 123 bytes, a PNG header |
| Clicking the PDF link | the browser downloads `[aura-misura] offerta misura.pdf`, 193 bytes |
| The PDF link with one signature character changed | 403 `{"error":"crm_media_expired"}` |
| Hosts the browser requested in the whole run | `127.0.0.1:9080` only |
| The form of `[aura-misura] Solo PDF` | no read-only warning; the text was edited (" Visto da Carla.") and saved: PATCH 200 |
| What the PATCH sent | the link absolute on the cockpit (`http://127.0.0.1:9080/api/crm/media/<uuid>?expires=…&amp;signature=…`) |
| What Relaticle stored (`custom_field_values.text_value`) | `<a href="http://127.0.0.1:8098/media/919e933e-…" …>[aura-misura] listino.pdf</a> Visto da Carla.`: the stable link, canonicalized by Relaticle on write |
| The file after the save (`media`) | still in the note's `attachments` collection |

Screenshots: `p7t1-note.png` (the panel with both notes) and `p7t1-form.png` (the form being
edited). They were kept out of the tree.

**Unit evidence.**
- `go test -race -run TestCRM ./internal/agui/`: the link is rewritten with either separator; another host and a stable link are left alone; key order is kept; only `expires` and `signature` are forwarded; the six headers are copied and `Set-Cookie` is not; Relaticle's answers are mapped as 403 → expired, 404 → not found, a redirect → 502 (not followed), and over 10 MiB → 502; a bad uuid, expiry or signature, or no session, is refused before any call.
- Vitest: `crmMedia.test.ts`, `mailHtml.test.ts` and `crmForm.test.ts`.

**Not proven.**
- The Compose address `http://aura-crm:8080`: here the base was `127.0.0.1:8098`. The rewrite takes the base from `sidecarurl.CRM()`, as the MCP mount does, so the two match by construction, but this was not run.
- A link older than 30 minutes: only a tampered signature was measured, and Relaticle answers both with the same 403.
- A file over 1 KB, or a note with an image in its form: that form stays read-only by design.
- The lab VM.
- A real model.

**Cleanup.**
- Both notes were deleted.
- The three `[aura-misura]` files were removed from `media`.
- Both measurement tokens were revoked.
