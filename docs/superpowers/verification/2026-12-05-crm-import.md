# CRM import, Task 1: contacts from a CSV file, from the cockpit (2026-12-05)

Plan: `docs/superpowers/plans/2026-12-05-crm-import.md`, Task 1. Spec: section 8 of
`docs/superpowers/specs/2026-12-05-crm-cockpit-view-design.md`. Branch `ccr-0dbcc008-iqvb8h`.

## The stack

- Relaticle 3.14.1 as `aura-crm:green`, built from `docker/aura-crm` (four upstream files patched,
  among them the REST guard `auth:aura,sanctum` and the upsert's `merge`), on Postgres 18.7, host
  network, port 8098, Italian workspace.
- `aura serve` on the disposable `aura_e2e` database, `crm` and `memory` mounted, the cockpit's
  embedded bundle rebuilt from this tree. The operator is `operator@aura.test`.
- The agent turn: `aura-model-in-the-loop`, Claude answering by hand as the model.
- The browser: Playwright's Chromium, 1440×900, dark theme, Italian, driving the real cockpit.

## The file

`contatti-misura.csv`: UTF-8 with a BOM, `;`-separated, CRLF, as Italian Excel saves it. Header
`Nome;E-mail;Ruolo;Telefono`, 30 rows:
- 25 new `[aura-misura] Contatto NN` people, each with an email, a role and a phone;
- 3 people already in the CRM, by email. One of them is written in capitals
  (`MISURA.UPSERT@AURA.TEST`);
- a row with no name, and a row whose email is `non-una-email`.

## Measured

| Step | What the cockpit did | Evidence |
|---|---|---|
| Choose the file | All four columns mapped by their Italian headers (`Nome` → Nome, `E-mail` → Email, `Ruolo` → Qualifica, `Telefono` → Telefono). "28 righe pronte", and the 2 bad rows named before anything is sent: "Riga 30: senza nome", "Riga 31: Email: "non-una-email" non è valido" | `r1-1-mapping.png` |
| Import, first run | **25 added, 3 updated, 2 not imported**, in 5.8 s. 28 calls: 25 × `201`, 3 × `200` on `/api/crm/people/upsert` | `r1-3-summary.png` |
| The failed rows file | `contatti-misura-non-importate-2026-12-05.csv`: the 2 rows as written, plus an `Errore` column with the reason, ready to fix and import again | the downloaded file |
| Import, the same file again | **0 added, 28 updated, 2 not imported**, in 5.3 s, 28 × `200` | `r2-3-summary.png` |
| No duplicates | 26 `[aura-misura] Contatto…` names, 26 distinct, 38 people in all (13 before + 25) | `aura_crm.people` |
| Who wrote | `activity_log`: `created` × 26 and `custom_field_changes` × 82 in the window, all by `operator@aura.test`, source `api` | `aura_crm.activity_log` |
| The agent reads one | A new cockpit turn, "Che ruolo ha il contatto con email misura.csv07@aura.test nel CRM?": `crm__list-people-tool {filter:{custom_fields:{emails:{$has_any:[…]}}}}` → `[aura-misura] Contatto 07`, Buyer 7, `+390115550007` | ledger `c4` ok, conversation `01a24706-…` |

The agent's first call (`c3`) put `emails` at the top of the filter and was refused with the valid
keys. That was my mistake as the hand model, not Aura's: the `crm-aura` skill, already in the turn,
gives the right shape. It is the cost of the hand, not a finding.

## Found by the run, and fixed in it

**An update replaced a contact's emails.** The email in capitals matched its person, but the stored
email was then rewritten in capitals. Measured directly: a person with two emails, upserted with
one, lost the other. Upstream's REST upsert replaces a multi-value field; Relaticle's own import
merges it, by its documentation and its code (`ExecuteImportJob::mergeWithExistingMultiChoiceValues`).
The operator chose the overlay patch over a read-then-write in the daemon. Now:

| Call through `/api/crm/people/upsert` | Stored before | Stored after |
|---|---|---|
| emails `MISURA.DUE@aura.test`, `misura.due.lavoro@aura.test`; phones `+390115559001`, `+39 011 555 9002` | emails `misura.due@`, `misura.due.casa@`; phone `+390115559001` | emails `misura.due@`, `misura.due.casa@`, `misura.due.lavoro@`; phones `+390115559001`, `+390115559002`; role untouched |
| a new email, with merge | nothing | created (`201`), one email |
| the 30-row file a third time | | 0 added, 28 updated, 2 not imported; 31 `[aura-misura]` people |

The daemon always sends `merge: true`; a browser body that carries `merge` is refused
(`TestCRMUpsertRefusesBeforeTheCall`).

## Not proven

- **Not the lab VM.** A local stack in a cloud container. The VM run is Task 4's.
- **Not a real model.** The agent turn was answered by hand; it shows what Aura does with the
  call, not that a model would make it.
- **Not the rate limit.** 28 writes a run stayed under 60 a minute, so no `429` was met live; the
  wait on `Retry-After` is covered by `importRunner.test.ts` only.
- **Not a large file.** 30 rows; the 1,000-row bound and the 5 MB bound are unit-tested only.
- **Not concurrency.** One operator, one import at a time. Two imports racing on one email rely on
  the upsert's lock, which the merge runs inside; not measured here.
- **Not companies, nor the Gofer address book**: Tasks 2 and 3.

The `[aura-misura]` records stay on the local stack until the plan's closing run deletes them.
