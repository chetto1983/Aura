# The settings redesigned, part 2b: Persone, Telegram, Accesso remoto, and leaving with unsaved text — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** the last three administration pages speak plainly in the rows of part 1, and signing out never throws away typed text without asking.

**Architecture:** the three pages keep their queries, mutations and steps, and change clothes. A small registry beside `useUnsavedGuard` answers two questions for the shell: is anything unsaved, and may the next navigation pass.

**Tech Stack:** React 19 with the React Compiler, React Router 8, TanStack Query, Tailwind 4, shadcn copy-ins, vitest 5, Playwright.

**Spec:** `docs/superpowers/specs/2026-12-23-settings-redesign-design.md`, "What moves where" first.

## Global Constraints

- **Needs part 2a landed** (`SecretRow`, `SettingsForm`), **the phone frame's plan landed** (`shell/`), **and strumenti-1 landed:** it moves `useUnsavedGuard` to `web/src/shell/area/` and gives both areas one history entry. `unsavedForms.ts` goes beside it there, and Strumenti's forms register too.
- **Nothing is lost; no new server route, no migration, no new dependency.**
- **No question that stands today goes away:** the typed confirmation before a person is removed, the one before a Telegram account is unlinked, the ones of remote access.
- **Plain words first.** No "identità operatore", "RBAC", "token", "tunnel" or "connettore" outside "Dettagli tecnici" or a step that must name what Cloudflare calls it.
- **A form with typed text asks before it is left:** the bot's key, a person's limit and the fields of remote access included.
- **The operator's real links are not touched in a live check:** their Telegram account and their remote address stay as they are.
- **Sizes:** rows at least 56 px, targets at least 44 px (in pixels: `min-h-11` is 42.6 px on a phone), fields 16 px, nothing cut at 320 px. Text sizes in `rem` classes that pass `readabilityTokens`.
- **Tests:** vitest on the touched files only, from `web/` on Windows, then `npm run typecheck`, `npm run lint`, `npm run deadcode`, `npm run build`. Playwright on `mobile-chrome` and `chrome`. A changed test is named in the commit body with its reason.
- **Commits:** one per task, by pathspec, no AI attribution. `internal/webui/dist` is rebuilt and committed when the plan lands on master.
- **E2E of each task:** lab VM, then the operator's Android phone over ADB, only while Aura is the page in front, and a desktop Chrome. Results in `docs/superpowers/verification/2026-12-24-settings-redesign-2b.md`. The operator set the goal "close E2E approved design" (2026-12-23): the next task starts when the one before has passed, with a report and no stop.
- **Push:** once, after the last task and the final review.
- **Models:** `sonnet`; `opus` for Task 3 (it ends sessions), its review and the final review.
- **Copy** (EN and IT; the rest is the implementer's, listed in the report):

  | Where | Italian | English |
  |---|---|---|
  | Persone | `Aggiungi una persona` / `Amministra` / `Usa Aura` / `Limite di spesa` / `Togli` | `Add a person` / `Administers` / `Uses Aura` / `Spending limit` / `Remove` |
  | Telegram | `Il tuo Telegram` / `Il bot` / `Chiave del bot` / `Collega un account` / `Mostra codice` | `Your Telegram` / `The bot` / `Bot key` / `Link an account` / `Show code` |
  | Accesso remoto | `Aura da fuori casa` / `Attivo` / `Spento` / `Indirizzo` | `Aura away from home` / `On` / `Off` / `Address` |
  | Accesso remoto | `Serve anche per ricevere le notifiche sul telefono.` | `Notifications on your phone need it too.` |
  | Disconnetti | `Hai modifiche non salvate: se ti disconnetti le perdi.` | `You have unsaved changes: if you sign out you lose them.` |

## Review Focus

1. **A sign-out that fails with typed text on the page:** the person, the page and the text stay, with today's error. Task 3.
2. **Two people administering at once:** a person removed elsewhere while their row is open does not leave a form that saves to nobody. Task 1.
3. **A remote access phase that changes while its fields are typed:** the wizard's refresh keeps the typed text, as today. Task 2.
4. **The forced password change** (`PasswordChangeGate`) uses the same sign-out: it never asks about text that no page holds. Task 3.
5. **A session that ends by itself** goes to the sign-in page without a question. Task 3.

## Decisions taken while writing this plan

- **A person opens in place,** as the roster does today, not on a page of its own.
- **Remote access has four steps** (Cloudflare, the address, the connection, the phone) and keeps them. When it is on, the page opens on "Attivo" and the address, with the management below.
- **The registry of unsaved forms lives with `useUnsavedGuard`:** `useAnythingUnsaved()` and `letNextNavigationPass()`. `DocumentDetail` registers too, also while a request of its runs, as its own question does today.
- **The order of a sign-out:** the question (today's, with one sentence more when something is unsaved), the POST, then the navigation, let through. Going to the sign-in page first is not safe: a failed POST would leave a live session behind it. The cache is cleared only once the address is `/login`, as today.
- **A failed sign-out still turns this device's notifications off** (`leavePush` runs before the POST). Left as it is: the next opening of Aura registers the device again.

## File structure

- New: `web/src/settings/admin/PeoplePage.tsx`, `web/src/shell/area/unsavedForms.ts`.
- Changed: `IdentityRoster.tsx`, `CreditPanel.tsx`, `IdentityAccessPanel.tsx` (goes), `TelegramSettingsPanel.tsx`, `TelegramLinkedAccounts.tsx`, `remoteAccess/*`, `useUnsavedGuard.tsx`, `documents/DocumentDetail.tsx`, `useLogoutSession.ts`, `LogoutButton`, `SettingsWorkspace.tsx`, the i18n files.
- Playwright: `settings.spec.ts`, `remote-access.spec.ts`, `telegram-linked-accounts.spec.ts`, `management-key-onboarding-live.spec.ts`, `identities.ts`.

---

### Task 1: Persone and Telegram

**Files:** as above, the first five and i18n. Tests next to them, `web/e2e/telegram-linked-accounts.spec.ts`, `web/e2e/identities.ts`, `web/e2e/settings.spec.ts`.

- [ ] **Step 1: Failing tests.** A row per person with "Amministra" or "Usa Aura" and "(tu)"; it opens in place to the limit, the spend and "Togli" with today's typed question; adding one opens today's flow; nobody removes themselves; a person gone elsewhere closes their row. Telegram: "Il tuo Telegram" with its state, the code to link, the accounts with "Scollega" and its question; the bot's key as a secret, its check and its reset. Typed text asks before it is left.
- [ ] **Step 2: Run** them. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the settings and admin suites. Expected: PASS.
- [ ] **Step 5: Commit** "Name the people of Aura and their Telegram plainly".
- [ ] **Step 6: Live.** Phone: a test person added, given a limit and removed; the code for Telegram shown and closed, the operator's link untouched.

### Task 2: Accesso remoto

**Files:** `remoteAccess/*`, `SettingsWorkspace.tsx` (the wide layout and the pages headed by their panel go), i18n. Tests next to them, `web/e2e/remote-access.spec.ts`, `web/e2e/settings.spec.ts`.

- [ ] **Step 1: Failing tests.** On: "Attivo", the address, what it is for, the management below with today's questions. Off: the four steps as cards, each with today's outcomes and reasons. A refresh keeps what is typed; typed text asks before it is left.
- [ ] **Step 2: Run** them. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the settings suite. Expected: PASS.
- [ ] **Step 5: E2E spec:** every administration page at 320, 360 and 1280 px, no sideways scroll, axe clean in both themes.
- [ ] **Step 6: Commit** "Redraw remote access in the settings' rows".
- [ ] **Step 7: Live.** Phone: the page as it is, nothing reconfigured. The link of `PhoneStep` opens the page.

### Task 3: Signing out with unsaved text

**Files:** `unsavedForms.ts`, `useUnsavedGuard.tsx`, `documents/DocumentDetail.tsx`, `useLogoutSession.ts`, `LogoutButton`, i18n. Tests next to them and `web/e2e/settings.spec.ts`.

**Interfaces — Produces:** `useAnythingUnsaved(): boolean`; `letNextNavigationPass(): void`.

- [ ] **Step 1: Failing tests.** Also two leftovers of part 1's final review: a failed re-read of the sign-in configuration leaves Sicurezza open, with any backup codes on screen; the mail alert's example words are in English for an English reader. The sign-out: the question names the unsaved text only when there is some; the POST before the navigation; no second question after it; a failed POST keeps the page, the text and the guard; the pass is used by that one navigation and by no later one; the password gate and an ended session never ask; the cache cleared at `/login` only.
- [ ] **Step 2: Run** them. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the settings, shell, chat session and documents suites. Expected: PASS.
- [ ] **Step 5: Commit** "Ask before a sign-out loses what is typed".
- [ ] **Step 6: Live.** Phone: text typed in the profile, "Disconnetti", the question, stay; the text is there and saves. The sign-out itself only with the operator, who has the password. Then the spec's acceptance, control by control, against "What moves where".

### Closing

- [ ] Final whole-branch review (`opus`), its findings fixed in one wave.
- [ ] prd.md: a dated paragraph in the cockpit's section, with what the runs measured and what they do not prove.
- [ ] Push, CI green, the plan's row and file go from the roadmap and `plans/`. The spec is closed.
