# CRM cockpit: UI/UX audit on the running stack (2026-12-08)

Asked by the operator after two field reports: a contact save refused by Relaticle on a phone
number (fixed in `85c343f`), and stage names cut in the pipeline settings dialog.

## Stack and method

Run in this session's cloud container (Docker 29.9.3), not on the lab VM.

- Tree: branch `ccr-a407a417-3ed7t7` at `85c343f`, the web rebuilt into the embed for the run
  (the committed `internal/webui/dist` is from 2026-12-06 and was restored afterwards).
- `aura serve` on the `dev` profile: the strict profile refuses to boot without the embedding
  sidecar, which a UI audit does not need. Postgres 18.7 (disposable `aura_audit`), ArcadeDB
  26.11.1 (`mirror.gcr.io`, the digest `compose.yaml` pins), and `docker/aura-crm` built from this
  tree (Relaticle 3.14.2 + Aura's overlay) on `aura_crm`. The `crm` recipe mounted with 39 tools.
- Data written through the cockpit's own `/api/crm` routes: 10 companies, 43 people, 8 deals over
  the default Italian stages, 2 tasks and a note. Long values on purpose: a 63-character company
  name, a 48-character person name, a 51-character email, a 67-character deal name.
- Chromium (Playwright) signed in as the operator, Italian, touch enabled, at **1000×690** (the
  window size of the operator's iPad screenshot), 1366×1024 and **390×844** (a phone). Each view was
  screenshotted and read.

## Findings

Evidence: `2026-12-08-crm-ui-ux-audit/evidence.png` (H1 at 1000 px and on a phone, H2/H3, H4, M3).

Severity: **High** loses or hides information the person needs on the screen meant for it, or
makes a control unusable; **Medium** slows the work or misleads; **Low** is polish.

### High

| # | Where | What the screenshot shows | Cause in the code |
|---|---|---|---|
| H1 | Pipeline stages dialog (and every choice field's options editor) | At 1000 px the name input is ~195 px: "Identificazione dei decisc". On a phone ~80 px: "Prospezio", "Qualificaz", unusable. The list stops mid-row with no scroll cue; on a phone the close × overlaps the title. Reproduces the operator's report. | `settings/CRMOptionsEditor.tsx`: one row holds the colour, the input (`flex-1`), a fixed `w-16` count and three 44 px icon buttons inside `sm:max-w-lg`; `max-h-80` on the list. |
| H2 | Record panel header | A deal's own name is cut in its own panel ("…programmata linee di…"). A long job title pushes the company out: "Responsabile pianificazione della produzione presso…" with the company link gone. | `CRMRecordPanel.tsx:128` and `:261`, `line-clamp-2` on the title and on the subtitle that carries the company link. |
| H3 | Emails | Contacts table: the email is clipped mid-word with no ellipsis ("giorgia@zagoautomatio"). Detail panel: "mariaantonietta.dellavallesantang…". | Fixed-width table column; `truncate` on list entries in `CRMRecordView.tsx:132`. |
| H4 | Pipeline cards | The contact is cut to ~9 characters ("Emanuele B…", "Marco Ferra…") because it shares the line with the close date. | `CRMPipeline.tsx:85`, contact and date on one row. |
| H5 | Vertical space at 1000×690 | App nav 64 + CRM tabs 60 + toolbar on two rows 104 + licence line 22 + token bar 54 ≈ 300 px of chrome: six table rows show, and the new-contact form shows three fields at a time ("Nuovo contatto" wraps onto its own toolbar row). | Layout: nothing collapses below ~1100 px wide or ~800 px tall. |

### Medium

| # | Where | What | Cause / note |
|---|---|---|---|
| M1 | Amounts everywhere | No currency, and grouping changes with the size: "9400", "1200", "5000" next to "42.000", "185.001". | `crmModel.ts:25`: `Intl.NumberFormat(it)` drops the separator below five digits (CLDR `minimumGroupingDigits: 2`). `useGrouping: 'always'` fixes the grouping; the currency needs Relaticle's field setting, not a guess. |
| M2 | Phone numbers | Shown raw as stored: "+393397440232" in the table, the panel, the history and the edit form. | Format with `libphonenumber-js` `formatInternational()`, already a dependency since `85c343f`. |
| M3 | A record open at ≤1000 px | The filter sidebar keeps its 200 px, the table shrinks to ~400 px: "ZAGO AUTOMATION…", "Studio Associa…", the "Trattative" column cut to "Tratta". | Sidebar does not yield to the panel. |
| M4 | Tables | Columns past the right edge with no scroll cue ("Ultima attività", "Chiusura" cut to "Ch"). In the deals list the name is cut while "Fase" has spare width, and the stage has no colour dot there, unlike the pipeline. | Fixed column widths. |
| M5 | Global search | Results show the name alone: "Amministrazione", "Assistenza Tecnica" could be anyone's. | `CRMGlobalSearch.tsx`: no company or email under the name. |
| M6 | Pipeline columns | Header "Analisi delle esigenze · 1 trattativa · 9400" wraps on two lines; at 1000 px 4 of 10 stages show, with no cue that more follow. | |
| M7 | Tasks | In a record, each task's status select shows "—" with no label. "Le mie attività" rows do not say which record the task belongs to. | |
| M8 | Wording | "affare / affari" in the stages dialog, "trattativa / trattative" everywhere else. | `resources.crm.settings.ts:137-149`. |
| M9 | Field settings dialog | Two icon columns (✓, eye) with no header or visible label; the type is 10 px text. | `CRMFieldSettings.tsx`. |
| M10 | Phone (390 px) | CRM sub-tabs overflow with no cue ("Le mie attività" off screen); toolbar actions are bare icons (export, import, address book, add); the table keeps desktop columns, email cut. | |

### Low

| # | What |
|---|---|
| L1 | "Al 8 dic 2026": Italian elides, "All'8 dic 2026" (`resources.crm.ts:318`). |
| L2 | Edit form: a "+ Aggiungi" under every list field adds a row of noise each (Email, Telefono, LinkedIn). |
| L3 | CSV import: the browser's unstyled file input. Chromium headless showed it in English; Safari localises it, not measured. |
| L4 | App nav (not the CRM's own): at the operator's window size the last item, "Impostazioni", is cut by the status pill. |

## What this does not prove

- Not the lab VM, not Safari, not a real iPad: Chromium emulating the viewport and touch.
  Font metrics on iPadOS differ slightly; the cuts above have tens of pixels of margin, not one.
- Not the address-book import with real contacts: no mail account was mounted, so its dialog was
  only seen empty.
- Not light mode: every screenshot is the dark theme.
- The `dev` profile: no gateway decision was involved, and none is in scope here.
