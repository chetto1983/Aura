# Phone fixes for the cockpit — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** On a phone the cockpit survives a deploy, tells the truth at sign-in, obeys the finger and the Back button, and leaves the chat readable while the person types.

**Architecture:**
- **Recovery.** The router gets an `errorElement`. When the fatal error is a code chunk that no longer exists, it reloads once by itself; otherwise it shows Aura's own page with a button.
- **Sign-in.** Authula answers 401 to every failure, a database error included. One Authula hook on that route turns a failure that is not about credentials into 503. The login page has one message per cause and never stays in the history.
- **Closing.** One hook, `useCloseRequest`, on the browser's `CloseWatcher`, turns Back into "close what is on top". The existing swipe hook moves onto the drawer's panel.
- **Pages.** The current page is kept in the history entry's state, so Back returns to the page before.
- **Room.** CSS only: while a field has focus on a short touch screen, the header and the dock go.

**Tech Stack:** Go 1.27, Authula 1.52; React 19 with the React Compiler, React Router 8, Radix Dialog, assistant-ui 0.15, Tailwind 4, vitest 5, Playwright.

**Spec:** none apart. These are fixes, and the section below is what they answer to. The redesign for phones is Plan 3 of `docs/superpowers/specs/2026-12-21-cockpit-shell-muse-layout-design.md`.

## Measured, 2026-12-23

On a realme with Android 15 and Chrome 159, Aura installed, 360×726 CSS px, build `6e2c6a011`, except where a line says otherwise.

1. **After a deploy**, a page not loaded before shows React Router's raw "Unexpected Application Error!" (simulated phone, build `b7a8b7d5e` → `6e2c6a011`). The old hashed chunk is gone, and `main.tsx` has no `errorElement`.
2. **Sign-in during a database outage** says "Email o password non corrispondono". Read in code: Authula's `sign_in_handler.go:77-83` answers 401 with `err.Error()` for any error, so the error's text also reaches the browser. `LoginPage.tsx:172` maps every failure to that message.
3. **Back** with the drawer open goes to `/login` with the session still valid: `LoginPage.tsx:196` leaves the login page in the history when the target is `/`. No reason for that exception is recorded; the first version simply called `navigate('/')`.
4. **Back between pages:** only Documenti has its own address, the other pages share `/`. Back from Impostazioni went to Documenti.
5. **A left swipe** on the open drawer closes nothing. The listener is on the shell and the drawer is a portal. **Sign-out** is one tap (read in code, not tapped).
6. **Keyboard open:** the page is 471 px high and the thread gets 90. Header 62, controls 73, composer 113, cost line and tabs 133. Muse hides its dock on the same phone.
7. **No jump-to-end** in the chat. Read in code: only the worker pane has one.

## Global Constraints

- **Starts after** `2026-12-23-push-notifications-1.md` has landed: its sign-out and session-return changes touch the same files. Read them again before Task 2 and Task 3.
- **Desktop does not change**, except the error page (Task 1), the sign-in messages (Task 2), the sign-out question (Task 3), Back between pages (Task 4) and the jump button (Task 5).
- **No new dependency.** `CloseWatcher` where it exists; where it does not, Back stays as today. No fake history entries.
- **No automatic reload** outside the error page: an optional chunk that fails must not cost the person a draft.
- **Copy** (EN and IT, both, or the parity gate fails):

  | Key | Italian | English |
  |---|---|---|
  | `errorBoundary.updated` | `Aura è stata aggiornata. Ricarica per continuare.` | `Aura was updated. Reload to continue.` |
  | `errorBoundary.reload` | `Ricarica` | `Reload` |
  | `login.errors.unavailable` | `Aura non riesce a verificare l'accesso in questo momento. Riprova tra poco.` | `Aura can't check your sign-in right now. Try again shortly.` |
  | `login.errors.tooMany` | `Troppi tentativi. Aspetta un minuto e riprova.` | `Too many attempts. Wait a minute and try again.` |
  | `shell.logoutConfirm.title` | `Vuoi uscire da Aura?` | `Sign out of Aura?` |
  | `shell.logoutConfirm.confirm` | `Esci` | `Sign out` |
  | `shell.logoutConfirm.cancel` | `Resta` | `Stay` |
  | `chat.scrollToEnd` | `Vai all'ultimo messaggio` | `Go to the last message` |

- **Sizes:** rem in classes (`readabilityTokens.test.ts`); touch targets at least 44 px. Files ≤600 LOC: `ExternalStoreChat.tsx` is at 579 and `AppShell.tsx` at 549, so new code goes in its own file.
- **Tests:** vitest on the touched files only, from `D:\Aura\web`, then `npm run typecheck` and `npm run lint`. Go from WSL: `time go test -race -count=1 -run '<names>' ./internal/webauth/`. A changed test is named in the commit body with its reason.
- **Commits:** one per task, from WSL, by pathspec, with the lefthook recipe. `internal/webui/dist` is rebuilt (`npm run build`) and committed with the task.
- **E2E of each task:** `bash scripts/lab_vm_deploy.sh aura`, after agreeing on the VM with the other sessions and checking its free space, then on the operator's Android phone over ADB. The operator unlocks the phone and signs in. Results go to `docs/superpowers/verification/2026-12-23-phone-fixes.md`. Then stop with the operator.
- **Push:** once, after Task 5 and the final review.
- **Models:** Task 2 `opus` (sign-in); Tasks 1, 3, 4 and 5 `sonnet`; final review `opus`.

## Review Focus

1. **A chunk that is missing on the server too.** One reload, then the page with the button: never a loop. Task 1.
2. **A wrong password while everything works** must still say so, and an unknown address must get the very same answer. Task 2.
3. **Two layers open**, a question over the drawer: one Back closes the top one only. Task 3.
4. **A document with unsaved changes** and Back: the existing guard still asks, and the page shown matches the address. Task 4.
5. **A card waiting while the person types:** its buttons can be reached by scrolling in the room left. Task 5.

## Prior art

- **LibreChat** (`b3701195`, MIT): `client/src/lib/assets/recovery.ts` and `lazy.ts` recognise a missing chunk by its message and reload once, guarded, for required imports only. **Taken:** the rule and the message list. **Left:** the rest of the recovery. Task 1's phone check proves whether a plain reload is enough with Aura's service worker. `hooks/Nav/useDrawerSwipe.ts` makes the drawer follow the finger; that is Plan 3's work.
- **Hermes** (`8b57a81693`): `apps/desktop/src/app/chat/scroll-to-bottom-button.tsx`, a button that jumps to the end. **Taken:** the button.
- **Muse** (Android app 21.0.0.21, same phone): the dock hides with the keyboard, Back closes the drawer and the sheets, and a button jumps to the end of the chat. All three taken.

## Decisions taken while writing this plan

- **`CloseWatcher`, not history entries.** It is the browser's own "close request", which Chrome on Android maps to Back. A fake entry would also have to be removed on every other way of closing, next to Task 4's real entries. The step before Task 1 measures it, and the plan stops there if the installed app does not deliver Back to it.
- **The 503 is made on the server.** The raw error text must stop there, and the page should not have to parse Authula's messages.
- **An Authula hook, not a wrapper of ours.** Inventory of 1.52.0, read in the module's source:
  - `Auth.RegisterHook(models.Hook)` is public (`auth.go:247`).
  - `HookAfter` runs also after a refused sign-in, but not when an earlier hook ended the request, and hooks of other plugins may stop it.
  - `HookOnComplete` runs once for every request, right before the response is sent, whatever came before (`router.go:402`). It can still replace the response, so it is the one used.
  - A sign-in has one message about the person, `constants.ErrInvalidCredentials`: Aura gives Authula no sign-in callbacks and does not ask for a verified address (`sign_in_usecase.go:47-115`).
  - The two-factor step answers this route with 200, or with its own 503 when it fails (`plugins/totp/hooks.go`). It never answers 401, so the hook does not touch it.
- **Page in the history state, not in the address.** Real addresses for every page belong to Plan 2, which redraws the navigation.
- **The cost line leaves the phone.** It is in the roadmap item the operator approved on 2026-12-23. Cost and context come back in the panel with Plan 3.
- **Hidden by focus and height, not by height alone.** In landscape with no field focused, the tabs stay.

## File structure

| File | Responsibility |
|---|---|
| `web/src/staleChunk.ts` (new) | Recognise a missing chunk, allow one reload |
| `web/src/RouteErrorView.tsx` (new) | The router's error page |
| `web/src/ErrorBoundary.tsx`, `web/src/main.tsx` | Share that page's look; wire `errorElement` |
| `internal/webauth/signin_unavailable.go` (new) | The hook: 503 for a sign-in that failed for another reason |
| `web/src/routes/LoginPage.tsx` | A message per cause; never left in the history |
| `web/src/shell/useCloseRequest.ts` (new) | Back closes what is on top |
| `web/src/shell/Drawer.tsx`, `useEdgeSwipe.ts` | Swipe and Back on the drawer |
| `web/src/components/ui/confirm-dialog.tsx` | Back on a question |
| `web/src/shell/LogoutButton.tsx` (new) | The sign-out button and its question |
| `web/src/shell/useRoutedSurface.ts` | The page in the history state |
| `web/src/chat/ThreadScrollToEnd.tsx` (new) | The jump button |
| `web/src/styles/responsive-containers.css` | Room for the thread, 16 px fields |

---

### Before Task 1: does Back reach the page?

- [ ] **Measure it on the phone**, in the installed Aura, over DevTools. Add a one-time `click` listener that creates a `CloseWatcher` logging its `close`, tap the page with a finger, then press Back. Expected: it logs, and `location.pathname` does not change. Then two watchers, each from its own tap: one Back closes the last one only. Record both in the verification file. **If either fails, stop and ask the operator:** Tasks 3 and 4 need another design.

### Task 1: The cockpit survives a deploy

**Files:** Create `web/src/staleChunk.ts`, `web/src/RouteErrorView.tsx`. Modify `web/src/main.tsx`, `web/src/ErrorBoundary.tsx`, `web/src/i18n/resources.ts`. Test `web/src/__tests__/staleChunk.test.ts`, `web/src/__tests__/RouteErrorView.test.tsx`, `web/e2e/stale-chunk.spec.ts`.

**Interfaces — Produces:**
- `isStaleChunkError(error: unknown): boolean`
- `reloadOnce(now?: number): boolean` — reloads and returns true, or returns false when it already did in the last 60 s (`sessionStorage`, key `aura.staleChunk.reloadedAt`). Without usable storage it returns false.
- `RouteErrorView(): ReactNode` — reads `useRouteError()`.

- [ ] **Step 1: Failing tests.**
  - `isStaleChunkError` is true, in any letter case, for `Failed to fetch dynamically imported module: …`, `Importing a module script failed.`, `error loading dynamically imported module: …`, `Unable to preload CSS for …` and `'text/html' is not a valid JavaScript MIME type.` It is false for `TypeError: x is not a function`, `null` and a string.
  - `reloadOnce(1000)` → true and one `location.reload`; `reloadOnce(60_999)` → false and still one; `reloadOnce(61_001)` → true. With `sessionStorage.setItem` throwing → false and no reload.
  - `RouteErrorView`, stale chunk, first time: one reload. Second time within 60 s: `errorBoundary.updated` and a button `errorBoundary.reload` that reloads. Any other error: `errorBoundary.title`, the same button, no automatic reload, and the error's text is not on the page.
- [ ] **Step 2: Run** `npx vitest run src/__tests__/staleChunk.test.ts src/__tests__/RouteErrorView.test.tsx`. Expected: FAIL, modules not found.
- [ ] **Step 3: Implement.** Put every route of `main.tsx` under one pathless parent whose `errorElement` is `<RouteErrorView />`. `ErrorBoundary` keeps its job and gets the same button through a shared piece in `RouteErrorView.tsx`. The reload runs in an effect, not during render.
- [ ] **Step 4: Run** the same tests and `src/__tests__/ErrorBoundary.test.tsx`. Expected: PASS.
- [ ] **Step 5: E2E spec** (`chrome`, `mobile-chrome`): with the cockpit open, answer 404 to the chunk of a page not opened yet, then open that page. Expected: one reload, then Aura's page with "Ricarica", and nowhere "Unexpected Application Error". Stop failing the chunk, press the button: the page opens.
- [ ] **Step 6: Commit** "Recover a cockpit left open across a deploy".
- [ ] **Step 7: Phone.** Open Aura, deploy a commit whose dist differs, open a page not loaded before. Expected: it reloads by itself and works. The build open before the deploy must already contain this task, so this takes two deploys.

### Task 2: Sign-in tells the truth

**Files:** Create `internal/webauth/signin_unavailable.go`. Modify `internal/webauth/authula.go` (one `RegisterHook` call), `web/src/routes/LoginPage.tsx`, `web/src/i18n/resources.login.ts`. Test `internal/webauth/signin_unavailable_test.go`, `web/src/__tests__/LoginPage.test.tsx`, `web/src/__tests__/LoginPage.authula-errors.test.tsx`, `web/src/__tests__/LoginPage.session.test.tsx`.

**Interfaces — Produces:** `func signInUnavailableHook() authulamodels.Hook`, stage `HookOnComplete`, registered on `auth` before `auth.Handler()` builds the routes.

**Threat, in three lines.** Protects the person from being told their password is wrong when it is not, and the server from sending a raw database error to an anonymous client. Nothing contains either today. It must not become a way to tell a known address from an unknown one.

- [ ] **Step 1: Failing Go tests** `TestSignInUnavailable`, the hook's matcher and handler on a `RequestContext`:
  - 401 `{"message":"invalid credentials"}` on the sign-in route → status, headers and body unchanged;
  - 401 with a pgx connection error as message → 503, body `{"message":"sign-in unavailable"}`, the original in the log and never in the body;
  - 401 with a body that is not JSON → 503;
  - 200 with `totp_redirect`, 422, 429 and the two-factor step's own 503 → unchanged;
  - a 401 on `/totp/verify` or on `GET /me` → unchanged.
- [ ] **Step 2: Failing integration test** (`db_integration`) through `Provider.Handler()`, next to `authula_totp_signin_test.go`: a wrong password and an unknown address get the same status and body; with the database closed under it, the right password gets 503. The existing two-factor sign-in tests stay as they are and green.
- [ ] **Step 3: Failing web tests.** 401 and 422 → `wrongCredentials`; 429 → `tooMany`; any other failure (403, 500, 502, 503) → `unavailable`; a rejected fetch → `network`. With `unavailable` or `tooMany` the fields are not marked invalid and the password stays. A submit made before `/api/auth/config` has answered waits for it and signs in: today the CSRF token is missing and the page says `network`. After a sign-in to `/`, `router.navigate(-1)` does not show the login page.
- [ ] **Step 4: Run** `go test -race -count=1 -run 'TestSignInUnavailable' ./internal/webauth/` and the three vitest files. Expected: FAIL.
- [ ] **Step 5: Implement.** The hook compares the message with `constants.ErrInvalidCredentials`, not with a copied string. In `enterCockpit`, `navigate(path, { replace: true })`. An existing test that expects `wrongCredentials` on a 500 changes, with the reason in the commit body.
- [ ] **Step 6: Run** both again, with the integration test and the existing sign-in, sign-out, CSRF and two-factor tests of the package. Expected: PASS.
- [ ] **Step 7: Commit** "Say when sign-in is unavailable, and leave it out of the history".
- [ ] **Step 8: Live, on a disposable stack, never the VM's database.** Stop Postgres and sign in with the right password: "Aura non riesce a verificare l'accesso". Start it again: the same password enters. A wrong password and an unknown address give the same words. An account with two-factor still gets the code step and enters. **Phone:** sign in, press Back: the app closes or goes to what was before, not to "Accedi".

### Task 3: Back and the finger close what is open

**Files:** Create `web/src/shell/useCloseRequest.ts`, `web/src/shell/LogoutButton.tsx`. Modify `web/src/shell/Drawer.tsx`, `web/src/shell/useEdgeSwipe.ts`, `web/src/AppShell.tsx`, `web/src/shell/ShellHeader.tsx`, `web/src/components/ui/confirm-dialog.tsx`, `web/src/i18n/resources.ts`. Test in `web/src/shell/__tests__/`: `useCloseRequest.test.ts`, `Drawer.test.tsx` and `LogoutButton.test.tsx` (new), `useEdgeSwipe.test.ts`; `web/e2e/shell.spec.ts`.

**Interfaces — Produces:**
- `useCloseRequest(open: boolean, onClose: () => void): void`
- `LogoutButton({ pending, onLogout }: { readonly pending: boolean; readonly onLogout: () => void })`

- [ ] **Step 1: Failing tests.**
  - `useCloseRequest`, with a stub `CloseWatcher`: opening creates one; its `close` event calls the latest `onClose` once; closing another way or unmounting destroys it without calling `onClose`; no `CloseWatcher` in `window` → no error and no history entry. With two open, a close request reaches the last one opened and the first stays.
  - Drawer: a left swipe that passes the hook's threshold closes a left drawer with `'swipe'`, a right swipe a right one; a vertical drag does not; a drag that starts in an input does not; Escape closes once.
  - `LogoutButton`: a press opens the question and calls nothing; "Resta" and Escape call nothing and return focus to the button; "Esci" calls `onLogout` once; it is disabled while pending.
- [ ] **Step 2: Run** the four files. Expected: FAIL.
- [ ] **Step 3: Implement.**
  - The Drawer's panel gets `useEdgeSwipe` with its own close handler. In the hook an excluded match counts only when it lies inside the listening element and is not that element, so the panel's own `role="dialog"` stops blocking it.
  - `AppShell` drops `onLeftClose` and `isLeftOpen`, which could never fire.
  - `Drawer` and `ConfirmDialog` call `useCloseRequest`. Escape is also a close request: with the drawer's own keydown handler it must still close once, and in a real browser, not only in jsdom.
- [ ] **Step 4: Run** the same files, `src/shell/SidePanelDrawer.focus.test.tsx` and `e2e/shell.spec.ts` (its sign-out test now confirms, and a new case presses Escape on the drawer and on the question). Expected: PASS.
- [ ] **Step 5: Commit** "Close the drawer with Back or a swipe, and ask before signing out".
- [ ] **Step 6: Phone.** Drawer, side panel, Documenti's menu and Studio's history: each closes by swipe and by Back, and the page stays. The conversations drawer open and the question that deletes one over it: one Back closes the question only and deletes nothing, the next closes the drawer. A drawer opened by swiping from the edge closes with Back too. Sign-out question open: Back closes it and the session lives. "Esci" is pressed only with the operator.

**Added on 2026-12-23**, two commits of their own, after Task 4's:
- [ ] **Step 7: Back with the focus in a frame.** The phone showed it: after a tap inside an HTML artifact or a document editor, Back does not reach `CloseWatcher` and the page changes under the open layer. While a layer is open and `document.activeElement` is an `IFRAME`, `useCloseRequest` prevents a cancelable `navigate` event of type `traverse` and closes the top layer. Commit "Close the open panel when Back comes from inside a frame".
- [ ] **Step 8: No page bar at the bottom, one menu button** (the operator, phone in hand). `ModeTabBar` goes, with its strings and tests; every page stays reachable from the drawer. Bacheca and CRM lose the second menu button next to their title. Documenti keeps its own: Aura's header is hidden there. Posta's stays too: it is Gofer's, and opens the mail folders and accounts (the operator asked to be careful with it). Commit "Drop the phone's bottom page bar and the second menu button".

### Task 4: Back returns to the page before

**Files:** Modify `web/src/shell/useRoutedSurface.ts`, `web/src/AppShell.tsx` (the calls that open a conversation). Test `web/src/shell/useRoutedSurface.test.tsx`, `web/e2e/shell.spec.ts`.

**Interfaces — Produces:** `setSurface(next: SurfaceIntent, path?: string): void`; with a path, page and address change in one entry. The history state gains `{ surface: SurfaceIntent }`. Today `selectThread` and `startNewConversation` call `setSurface('chat')` and then `navigate('/c/…')`, which would become two entries.

- [ ] **Step 1: Failing tests.**
  - chat → Posta → Bacheca, Back → Posta, Back → chat, Forward → Posta.
  - Impostazioni reached from Documenti: Back → Documenti; from Bacheca: Back → Bacheca.
  - On `/c/abc`, Posta then Back: still `/c/abc`, on the chat.
  - From Posta, opening a conversation, a new one or a search hit adds one entry: one Back → Posta. The same from Documenti.
  - Choosing the page already shown adds no entry.
  - A first load on `/` with `crm` stored opens CRM, and `history.length` does not grow.
  - A state with an unknown page falls back to the stored one.
  - `preserves a routed dirty document when a global mode or browser Back is blocked` stays as it is and green.
- [ ] **Step 2: Run** `npx vitest run src/shell/useRoutedSurface.test.tsx`. Expected: FAIL on the new cases.
- [ ] **Step 3: Implement.** Outside `/documents` the page is `location.state.surface` when it is a page Aura knows, else the stored one. `setSurface` pushes the current address (or `/` when leaving Documenti) with the new state. An entry without a page is stamped once with `replace: true`. Other keys of the state are kept. The stored page still follows what is shown.
- [ ] **Step 4: Run** the file again and `e2e/shell.spec.ts` with a Back case on `mobile-chrome`. Expected: PASS.
- [ ] **Step 5: Commit** "Let Back return to the page before".
- [ ] **Step 6: Phone.** Chat → Posta → CRM → Impostazioni, then Back three times: CRM, Posta, chat. In a member's session, no Back opens Governance.

### Task 5: The chat keeps its room

**Files:** Create `web/src/chat/ThreadScrollToEnd.tsx`. Modify `web/src/chat/ExternalStoreChat.tsx`, `web/src/chat/RuntimeFooter.tsx` (a class), `web/src/styles/responsive-containers.css`, the chat's i18n file. Test `web/src/chat/__tests__/ThreadScrollToEnd.test.tsx`, `web/src/styles/__tests__/responsive-containers.test.ts`, `web/e2e/phone-room.spec.ts`.

**Interfaces — Produces:** `ThreadScrollToEnd(): ReactNode`, on `ThreadPrimitive.ScrollToBottom`, styled as in `WorkerPane.tsx:263`.

- [ ] **Step 1: Failing e2e spec** on `mobile-chrome`, touch on, a conversation of 30 messages, one waiting approval in a second case:
  - at 360×726 no cost line;
  - at 360×471 with the composer focused: no header, nothing under the composer, and the thread is at least **235** px high, half of the page;
  - focus lost: the header is back. At 726×360 with nothing focused: the header is there;
  - with the approval waiting and the composer focused, its last button scrolls fully into the thread;
  - tapping the send button while the composer is focused sends the message: the header coming back must not move the button away from the finger;
  - scrolled up, the jump button shows (44×44 at least) and brings the last message into view; at the end it is hidden;
  - the composer's computed font size is 16 px;
  - on the `chrome` project at 1280×471 with a mouse, nothing hides.
- [ ] **Step 2: Run** `npx playwright test e2e/phone-room.spec.ts --project=mobile-chrome --project=chrome`. Expected: FAIL.
- [ ] **Step 3: Implement.**
  - Under the existing `aura-shell (max-width: 44rem)` container rule, hide the footer by its new class `shell-runtime-footer`.
  - `@media (max-height: 34rem) and (pointer: coarse)`: when `.aura-shell` `:has()` a focused input or textarea, hide `.shell-header`, and set the grid rows to `minmax(0, 1fr)`, as the documents rule does.
  - `@media (pointer: coarse)`: inputs, textareas and selects at `max(1rem, 16px)`.
  - The button sits in a positioned wrapper around the viewport, above the composer, and never over a waiting card's buttons.
- [ ] **Step 4: Run** the spec, `e2e/approval-card-reach.spec.ts`, `e2e/shell-overscroll.spec.ts` and the two vitest files. Expected: PASS. Calm-prism pictures that change are redone and named in the commit.
- [ ] **Step 5: Commit** "Give the chat its room on a phone".
- [ ] **Step 6: Phone.** Keyboard open in a real conversation: the last answer and a three-line draft can both be read. Measure the thread: at least half of the page. A keyboard with a suggestion row, and landscape, are looked at too.

## Closing

- [ ] Final whole-branch review (`opus`), one fix wave.
- [ ] A dated paragraph in `prd.md` §3 for the sign-in answer, and one in §12 for the rest: what was measured before and after on the phone, and what it does not prove.
- [ ] The roadmap row goes, this file is deleted, and anything owed moves to "Owed by closed plans".

## What this plan does not do

- The number of tabs, theme and language on the phone, bottom sheets, the conversation list's height: Plan 3 of the shell.
- The code step of a two-factor sign-in has the same kind of wrong message. It answers on another route and is not touched here.
- A session check that fails because the database is down still sends the person to `/login`. Task 2 makes that page honest; it does not change the check.
- iPhone. No iPhone was measured, and neither Back nor the keyboard behaves there as on Android. The 16 px fields are meant for it, but their effect is not proven.
