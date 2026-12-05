# Import into the CRM: CSV files and the Gofer address book. Implementation plan (plan 2b)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this
> plan task by task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** the person brings contacts and companies into the team CRM from the cockpit: from a CSV
file, with its columns mapped onto the CRM's fields, and from their own Gofer address book, by
ticking contacts. A record already in the CRM is updated, not duplicated. The agent reads what was
imported.

**Architecture:**
- **Relaticle's own upsert** (`POST /api/v1/{people,companies}/upsert`, 3.14.1), matched on the
  unique custom field (`emails`, `domains`). The overlay's `aura` guard joins the REST group in
  `aura.patch`, so Aura's per-identity token signs the call in as it does on MCP.
- **The daemon** (`internal/agui/crm_import_api.go`) adds `POST /api/crm/{entity}/upsert` for
  `people` and `companies`. It resolves the identity's bearer through
  `mcp.StoredOAuthAccessToken` (the seam for HTTP surfaces beside an MCP server) and posts to the
  one upsert route the entity table names. The browser never names a URL or a match field.
- **The browser** parses with `papaparse`, maps columns to the schema's fields, previews in SVAR
  Grid with each row's problems, then writes one row at a time, honouring `Retry-After`.
- **The address book**: `GET /api/crm/address-book?q=` calls Gofer's `search_contacts` on the
  identity's `mail` mount, from a fixed table, and answers the contacts in the CRM's shape.

**Tech Stack:** Go 1.27; PHP overlay on Relaticle 3.14.1 (`docker/aura-crm`); React 19, TanStack
Query 5, the cockpit's shadcn, `@svar-ui/react-grid` 2.7.7; `papaparse` 5.7.1 (new, MIT).

**Spec:** [docs/superpowers/specs/2026-12-05-crm-cockpit-view-design.md](../specs/2026-12-05-crm-cockpit-view-design.md),
section 8 (measurements, ecosystem search, LibreChat / Hermes) and "Plans" item 2b.

**Prerequisite:** plan 2 Task 2 (`743233d`): the CRM mode, its lists, record panel and writes.
Plan 2 Task 3 (the pipeline, on the seeded stages: operator, 2026-12-05) follows this plan.

## Global Constraints

- Files ≤ 600 lines; one atomic commit per task, by pathspec; the PRD commit before the code when
  the work reveals a contract gap.
- No approval card for the person's import: it is their click on their team's data (spec §7).
- Every task closes with its own live run (cockpit, a second identity, an agent turn) and a section
  in `docs/superpowers/verification/2026-12-05-crm-import.md`; then stop for the operator.
- `[aura-misura]` on every measurement record; deleted after the run (this plan's, by the cockpit
  plan's Task 5, which brings the delete).
- No mutation testing locally.

## Review Focus

1. **The browser names no URL and no match field.** The entity table maps `people` → `emails`,
   `companies` → `domains`; any other entity is 404. → Task 1, `TestCRMUpsertReachesOnlyItsRoute`.
2. **The bearer is the identity's own**, from the stored grant. No grant answers 503
   `crm_unavailable`, as the MCP routes do for an identity without the mount; a call never leaves
   without a token. → Task 1.
3. **Relaticle's answers keep their meaning per row**: 201 created, 200 updated, 409 duplicates
   (with ids), 422 with Relaticle's sentence, 429 with `Retry-After`. → Task 1,
   `TestCRMUpsertErrorsKeepTheirMeaning`.
4. **CSV injection**: values are written as text; the failed-rows download reuses `crmCSV`'s
   defusing. → Task 1.
5. **Bounds**: 1,000 rows, 5 MB file, 64 KB per row body (the existing `crmBodyMaxBytes`). → Task 1.

## Decisions taken while writing this plan

1. **The guard joins the whole REST group**, not the two routes: Laravel's group middleware
   `auth:sanctum,api` answers 401 before a route-level guard could run. The token's user,
   workspace and abilities are the same on both doors (spec §8, threat before defence).
2. **Browser-side loop, not a server job.** Relaticle's 60 writes a minute set the pace; a job
   would add a queue, a status table and a resume path for no gain. The page shows progress and
   can be cancelled; closing it stops the import, and the summary says how far it got.
3. **A row without the match value is created**, through the existing `POST /api/crm/{entity}`.
4. **A person's company in a CSV** is matched by the company's domain when the file has one,
   else by exact name through the list's search; a company not found is created first. → Task 2.
5. **Gofer's shape is measured before it is mapped** (Task 3): `internal/agent/display/sidecars.go`
   describes the retired PIM's `search_contacts`, not Gofer's.

## File structure

- `docker/aura-crm/aura.patch`: `routes/api.php`, `auth:aura,sanctum` (as `routes/ai.php`).
- `internal/agent/mcptools/crm_entities.go`: `Upsert` (route) and `MatchField` per entity.
- `internal/agui/crm_import_api.go` (+ test): the upsert and address-book routes.
- `cmd/aura/serve_agui.go`: the bearer resolver wired beside `SetCRM`.
- `web/src/crm/import/`: `csvImport.ts` (parse, map, validate), `importRunner.ts` (the loop),
  `CRMImportDialog.tsx`, `CRMImportMapping.tsx`, `CRMImportSummary.tsx`,
  `CRMAddressBookDialog.tsx`, with their tests; `resources.crm.ts` gains `crm.import.*`.

## Tasks

### Task 1: Contacts from a CSV, end to end

- [x] Overlay: the guard on the REST group; image rebuilt; a person's MCP token upserts one
  `[aura-misura]` person through `/api/v1/people/upsert` (measures the audience question).
- [x] `POST /api/crm/people/upsert` with the bearer seam; tests for the route table, the bearer
  (none → 503), and the answers kept per row.
- [x] The import dialog on Contatti: file → mapping (auto-matched on the schema's codes and Italian
  labels, editable) → preview with row problems → run with progress and cancel → summary with the
  failed rows as CSV.
- [x] Live: the operator imports a 30-row `[aura-misura]` file with 3 rows already in the CRM and
  2 bad rows; then re-imports it. Counted: created, updated, failed, and no duplicate. Relaticle's
  `activity_log` names the operator, source `api`. A new agent turn reads an imported contact.
- [x] Added by the live run (operator's choice, 2026-12-05): an update adds to a contact's emails and
  phones instead of replacing them, through `aura.patch`'s `merge` on the upsert, which the daemon
  always sends (spec section 8).

### Task 2: Companies from a CSV, and people linked to them

- [x] `POST /api/crm/companies/upsert`; the dialog on Aziende.
- [x] A people file's company column: matched by domain, else by name; created when missing. A name
  several companies hold stops the row (spec section 8).
- [x] Live: a companies file, then a people file naming those companies; the company panels list
  their people. A second identity imports into the same CRM; attribution per identity.

### Task 3: The Gofer address book

- [x] Measure Gofer's `search_contacts` answer on the local stack (or the VM if the image cannot be
  pulled here); record it in the verification file before mapping.
- [x] `GET /api/crm/address-book?q=`; "Importa dalla rubrica" on Contatti: search, tick, import
  through the same runner; contacts already in the CRM are marked by email.
- [x] Live: the operator imports two `[aura-misura]` address-book contacts; the agent reads them in
  the CRM. A contact without an email is created; the same contact again is updated.

### Task 4: The closing run

- [x] The four imports (contacts, companies, people with companies, address book) once more on a
  clean `[aura-misura]` set, from the cockpit, with the agent reading after each; the verification
  file closes with what is not proven.
- [x] A second identity imports the contacts file; the activity log names her (added after
  CodeRabbit's review of PR #346).
- [x] prd.md §13: the amendment recording the measured import and its bounds.
- [ ] The `[aura-misura]` records deleted: deferred to the cockpit plan's Task 5, since the
  throwaway token cannot delete (`403`).

## What this plan does not do

- A continuous sync with Gofer (spec non-goal, amended 2026-12-05: one-off copies only).
- Deals or notes from a CSV: Relaticle has no upsert for them, and no field marked unique.
- Excel files: the person saves as CSV. `papaparse` reads CSV only.
