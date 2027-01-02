# The CRM's page of administration — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** an administrator looks after the CRM's fields and stages in one page of the CRM, may rename and order every field, and a company has an address, a VAT number and a phone.

**Architecture:** the two dialogs over the lists (`CRMFieldSettings`, `CRMStageSettings`) lose their dialog and become the two first topics of a new tab, "Amministrazione". The service (`internal/crm`) lets its own fields be renamed, takes an order, and names a field in the history by its code. Three fields come with a migration for who has a CRM already, and with the seed for who has not.

**Tech Stack:** React 19 with TanStack Query (`web/src/crm`), Go (`internal/crm`, `internal/agent/mcptools`, `internal/agui`), Postgres (database `aura_crm`).

**Spec:** `docs/superpowers/specs/2027-01-02-crm-who-sees-what-design.md`, approved by the operator on 2027-01-02. This is the first of its four plans. Nothing here hides anything from anybody.

## Global Constraints

- **The server decides.** Every change is refused by the service to who is not an administrator (`ErrNotAdmin`), whatever the page shows. A member does not see the tab.
- **A field's `code` never changes.** The agent, the filters, the imports and the values hold on to it. Only its name does.
- **No customer's field is overwritten.** The migration adds what is missing and touches nothing that is there.
- **Texts** in Italian and English, in `web/src/i18n/resources.crm*.ts`. No id is shown to a person.
- **Files** of at most 600 lines. `CRMWorkspace.tsx` has 430.
- **Checks:** Go by name with `-race`, the `db_integration` tests of `internal/crm` with `-p 1`; the web tests of the touched files. Each task ends on the lab VM.
- **The built cockpit** (`internal/webui/dist`) is rebuilt with Node 24, in a commit of its own.
- **Models:** `opus` for Task 4, which writes in customers' databases, its review and the final review; `sonnet` for the others. One push, when all the tasks are done.

## Review Focus

1. **An installation that already has a field "Partita IVA" or "Telefono" on companies,** made by hand or hidden: it keeps it, and gets no second one. Task 4.
2. **The service restarted in the middle of the migration,** or an administrator who deletes "Telefono" and restarts: it does not come back. Task 4.
3. **A field renamed after years of use:** old lines of the history still read well, amounts as amounts. Today the cockpit finds the field by its name. Task 2.
4. **Two administrators on the fields at once:** one adds a field while the other saves an order. Nothing is lost. Task 3.
5. **Something typed and not saved** when another topic or tab is pressed. Task 1.

## Decisions taken while writing this plan

- **The page is a tab of the CRM, with its topics in a second row,** the CRM's own way of moving about, kept in the state of the page like the other tabs. `AreaWorkspace` (Impostazioni, Strumenti) is not used: it
  names its pages in the browser's history under a surface of the shell, and the CRM is one surface already. To be looked at again when the topics are six.
- **The two buttons over the lists go,** with nothing in their place but the tab: one place for each thing.
- **The CRM's own fields can be renamed.** Checked at `790847b1`: the service and the agent's tools find a field by `code`; the cockpit does too, but for one place, the history
  (`CRMRecordHistory.tsx`, `candidate.name === change.field`). Task 2 mends it first. Hiding and deleting them stays refused.
- **The record's own name** ("Nome", "Titolo") is a column, not a field: it is not in the list, as today.
- **More types for a new field:** amount, phone, email, link, yes or no. The service takes them and the record's form edits them; only the page and the daemon's list (`crmFieldTypes`) keep them out. Without
  the amount, a field "Fatturato" cannot be made as money.
- **The VAT number is unique and its form is not checked.** Two companies cannot have the same one, letter case and outer blanks aside, with the mark `unique_per_entity_type` the domains use. "IT01234567890" and "01234567890" are two
  values for the service: a limit, written in the verification file. A check digit would refuse foreign numbers.
- **The address is one line of text.** Nobody asked to filter by town.
- **The three are ordinary fields:** an administrator may rename, hide and delete them.
- **LibreChat, Hermes:** in the spec. **Muse:** owed by the spec before a page is drawn; it is Step 1 of Task 1.

## File structure

- New: `web/src/crm/admin/CRMAdministration.tsx` (the tab: topics, and which is shown) with its test, `web/src/crm/admin/CRMFieldsPage.tsx`, `web/src/crm/admin/CRMStagesPage.tsx`, `internal/crm/fields_order.go` with its test, migration `NNNN_company_contacts` in `internal/crm/crmdb/migrations` (the number is taken at landing).
- Changed: `web/src/crm/CRMWorkspace.tsx`, `web/src/crm/CRMRecordHistory.tsx`, `web/src/crm/crmApi.ts`, `web/src/crm/settings/*` (editors stay, dialogs go), `web/src/i18n/resources.crm*.ts`, `internal/crm/fields_write.go`, `internal/crm/activity.go`, `internal/crm/activity_text.go`, `internal/crm/crmserver/rest_settings.go`, `internal/crm/crmdb/seed.go`, `internal/agent/mcptools/crm_fields.go`, `internal/agui/crm_settings_api.go`.
- Deleted: `CRMFieldSettings.tsx` and `CRMStageSettings.tsx` as buttons with a dialog; their tests move with the editors.

---

### Task 1: The tab "Amministrazione", with fields and stages in it

**Interfaces, produces:** `CRMAdministration()`, shown by `CRMWorkspace` when `board === 'admin'`; topics `'fields' | 'stages'`, to which the next plans add; `CRMFieldsPage()` with the choice among Contatti, Aziende and Trattative.

- [ ] **Step 1: Look at Muse** in the operator's Chrome: where it puts the administration of a thing beside the use of it. Two lines in the spec's Muse note.
- [ ] **Step 2: Failing tests,** in `CRMAdministration.test.tsx`. An administrator has the tab, last of the row; a member has not. It opens on the fields of Contatti; choosing Aziende asks for those and no others.
  "Fasi" shows the stages' editor. The choices of a field open in place of the list and go back to it. A name typed and not saved asks before it is dropped, by a topic, by a tab and by a kind (`useUnsavedGuard` is looked at first). The lists have no button for fields or stages.
  A 403 from the server, for who stopped being an administrator, is said in the page and the tab goes at the next read of the capabilities.
- [ ] **Step 3: Implement.** The editors are moved, not written again. On a phone the topics scroll in their row like the tabs, and a row of a field shows its name whole, its actions under it.
- [ ] **Step 4: Run** `npx vitest run src/crm/admin src/crm/settings src/crm/CRMWorkspace.test.tsx`, typecheck, lint; commit "Give the CRM a page of administration".
- [ ] **Step 5: Live, lab VM,** in the operator's Chrome and at phone width: a stage renamed and put back, a field added to companies and deleted, both marked `[aura-misura]`. The same as a member: no tab, and the route answers 403.

### Task 2: Every field can be renamed

**Interfaces, produces:** each change in `list-activity-tool` and in `GET /api/crm/history/...` gains `code`, the field's code, null for a column of the record. `field` stays, the name it had then.

- [ ] **Step 1: Failing tests.** Go: "Importo" becomes "Valore", and filters, sums by stage, imports and the agent's writes by `amount` go on; hiding or deleting it is refused as today; a name another field has is refused; the history says who renamed it.
  A change saved before and one after the rename both carry `code: "amount"`; a deleted field's old line still reads. Web: the old line of a renamed amount shows as an amount. Two fields that swapped their names keep each its own type.
- [ ] **Step 2: Implement.** `refusedOn` refuses a field of the CRM's only when it would be hidden. `settings-system-field.json` is a recorded answer of Relaticle's: it is not edited, the difference goes among those accepted (`internal/crm/crmserver/differences_settings_test.go`) with its reason.
- [ ] **Step 3: Run** the touched Go tests with `-race`, `db_integration` of `internal/crm/...`, the web tests; commit "Let an administrator rename every field of the CRM".
- [ ] **Step 4: Live.** "Importo" renamed on the VM; Aura is asked for the value of the pipeline and to write an amount; the history of a deal read before and after; the name put back.

### Task 3: Their order, and the types they can have

**Interfaces, produces:** `PUT /api/v1/aura/fields/{entity}/order` with `{"fields": ["<id>", ...]}`, answered with the fields; `(*Store).OrderFields(ctx, Caller, Origin, Entity, ids []string) ([]FieldSetting, error)`; the daemon's `PUT /api/crm/settings/fields/{entity}/order`.

- [ ] **Step 1: Failing tests.** The order holds in the form, the table, the export and the schema the agent reads. A list without a field, added meanwhile by somebody else, puts it after those named and loses nothing; an id twice, of another kind or of another
  workspace is refused; the same order again writes nothing, in the history either. A member gets 403. A field is moved with the keyboard, and with up and down buttons on a phone, as the options are (`CRMOptionsEditor`).
  New types: an amount with its currency, a phone, an email, a link, a yes or no, each made, filled in from the form, read back and filtered.
- [ ] **Step 2: Implement.** `holdField`'s lock is on one row: the order takes the rows of the kind in the order of their ids, so that two saves wait for each other and never lock each other out.
- [ ] **Step 3: Run, commit** "Let an administrator order the CRM's fields and choose more types".
- [ ] **Step 4: Live.** A field "Fatturato [aura-misura]" of type amount on companies, moved to the top, filled in, asked of Aura, deleted.

### Task 4: A company has an address, a VAT number and a phone

**Interfaces, produces:** on `company`, the fields `address` (Indirizzo, `text`), `vat_number` (Partita IVA, `text`, unique) and `phone_number` (Telefono, `phone`), for the next plans to mark as common.

- [ ] **Step 1: Failing tests** in `internal/crm/crmdb`. On a new database: the seed has them after "Domini", and `bornRows` counts three more. On one with records: they are added last, nothing else changes, by digest of every other row. With a field on companies that has one
  of these codes, or one of these names whatever its letters, accents and dots (Indirizzo, Sede; Partita IVA, P.IVA, PIVA, VAT; Telefono, Tel): that one is left as it is, hidden ones included, and no other is added. Run twice, and cut short and run again: three fields. Deleted by hand and
  restarted: not there. A workspace with the 50 fields a kind may have: they are added all the same. Ids are of the shape `isID` takes.
- [ ] **Step 2: Failing tests** in `internal/crm`. The same VAT number on a second company is refused and names the first, from the form, the agent and an import; in two writes at once one wins. `TestSeedIsWhatWasRecorded` compares with a recording of Relaticle's: the three are accepted differences, with the reason.
- [ ] **Step 3: Implement.** SQL alone, in one statement, as `Migrate` asks that each can run again. `seedField` says apart whether a field is unique and whether it takes many.
- [ ] **Step 4: Run** `db_integration` of `internal/crm/...` with `-race -p 1`; commit "Give the CRM's companies an address, a VAT number and a phone".
- [ ] **Step 5: Live.** First on a copy of the VM's `aura_crm`, then on the VM: rows counted before and after. Aura is asked, in words, to add a company with all three, then a second with the same VAT number. A CSV with the three columns is imported.
- [ ] **Step 6: Close.** Final review of Tasks 1-4. The built cockpit. `docs/superpowers/verification/` with what was seen and what was not (another installation's own fields, a VAT number written in two ways); a dated paragraph in prd.md §13; the roadmap. Push, CI green. Then the operator looks at the page, and the
  second plan, the organisation chart, is written.
