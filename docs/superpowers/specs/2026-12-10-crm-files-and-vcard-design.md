# The CRM's files and a contact's vCard (2026-12-10)

## Intent

The operator asked on 2026-12-06 for what remained against Atomic CRM after plan 6: attachments
and a contact's vCard. On 2026-12-10 the operator approved measuring the attachments first, then
the three tasks proposed from that measurement ("Procedi pure").

## What was measured

Recorded in prd.md §13, 2026-12-10 ("Files in the CRM, measured before any design"). In short:

- A file lives inside a rich text: a note's body or a task's description. `upload-file` stores it
  as pending. The rich text that references it ties it to the record's `attachments`. No tool
  attaches a file to a person, a company or a deal on its own.
- The text is stored with stable references (`<a href=".../media/{uuid}">`,
  `<img data-id="{uuid}">`). Each read returns them signed, `?expires=…&signature=…`, valid for 30
  minutes.
- The signature is the only check on `/media/{uuid}`, and it is bound to the host the MCP call
  arrived on, not to `APP_URL`.
- Today the daemon passes those links to the browser unchanged. The browser gets Relaticle's own
  address (`http://aura-crm:8080/…` in Compose), which it cannot reach. An image turns the note's
  text read-only in the cockpit.

Relaticle's JSON is encoded with `JSON_UNESCAPED_SLASHES` and without `JSON_HEX_AMP`
(`vendor/laravel/mcp/src/Response.php`). The raw text therefore carries each link literally:
`<base>/media/<uuid>?expires=<n>&amp;signature=<hex>` inside an HTML body, and with a plain `&` in
`upload-file`'s `url`.

## Decisions

1. **The daemon rewrites Relaticle's signed links, nothing else.** In the answer of every CRM read
   it serves, the daemon rewrites each `<CRM base>/media/<uuid>?expires=<digits><sep>signature=<64
   hex>` to `/api/crm/media/<uuid>?expires=…<sep>signature=…`. The separator is kept as it came
   (`&amp;` or `&`). The match is anchored on the exact base the daemon dials
   (`sidecarurl.CRM()`). Bytes are replaced in place, so the JSON keeps its key order, which
   `crmBody` exists to keep. A stable, unsigned link is left as it is: it opens nothing without
   its signature.
2. **`GET /api/crm/media/{uuid}` forwards the signed request.** The route asks for an Aura
   session, as every CRM route does. It forwards only `expires` and `signature`, each checked
   against its pattern, to `<CRM base>/media/<uuid>`, the same base the MCP call used, so the
   signature holds. It answers Relaticle's status and body, with the headers Relaticle chose:
   `Content-Type`, `Content-Length`, `Content-Disposition`, `Cache-Control`,
   `Content-Security-Policy` and `X-Content-Type-Options`. It reads at most Relaticle's own limit,
   10 MiB. A 403 becomes `crm_media_expired`: the link is older than 30 minutes, and reopening
   the record signs it again.
3. **Threat before defence.** The route protects the CRM's files from anyone who is not a member
   of the workspace. Relaticle's signature already contains that: it is issued only inside the
   answer to a read the person was allowed to make, and it expires in 30 minutes. The route
   therefore adds only the Aura session, and no record lookup of its own.
4. **The cockpit makes the links whole before the editor.** The editor accepts only absolute web
   links (`MAIL_HREF`). One helper turns `/api/crm/media/…` into the page's origin plus that path.
   It runs in the read view and in the form. In the read view an image becomes a link named
   "🖼 name" that opens it. In the form an image still keeps the text read-only: turning it into a
   link would change the note without the person asking.
5. **Uploading goes through the daemon, as bytes.** `POST /api/crm/files` (multipart, one `file`,
   at most 10 MiB) runs three steps, each as the signed-in person:
   - it calls `create-upload-url` with the file's name;
   - it PUTs the bytes to the URL it got back, with the headers it got back (the same base);
   - it calls `upload-file` with the `upload_id`.

   It answers what `upload-file` answers, its `url` rewritten as in decision 1. The browser never
   names a tool: the two verbs join the table's workspace verbs. Relaticle judges the type, the
   size and its hourly limit.
6. **"Allega un file" in a note's body and a task's description.** The uploaded file is added at
   the end of the text as a link with its name, images included, so the text stays editable. When
   the text is saved, Relaticle stores the link stably and ties the file to the record. It does so
   for any link whose path holds `/media/<uuid>` (`MediaLookup::UPLOAD_URL`).
7. **The vCard is built in the browser with `vcard-creator`.** "Scarica vCard" on a contact's
   panel writes a vCard 3.0: the name, the emails, the phones, the job title, the company and the
   LinkedIn address, saved as `<name>.vcf`. No daemon change.

## Search before building

- **Files.** The first place to look was Relaticle's own surface. It already stores, claims,
  signs and serves the files (`UploadFileTool`, `UploadClaims`, `MediaUrlGenerator`,
  `ShowMediaController`). Aura adds only the forwarding the browser lacks.
- **vCard**, searched on the npm registry on 2026-12-10:

| Package | Version, licence | Last change | Fit |
|---|---|---|---|
| `vcard-creator` | 1.1.0, MIT | 2026-11 | vCard 3.0, browser and node, no dependencies: taken |
| `vcards-js` | 2.11.1, MIT | 2026-06 | written for node (file output), vCard 3.0: left |
| `vcard4` | 4.0.5, ISC | 2026-02 | vCard 4.0, which phones import less reliably than 3.0: left |
| `ical.js` | 2.2.1, MPL-2.0 | 2025-08 | a parser first, and a copyleft licence for one writer: left |
| `vcf` | 2.1.2, MIT | 2023-12 | stale, two dependencies: left |

## LibreChat / Hermes

Read on 2026-12-10, LibreChat at `5e0348c`, Hermes at `5816e79b`.

- **LibreChat** serves a stored file from its own authenticated route,
  `GET /api/files/download/:userId/:file_id` (`api/server/routes/files/files.js`). Its
  `fileAccess` middleware checks access first; then the server sets `Content-Disposition` and
  `no-store` and streams the bytes. The storage's address never reaches the browser.
  `download-url` hands out a direct URL only where the storage can sign one. Aura takes the first
  model: its own route, with the server's headers kept, and storage that stays internal.
  Relaticle's signature plays the part of `fileAccess`.
- **Hermes** is a command-line agent with no CRM and no file serving to take.

## Not in scope

- The agent uploading a file from the chat: it would have to write the file out as base64 in its
  own call.
- Images shown inline in a note: the editor keeps none.
- Files on a person, a company or a deal outside a rich text: Relaticle has no tool for it.
