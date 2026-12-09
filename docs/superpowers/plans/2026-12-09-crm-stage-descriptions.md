# A description for each pipeline stage: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Every choice option, the deal stages among them, can carry a description. It is edited in Impostazioni CRM and opened on request beside the stage select of the deal form (issue #356).

**Architecture:**
- `description` lives in the option's `settings` JSON, beside `color` and `celebrate`.
- It is written by Relaticle's own `SetCustomFieldOptions` and returned by Aura's `OptionsController` and by the MCP schema (`CustomFieldSchema`).
- The PHP change is built and tested in the Relaticle clone, on a branch from `v3.15.1`. Its diff becomes new hunks of `docker/aura-crm/aura.patch`, and later an upstream PR.
- The Go gateway carries the field. The cockpit edits it in `CRMOptionsEditor` and shows it in a Radix Popover beside the select.

**Tech Stack:**
- Relaticle 3.15.1: Laravel, Spatie Data, Pest on pgsql.
- Go 1.x gateway (`internal/mcp`, `internal/agent/mcptools`, `internal/agui`).
- React 19, Radix (`components/ui/popover.tsx`), react-i18next, Vitest.

**Spec:** [docs/superpowers/specs/2026-12-09-crm-stage-descriptions-design.md](../specs/2026-12-09-crm-stage-descriptions-design.md), approved by the operator on 2026-12-09.

**Prerequisite, done on 2026-12-09:** the operator asked for Relaticle 3.15.1 before this plan. It landed as `03719660d` and was checked on the lab VM ([verification](../verification/2026-12-09-crm-relaticle-3-15-1.md)). The custom-fields package now lives in-tree under `Relaticle\CustomAttributes`.

## Global Constraints

- `description`: optional, at most **500** characters.
  - **Absent** in a change keeps the stored one.
  - **`""`** clears it.
  - **Text** sets it.
- Aura's default stages and seed do not change: the 11 stages are the operator's data (Task 3).
- Upstream files change only through `aura.patch` (`patch --fuzz=0`), never by an overlay copy.
  - The comment in `docker/aura-crm/Dockerfile` that counts the patched files moves from "eleven" to the new count.
  - `git grep -n "eleven upstream"` finds any other place that asserts the count.
- Strings in both locales (`web/src/i18n/resources.crm.ts`), Italian with "tu".
- No AI attribution in commits. Commit from WSL with the lefthook recipe (CLAUDE.md). One commit per task, plus the patch regeneration inside Task 1's commit.
- Every task closes with its E2E on the lab VM (push, updater consent, the behaviour driven live), its row in `docs/superpowers/verification/2026-12-09-crm-stage-descriptions.md`, and a stop with the operator.

## Review Focus

1. **A rename and a description change in the same save:** the renamed option keeps its id, its records and the new description.
   - Test: Task 1, `it('renames an option and sets its description in one change')`.
2. **A save that sends no description**, as the agent's tool and the colour picker do, keeps the stored one.
   - Tests: Task 1, `it('keeps the description when a change leaves it out')`; Task 1, Go, `TestCRMOptionChangeOmitsAnAbsentDescription`.
3. **An encrypted choice field.** The option name is ciphertext there, so a plaintext description would leak what the encryption hides. It is refused.
   - Test: Task 1, `it('refuses a description on an encrypted field')`.
4. **Opening and closing the help leaves the chosen stage and the rest of the form untouched.**
   - Test: Task 2, `keeps the chosen stage when the help opens and closes`.
5. **A field none of whose options has a description shows no ⓘ**, so other choice fields look as today.
   - Test: Task 2, `shows no help when no option has a description`.

---

### Task 1: The description is stored, returned, and edited in the options dialog

**Files:**
- Relaticle clone `D:\tmp\upstream\relaticle`, new branch `feat/option-descriptions` from tag `v3.15.1`:
  - Modify `app/Data/StageOptionSettings.php`: add `public ?string $description = null` after `$celebrate`.
  - Modify `app/Support/CustomFieldOptionPlan.php`:
    - `validatedOptions`: `'options.*' => ['array:id,name,was,color,celebrate,description']`, plus `'options.*.description' => ['nullable', 'string', 'max:500']`.
    - Each target gains `'description' => array_key_exists('description', $option) ? (string) ($option['description'] ?? '') : null`. `null` means keep, `''` means clear.
    - `validated()` throws a `ValidationException` on `options` when the field is encrypted (`$field->settings->encrypted`) and any target carries a non-empty description.
  - Modify `app/Actions/CustomFields/SetCustomFieldOptions.php`:
    - `create` passes `description` (`''` stored as `null`).
    - `mergedSettings` changes it when the target's is not `null` and differs from the stored one.
  - Modify `app/Mcp/Schema/CustomFieldSchema.php`: eager-load `options:id,custom_field_id,name,settings`, and add `'description' => …` to an option entry only when non-empty.
  - Test: `tests/Feature/CustomFields/OptionDescriptionTest.php`, new.
- `docker/aura-crm/aura.patch`: the new hunks, generated as `git diff v3.15.1 -- <the 4 files>`, merged with the existing `CustomFieldSchema.php` hunk.
- `docker/aura-crm/Dockerfile`: the patched-file count in the comment.
- `docker/aura-crm/overlay/app/Http/Controllers/Aura/OptionsController.php`: `answer()` adds `'description' => $option->settings->description ?? null`.
- `internal/mcp/crm_records.go`: `CRMOption` gains `Description *string \`json:"description,omitempty"\``.
- `internal/agent/mcptools/crm_options_test.go`, `internal/agui/crm_settings_api_test.go`: tests.
- Web:
  - `web/src/crm/settings/settingsApi.ts`: `CRMOption.description: string | null`, and `CRMOptionChange.options[].description?: string`.
  - `web/src/crm/settings/optionDraft.ts`: `DraftOption.description: string`; `optionChange` sends it only when changed; `draftProblem` `'unchanged'` compares it.
  - `web/src/crm/settings/CRMOptionsEditor.tsx`: a one-row, auto-growing `Textarea` under each name, labelled by the option's name, `maxLength={500}`.
  - `web/src/i18n/resources.crm.ts`: the keys.
  - Tests: `optionDraft.test.ts`, `CRMStageSettings.test.tsx`, and `web/src/test/crmServer.tsx` (the mock answers `description`).

**Interfaces:**
- Produces, for Task 2:
  - The schema's choice option is `{id, label, description?}`, with `description` present only when non-empty.
  - Web `CRMOption` in `crmApi.ts` gains `readonly description?: string`.
- Produces, for Task 3: `PUT /api/crm/settings/stages` takes `options[].description`.

- [ ] **Step 1: Branch the clone and write the failing Pest tests.**
  `OptionDescriptionTest.php` follows `SetCustomFieldOptionsToolTest.php`'s `beforeEach`: owner, workspace, tenant context, a select field with options. It holds these cases:
  - `it('sets a description on an option and returns it in the schema')`: after `execute(... ['options' => [[...'description' => 'Ricerca di un nuovo cliente.']]])`, the option's `settings->description` equals that text, and `CustomFieldSchema` lists `'description' => 'Ricerca di un nuovo cliente.'` on it.
  - `it('keeps the description when a change leaves it out')`.
  - `it('clears the description with an empty string')`: stored `null`, and the schema entry has no `description` key.
  - `it('renames an option and sets its description in one change')`: same id, new name, new description.
  - `it('keeps celebrate and color when only the description changes')`.
  - `it('refuses a description longer than 500 characters')`: `ValidationException`.
  - `it('refuses a description on an encrypted field')`: `ValidationException`.

- [ ] **Step 2: Run them and see them fail.**
  1. Start a disposable `postgres:17` on a user-defined docker network, in WSL.
  2. Run `relaticle-dev:8.5` on the same network, with `DB_HOST` pointing at it and `.env.testing` naming the database, through `scratchpad/relrun.sh`, adapted for the network.
  3. Run `vendor/bin/pest tests/Feature/CustomFields/OptionDescriptionTest.php`.

  Expected: FAIL, because `options.*` refuses the `description` key. Remove the container afterwards.

- [ ] **Step 3: Implement the four PHP changes listed under Files.**

- [ ] **Step 4: Run the Pest tests until they pass.**
  1. Run the new file and `tests/Feature/Chat/SetCustomFieldOptionsToolTest.php` and `tests/Feature/Mcp/SchemaResourcesTest.php`. Expected: PASS, no regression.
  2. Commit on the clone branch, with no AI attribution.

- [ ] **Step 5: Regenerate `aura.patch` and prove it applies.**
  1. Rebuild the four files' hunks from the branch diff, keeping every other hunk byte for byte.
  2. In WSL, `docker build -f docker/aura-crm/Dockerfile -t aura-crm:desc-probe .` must succeed. That proves `patch --fuzz=0` and the lang parity steps.
  3. Fix the Dockerfile's file count.

- [ ] **Step 6: Overlay and Go, test first.**
  1. Add `OptionsController::answer`'s `description`.
  2. Add `TestCRMOptionChangeOmitsAnAbsentDescription` in `crm_options_test.go`:
     - a `CRMOption` with `Description: nil` marshals without the key;
     - one with `ptr("")` marshals `"description":""`;
     - one with text marshals it.
  3. Extend `TestCRMStagesReadAndChangeAsTheIdentity` in `crm_settings_api_test.go`: a body with `description` reaches the CRM unchanged.
  4. Run `time go test -race -count=1 -run 'TestCRMOptionChange|TestCRMStages' ./internal/agent/mcptools/ ./internal/agui/` in WSL. Expected: FAIL first, then PASS after the field is added.

- [ ] **Step 7: Web, test first.**
  - `optionDraft.test.ts`:
    - `sends a changed description and leaves an unchanged one out`;
    - `sends an empty description to clear it`;
    - `counts a description edit as a change`.
  - `CRMStageSettings.test.tsx`, `saves a stage's description from the dialog`: type into the description of "Prospezione", save, and the PUT body's first option has `description: 'Ricerca…'`.
  - Run `npx vitest run src/crm/settings` in the Windows web tree (memory: web tests run on Windows). Expected: FAIL, then PASS after the implementation.

- [ ] **Step 8: Commit.**
  Pathspec commit: patch, Dockerfile, overlay, Go, web, i18n. Subject: `feat(crm): store, return and edit a description for each choice option`. The body says why: #356, and Relaticle has no description.

- [ ] **Step 9: E2E on the lab VM.**
  1. Push with the WSL recipe. Wait for CI green on the SHA and for the edge image. Apply the update with "Aggiorna subito".
  2. In Chrome, in Impostazioni CRM → fasi, write the #356 description for "Prospezione" and save.
  3. Reload: it is there.
  4. `GET /api/crm/schema/opportunities` (driver `e.sh api`) lists it on the option.
  5. Ask the agent in chat "cosa vuol dire la fase Prospezione nel CRM?": it answers from the schema.
  6. Write the verification file and stop with the operator.

### Task 2: The ⓘ beside the stage select, in create and edit

**Files:**
- Create `web/src/crm/CRMOptionHelp.tsx`: `export function CRMOptionHelp(props: { readonly field: CRMSchemaField; readonly chosen: string }): JSX.Element | null`.
  - It returns `null` when no option has a description.
  - Otherwise it renders a 44×44 icon button with the `Info` icon (lucide), accessible name `t('crm.optionHelp.open', { field: field.name })`, Italian "Spiegazione delle fasi" for `stage` and "Spiegazione di {{field}}" otherwise.
  - The button opens a `Popover`. Its content is a `dl` of every option in order (name, then description or "—"), with the chosen one marked `aria-current="true"` and scrolled into view on open, plus a close button.
  - Popover width: `w-[min(22rem,calc(100vw-2rem))]`, `max-h-[60dvh] overflow-y-auto`.
- Modify `web/src/crm/CRMRecordForm.tsx`, `case 'select'`: wrap the `Select` and `<CRMOptionHelp field={field} chosen={text} />` in a `flex gap-2` row. The file stays ≤ 600 LOC (484 today).
- Modify `web/src/crm/crmApi.ts`: `CRMOption.description?: string`.
- Test: create `web/src/crm/CRMOptionHelp.test.tsx`; extend `CRMRecordForm.test.tsx`.

**Interfaces:**
- Consumes: Task 1's schema shape, `{id, label, description?}`.

- [ ] **Step 1: Failing tests.**
  - `CRMOptionHelp.test.tsx`:
    - `shows no help when no option has a description`: renders nothing.
    - `lists every stage with its description, the chosen one marked`.
    - `opens and closes from the keyboard`: Enter opens it, Esc closes it, and focus returns to the button.
  - `CRMRecordForm.test.tsx`:
    - `keeps the chosen stage when the help opens and closes`: the select's value and a typed name are unchanged after open and close, and no PATCH or POST is sent.
    - The same check on a new deal (create).

- [ ] **Step 2: Run `npx vitest run src/crm/CRMOptionHelp.test.tsx src/crm/CRMRecordForm.test.tsx`.** Expected: FAIL.
- [ ] **Step 3: Implement `CRMOptionHelp` and its use in `CRMRecordForm`.**
- [ ] **Step 4: Run the same command.** Expected: PASS. Also run `npx tsc -b`, and the oxlint the pre-commit runs on staged files.
- [ ] **Step 5: Commit.** Subject: `feat(crm): explain a choice field's options beside its select`.
- [ ] **Step 6: E2E on the lab VM.**
  1. Push and update the VM.
  2. In Chrome, open a new deal and an existing one. Open the ⓘ with a click and with the keyboard. Close it. The stage and the typed fields stay as they were.
  3. Repeat in a narrow viewport (Chrome DevTools device emulation, because `resize_window` did not narrow the window on 2026-12-07) to check the popover on a phone width.
  4. Write the verification row and stop with the operator.

### Task 3: The 11 stages and their descriptions in the operator's CRM

No code. The operator's data, changed only after their explicit yes.

- [ ] **Step 1: Ask the operator which CRM is "theirs"** (the appliance or the lab VM). Read its stages read-only with `GET /api/crm/settings/stages`: names and `records`.
- [ ] **Step 2: Build the old → new table** from what was read, using the spec's table as the hypothesis.
  - Each removed stage gets an explicit replacement.
  - The 11 descriptions are #356's texts, verbatim.
  - Show the table and the PUT body to the operator, and wait for a clear yes.
- [ ] **Step 3: Apply it** through the stage dialog or the PUT. Re-read: 11 stages, in order, with descriptions, and the record counts conserved (sum before equals sum after).
- [ ] **Step 4: Add the deal field "Motivo della perdita"** (text) from Impostazioni CRM → Campi, if the operator wants it.
- [ ] **Step 5: Close.**
  1. Update the verification file. Comment on #356 with what was done, citing the commits.
  2. Close the issue only on the operator's word.
  3. Stop with the operator.

### After the plan: the upstream PR to Relaticle (operator, 2026-12-09)

Once Task 1 has run on the VM:
1. Rebase `feat/option-descriptions` onto Relaticle's `main`. Re-run the Pest file and their lint.
2. Show the operator the PR's title and body, with no AI attribution.
3. Open it only after their yes.

The cockpit's Popover is Aura's own and does not go upstream. If Relaticle wants the description shown in its Filament board, that is a separate PR, proposed only if they ask.

The same review is done for the other `aura.patch` hunks, which may be useful upstream too. That is a separate list, which goes to the operator before any PR.
