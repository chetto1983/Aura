# The CRM's choice filters, tags, owners and bulk actions: verification (plan 6)

Plan: [docs/superpowers/plans/2026-12-06-crm-sort-and-act.md](../plans/2026-12-06-crm-sort-and-act.md).

# Task 1: a list narrows by its choice fields (2026-12-06)

## Tree and stack

- The working tree of this task's commit, on `426205a`, built into the daemon with the web bundle
  built from the same tree.
- A cloud container. Postgres 18.7 (`aura_e2e` for Aura, `aura_crm` for Relaticle) and Relaticle
  3.14.1 with the overlay (`aura-crm:green`, host network).
- The cockpit driven by Playwright (Chromium) as Carla, a CRM member who is not an administrator;
  the field created and deleted by the operator, an administrator.

## Measured before building

| Question | Answer | How |
|---|---|---|
| A select's operators | `$eq`, `$in`, `$not_in`, `$is_empty`; by id or label | the schema's `filterable_fields.types.select`; `$in` [id] 1, `$eq` label 1, `$in` [two] 1, `$is_empty` 5 on six companies |
| A multi-select's | `$has_any`, `$has_none`, `$is_empty`; no sort | `CustomFieldFilterSchema::operatorsForType` |
| The deals' stage | `$in` [option id] | 1 |
| Owners | companies `accountOwner` (none set on the e2e workspace); people and deals only `creator` | `$is_empty: false` 0 |

## What was measured

| Step | What happened | Evidence |
|---|---|---|
| The operator adds `[aura-misura] Settore` (Meccanica, Alimentare) to companies | 201 | `POST /api/crm/settings/fields/companies` |
| Carla sets Meccanica on Cantine Dal Molin and Logistica Adriatica, Alimentare on Officine Meccaniche Ferraris | 200 ×3 | `PATCH /api/crm/companies/<id>` |
| Aziende, the sidebar | ICP under "Solo", the new field as a group of its two options | `p6t1-companies.png` |
| Meccanica | 2 record: the two companies | Playwright, the grid and the footer |
| And Alimentare | 3 record | the footer |
| Togli i filtri | 6 record | the footer |
| Trattative, Elenco, the sidebar's "Fase" | Negoziazione/Revisione 1 record; with Prospezione 2 | the footer; `p6t1-deals.png`; `/api/crm/pipeline` counts one deal in each |
| The cockpit | the choice fields offered, `$in` or `$has_any` by type, two fields under `$and`, an option taken off by a second click; the deals' list sends the stages picked | `npx vitest run src/crm/crmFilters.test.ts src/crm/CRMWorkspace.test.tsx` |

Cleanup: the three companies' values cleared, the field hidden and deleted (204).

## What this does not prove

- A multi-select field on the live stack (Task 2 creates the first).
- The lab VM.

# Task 2: tags (2026-12-06)

## Tree and stack

As Task 1, on `1e21d67` with this task's working tree.

## Measured before building

| Question | Answer | How |
|---|---|---|
| Can the overlay create a multi-select? | yes, Relaticle's `CreateCustomField` takes it; only the daemon's `crmFieldTypes` refused it | 201 once admitted |
| Read | `[{id, label}]`, on a record and on a list | `GET /api/crm/people/<id>`, `GET /api/crm/people` |
| Write | a list of option ids; `[]` and `null` both clear it, read back `[]` | `PATCH` 200 ×3 |
| Filter | `$has_any`, `$has_none`, `$is_empty`; `$has_any` [Web] 1, [Referenza] 0 | the schema; the list |
| Colours | none on a new field (`colors: false`) | `GET /api/crm/settings/fields/people/<id>/options` |

## What was measured

| Step | What happened | Evidence |
|---|---|---|
| The operator: Contatti, Campi, "[aura-misura] Etichette", Più scelte, Fiera / Web / Referenza | created, `multi-select` | the dialog; `p6t2-settings.png` |
| Carla: Giulia Rossetti, Modifica, Fiera and Web, Salva | `PATCH` 200 with the two option ids | the request log |
| The panel and the list | chips Fiera, Web beside her name and in "Dettagli"; the history: "vuoto → Fiera, Web" | Playwright; `p6t2-tags.png` |
| The sidebar's group | Web: 1 record; Referenza: "Nessun record corrisponde ai filtri."; Referenza or Fiera: 1 | the footer and status; `p6t2-filter.png` |
| The daemon | a multi-select with choices sent, one without refused | `go test -race -run TestCRMFields ./internal/agent/mcptools/` |
| The cockpit | the type offered with its choices, chips edited and written by id, none clearing, the row's badges | `npx vitest run src/crm` (163) |

Cleanup: Giulia's tags cleared (200), the field hidden and deleted (204). Her history keeps the
two entries naming the field.

## What this does not prove

- Coloured chips: an administrator can colour the options in "Scelte", the cockpit does not read
  the colours for the chips.
- A checkbox-list field, which the cockpit reads and filters as tags but does not create.
- The lab VM.

# Task 3: a company's owner, and "Le mie" (2026-12-06)

## Tree and stack

As Task 1, on `d756646` with this task's working tree.

## Measured before building

| Question | Answer | How |
|---|---|---|
| Who owns a new company? | nobody: `CreateCompany` writes `account_owner_id` only when given | `app/Actions/Company/CreateCompany.php` |
| Owners on people and deals | none: only `creator` | the schemas' `filterable_fields` |
| The owner filter | `accountOwner` `$in` member ids | the companies' schema; 0 before this task, none owned |

## What was measured

| Step | What happened | Evidence |
|---|---|---|
| Carla: Cantine Dal Molin, Modifica, Responsabile "carla@aura.test (tu)", Salva | `PATCH` 200 `{"account_owner_id": <her id>}`; the panel's Responsabile reads her | the request log; Playwright |
| Carla: Nuova azienda | Responsabile starts at "carla@aura.test (tu)"; the POST carries her id | the request log |
| Carla: "Le mie" | 2 record: Cantine Dal Molin, [aura-misura] Vetreria | the footer and grid; `p6t3-mine.png` |
| The operator: "Le mie" | "Nessun record corrisponde ai filtri." | the status line |
| The cockpit | the owner read and written (changed, cleared, given to a new company), "Le mie" sent with the reader's id and not without it | `npx vitest run src/crm` (166) |

Cleanup: Cantine Dal Molin's owner cleared (200), the new company deleted (200).

## What this does not prove

- The lab VM.
- Bruno's own view: the operator stood in as the other member.

# Task 4: acting on several records (2026-12-06)

## Tree and stack

As Task 1, on `8086ff2` with this task's working tree.

## Found while measuring

| What | Where | Effect, and the fix |
|---|---|---|
| A click on a row's box opened the record | SVAR's row listener is native, on the grid's body (`delegateEvent` in `@svar-ui/lib-react`), below React's root: the box's React `stopPropagation` ran after it | the first build opened Carla's panel on every pick (live: 1 panel). The cell now carries `data-action="ignore-click"`, which the grid's click delegate routes to its no-op `ignore-click` (live: 0). The workspace test had clicked only the page's box; it now clicks a row's box and asserts no panel, red before the fix |

## What was measured

| Step | What happened | Evidence |
|---|---|---|
| Three `[aura-misura]` contacts, searched | 3 record | the footer |
| A row's box | picked; no panel opened | Playwright, `aside.aura-crm-panel` count 0 |
| The page's box, then "Elimina" | the bar read "3 selezionati"; the dialog "Eliminare 3 record?"; `DELETE` 200 ×3; the list empty, the bar gone | the request log; `p6t4-picked.png` |
| Two `[aura-misura]` deals in Prospezione, the list view, the page's box, "Sposta in fase" Qualificazione | `PATCH` 200 ×2; each deal read back in Qualificazione; the bar gone | the request log, `GET /api/crm/opportunities/<id>`; `p6t4-moved.png` |
| The loop | one record at a time, the stop checked before each, the failures named with their error | `npx vitest run src/crm/crmBulk.test.ts` |
| The cockpit | a row picked without opening it, one confirmation, the DELETE sent, the bar gone; the deals moved by `custom_fields.stage` | `npx vitest run src/crm` (170) |

Cleanup: the two deals deleted (200 ×2); a search for "aura-misura" answers no hit.

## What this does not prove

- The lab VM.
- A failure or a stop in the middle of a live loop: unit-tested only.
- A selection kept across pages: a new search, filter or list clears it; a page change keeps it,
  and that was not measured live.

# Task 5: the CRM on a phone (2026-12-06)

## Tree and stack

As Task 1, on `0fbaf71` with this task's working tree. Chromium through Playwright at 390×844,
`isMobile` and `hasTouch`, dark theme, as Carla.

## Method

A control counts as reachable when it is on screen, or when the first box that clips it scrolls
(`overflow-x` auto or scroll). The first pass also counted page overflow, which read 0 everywhere
while half the toolbar sat in a box that clips without scrolling: the screenshots, not the number,
showed it.

## Measured before the fix

| View | What was wrong | Evidence |
|---|---|---|
| Contatti, Aziende | the toolbar one row 944 px wide in an `overflow-hidden` box: the search at 205..422, Esporta at 430..531, Nuovo contatto at 794..944, out of reach | Playwright rects; `m-people.png` |
| Contatti, Aziende | the name column 17 px: the email, phone and activity columns took the screen | header cell widths 44, 17, 240, 160, 150 |
| Every list | the filter sidebar `hidden` below `md`: no filter on a phone | its width 0 |
| The record panel | it shared the row with the list, 390×407, the pager drawn through it | `m-panel.png` |
| The tabs | "Le mie attività" at 376..446, clipped | Playwright rect |
| Panoramica, Trattative (board), Le mie attività, the search | fine: the board scrolls its stages sideways | `m-all.png` |

## Measured after the fix

| Step | What happened | Evidence |
|---|---|---|
| The tabs | four on screen, "Le mie attività" in the tab row, which scrolls | `t5c.js` |
| Contatti's toolbar | Filtri, sort, search, Esporta, Importa, Dalla rubrica, Nuovo contatto all on screen (12..378), in two rows; icons alone, the words their names | `m2-people.png` |
| The name column | 200 px, the first row's name on screen; Aziende 200 px, the deals' list's on screen | header cell widths |
| Filtri | the sidebar over the list (390 wide); "Oggi" then "Mostra l'elenco": 9 → 5 record; again: 9 | the footer; `m2-filters.png` |
| A contact | the panel 390×844; close and edit on screen; closed by its button | `m2-panel.png` |
| Trattative | Pipeline, Elenco and the new deal's button on screen | `m2-trattative.png`, `m2-deals-list.png` |
| The page | no horizontal overflow | `scrollWidth − innerWidth` 0 |
| The desktop, 1440×900 | toolbar words shown, sidebar beside the list, Filtri hidden, the panel 400 wide beside the list, the name column 245 px with the panel open | `d-people.png` |
| The cockpit | Filtri opens and "Mostra l'elenco" closes the filters | `npx vitest run src/crm` (171) |

## What this does not prove

- A real phone, Safari on iOS, or a tablet between `md` and `lg`.
- The import, address-book, field and stage dialogs on a phone: not opened.
- Landscape.
- The lab VM.
