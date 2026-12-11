# The CRM on Relaticle 3.17.0: verification (2026-12-11)

Change under test:

- `d509d432a`: Relaticle 3.17.0, pinned by index digest. `aura.patch` was recut from the
  `aura/v3.17.0` branch (the same 19 files and lines, new context), `overlay/lang/it.json` took
  upstream's 25 new chat status lines, and the 93 overlay language files that upstream now ships
  identical were dropped. The cockpit footer names 3.17.0. No Relaticle migration lies between
  3.15.1 and 3.17.0, and `composer.lock` is unchanged.

## Tree and stack

- Lab VM `192.168.101.158`, updated by the updater to `a7ee58b2e`, which carries `d509d432a`
  plus the peer sessions' Gofer and ArcadeDB commits. `aura-crm` runs
  `ghcr.io/chetto1983/aura-crm:edge` at revision `a7ee58b2e`, started 18:59 UTC; `aura`,
  `aura-crm-worker` and `aura-crm-scheduler` are on the same revision. All four are healthy.
- Before the update the VM ran Relaticle 3.15.1. The database was kept, not created fresh.
- Driven as the operator: the cockpit's routes (`/api/crm/*`, `/agent/run`) and the cockpit in
  Chrome. One conversation, `01a26683-f03c-70da-bf4d-bfbe246b4ce5`, on the VM's model route.

## Offline, before the push

| Check | Result |
|---|---|
| Image build | `patch --fuzz=0` applies, `lang_parity.php`: 3895 Relaticle strings in Italian, 970 Filament keys covered, 74 identical by design |
| Relaticle's suite on the patched tree | CustomFields and chat tests green. MCP 352 passed, 15 failed: the Passport-token cases, which fail by design because `aura.patch` routes MCP through `auth:aura,sanctum` (unchanged since 3.15.1); on pure v3.17.0 they pass. TranslationsTest 68/69: `lang:extract --check` flags the "(and :count more error)" keys the patch adds on purpose |
| Cockpit | `CRMWorkspace.test.tsx` 19/19 in WSL |

## On the VM

| Step | What happened | Evidence |
|---|---|---|
| Migration from 3.15.1 | "No pending migrations". 0 error, exception or fatal lines in `aura-crm`, `aura-crm-worker` and `aura-crm-scheduler` over the last 3 h | `artisan migrate:status --pending`, `docker logs` |
| Aura mounts the CRM | `mcp live mounted server=crm tools=39` at 19:01:43, with the stored grant | `docker logs aura` |
| Stages with descriptions | 200, the 11 stages in order, each with its Italian description, from Prospezione to Chiusa persa; the opportunities schema's stage options carry the same descriptions | `GET /api/crm/settings/stages`, `/api/crm/schema/opportunities` |
| Reads | summary, companies, people, opportunities and pipeline all 200 | cockpit API |
| Footer | "Relaticle v3.17.0", linking to the `v3.17.0` tree | cockpit in Chrome |
| A company and its first person | `[aura-misura]` company and `[aura-misura] Mario Rossi` created, 200 and 200 | `POST /api/crm/companies`, `/api/crm/people` |
| "Aggiungi persona" from the company panel | The form opened with the company preset; `[aura-misura] Laura Bianchi` with an email was saved, and the panel and list showed 2 contacts | cockpit in Chrome |
| New deal with the ⓘ popover | Stage "Qualificazione" chosen; the "Spiegazione delle fasi" popover listed every stage with its description and highlighted the chosen one. The deal saved into the Qualificazione column | cockpit in Chrome |
| The agent reads the CRM | `crm-aura` skill, `tool_search`, then `crm__list-companies-tool` (filter `$starts_with`), `crm__list-people-tool` and `crm__list-opportunities-tool` (filter by company). The answer, in Italian, names the 2 contacts with Laura's email and the deal in Qualificazione, and says nothing was changed | SSE tool calls and results |
| Clean-up | The deal, both people and the company deleted, each 200. The summary reads 0 companies, 0 people, 0 deals | cockpit API |

Cards approved by the agent's driver: none. The agent only read.

## Found while measuring

- The deal form shows a choice field labelled `pippo` on the VM's opportunities. It is data in
  the VM's CRM, not created by this run or by this change.
- Laura's job title was not saved: the driver's typing missed the field (Chrome reported no
  focused input). The field itself was not exercised.

## What this does not prove

- Migrating a CRM that holds real data: the VM's CRM was empty before the run.
- A member's view: the run used the operator, an administrator.
- The 25 new Italian chat lines on screen: they belong to Relaticle's own chat panel, which the
  cockpit does not show. They were checked by the parity script only.
- The popover on a narrow viewport: it was opened at desktop width. Its code did not change in
  this bump; the narrow case was measured in the stage-descriptions run of 2026-12-09.
- The CRM's write tools through the agent, and Relaticle's own Filament panel.
