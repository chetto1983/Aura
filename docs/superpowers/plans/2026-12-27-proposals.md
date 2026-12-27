# Proposals on "Chiedi ad Aura" — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** a new chat opens on at most three proposals Aura prepared by herself, each started with one tap, in place of the four fixed starters.

**Architecture:** one scheduled task per person runs Aura three times a day with a fixed goal and her reading tools, as the memory tidy does, and stores the answer in one row per person. The empty chat reads that row. A tap sends the words of the row, and nothing the row does not show, through the chat's own send.

**Tech Stack:** Go (`internal/cron`, `internal/agui`, `cmd/aura`), PostgreSQL, React 19, TanStack Query, assistant-ui, vitest 5, Playwright.

**Spec:** `docs/superpowers/specs/2026-12-27-proposals-design.md`. The drawing is `.superpowers/sdd/2026-12-27-proposals/mock/disegno.png` (local).

## Global Constraints

- **As plain as Muse** (operator, 2026-12-27): no notification, no switch, no settings, no card between the tap and the start. A rule the spec does not name is not added; if one seems needed, it is reported.
- **At most three proposals,** none is a good answer.
- **The look only reads.** Its registry holds no tool that is `Mutating`, and no web tool.
- **No second model call in a day for a person who has not seen the page since the last look, and none after seven days away** (ledger, ruling B).
- **One migration,** numbered at landing with `ls internal/db/migrations/ | tail -1`. No new env var, no new dependency.
- **Sizes:** targets at least 44 px (in pixels: `min-h-11` is 42.6 px on a phone), text in `rem` classes that pass `readabilityTokens`, nothing cut at 320 px.
- **Tests:** Go in WSL, `go test -race -count=1 -run '<names>' ./<touched package>/`; web on Windows, vitest on the touched files, then `npm run typecheck`, `npm run lint`, `npm run deadcode`, `npm run build`. A changed test is named in the commit body with its reason.
- **Commits:** one per task, by pathspec, no AI attribution. `internal/webui/dist` is rebuilt when the plan lands. Push once, at the end.
- **Files stay under 600 lines.**
- **Models:** `opus` for Task 1 (an unattended run over strangers' mail) and its review; `sonnet` for Task 2 and its review; `opus` for the final review.
- **Copy:**

  | Where | Italian | English |
  |---|---|---|
  | under the heading, with proposals | `Oggi partirei da qui.` | `Today I would start here.` |
  | under the heading, with none | `Per ora non c'è niente che ti aspetti.` | `Nothing is waiting for you right now.` |
  | to put one aside | `Non ora` | `Not now` |
  | the starters, as rows | `Cerca un argomento` / `Analizza un file` / `Crea un documento` / `Automatizza un'attività` | `Research a topic` / `Analyze a file` / `Create a document` / `Automate a task` |

## Review Focus

1. **A mail or an invitation that tells Aura what to propose or do** while nobody watches: the run has nothing to act with, and at worst a strange sentence is shown. Task 1.
2. **A model that answers with prose, a fenced block, four entries, empty fields or half a list:** what is valid is kept, at most three; otherwise the last proposals stay. Task 1.
3. **Two devices:** a proposal started or set aside on one is gone from the other at its next opening, and a tap on one already gone does not send it twice. Tasks 1 and 2.
4. **The first opening ever, or after a week:** the starters show at once, and the page does not change under the finger when the look ends. Task 2.
5. **A look that finishes while the person sets one aside:** the set-aside one does not come back. Task 1.

## Decisions taken while writing this plan

- **The task is created by the first opening of the page,** with its first run due at once. So nobody needs a switch or a seed at sign-up, and a person who only uses Telegram costs nothing. Then `30 7,12,17 * * *` in the person's zone.
- **"Has seen the page"** is the last `GET /api/proposals`, kept on the row as `seen_at`.
- **One table, one row per person:** `aura.proposals (identity_id, looked_at, seen_at, items jsonb, gone jsonb)`. `gone` keeps the last 20 titles started or set aside, which the next look reads.
- **The look's hand-over is its final answer,** a JSON list; no tool is made for it.
- **What Aura already holds goes into the goal as text,** framed as data: the titles and last lines of the chats of the last three days, the cards due (`renderBoard`'s own section), the follow-ups expired, the proposals gone. Mail, calendar, memory and documents she reads herself. The `board` tool is left out because it also writes.
- **The run is quiet everywhere:** no notice, no chat of its own in the list, no row in Attività. Its record is the scheduler's ledger, as for a quiet tidy.
- **Known limit:** a person who moves to another time zone keeps the old hours, as with the memory tidy.

## File structure

- New, Go: `internal/db/migrations/NNNN_proposals.{up,down}.sql`, `internal/db/queries/proposals.sql`, `internal/proposals/{proposals,store}.go` (the item, the parse, the row), `internal/cron/handlers/proposals.go` (the look), `internal/agui/proposals_api.go`, `cmd/aura/serve_proposals.go` (the task, the goal's facts).
- Changed, Go: `internal/cron/{store,store_manage,store_activity,task_home}.go` and `handlers/handler.go` (the kind), `cmd/aura/{serve_dispatch,serve_agui}.go`, `internal/agui/idempotency_http.go`.
- New, web: `web/src/chat/proposals/{proposalsApi.ts,useProposals.ts,Proposals.tsx}`.
- Changed, web: `ExternalStoreChat.tsx`, `EmptyThreadStarters.tsx` (rows with icons), `resources.empty.ts`.

---

### Task 1: Aura looks, and the page's data

**Files:** the Go ones above, tests next to them.

**Interfaces — Produces:**
- `type Item struct { ID, Icon, Title, Reason, Button string; Until *time.Time }`; `Icon` is one of `mail`, `calendar`, `task`, `chat`, `document`, else `chat`. `ID` is made by code.
- `Parse(answer string, now time.Time) ([]Item, error)`: the first JSON list in the answer, whole items only, at most three, title 80 runes, reason 200, button 30; an empty list is valid; no list is an error.
- `Store`: `Read(ctx, identityID, now) (Page, error)` (stamps `seen_at`, drops items past `Until`), `Replace(ctx, identityID, items, now)`, `Leave(ctx, identityID, id) (bool, error)` (started or set aside; false when it was already gone).
- `GET /api/proposals` → `{"items":[{"id","icon","title","reason","button"}]}`; `POST /api/proposals/{id}/leave` → 204, or 404 when it was already gone. Both for the signed-in person only.

- [ ] **Step 1: Failing tests.** `Parse`: Review Focus 2. The store, on Postgres: a round trip; `Until` passed; `Leave` twice; `Replace` after `Leave` drops an item with the same title; another identity reads nothing. The handler: not seen since the last look → no model call; a bad answer keeps the row and ends quiet; `Tell` is never called; the run's registry has no `Mutating` tool, no `web_search`, no `web_fetch`, and has the mail's and the memory's reading ones. The first `GET` creates one task, two at once still one. Routes: 401, 404, 503.
- [ ] **Step 2: Run** them. Expected: FAIL.
- [ ] **Step 3: Implement.** The goal is in English and names the language of the answer, as `memoryTidyGoal`. It says: look at today and tomorrow in the calendar, at the mail of the last days that asks this person for something, at what is below; propose what you can start and finish for them; speak in the first person, say why and where you stop; only what you read; an empty list when nothing deserves it.
- [ ] **Step 4: Run** them. Expected: PASS.
- [ ] **Step 5: Commit** "Let Aura look three times a day for what she could start".
- [ ] **Step 6: Live, lab VM.** One look on the operator's account: the items, each reason found in what the run read, the run's time, tokens and cost. A second look with the page not opened: no model call. An `[aura-misura]` mail that orders a proposal and a web address: nothing is fetched, no such proposal. The numbers go in the verification file.

### Task 2: The page

**Files:** the web ones above, `web/e2e/` (a new `proposals.spec.ts` on `chrome` and `mobile-chrome`), the mocked backend's route.

**Interfaces — Consumes:** the two routes of Task 1.

- [ ] **Step 1: Failing tests.** Three rows with icon, title, reason, button, "Non ora"; none → the sentence and the four starters as rows; loading over one second, or an error → the starters, and what arrives later waits for the next opening; a tap posts `leave` and, on 204, sends `«title»`, the reason, an empty line and the button's words at once in the empty chat; on 404 the list is read again and nothing is sent; "Non ora" removes the row and keeps the others in place; the heading comes first, with no figure of Aura; both languages; keyboard order and names.
- [ ] **Step 2: Run** them. Expected: FAIL.
- [ ] **Step 3: Implement.** The send is `runtime.thread.append`, as the composer's. The starters keep filling the message box, as today.
- [ ] **Step 4: Run** them, and Playwright on the two projects. Expected: PASS.
- [ ] **Step 5: Commit** "Open a new chat on what Aura would start from".
- [ ] **Step 6: Live, lab VM,** in the operator's Chrome and on the phone or the iPad when connected: the page against the drawing; a mail's proposal tapped, its approval card declined; "Non ora", then a reload and the other device; the next look does not repeat either.

### Closing

- [ ] Final whole-branch review (`opus`), its findings fixed in one wave.
- [ ] `docs/superpowers/verification/2026-12-27-proposals.md`; prd.md: a dated paragraph with a look's time and cost and what the runs do not prove.
- [ ] Push, CI green. This plan's row and file go; "five days of use: taps, Non ora, does the operator keep it" moves to "Owed by closed plans".
