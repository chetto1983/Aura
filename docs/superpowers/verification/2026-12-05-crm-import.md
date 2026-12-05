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

## Task 2: companies, and people linked to them

The same stack, the bundle of `cf04c47`. Three files, each imported from the cockpit:

- `aziende-misura.csv` (`Ragione sociale;Sito web`): Alfa Meccanica, Beta Vini written as
  `https://www.beta-vini.aura.test/`, two companies both named `[aura-misura] Gemelle` with different
  domains, and `[aura-misura] Azienda di Carla`, already in the CRM by its domain;
- `persone-aziende.csv` (`Nome;E-mail;Azienda`): 7 people naming their company by a name in another
  letter case and with a double space, by a bare domain, by `www.` + domain, by a new name twice in
  two letter cases, by the shared name Gemelle, and an existing person (`Contatto 07`) by name;
- `persone-carla.csv`, imported by `carla@aura.test` in her own session.

| Step | What the cockpit did | Evidence |
|---|---|---|
| Companies | **4 added, 1 updated** (4 × `201`, 1 × `200` on `/api/crm/companies/upsert`) | `rt2a-3-summary.png` |
| People | `Azienda` mapped as "Azienda (collegamento)" by its header. **5 added, 1 updated, 1 not imported, 1 company created**. The row not imported: "più aziende si chiamano "[aura-misura] Gemelle": uniscile, o indica l'azienda col suo sito" | `rt2b-1-mapping.png`, `rt2b-3-summary.png` |
| The links | Persona Alfa 1 (by name) and Alfa 2 (by domain) → Alfa Meccanica; Persona Beta and Contatto 07 → Beta Vini; Persona Nuova and Nuova 2 → one `Nuova Azienda Srl`; Persona Gemella not created | `aura_crm.people` ⋈ `companies` |
| The company panel | Alfa Meccanica lists its 2 contacts | `rt2e-5-azienda.png` |
| The people file again | **0 added, 6 updated, 1 not imported**, no company created: 7 `[aura-misura]` companies before and after | `aura_crm.companies` |
| A second identity | Carla's row: 1 added, linked to her company by its domain; `activity_log` `created` by `carla@aura.test`, source `api`, beside the operator's rows by `operator@aura.test` | `aura_crm.activity_log` |

Found by the tests while writing, before the run: a company name typed with a double space was not
found by `$contains` and would have been created again; the name is now collapsed before the lookup.
The start button read "Importa 1 righe"; it now has a singular.

## Task 3: people from the person's own address book

The same stack, plus the managed Gofer (`ghcr.io/chetto1983/gofer:0.25.0-aura.4`, the `mail` recipe)
with two `[aura-misura]` contacts in the operator's own address book.

**Gofer's `search_contacts`, measured before the mapping.** The answer is
`{"contacts":[{"id","name","emails":[{"value"}],"phones":[{"value"}],"organization","title","stored_in"}]}`,
a field left out when empty. `query` is required: empty, Gofer refuses it ("say what to look for in
query"). It matches a name or an email as a substring; **not the company**, despite the tool's
description, and several words only as written, in order. `limit` is 20 by default, 50 at most.

| Step | What happened | Evidence |
|---|---|---|
| The route | `GET /api/crm/address-book?q=rubrica.uno@` → the one contact, projected to `{id,name,emails,phones,organization,title}`; `q` of blanks or of 201 characters → `400 invalid_query` before Gofer | `cockpit.py get` |
| **Found by the run** | The first live call answered `503 address_book_unavailable` with `mail` mounted. The bridge records a recipe's source only when the recipe has a curated risk table, and Gofer has none (its tools are tiered by their annotations); the unit tests had built that policy by hand. Now the bridge records every trusted recipe's source apart from its table, and the tests take the policy from the catalog entry, as production does | `bridge_policy.go`, `recipePolicy` in `crm_caller_test.go` |
| Searching the company | "Alfa Meccanica" → "Nessun contatto ha "Alfa Meccanica" nel nome o nell'email. L'azienda non si cerca." | `b1-0-company-not-searched.png` |
| First import | `aura-misura` → both contacts, "Senza email" on the one without. Both chosen: **2 added**. Rubrica Uno through the upsert (`201`), linked to the existing `[aura-misura] Alfa Meccanica` (no company created, still one by that name), role `Acquisti`, phone stored as `+39025550101`; Rubrica Senza Email created (`POST /api/crm/people` `200`) | `b1-1-found.png`, `b1-3-summary.png`, `b1-4-list.png` |
| Second import | Rubrica Uno marked "Nel CRM". **1 updated, 1 added**: Uno through the upsert (`200`), the contact without an email created again, as the badge warns | `b2-2-chosen.png`, `b2-3-summary.png` |
| Who wrote | `activity_log` in the window: `created` × 1 source `api` (the upsert) and × 2 source `mcp` (the creates), all by `operator@aura.test` | `aura_crm.activity_log` |
| A second identity | Carla, with no mail account in Gofer: `200 {"contacts":[]}`, "Nessun contatto…". Her session reaches her own address book, not the operator's | `b3-carla.png` |
| The agent reads one | A cockpit turn, "Che ruolo ha nel CRM il contatto rubrica.uno@aura.test, e di quale azienda è?": `tool_search` then `crm__list-people-tool {filter:{custom_fields:{emails:{$has_any:[…]}}}}` → Acquisti, `[aura-misura] Alfa Meccanica` | ledger `b1`, `b2` ok, conversation `01a24744-…` |

## Task 4: the closing run, on an empty set

The 40 `[aura-misura]` people and 7 companies of Tasks 1–3 were purged from `aura_crm` (their
custom field values and activity first; no other person was linked to them, no deal). The four
imports then ran again from the cockpit as the operator, the agent reading after each in one
conversation (`01a2477a-…`), and then the four once more.

| Import | First pass | Second pass |
|---|---|---|
| `contatti-misura.csv` (30 rows) | 28 added, 2 refused before sending; 28 × `201` | 0 added, 28 updated; 28 × `200` |
| `aziende-misura.csv` (5) | 5 added | 5 updated |
| `persone-aziende.csv` (7) | 5 added, 1 updated (Contatto 07), 1 stopped on "Gemelle", 1 company created | 6 updated, 1 stopped, no company created |
| Address book (2) | 2 added, Rubrica Uno linked to Alfa Meccanica | 1 updated, 1 added (the contact without an email) |
| `[aura-misura]` people / companies | 35 / 6 | 36 / 6 |

| The agent reads | Call | Answer |
|---|---|---|
| After the contacts | `crm__list-people-tool` on `emails $has_any` | Contatto 12: Buyer 12, `+390115550012` |
| After the companies | `list-companies-tool` by name, then `list-people-tool {filter: {company: {$in: [id]}}}` | Persona Alfa 1 and 2 |
| After the address book | the same company filter | Rubrica Uno (Acquisti), Persona Alfa 1 and 2 |

**Found by the run.** Asked who works at a company, the hand model tried `include: [people]` on
the list (refused: "List tools do not expand to-many relationships") and then a `company_id`
filter (refused: "company_id è stato sostituito. Usa company … with $in"). The skill `crm-aura`
said how to write a person's company, not how to list a company's people; it now does, with the
shape the third try measured. Both refusals came from Relaticle with the fix in their words. Only the
hand model's three tries were measured: whether a real model recovers from them, and in how many
round trips, was not.

The throwaway Sanctum token could not delete a person (`403`): deleting, and re-importing a
deleted person, were measured in the cockpit plan's Task 5: a person deleted and imported again
comes back as a new record (`docs/superpowers/verification/2026-12-05-crm-in-the-cockpit.md`).

### Added after CodeRabbit's review of PR #346

**A second identity imports contacts.** Task 4 had run as the operator only. Carla imported
`contatti-misura.csv` from the cockpit, then `contatti-carla.csv`: the same 30 rows with every role
changed ("Buyer Carla NN") and one new contact.

| Import as Carla | Result | Relaticle's `activity_log` in the window |
|---|---|---|
| `contatti-misura.csv`, unchanged | 0 added, 28 updated (`200`), 2 refused before sending | no row: an update that changes nothing logs nothing |
| `contatti-carla.csv` | 1 added (`201`), 28 updated (`200`), 2 refused; Contatto 12 reads "Buyer Carla 12" | `custom_field_changes` × 28 and `created` × 1, all `carla@aura.test`, source `api` |

`[aura-misura]` people: 36 → 37. Screenshots `ck-*.png`, `ck2-*.png`.

**A company lookup past its first page.** `companyLinks.ts` asked for one page of 25 and stopped
on two matches, so a name with one match on page 1 and its twin on page 2 was linked to the first.
A lookup that finds fewer than two and has more pages now stops the row as `crm_company_unsure`,
by domain as by name; test "stops a row whose one equal name on the first page may have a twin
past it".

## Not proven

- **Not the lab VM.** A local stack in a cloud container, Task 4's closing run included.
- **Not a real model.** The agent turn was answered by hand; it shows what Aura does with the
  call, not that a model would make it.
- **Not the rate limit.** 28 writes a run stayed under 60 a minute, so no `429` was met live; the
  wait on `Retry-After` is covered by `importRunner.test.ts` only.
- **Not a large file.** 30 rows; the 1,000-row bound and the 5 MB bound are unit-tested only.
- **Not concurrency.** One operator, one import at a time. Two imports racing on one email rely on
  the upsert's lock, which the merge runs inside; not measured here.
- **Not a real mail account.** Gofer's address book held two contacts written by hand on the local
  stack; a Google or Microsoft address book of thousands was not searched. Gofer answers at most 50.
- **Not a contact without an email, twice, without a duplicate.** It was created again on each
  import, as a CSV row without an email was. Since the cockpit plan's closing points, a row without
  an email stops when a record holds its name: measured there
  (`docs/superpowers/verification/2026-12-05-crm-in-the-cockpit.md`, "The open points closed").
- **Not "the mail service is not linked" for a person without an account.** Gofer answers an empty
  list, so Carla reads "no contact", not "not available".
- **Not a company lookup of more than 25 matches, live.** The row stops as unsure instead of
  reading further pages; unit-tested only.
- **Not two imports creating the same company at once.** The lookup and the create are two calls;
  two people importing the same new company name in the same second can create it twice.

The `[aura-misura]` records (37 people, 6 companies) were deleted by the cockpit plan's Task 5,
which brings the delete: the throwaway token cannot delete.
