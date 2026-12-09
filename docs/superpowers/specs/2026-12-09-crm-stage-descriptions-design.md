# A description for each pipeline stage: design

Date: 2026-12-09. Status: **awaiting the operator's approval.** Issue:
[#356](https://github.com/chetto1983/Aura/issues/356). Spec of the cockpit's CRM view:
[2026-12-05-crm-cockpit-view-design.md](2026-12-05-crm-cockpit-view-design.md).

## Intent

Whoever fills in a deal should pick the right stage without guessing what a name means. Each stage
gets a short explanation, opened on request (click, tap or keyboard), in both the create and the
edit form. The operator also wants the 11 stages of #356 in their own CRM. Those stages are data
for that workspace, not Aura's seed (operator, 2026-12-09: "solo per il mio CRM").

**Non-goals.** Aura's default stages do not change. Won and lost do not get a meaning: today no
stage has one (`CRMPipeline.tsx`, `CrmSummaryQuery`), so "Sospesa" already counts as neither.

**Anti-goals.**
- No silent reclassification of the real deals.
- Opening the help never changes the chosen stage.

## What exists, inventoried

| Need | Where it is | State |
|---|---|---|
| Rename, reorder, add or remove stages, moving the deals of a removed one | `CRMStageSettings` → `OptionsController::updateStages` → Relaticle's `SetCustomFieldOptions` | **Exists.** The 11 stages need no code |
| A reason for "Chiusa persa" | Custom deal field (Impostazioni CRM → Campi) | **Exists.** A text field "Motivo della perdita", no code |
| A description per stage | Relaticle 3.14.2 and `origin/main` (read 2026-12-09): an option's `settings` holds only `color`, and `celebrate` for stages (`app/Data/StageOptionSettings.php`) | **Missing** |
| The stage picker in the form | `CRMRecordForm.tsx`, `case 'select'`: Radix Select (`components/ui/select.tsx`) | A button inside an item would select it |
| A touch-friendly popover | `components/ui/popover.tsx` (Radix). `tooltip.tsx` opens on hover only | **Exists** |

Ecosystem, read 2026-12-09:
- **Atomic CRM**, which the cockpit's look follows: `dealStages` is `{value, label}` (`src/components/atomic-crm/deals/stages.ts`).
- **Relaticle `main`:** no option description.
- **LibreChat / Hermes:** neither has a CRM, so nothing to take.

## Approaches

1. **A `description` in the option's settings, carried by Relaticle's own write path (chosen).**
   `StageOptionSettings` gains `?string $description`. `CustomFieldOptionPlan` and
   `SetCustomFieldOptions` carry it as they carry `celebrate`. `OptionsController` and the MCP
   schema (`CustomFieldSchema`) return it. One place to store it, in the CRM's own database. One
   write path, which already checks the admin role, the stale list and the transaction. The agent
   reads the description in the schema, so it picks stages by meaning too. Cost: four upstream
   files more in `aura.patch`, applied with `--fuzz=0`, so a Relaticle bump that moves them fails
   loudly.
2. **The descriptions in Aura's Postgres, keyed by option id.** No patch, but a second source of
   truth that drifts when a stage is renamed or removed, and that the agent's schema does not see.
3. **The descriptions written into the stage names** ("Prospezione: ricerca…"). No code, but it
   breaks the issue's "the name stays short", the board's columns and the filters by label.

Approach 2 splits the data and 3 breaks the requirement, so 1 is the only one that fits. The patch
is a candidate for an upstream PR to Relaticle once it has run on the VM.

## Design

**Storage and write.**
- `description` is an optional option setting of at most 500 characters.
- In the change list: absent means unchanged, and `""` clears it. That differs from `color` on
  purpose, because a description is removed, never replaced by a default.
- The model's `saving` hook preserves `celebrate` for Filament's repeater, and now the description
  too: a save through the package's own settings class keeps both (Pest "keeps the description when
  the package saves its own settings class", 2026-12-09). A `StageOptionSettings` assigned whole,
  from the class or an array, is taken as the whole settings: its null description is a clear,
  which `SetCustomFieldOptions` relies on.
- An encrypted field refuses a non-empty description, since its option names are ciphertext. The
  options answer says `encrypted`, and the cockpit offers no description field there.

**Read.**
- `OptionsController::answer` adds `description`.
- `CustomFieldSchema` loads the options' `settings` and adds `description` to a choice option that
  has one, for every choice field and not only stages: one shape, no special case.
- The Go gateway forwards it: `mcp.CRMOption.Description *string`. `nil` means absent, which
  keeps the stored description.

**Editing.**
- The options editor (`CRMOptionsEditor`, shared by the stages and by every choice field) gets a
  description input under each option's name.
- The input is small, one row, and grows as you type.

**The help in the form.**
- An ⓘ button sits beside the Fase select, with the accessible name "Spiegazione delle fasi". It
  appears only when at least one option has a description.
- It opens a Radix Popover that lists every stage in order, name and description, with the chosen
  one marked and scrolled into view.
- The popover closes with Esc, a click outside or its close button. It never touches the
  select's value, and its width is `min(22rem, 100vw - 2rem)`.
- **Why not an ⓘ inside each item:** in a Radix Select, a click on an item selects it, which is
  the issue's anti-goal. The list in the popover also lets you compare stages before you choose.
- The same help serves every choice field that has descriptions.

**The data change, last and separate.**
1. Read the real CRM's stages and their record counts, read-only.
2. Show the operator the old → new table and get an explicit yes.
3. Apply it through the stage dialog or its PUT, with explicit replacements.

The likely table, if the real CRM has the same 10 stages as the lab VM (2026-12-09):

| Kind | Stages |
|---|---|
| Kept (4) | Prospezione, Qualificazione, Chiusa vinta, Chiusa persa |
| Renamed (4) | Analisi delle esigenze → Analisi problema / Esigenza; Proposta di valore → Proposta tecnica; Proposta/Preventivo → Proposta economica / Preventivo; Negoziazione/Revisione → Negoziazione / Revisione |
| Removed, with replacement (2) | Identificazione dei decisori → Qualificazione; Analisi della percezione → Negoziazione / Revisione |
| New (3) | Valutazione tecnica, Attesa decisione / Ordine, Sospesa / Posticipata |

A rename keeps the stage's id and its history. The descriptions are the issue's texts.

## Left to the builder

- The test layout and the exact i18n keys.
- Whether the description input shows on every option editor or only after "Aggiungi
  descrizione". Pick what keeps the editor short.

## What this design does not prove

- That the real CRM has the lab VM's 10 stages. The table above is a hypothesis until the
  read-only look.
- That Relaticle would take the patch upstream.
