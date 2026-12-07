# The CRM mounts by default, on Relaticle 3.14.2: verification (2026-12-07)

Changes under test:

- `a9f869df5`: the `crm` recipe is default-on in the appliance container (prd.md §13, 2026-12-07).
- `9f8d939f7`: Relaticle 3.14.2. Its MediaLookup fix (upstream `fb73233`) replaces Aura's own patch hunk, and the Italian overlay adds `skip_confirm`.

## Tree and stack

- Lab VM `192.168.101.158`, updated by its updater at 09:12 UTC (journal: "Aura image update completed; the appliance is healthy").
- `aura`, `aura-crm`, `aura-crm-worker`, `aura-crm-scheduler` are all on revision `9f8d939f7`. The three CRM containers are on version label 3.14.2. All four are healthy.
- Before the update the VM ran `3b1109fa0` with Relaticle 3.14.1. The crm mount was already visible there, at 08:52 and 08:56.
- Driven as the operator, through the cockpit's own routes: `/api/crm/settings/fields/*` and `/agent/run` (AG-UI SSE) for one conversation, `01a24fcf-fe53-7c4c-83b3-0061d3c1b752`. The model is the VM's configured route.

## What was measured

| Step | What happened | Evidence |
|---|---|---|
| Boot on 9f8d939f7 | `mcp live mounted server=crm tools=39` at 09:09 and again at 09:12, after the updater's restart. No operator entry for crm | `docker logs aura` |
| An administrator adds a company field | `Canale [aura-misura]`, text, 201, code `canale_aura_misura` | `POST /api/crm/settings/fields/companies` |
| The agent creates a company with that field | The `crm-aura` skill loads, then `crm__get-crm-schema-tool`, `crm__search` (no duplicate), `crm__create-company-tool` with `custom_fields.canale_aura_misura = "Fiera"`. Company `01m97x08yqb366vffxhmrneypj` is created | SSE tool calls and results |
| The field is hidden, then companies are listed | The cockpit list answers 200 with the company, and the hidden field is absent. The agent's `crm__list-companies-tool` and `crm__get-company-tool` answer too, and the agent says the field is deactivated. 3.14.1 failed the whole list here (prd.md §13, 2026-12-06) | `GET /api/crm/companies`; SSE |
| A PATCH that never left the workstation (WSL timed out) | The agent read `active: false` from `crm__list-custom-fields-tool` and said it could not confirm the value. It did not invent one | SSE |
| The field is shown again | The agent reads `"canale_aura_misura": "Fiera"`, so the value survived while the field was hidden | SSE |
| The agent is asked to delete the company | The turn stops on an approval card: "Approve crm__delete-company-tool (risk=destructive)", target `azienda «Fiera Verona [aura-misura]» · 01m97x08yqb366vffxhmrneypj` | `GET /api/approvals` |
| The card is approved once (`gateway_scope:once:crm__delete-company-tool`) and the run resumed | `outcome: continue`. Then `crm__delete-company-tool` reports `deleted: true`, and the agent's own check with `crm__list-companies-tool` finds 0 | resolve response; SSE |
| The field is deleted while shown | 422: "\"Canale [aura-misura]\" è visibile e alcuni record hanno ancora un valore. Nascondi prima il campo, poi eliminalo." | `DELETE` |
| The field is hidden, then deleted | 204 | `PATCH`, `DELETE` |
| What is left | 0 `[aura-misura]` fields and 0 values of the deleted field in `aura_crm`. 0 live `[aura-misura]` companies; 1 soft-deleted row (`deleted_at` set), as Relaticle deletes | `psql` in `aura-postgres` |
| The new Italian strings | The three lines of `setup_workspace.email.skip_confirm` resolve in Italian: "Continuare senza la tua casella di posta?", "Se colleghi la tua casella di posta, questo lavoro lo fa lei al posto tuo.", "Sì, continua" | `artisan tinker` in `aura-crm` with locale `it` |

Cards approved by the agent's driver: one, the delete of its own `[aura-misura]` company above.

## Found while measuring

- On a desktop width, the cockpit's CRM menu button did nothing (operator, screenshot). The button opens the navigation Drawer, which is `lg:hidden`. Fixed in `7be052c63`: the button is `lg:hidden` too, for every surface that places it. That fix still needs the VM, once its edge image is applied.
- The agent said "un'ora fa" for a write made seconds earlier. Its timestamps were right; its sense of elapsed time was not.

## The cockpit fixes found here, on the VM (2026-12-07, 10:51 UTC)

The VM updated to `c787bfd0a`, which carries `7be052c63`, `f1faf6a35`, `9dc422795` and `d1043a072`.
Checked in the operator's Chrome at 1920 px, read-only, with the new bundle `index-DoiM3_nR.js`
(before: `index-3lS2DbV5.js`).

| Fix | What the page showed |
|---|---|
| The menu button opened nothing on a desktop | Both "Apri navigazione" buttons are in the DOM, and neither is displayed |
| The source link named 3.14.1 | The footer reads "Relaticle v3.14.2" |
| The overview hugged the left edge | Tiles, stages and tasks form one column in the middle of the page |
| Field settings: a cut focus ring, uneven names | ICP focused with its ring whole. ICP, Domini and LinkedIn are 215 px wide, all from x=729 |

Not checked live: the menu button below `lg`. The window did not narrow (`innerWidth` stayed
1920). `AppShell.shell.test.tsx` covers the class, and the drawer is the one it always was.

## What this does not prove

- A member's view. The run used the operator, an administrator. Member refusals were measured on 3.14.1 (`2026-12-05-crm-administration.md`), not again here.
- Relaticle's own panel in Italian on 3.14.2. Only the three new strings were resolved, and no page was rendered.
- A fresh appliance. The VM's workspace and grants existed before this update.
- The other 36 CRM tools. Only create, search, list, get, schema, custom fields, activity and delete ran.
