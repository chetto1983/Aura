# The settings redesigned, part 1: "Per te" — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Impostazioni opens on one list whose first row is Notifiche; every personal topic has its own short page; Back and a back arrow work on a phone.

**Architecture:** One registry (`settingsSections.ts`) says which pages exist, who sees them and which state a row shows. The page in view is named in the history entry beside the shell's `surface`, read by one hook that both the settings and the shell's phone bar use. Rows and cards are shadcn's `item`, wrapped once. The admin rows open today's panels under their new names; part 2 redraws those.

**Tech Stack:** React 19 with the React Compiler, React Router 8, TanStack Query, Tailwind 4, shadcn copy-ins, vitest 5, Playwright.

**Spec:** `docs/superpowers/specs/2026-12-23-settings-redesign-design.md`. Read it with this plan.

## Global Constraints

- **Needs** `web/src/shell/PhoneBar.tsx` and `web/src/shell/breakpoints.ts` (`usePhoneShell()`), from Task 1 of `2026-12-23-cockpit-phone-frame.md`. That plan's owner is told before `useRoutedSurface.ts`, `PhoneBar.tsx` or `AppShell.tsx` is touched. No bar of our own meanwhile.
- **Nothing is lost.** The spec's "What moves where" is the inventory: a control leaves its old place in the task that gives it the new one.
- **No new server route, no migration, no new dependency.** `item` and `separator` are copied in with the shadcn CLI, their imports adapted to `@/lib/utils` as in the other parts.
- **What stops being used is deleted** in the same task: `SettingsRail.tsx`, `useSettingsSection.ts`, `aura.settings.section`, the strings no page shows. `SectionRail` stays: Governance uses it.
- **A state in the list never probes an outside service** and never delays a row.
- **Sizes:** rows at least 56 px, targets at least 44 px, fields 16 px, nothing cut at 320 px. Text sizes in `rem` classes that pass `readabilityTokens`.
- **Copy** (EN and IT, `web/src/i18n/resources.settings.list.ts`; page titles are the row labels):

  | Key | Italian | English |
  |---|---|---|
  | `settings.groups.personal` / `admin` | `Per te` / `Amministrazione` | `For you` / `Administration` |
  | `settings.pages.notifications` | `Notifiche` | `Notifications` |
  | `settings.pages.appearance` | `Aspetto e lingua` | `Appearance and language` |
  | `settings.pages.profile` | `Il tuo profilo` | `Your profile` |
  | `settings.pages.mail` | `Posta e calendario` | `Mail and calendar` |
  | `settings.pages.permissions` | `Permessi di Aura` | `Aura's permissions` |
  | `settings.pages.sharing` | `Link condivisi` | `Shared links` |
  | `settings.pages.security` | `Sicurezza` | `Security` |
  | `settings.pages.model` | `Modelli` | `Models` |
  | `settings.pages.budget` | `Spesa e limiti` | `Spending and limits` |
  | `settings.pages.identities` | `Persone` | `People` |
  | `settings.pages.channels` | `Telegram` | `Telegram` |
  | `settings.pages.remote-access` | `Accesso remoto` | `Remote access` |
  | `settings.pages.backends` | `Servizi` | `Services` |
  | `settings.pages.mail-alerts` | `Quali mail contano` | `Which mail matters` |
  | `settings.pages.reminders` | `Promemoria e risultati` | `Reminders and results` |
  | `settings.notifications.off` | `Aura non può avvisarti quando è chiusa.` | `Aura can't tell you anything while it is closed.` |
  | `settings.notifications.what` / `when` | `Che cosa ti avvisa` / `Quando` | `What tells you` / `When` |
  | `settings.notifications.waits` / `always` | `Aura aspetta una tua risposta` / `Sempre` | `Aura is waiting for your answer` / `Always` |
  | `settings.notifications.mail` | `Mail importanti` | `Important mail` |
  | `settings.state.on` / `off` / `blocked` / `unavailable` | `Attive` / `Spente` / `Bloccate` / `Non disponibili qui` | `On` / `Off` / `Blocked` / `Not available here` |
  | `settings.back` | `Indietro` | `Back` |
  | `theme.system` | `Come il dispositivo` | `Same as the device` |
  | `settings.appearance.colors` / `language` | `Colori` / `Lingua` | `Colours` / `Language` |
  | `settings.profile.who` / `how` / `more` | `Chi sei` / `Come ti risponde` / `Altro su di te` | `Who you are` / `How Aura answers you` / `More about you` |
  | `settings.permissions.standing` / `rules` | `Approvate per sempre` / `Le tue regole` | `Always approved` / `Your rules` |
  | `settings.technical` | `Dettagli tecnici` | `Technical details` |
  | `settings.unsaved.title` / `body` | `Hai modifiche non salvate` / `Se esci adesso le perdi.` | `You have unsaved changes` / `If you leave now you lose them.` |
  | `settings.unsaved.stay` / `leave` | `Resta` / `Esci senza salvare` | `Stay` / `Leave without saving` |

- **Tests:** vitest on the touched files only, from `web/` on Windows, then `npm run typecheck`, `npm run lint`, `npx knip`. Playwright on `mobile-chrome` and `chrome`. A changed test is named in the commit body with its reason.
- **Commits:** one per task, by pathspec, no AI attribution. `internal/webui/dist` is rebuilt and committed when the task lands on master.
- **E2E of each task:** lab VM, then the operator's Android phone over ADB, only while Aura is the page in front, and a desktop Chrome. Results in `docs/superpowers/verification/2026-12-23-settings-redesign.md`. The operator set the goal "close E2E approved design" (2026-12-23): the next task starts when the one before has passed, with a report and no stop.
- **Push:** once, after the last task and the final review.
- **Models:** `opus` for Task 1's implementer and review (the history) and for the final review; `sonnet` for the rest.

## Review Focus

1. **A person lands on a page with nothing under it** (`?settings=notifications`, a reload, a link in the notification text): the back arrow goes to the list, never out of Aura. Task 1.
2. **A switch pressed while its save fails or the network is gone** returns to what the server holds and says so. Tasks 1 and 2.
3. **The profile saved on one device while the channel is changed on another**: both survive. Task 1 (the write) and Task 3 (the form).
4. **A window crossing 48rem, or a phone turned, with text typed in the profile:** the text stays and the same page is in view. Task 3.
5. **A member** never sees an admin row, an admin's request never leaves the browser for them, and `?settings=model` shows them the list. Tasks 1 and 4.

## Decisions taken while writing this plan

- **The page is in the history entry's state,** `{ surface: 'settings', settings: '<id>', settingsUnder: true }`, as `useRoutedSurface` names every page but Documents. No address of its own: the server would need a new route to serve it. `settingsUnder` says that the entry below is the parent, so the arrow may go back in the history; without it the arrow replaces the entry with the parent.
- **`mail-alerts` and `reminders` are pages with a parent** (`notifications`), not rows of the list.
- **Section ids stay** (`model`, `budget`, `identities`, `channels`, `backends`), so every existing `?settings=` link works; only the labels change.
- **The profile is written through one function,** `patchProfile(fields)`: read, change those fields, PUT. The server has no partial write and none is added.
- **The desktop's list is 18rem wide and no longer resizable.** Its labels are short and the same for everyone.
- **`DocumentDetail` keeps its own question** (Task 3). Its blocker also holds while a request is running, lets
  its own navigations through by a flag it sets around them, and shares the dialog with actions of the page that
  navigate nowhere, under Documents' own words: none of it fits `useUnsavedGuard(dirty)` without a flag.
- **Quiet hours keep their save button** and the alert's words theirs: a time field changes digit by digit.

## File structure

| File | Responsibility |
|---|---|
| `web/src/components/ui/item.tsx`, `separator.tsx` (new, shadcn) | The row and its line |
| `web/src/settings/SettingsRows.tsx` (new) | `SettingsCard`, `LinkRow`, `SwitchRow`, `ChoiceRows`, `ValueRow`, `ActionRow`, `TechnicalDetails` |
| `web/src/settings/settingsSections.ts` | The registry: id, group, icon, label, who, parent |
| `web/src/settings/useSettingsPage.ts` (new) | The page in the history: `page`, `open`, `back` |
| `web/src/settings/SettingsList.tsx` (new) | The list, its groups and states |
| `web/src/settings/settingsStates.ts` (new) | Each row's state hook |
| `web/src/settings/SettingsWorkspace.tsx` | List and page, on a phone and on a desktop |
| `web/src/settings/notifications/NotificationsPage.tsx`, `RemindersPage.tsx` (new) | Notifiche and the channel |
| `web/src/settings/mail/MailAlertsPage.tsx` (new, from `MailAlertSection.tsx`) | Quali mail contano |
| `web/src/settings/AppearancePage.tsx` (new) | Theme, language, animations |
| `web/src/settings/useUnsavedGuard.tsx` (new) | The question before unsaved text is lost |

---

### Task 1: The list, and Notifiche first

**Files:** Create `item.tsx`, `separator.tsx`, `SettingsRows.tsx`, `useSettingsPage.ts`, `SettingsList.tsx`, `settingsStates.ts`, `NotificationsPage.tsx`, `RemindersPage.tsx`, `MailAlertsPage.tsx`, `resources.settings.list.ts`. Modify `settingsSections.ts`, `SettingsWorkspace.tsx`, `DeviceNotificationsSection.tsx`, `QuietHoursSection.tsx`, `MailSettingsSection.tsx`, `ProfilePanel.tsx` (the channel and nothing else leaves), `profileApi.ts`, `IdentityAccessPanel.tsx` (approvals and spend leave), `shell/useRoutedSurface.ts`, `shell/PhoneBar.tsx`, `AppShell.tsx`, `i18n/resources*.ts`. Delete `SettingsRail.tsx`, `useSettingsSection.ts`, `MailAlertSection.tsx`. Tests next to them; `web/e2e/settings.spec.ts` (new) and the specs that open a section by its old name (`git grep -n "settings" web/e2e`).

**Interfaces — Produces:**
- `type SettingsPageId`; `SETTINGS_PAGES: readonly SettingsPageDef[]` with `{ id, icon, labelKey, group?: 'personal' | 'admin', parent?: SettingsPageId, adminOnly }`; `visiblePages(isAdmin, authula)`
- `useSettingsPage(): { page: SettingsPageId | undefined; open(id): void; back(): void }`
- `SettingsRows`: `SettingsCard({ title?, children })`, `LinkRow({ icon?, label, hint?, value?, current?, onOpen })`, `SwitchRow({ label, hint?, checked, busy?, disabled?, error?, onChange })`, `ChoiceRows<T>({ label, value, options, onChange })`, `ValueRow({ label, hint?, value })`, `ActionRow({ label, hint?, children })`, `TechnicalDetails({ children })`
- `patchProfile(fields: Partial<ProfileDoc>): Promise<ProfileDoc>`
- `PhoneBarProps.onBack?: () => void`: when set, a back arrow named `settings.back` takes the place of the menu button

- [ ] **Step 1: Failing tests.**
  - `useSettingsPage`: `open` adds one entry; `back` after `open` returns to the entry below with the list in view; `back` on an entry without `settingsUnder` replaces it with the parent and leaves the history's length alone; a page the person may not see reads as the list; leaving Impostazioni through `setSurface` drops both keys, and coming back shows the list; Back from another surface returns to the page that was open.
  - `?settings=<id>`: on a phone the list is under the page; for each of the ten old ids the right page opens; an unknown id opens nothing; the parameter leaves the address.
  - `SettingsList`: an admin's thirteen rows and a member's seven, in the spec's order, Sicurezza only with Authula; the rows are drawn before any read answers; a failed read leaves the row without a state; for a member no request goes to `/api/settings` or `/api/admin`; opening the list asks neither the spend, nor remote access, nor the shares.
  - Notifiche's state: `on` → Attive, `ready` → Spente, `blocked` → Bloccate, `address` / `home-screen` / `unsupported` → Non disponibili qui, no server push → no state.
  - `NotificationsPage`: off and allowed → the box with "Attiva", which turns it on inside the press (no `await` before `turnOnPush`); address, blocked, home-screen, unsupported → the box with today's sentence, and Accesso remoto's button for an admin while it is off; the mail switch with its consent sentence and, once on, the row to "Quali mail contano"; the hours only while "Non disturbare" is on. Every case the three old section tests cover still holds, moved and not weakened.
  - `RemindersPage`: today's five channels; a choice calls `patchProfile({ defaultNotify })`; a failure goes back to the stored one and says so.
  - `patchProfile`: the PUT carries the fresh document with only the given fields changed; a failed read writes nothing.
  - `PhoneBar` with `onBack`: the arrow replaces the menu button; without it nothing changes.
- [ ] **Step 2: Run** the touched vitest files. Expected: FAIL.
- [ ] **Step 3: Implement.** Phone (`usePhoneShell()`): the list or the page, never both; the bar's title is the page's. Desktop: the list at 18rem and the page, `max-w-3xl`, Notifiche when none is named. Focus goes to the page's title on `open`, to the row on `back`; the list's scroll position is kept. The pages not redrawn yet mount today's panels: `profile`, `mail`, `security`, `sharing`, `permissions` (`StandingApprovalsPanel`), `model`, `budget` (`SpendOverview` and the tokens group), `identities`, `channels`, `remote-access`, `backends`. "Aspetto e lingua" enters the list in Task 2 with its page.
- [ ] **Step 4: Run** the same files, then the settings and shell suites. Expected: PASS.
- [ ] **Step 5: E2E spec** (`web/e2e/settings.spec.ts`): `mobile-chrome` at 360×726: from the chat to the notifications' switch in four taps, the switch in view without a scroll; arrow and Back both return to the list, then to the chat; at 320 px no sideways scroll on the list, Notifiche, Quali mail contano, Promemoria. `chrome` at 1280 px: list and page side by side, one entry per topic.
- [ ] **Step 6: Commit** "Open the settings on one list, with the notifications first".
- [ ] **Step 7: Live.** Lab VM and phone: the row says Attive; off and on again (the device row goes and returns); "Non disturbare" off and on, hours as they were; the channel changed and put back; arrow, Back, swipe; `?settings=remote-access` from the tunnel's address. A member account's list, if one can sign in.

### Task 2: Aspetto e lingua

**Files:** Create `AppearancePage.tsx`. Modify `theme/applyTheme.ts`, `theme/useThemeMode.ts`, `theme/ThemeSwitcher.tsx`, `settingsSections.ts`, `settingsStates.ts`, `ProfilePanel.tsx` (Anima Aura leaves), the i18n files, and any inline script that stamps the theme before React. Tests next to them.

**Interfaces — Produces:** `type ThemeChoice = 'light' | 'dark' | 'system'`; `getThemeChoice()`, `setThemeChoice(choice)`, `useThemeChoice()`; `useThemeMode()` stays the theme in force.

- [ ] **Step 1: Failing tests.** Nothing stored → dark; `system` follows `prefers-color-scheme` at load and when it changes, and stops following once light or dark is chosen; the header's switcher shows the theme in force, changes with the page without a reload, and choosing there leaves `system`; the language changes the page at once and `<html lang>` with it; the animations' switch as today; the row's state is the choice.
- [ ] **Step 2: Run** them. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the theme, i18n and settings suites. Expected: PASS.
- [ ] **Step 5: Commit** "Give the theme, the language and the animations a page".
- [ ] **Step 6: Live.** Phone: Come il dispositivo follows Android's dark mode, switched by the operator or over ADB and put back; Chiaro looked at on the list and on Notifiche; English and back.

### Task 3: Il tuo profilo, and text that is not lost

**Files:** Create `useUnsavedGuard.tsx`. Modify `ProfilePanel.tsx` (split at 600 lines or below), `MailAlertsPage.tsx`, `documents/DocumentDetail.tsx` (uses the shared guard if its extra conditions fit without a flag; otherwise it stays and the plan says why), `settingsStates.ts`, the i18n files. Tests next to them and `web/e2e/settings.spec.ts`.

**Interfaces — Produces:** `useUnsavedGuard(dirty: boolean): ReactNode` — the question to render; it blocks a row, Back, another surface and, through `beforeunload`, a closed tab.

- [ ] **Step 1: Failing tests.** The three cards with their fields, "Altro su di te" closed and opened by a field that fails; all 16 fields reach the PUT, the channel is not among those the form changes; saving after the channel changed elsewhere keeps the new channel; a comma can be typed in a list; the guard asks on a row, on the arrow, on Back and on another surface, "Resta" keeps the text and the place, "Esci senza salvare" goes where the person was going; a saved form does not ask; crossing the phone's breakpoint keeps the text; the member's ChatGPT card, absent for an admin; the row's state is the name.
- [ ] **Step 2: Run** them. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the settings and documents suites. Expected: PASS.
- [ ] **Step 5: Commit** "Fold the profile into three cards and ask before losing text".
- [ ] **Step 6: Live.** Phone: a word added to "Interessi", Back, Resta; saved; removed and saved again, the document as it was.

### Task 4: Posta, Permessi, Link and Sicurezza

**Files:** Modify `mail/MailSettingsSection.tsx`, `mail/providerApps/ProviderAppsPanel.tsx`, `StandingApprovalsPanel.tsx`, `ToolPoliciesPanel.tsx`, `SharedLinksSection.tsx`, `SecurityPanel.tsx`, `BackupCodes.tsx`, `TotpSetup.tsx`, the i18n files. Tests next to them and `web/e2e/settings.spec.ts`.

- [ ] **Step 1: Failing tests.** Posta: the way to the accounts, the row to "Quali mail contano" with its state, the provider apps inside "Dettagli tecnici" for an admin and no request for them from a member. Permessi: the two cards, each with its empty sentence; a member adds and removes a rule. Link: today's list, close one, close all with its question. Sicurezza: the two steps' switch-on, the codes, the password form, each with today's outcomes. Each page has one `h1` or title and no heading twice.
- [ ] **Step 2: Run** them. Expected: FAIL.
- [ ] **Step 3: Implement.** The panels lose their own headings, icons and pitches where the page's title says the same.
- [ ] **Step 4: Run** the settings suite. Expected: PASS.
- [ ] **Step 5: E2E spec:** every page of "Per te" at 320 and 360 px and at 1280, no sideways scroll, axe clean in both themes.
- [ ] **Step 6: Commit** "Put mail, permissions, links and security in the same rows".
- [ ] **Step 7: Live.** Phone and desktop: every page of "Per te" opened; a tool rule added and removed; one test conversation shared and its link closed. Then the acceptance of the spec, control by control, against "What moves where".

### Closing

- [ ] Final whole-branch review (`opus`), its findings fixed in one wave.
- [ ] prd.md: a dated paragraph in the cockpit's section, with what the runs measured and what they do not prove.
- [ ] Push, CI green, the plan's row and file go from the roadmap and `plans/`. Part 2 gets its plan.
