# The settings redesigned, part 2a: Spesa, Modelli, Servizi — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** an administrator chooses the models, the spending limits and the services in plain words, in the rows of part 1, with every technical name and rare value inside "Dettagli tecnici".

**Architecture:** `useModelSettings(scope)` already loads, tracks and saves any set of keys, so each page is one form over its own scope. What the forms share (the save row with its outcomes, a secret's row, the names card) is built once with the simplest page, Spesa. The route's logic (provider, held route, ChatGPT and Claude accounts) is lifted from `ModelSettingsPanel` into one hook used by Modelli and by the first run, which keeps today's form.

**Tech Stack:** React 19 with the React Compiler, TanStack Query, Tailwind 4, shadcn copy-ins, vitest 5, Playwright.

**Spec:** `docs/superpowers/specs/2026-12-23-settings-redesign-design.md`, "What moves where" first. Part 2b (Persone, Telegram, Accesso remoto, signing out with unsaved text) follows this plan.

## Global Constraints

- **Needs part 1 landed:** `SettingsRows.tsx` with the shared "Dettagli tecnici" card, `useUnsavedGuard(dirty, save)`, `settingsSections.ts`.
- **Nothing is lost, at any commit.** Every key of `ALL_SETTINGS` (25) is editable on exactly one page after each task: a task takes from the old pane only what it moves, and the old pane keeps the rest until its own task.
- **No new server route, no migration, no new dependency.**
- **The order of the writes stays** (`modelSettingsState.ts`): the Claude key, the profile batch, then single rows in scope order. A held route is not written; the rest of the profile batch then goes last.
- **The first run keeps today's form,** fields, variable names and order included.
- **Plain words first.** Outside "Dettagli tecnici" no variable name, "token", "sidecar", "embedding", "routing". OpenRouter, Claude, ChatGPT and Ollama stay. The restart notice says what waits in plain words, not in variable names.
- **"Dettagli tecnici" is one closed card per page:** first the rare controls named in each task, editable, then the names list: for each key of the page its plain label, the variable, whether the value is saved here or the default, whether it applies at once, and "Ripristina" where the panel has it today.
- **A secret is never shown:** "Salvata" or "Non impostata", and "Cambia" opens a field.
- **A member** never sees these pages, and their browser asks none of these routes.
- **Sizes:** rows at least 56 px, targets at least 44 px (in pixels: `min-h-11` is 42.6 px on a phone), fields 16 px, nothing cut at 320 px. Text sizes in `rem` classes that pass `readabilityTokens`.
- **Tests:** vitest on the touched files only, from `web/` on Windows, then `npm run typecheck`, `npm run lint`, `npm run deadcode`, `npm run build`. Playwright on `mobile-chrome` and `chrome`. A changed test is named in the commit body with its reason.
- **Commits:** one per task, by pathspec, no AI attribution. `internal/webui/dist` is rebuilt and committed when the plan lands on master.
- **E2E of each task:** lab VM, then the operator's Android phone over ADB, only while Aura is the page in front, and a desktop Chrome. Results in `docs/superpowers/verification/2026-12-24-settings-redesign-2a.md`. The operator set the goal "close E2E approved design" (2026-12-23): the next task starts when the one before has passed, with a report and no stop.
- **Push:** once, after the last task and the final review.
- **Models:** `sonnet` for the implementers and the task reviews; `opus` for the final review.
- **Copy** (EN and IT; what is not here is the implementer's, in the same plain words, listed in the report):

  | Where | Italian | English |
  |---|---|---|
  | Spesa | `Spesa` / `Ultimi 12 giorni` / `Chi ha speso di più, da sempre` | `Spending` / `Last 12 days` / `Who has spent most, all time` |
  | Spesa | `Limite mensile dei servizi` / `Chiave di gestione di OpenRouter` | `Monthly limit for services` / `OpenRouter management key` |
  | Spesa | `Per ogni risposta` / `Passaggi al massimo` / `Tempo al massimo` | `For each answer` / `Steps at most` / `Time at most` |
  | a key | `Salvata` / `Non impostata` / `Cambia` | `Saved` / `Not set` / `Change` |
  | Modelli | `Conversazione` / `Servizio` / `Modello` / `Chiave` / `Indirizzo` | `Conversation` / `Service` / `Model` / `Key` / `Address` |
  | Modelli | `Immagini, video e voce` / `Immagini` / `Video` / `Ascolto` / `Voce` / `Timbro` | `Images, video and voice` / `Images` / `Video` / `Listening` / `Voice` / `Tone of voice` |
  | listening, voice, search | `Sul computer di Aura` / `In rete` | `On Aura's computer` / `Online` |
  | Servizi | `Ascolto` / `Voce` / `Memoria e ricerca` / `Lettura delle mail` | `Listening` / `Voice` / `Memory and search` / `Reading mail` |
  | Servizi | `In funzione` / `Si sta avviando` / `Fermo` / `Non serve: si usa in rete` / `Da controllare` | `Running` / `Starting` / `Stopped` / `Not needed: online is used` / `Needs a look` |
  | Servizi | `Riavvia Aura` / `Aura si ferma per circa un minuto. Riavviarla adesso?` / `Riavvia` | `Restart Aura` / `Aura stops for about a minute. Restart it now?` / `Restart` |
  | a notice | `Una modifica aspetta il riavvio di Aura.` | `A change is waiting for Aura to restart.` |

## Review Focus

1. **An admin changes the service, leaves the page and comes back:** part 1's question asks first, and nothing half-saved is left. Task 2.
2. **A first key for Claude:** the key alone is saved, the route waits, and the page says what is next. Task 2.
3. **One "Salva" is several writes.** On Spesa the six batch limits go first, then the cap, the key and the two background limits one by one: a refused batch stops the rest. The message says that it was not all saved, every edit stays on the form, and saving again is safe. Tasks 1 and 2.
4. **A route for memory and search edited but not applied:** leaving asks, and "Salva" or a "Ripristina" elsewhere on the page does not wipe it. Task 3.
5. **A stray tap on "Riavvia Aura":** nothing restarts without the question. Task 3.

## Decisions taken while writing this plan

- **Three scopes, no key twice:** `SPENDING_SCOPE` (the cap, then the management key, in this order so that one reconciler pass mints both, then the eight limits), `MODELS_SCOPE` (the Claude key, provider, address, model, provider order, image, video, listening, voice, timbre), `SERVICES_SCOPE` (the four of the embedding route and the decision model). `FIRST_RUN_SCOPE` is today's routing group whole. A test checks the union and the overlaps.
- **Spesa comes first** because it needs none of the route's logic, and the shared parts settle there.
- **The spend's window is the server's:** twelve days for the figures, all time for the ranking. The words follow the server, not the other way round.
- **Image and video have no "Sul computer di Aura":** they always run on OpenRouter. Listening, voice and search do.
- **Only listening and voice have a health to show** (`/api/admin/sidecars`). "Memoria e ricerca" and "Lettura delle mail" show the route in use, never an invented state. A service stopped because the online one is in use is normal, and says so.
- **The restart gets a question.** Today the button appears only after a change that needs it; on Servizi it is always there. One button on the page serves the row and both notices.
- **The notice follows the page:** Modelli shows it when a waiting key is one of its own (the voices); Spesa never has one, all its keys apply at once; Servizi shows it for any.
- **The refused limit cannot be named:** the server's answer carries no key. When a save is refused and a limit inside the closed card was edited, the card opens; the message stays by the button.
- **What OpenRouter answers to a new cap or key** is not shown on Spesa, as today; the first run keeps showing it.
- **`SettingField` gains a plain variant** (label, control, one sentence). The first run keeps the full one.

## File structure

- New in `web/src/settings/admin/`: `SpendingPage.tsx`, `ModelsPage.tsx`, `ServicesPage.tsx`, `SettingsForm.tsx`, `TechnicalNames.tsx`, `SecretRow.tsx`, `useModelRoute.ts`.
- Changed: `modelSettingsDefs.ts`, `modelSettingsState.ts`, `SettingField.tsx`, `SpendOverview.tsx`, `EmbeddingBackendControl.tsx`, `EmbeddingSpacePanel.tsx`, `DecideBackendControl.tsx`, `SidecarStatus.tsx`, `RestartAuraControl.tsx`, `SettingsWorkspace.tsx`, `ModelSettingsPanel.tsx` → `FirstRunModelForm.tsx`, `onboarding/RouteStep.tsx`, the i18n files.
- `ModelSettingsPanel`'s twelve test files follow what they test: `openrouter` and the limits to `SpendingPage`; `chatgpt`, `claude`, `providerMemory`, `routes`, `media`, `voice`, `applied`, `restart` to `ModelsPage` or `useModelRoute`; `ModelSettingsPanelDecide` to `ServicesPage`; `saveOutcome` and the base file to `FirstRunModelForm`. A case is dropped only with its reason in the commit body.
- Playwright: `settings.spec.ts`, `chatgpt-plan.spec.ts`, `management-key-onboarding-live.spec.ts`, `model-settings-hot-reload-live.spec.ts` press or read what moves.

---

### Task 1: Spesa e limiti, with the parts the forms share

**Files:** Create `admin/{SpendingPage,SettingsForm,TechnicalNames,SecretRow}.tsx`. Modify `modelSettingsDefs.ts` (the scopes; the old routing pane in the settings loses the cap and the management key, the first run keeps them), `SettingField.tsx`, `SpendOverview.tsx`, `SettingsWorkspace.tsx`, i18n. Tests next to them and `web/e2e/settings.spec.ts`.

**Interfaces — Produces:**
- `SettingsForm({ settings: ModelSettingsState, blocked?: boolean, holdRoute?: boolean, onSaved?: () => void, children })`: the fields, "Salva", saved and refused, and the unsaved question.
- `TechnicalNames({ defs, settings })`; `SecretRow({ def, settings })`; `SettingField`'s `plain` variant.
- `SPENDING_SCOPE`, `MODELS_SCOPE`, `SERVICES_SCOPE`, `FIRST_RUN_SCOPE`.

- [ ] **Step 1: Failing tests.** The scopes: their union is `ALL_SETTINGS`, the three pages share no key, the cap comes before the management key. The page: the total of twelve days and who has spent most in view, the other four figures with their lines in "Dettagli tecnici"; the over-allocation warning still in view; a failed read of the spend leaves the form usable; the cap; the management key as a secret; steps and time in view, the other six limits in the closed card. The writes in order; a refused batch stops the rest, keeps every edit, says that not all was saved and opens the card when one of its limits was edited; the unsaved question; the first run's fields unchanged.
- [ ] **Step 2: Run** them. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the settings and onboarding suites. Expected: PASS.
- [ ] **Step 5: Commit** "Put what Aura spends and its limits on one page".
- [ ] **Step 6: Live.** Phone: the figures against the old pane's, taken before the deploy; the steps changed by one and put back; the cap and the key still reachable, and not touched.

### Task 2: Modelli

**Files:** Create `admin/ModelsPage.tsx`, `admin/useModelRoute.ts`. Modify `ModelSettingsPanel.tsx` (uses the hook; its settings' Servizi pane loses the three speech keys), `SettingsWorkspace.tsx`, i18n. Tests next to them, `web/e2e/settings.spec.ts`, `web/e2e/chatgpt-plan.spec.ts`.

**Interfaces — Produces:** `useModelRoute(settings: ModelSettingsState)`: the provider in use, `choose(provider)`, the model picker's binding, whether the route is held or blocked, the ChatGPT account's readiness, and `afterSave()` for the catalogue after a replaced Claude key.

- [ ] **Step 1: Failing tests.** "Conversazione": the service as a choice among five; each service's last model and address come back; the Claude key as a secret; the ChatGPT account; the address only where it can be edited. "Immagini, video e voce": the five keys; "Sul computer di Aura" for listening and voice only; the timbre only with an online voice. "Dettagli tecnici": OpenRouter's provider order, then the names. A held route, a first Claude key, a refused batch; the notice only when a waiting key is this page's, in plain words; the unsaved question.
- [ ] **Step 2: Run** them. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the settings and onboarding suites. Expected: PASS.
- [ ] **Step 5: Commit** "Say which model Aura uses in plain rows".
- [ ] **Step 6: Live.** Phone: the page against the old pane's values; the image model changed and put back; a question to Aura answered after it.

### Task 3: Servizi, and what is left of the old panel

**Files:** Create `admin/ServicesPage.tsx`. Modify `SidecarStatus.tsx`, `EmbeddingBackendControl.tsx`, `EmbeddingSpacePanel.tsx`, `DecideBackendControl.tsx`, `RestartAuraControl.tsx`, `modelSettingsState.ts`, `ModelSettingsPanel.tsx` → `FirstRunModelForm.tsx`, `onboarding/RouteStep.tsx`, `modelSettingsDefs.ts` (the groups go), i18n. Tests next to them, `web/e2e/settings.spec.ts`, `web/e2e/management-key-onboarding-live.spec.ts`.

- [ ] **Step 1: Failing tests.** In view: the four services, listening and voice with each of the daemon's states in words, the other two with their route; the restart row where the daemon supports it, its question, its wait and its failures as today. In "Dettagli tecnici": the search route's three choices with its preview, its warnings and its own "Applica", the state of the space, the decision model with "Salva", then the names. An edited and unapplied route counts as unsaved and survives "Salva" and "Ripristina". One restart button on the page. The first run: today's fields, outcomes and restart.
- [ ] **Step 2: Run** them. Expected: FAIL.
- [ ] **Step 3: Implement.** `groups`, `MODEL_SETTINGS_GROUPS` and the dead branches go.
- [ ] **Step 4: Run** the settings and onboarding suites. Expected: PASS.
- [ ] **Step 5: E2E spec:** the three pages at 320, 360 and 1280 px, no sideways scroll, axe clean in both themes.
- [ ] **Step 6: Commit** "Show Aura's services by what they do".
- [ ] **Step 7: Live.** Phone: the states against `docker ps` on the VM; the question of the restart refused, then a restart from the page and Aura back.

### Closing

- [ ] Final whole-branch review (`opus`), its findings fixed in one wave.
- [ ] prd.md: a dated paragraph in the cockpit's section, with what the runs measured and what they do not prove.
- [ ] Push, CI green, the plan's row and file go from the roadmap and `plans/`.
