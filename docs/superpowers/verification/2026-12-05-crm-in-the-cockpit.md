# CRM in the cockpit, Task 1: the read routes, and the UI measured (2026-12-05)

Plan: `docs/superpowers/plans/2026-12-05-crm-in-the-cockpit.md`, Task 1. Branch `ccr-0dbcc008-iqvb8h`.
This file opens with the numbers the operator chooses the UI on; the run behind them follows.

## The numbers

Both candidates ran against the same live `/api/crm`, the same Relaticle 3.14.1 and the same data:
6 companies, 9 people and 9 deals spread over the 10 stages.

| | SVAR Grid + Kanban + shadcn, in the cockpit | Atomic CRM `3db4d5b`, on an Aura data provider |
|---|---|---|
| Where it runs | A `crm` mode of the cockpit (`web/src/crm/`) | A separate React app, Vite dev server, `/api` proxied to the daemon |
| Code Aura writes and keeps | 980 lines (7 files + i18n), and 403 lines of tests (16 tests) | 191 lines of provider, plus the 41,092 lines / 370 files of Atomic's `src`, which Atomic ships to be copied and owned |
| Added to what the browser loads | `CRMWorkspace` chunk 20.5 kB (8.0 kB gzip) + 0.5 kB CSS; SVAR, React and the router are already in the cockpit | a whole second app: 3.42 MB of JS (≈ 0.91 MB gzip), its own React, router and UI kit |
| New npm dependencies | none | 39 of Atomic's 51 runtime dependencies are not in the cockpit (`ra-core`, `@base-ui/react`, `@hello-pangea/dnd`, `@nivo/bar`, `react-hook-form`, `zod`, `@supabase/supabase-js`, ...) |
| Version conflicts with the cockpit | none | `react-router` 7.17 against the cockpit's 8.5; `@base-ui/react` against Radix; `lucide-react` 0.542 against 1.83; TypeScript 5.8 against 7.0 |
| Italian | yes, through the cockpit's i18n (`resources.crm.ts`), with plurals | no: Atomic ships `en` and `fr` only, so every label is English ("Contacts", "Deals", "Add a note", "Sort by last seen") |
| Amounts | the number alone (`185.000`) | `$185K`: Atomic's default currency is USD, and so is Relaticle's (see below) |
| Sign-in | the cockpit's own session | none of its own: Atomic needs its auth provider replaced; here it trusts the daemon's cookie, shared through the proxy |
| Writes | none yet (Tasks 2-5) | none: the provider refuses them, yet Atomic shows Edit, Archive, Add a note, Import CSV and New Deal, which fail |
| Licence | MIT (SVAR), MIT (shadcn) | MIT (Marmelab) |

What each one gives for free, measured on the screenshots:
- Atomic: a filter sidebar (last seen, status, tags, tasks), avatars, a notes timeline on the
  record page, Ctrl+K search, a dashboard, CSV import and export, a pipeline column total.
  Half of these read fields Relaticle has no counterpart for: `status`, `tags`, `sales_id`,
  `last_seen`, `archived_at`, deal `categories` and `index`. The provider has to invent them
  or leave them empty, and the panels that use them stay empty.
- SVAR in the cockpit: the cockpit's look, theme and language; each stage's count and total in
  the column header; a red close date once it has passed; the record beside the list or the
  pipeline instead of a page change; Relaticle's own field names in Italian from its schema.

Screenshots (1440×900, deviceScaleFactor 2, dark theme), sent to the operator in the session:
`svar-{contatti,contatto,aziende,pipeline,trattativa,trattative-elenco}.png` and
`atomicaura-{contatti,contatto,aziende,azienda,pipeline,trattativa,dashboard}.png`.

**Stop: the operator picks the UI.** The plan goes on with Task 2 only after that choice.

## Tree and stack

- Tree: `c86f8ee` (the routes), then `4371ee3` (`include` on lists), `cce6d43` (`getJSON`
  carries the server's code), and the SVAR surface committed with this file.
- Stack: the local model-in-the-loop stack (`.claude/skills/aura-model-in-the-loop`), with
  `aura serve` on a disposable database, the `crm` recipe mounted (39 tools), Relaticle 3.14.1
  on Postgres 18.7 (`aura-crm-e2e`).
- Atomic CRM: `marmelab/atomic-crm` at `3db4d5b`, `npm ci` on Node 24, Vite 8.3.5 dev server on
  127.0.0.1:5173 with `/api` proxied to the daemon on :9080. Its changes live outside the
  repository: `src/aura/auraProvider.ts`, `src/App.tsx`, `src/main.tsx`, `vite.config.ts`.

## The data

Seeded through the agent in a cockpit turn, the agent being played by hand: "Popola il CRM con
alcune aziende, contatti e trattative di esempio per la demo del cockpit [aura-misura]."
19 creates in three parallel rounds, all accepted by Relaticle at once (creates carry no card,
plan 1). The demo records do not carry `[aura-misura]` in their names, so the screenshots read
as a CRM; their ids are kept in the session's scratchpad (`seed-*.json`) and they are deleted
after the operator's choice.

The hand-played final answer said the pipeline was worth 527.700; `/api/crm/pipeline` sums it to
527,300. The slip is the hand model's arithmetic, not Aura's: it shows that a total a model
writes is not a total the CRM computed.

## What the run found, and what was fixed

| Finding | Where | Fixed |
|---|---|---|
| A person's list row had no company name: lists returned only `company_id` | `crm_api.go` | Relaticle's list tools take `include`; the route passes it (`4371ee3`) |
| Relaticle's counts are camelCase (`peopleCount`), which the relation pattern refused | `crm_api.go` | the pattern admits camelCase after a lower-case first letter |
| A 503 `crm_unavailable` read as "the CRM could not be read" | `web/src/api/json.ts` | `getJSON` throws `httpErrorFrom(res)` (`cce6d43`), test in `json.test.ts` |
| The page scrolled sideways and pushed the record panel off screen | `web/src/crm/*` | `min-w-0` on the flex chain |
| SVAR Kanban with `readonly` ignores a click on a card (its handler returns on `t.readonly`) | `CRMPipeline.tsx` | the card's content is a button that opens the record |
| "1 trattative" | `resources.crm.ts` | i18next plurals (`_one` / `_other`) |
| Atomic: one person points at a company deleted since, and `getMany` failed for every row | Atomic provider | missing ids are left out, as PostgREST does |
| Atomic: the archived-deals list crashed on a missing `archived_at` (RangeError in `Intl.RelativeTimeFormat`) | Atomic provider | Relaticle has no archive: that list answers empty |
| Atomic: an empty pipeline; its stages come from a stored configuration, not from the `dealStages` prop once a configuration is stored | Atomic provider | `getConfiguration` returns Relaticle's stages |

## Gaps that stay open, for the next tasks

- **Currency.** Relaticle's `amount` field has `"additional": []` in `custom_fields.settings`
  (read on `aura_crm`), so it falls back to `CurrencyFieldSettingsData`'s default `USD`. The
  schema the MCP exposes carries no currency code. The cockpit shows the bare number until
  the workspace's field is set to EUR (plan 1's workspace seeding) and the code is exposed.
- **Won and lost.** Relaticle's stage options carry no won/lost meaning the schema exposes,
  only a colour in its own database (`OpportunityField::optionKeyColors`: green, gray). A past
  close date is red on a closed deal too. Plan 3 (stage settings) decides it.
- **Pipeline size.** The pipeline reads at most 8 pages of 25 deals and says so past that.

## Gates run

- Go: `go test -race -count=1 -run TestCRM ./internal/agui/ ./internal/agent/mcptools/` green;
  `golangci-lint run ./internal/agui/` 0 issues.
- Web: the whole suite with coverage, 447 files and 4501 tests green; all files 93.33 %
  statements, 88.34 % branches; `src/crm` 98.21 % statements, 87.33 % branches. Prettier,
  `oxlint --type-aware --max-warnings=0`, `tsc --noEmit`, knip and jscpd (0 clones in
  `src/crm`) clean.

## What this run does not prove

- No real model: the agent's seeding turn was played by hand. The surface reads Relaticle
  through `/api/crm`; no model is involved in that path.
- Not the lab VM: a local stack. The operator's VM run is still owed, as for plan 1.
- One identity on screen (the operator). The routes ran as three identities in the morning's
  run (see the plan 1 verification file); the screenshots do not repeat it.
- Read only. Neither candidate writes yet: Atomic's write buttons fail, the SVAR surface has none.
- Atomic ran as a separate app behind a proxy, not inside the cockpit. Embedding it would add
  the router and UI kit conflicts in the table above, which this run did not attempt.
- Bundle figures are Vite's `build` output on this host; the gzip figure for Atomic is all its
  JS concatenated, not what a browser fetches per route.
