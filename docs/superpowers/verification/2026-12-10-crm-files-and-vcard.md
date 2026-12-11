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

## Task 2: attach a file from the cockpit (2026-12-10)

**Stack.** The same as Task 1. The daemon was rebuilt from this branch, on parent `0f1c5ebda`.

**Measured first, over MCP as Carla.** Relaticle 3.15.1 does it in three steps:
- `create-upload-url {filename}` answers `{upload_id, url, headers: {"Content-Type": "application/octet-stream"}, expires_at}`. The url is `<the base the MCP call reached>/mcp/uploads/<id>?expires=…&signature=…`, valid 5 minutes (`CreateUploadUrlTool`).
- A PUT of the bytes to that url answers 204. It needs a Content-Length (`ReceiveUploadController`: `signed` middleware, `throttle:60,1`).
- `upload-file {upload_id, filename}` answers what the base64 form answers: `{file_id, name, url (signed), mime_type, size, suggested_markdown}`.

Relaticle refuses, in Italian:
- a `.exe` name, at `create-upload-url`: "I file di tipo exe non sono accettati. Consentiti: pdf, …";
- a `.pdf` whose bytes are text, at `upload-file`: "I file di tipo text/plain non sono accettati. …".

| Check (browser, as Carla, on Giulia Rossetti's panel) | Result |
|---|---|
| "Aggiungi una nota", a title and a line typed, then "Allega un file" with `[aura-misura] setup.exe` | an alert in the form: "Il CRM ha rifiutato la richiesta: I file di tipo exe non sono accettati. Consentiti: pdf, doc, docx, xlsx, pptx, jpg, png, gif, webp, jpeg." |
| "Allega un file" with `[aura-misura] preventivo.pdf` (193 bytes) | `POST /api/crm/files` 200; the answer's `url` is `/api/crm/media/<uuid>?expires=…&signature=…` |
| The editor after the upload | the typed line, then a paragraph linking `[aura-misura] preventivo.pdf` on `http://127.0.0.1:9080/api/crm/media/…` |
| Save | `POST /api/crm/notes` 200 |
| What Relaticle stored | `<p>…</p><p><a href="http://127.0.0.1:8098/media/b46002fe-…">[aura-misura] preventivo.pdf</a></p>`, the stable link |
| The file (`media`) | `note`, the new note's id, collection `attachments`, 193 bytes |
| The note on Giulia (`noteables`) | 1 row |
| The link in the reopened panel, clicked | download `[aura-misura] preventivo.pdf`, 193 bytes, `%PDF-1.4` |
| Hosts the browser requested | `127.0.0.1:9080` only |

Screenshots (kept out of the tree): `p7t2-refused.png`, `p7t2-form.png` and `p7t2-note.png`.

**Unit evidence.**
- Go, `go test -race -run TestCRM ./internal/agui/ ./internal/agent/mcptools/`:
  - the three steps run as the signed-in person, with the name reduced to its last path element;
  - the PUT carries the bytes, their length and Relaticle's header;
  - the answer's link is the daemon's;
  - each failure stops before the next step: no file field, a hidden name, over 10 MiB, a refused type (422 with Relaticle's words), an upload url on another host (502, no PUT), a PUT answered 413 or 403, and `upload-file` refusing;
  - nothing is sent without the media base or without a session.
- Vitest, `CRMRichInput.test.tsx` and `crmMedia.test.ts`:
  - a picked file is sent and linked at the end of the text, and the editor reopens on it;
  - a refusal is shown in the CRM's words;
  - a file over 10 MB is not sent.

**Not proven.**
- A task's description: it is the same field component, and was not run live.
- An image attached, a file near 10 MB, or the hourly limit.
- The Compose address.
- The lab VM.

**Cleanup.**
- The note was deleted.
- The two `[aura-misura]` files (the measurement's and the note's) were removed from `media`.
- The measurement tokens were revoked.

## Task 3: a contact's vCard (2026-12-10)

**Stack.** The same as Task 1. The cockpit was rebuilt from this branch, on parent `2d44c9990`, with
`vcard-creator` 1.1.0 (MIT, no dependencies).

**Measured first, in node.** The library:
- writes vCard 3.0 with CRLF line ends and UTF-8 text (`Niccolò`, `D’Amico` kept);
- escapes `;` and `,` (`ORG:Officine Meccaniche Ferraris\; S.r.l.`, `TITLE:Responsabile acquisti\, Nord-Est`);
- writes one `EMAIL` and one `TEL` per value;
- writes `FN` only, without `N`, if `addName` is not called. vCard 3.0 requires `N`, so the cockpit splits Relaticle's single name: the first word is the given name, the rest the family name.

`addSocial` writes `X-SOCIALPROFILE` and an `IMPP` holding an https URL. The cockpit uses `URL` for LinkedIn instead.

**Measured on the live CRM.** `linkedin` is a `link` field, a list like the emails. A write with a
lone string was refused ("Il campo custom fields.linkedin deve essere un array."), and a read gives
`[{id, label}]`. The first build read it as text, which joins the labels with ", ". It now writes one `URL` per link.

| Check (browser, as Carla) | Result |
|---|---|
| Giulia Rossetti's panel | a "Scarica vCard" icon button (lucide `Contact`) beside Edit |
| Clicked | `Giulia Rossetti.vcf`: `FN:Giulia Rossetti`, `N:Rossetti;Giulia;;;`, `ORG:Officine Meccaniche Ferraris`, `TITLE:Responsabile acquisti`, `EMAIL:g.rossetti@ferraris-om.it`, `TEL:+390115550145`: each one the panel shows, and no `URL`, as her LinkedIn is empty |
| `[aura-misura] Niccolò De Ferraris`, created through `/api/crm/people` with two emails, two phones, a title with a comma and two LinkedIn links | `[aura-misura] Niccolò De Ferraris.vcf`: both `EMAIL`, both `TEL`, `TITLE:Responsabile acquisti\, Nord-Est`, two `URL`, and no `ORG` (no company) |
| A company's panel | no vCard button |

**A trap, measured.** In this container's headless Chromium, a download name with a non-ASCII
character (`Niccolò`) came out as `download` under the default C locale, and as written under
`LANG=C.UTF-8`. An ASCII name with brackets is kept either way. The name is the browser's
filesystem encoding, not the page's. The runs above used `C.UTF-8`.

**Unit evidence.** Vitest, `crmVCard.test.ts`:
- the full card, byte for byte;
- a name-only card;
- the `.vcf` name, with `/` replaced;
- the `text/vcard;charset=utf-8` type.

**Not proven.**
- The import into a real phone or mail client: the file was only read back as text.
- A name the first-word split files wrongly (a compound given name such as "Gian Luca"). The full name stays whole in `FN`, which is what a client shows.
- The lab VM.

**Cleanup.** The two `[aura-misura]` people created for this check were deleted through
`DELETE /api/crm/people/<id>`. Relaticle soft-deletes them.
