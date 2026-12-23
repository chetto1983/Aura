# Compact approval and tool cards — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** In the thread, an approval is a short card with its values as pairs and a one-click "Approva una volta"; several approvals share one card, decided one at a time; a turn's work is one line that opens, with the tools named in words.

**Architecture:**
- **Approval card.** `InlineApprovalCard` is split into the answer logic (a hook), the values and the answer buttons. The single card and the shared card draw from the same three.
- **Shared card.** A pure reducer keeps the lines of the present group: order, open line, outcomes. It also names the lead card, so `useHeldCard` brings the line that opened into view.
- **Work line.** `toolGrouping.ts` gathers consecutive reasoning and tool parts. The first member draws the line, the others draw nothing, as `ToolGroup` works today.
- **Names.** Built-in tools are named in i18n. MCP titles come from `GET /api/approvals/policies/tools`, which gains `title`.

**Tech Stack:** React 19 with the React Compiler, TanStack Query, react-i18next, assistant-ui 0.15, Radix dropdown menu, vitest, Playwright; Go 1.27 for one field.

**Spec:** `docs/superpowers/specs/2026-12-22-compact-cards-design.md`. The layout tried is in `D:\tmp\aura-spike-elements\web\src\trial-cards.tsx`: a picture to follow, not code to copy.

## Global Constraints

- **Every value shows.** No value is cut, folded or put behind a scroll of its own. Masked ones stay `••••`. The lines after the values (`tail`: characters and arguments left out, target) stay.
- **No approve all, no refuse all.** One decision, one call.
- **600 ms.** A line takes no answer for its first 600 ms, whether it opened by itself or by hand (widened 2026-12-23, Task 2's review).
- **Only `kind === 'approval'` rows share a card.** `ask_user` questions, drafts and MCP forms keep their own.
- **No server names, no per-server table in the cockpit.** An MCP tool shows its declared `title`, else its name.
- **Buttons** are `components/ui/button.tsx`, 44 px. Work rows are `min-h-8`, and `min-h-11` on a coarse pointer.
- **Copy** (EN and IT, both or the parity gate fails):

  | Key | Italian | English |
  |---|---|---|
  | `approval.group.title` | `{{count}} richieste da approvare` | `{{count}} requests to approve` |
  | `approval.group.progress` | `{{done}} di {{total}}` | `{{done}} of {{total}}` |
  | `approval.group.approved` | `Approvata` | `Approved` |
  | `approval.group.declined` | `Rifiutata` | `Declined` |
  | `approval.group.gone` | `Non più in attesa` | `No longer waiting` |
  | `approval.scope.more` | `Altre durate` | `Other durations` |
  | `chat.work.running` | `Sto lavorando` | `Working` |
  | `chat.work.waiting` | `Mi sono fermata` | `Paused` |
  | `chat.work.waitingYou` | `aspetto te` | `waiting for you` |
  | `chat.work.done` | `Ho lavorato {{duration}}` | `Worked for {{duration}}` |
  | `chat.work.steps_one` / `_other` | `{{count}} passo` / `{{count}} passi` | `{{count}} step` / `{{count}} steps` |
  | `chat.work.failed_one` / `_other` | `{{count}} non riuscito` / `{{count}} non riusciti` | `{{count}} failed` |
  | `chat.work.unknown` | `{{count}} senza esito` | `{{count}} with no known result` |
  | `chat.work.refused_one` / `_other` | `{{count}} rifiutato` / `{{count}} rifiutati` | `{{count}} refused` |
  | `chat.work.notRun_one` / `_other` | `{{count}} non eseguito` / `{{count}} non eseguiti` | `{{count}} not run` |

- **Sizes:** rem only, no px font sizes (`readabilityTokens.test.ts`). Files ≤600 LOC: `ExternalStoreChat.tsx` is at about 554 and must not grow past 580.
- **Nothing unused stays:** `ToolGroup.tsx`, `TOOL_GROUP_MIN`, `approval.frame.review`, and `chat.tool.group*` go when their last user goes. `npx knip` is clean.
- **Tests:** vitest on the touched files only, from `D:\Aura\web`; `npm run typecheck` and `npm run lint`. Go from WSL: `time go test -race -count=1 -run '<names>' ./internal/agui/`. A changed test is named in the commit body with its reason.
- **Commits:** one per task, from WSL, by pathspec: `LEFTHOOK_BIN=$HOME/go/bin/lefthook git -c core.hooksPath=.git/hooks commit --only -F <msgfile> -- <paths>`. `internal/webui/dist` is rebuilt (`npm run build`) and committed with the task. No AI attribution.
- **VM:** no deploy until the session holding migration 0191 (aura-d6) has cleared it. Then `bash scripts/lab_vm_deploy.sh aura`, driven with Claude in Chrome. Test mails carry `[aura-misura]`, go only to the operator's own address and are declined. After each task: verification file, then stop with the operator.
- **Push:** once, after Task 3 and the final review. Not before Plan 1 of the shell spec has been pushed.
- **Models:** Tasks 1 and 2 `opus` (approvals), Task 3 `sonnet`, final review `opus`.

## Review Focus

1. **A value that looks like another field.** A mail body with the line `to: someone@else.test` must stay inside the body: the server indents it, and the split must not turn it into a pair. Task 1.
2. **A second click that lands on the next call.** The server answers in 5 ms, the next line opens under the pointer. It must decide nothing. Task 2.
3. **The open call decided from Telegram.** Its line says it no longer waits, no other line opens, and the thread does not jump to its bottom. Task 2.
4. **A sent mail with no recorded result.** The closed line must say "1 senza esito", never only "Ho lavorato". Task 3.
5. **A run that arrives step by step while its line is open.** The line stays open and the opened row stays open, from the first step to the last, and when the stream is replaced by the history. Task 3.

## Decisions taken while writing this plan

- **The split reads the text, not a new field.** `internal/approvaltext/presentation_gateway.go` already reads it back the same way: a line with a two-space indent continues the value before it.
- **The group lives in the page.** The server drops a decided pause from its list. Lines and outcomes are kept by the reducer until nothing waits, and a reload starts from what still waits.
- **The lead card is the line that opened by itself.** `leadCardId` takes the group's lead instead of the first pending row. While anything waits it is never undefined, because an undefined lead turns following the bottom back on.
- **"Annulla esecuzione" sends cancel on the first waiting call.** The server resolves the whole conversation on any cancel.
- **The work line names its members by the first part.** Its React key and its open state hang on that part, which does not change as steps arrive.
- **The tool list is one query for the page,** `usePolicyTools`, cached. A failure leaves the plain names.

## File structure

| File | Does |
|---|---|
| `web/src/approvals/approvalArgs.ts` (new) | `argPairs`: the argument text as name and value pairs |
| `web/src/approvals/ApprovalValues.tsx` (new) | the values box, or today's text for the other approvals |
| `web/src/approvals/ApprovalAnswers.tsx` (new) | Rifiuta, the approve button with its menu, option rows, free reply |
| `web/src/approvals/useApprovalAnswer.ts` (new) | submit, attempt identity, busy and failed state; from `InlineApprovalCard` |
| `web/src/approvals/InlineApprovalCard.tsx` | the single card, and `ask_user` questions as today |
| `web/src/approvals/approvalGroup.ts` (new) | the reducer: lines, open line, outcomes, lead |
| `web/src/approvals/ApprovalGroupCard.tsx` (new) | the shared card |
| `web/src/chat/toolGrouping.ts` | `workRun`: which parts one line gathers |
| `web/src/chat/workSummary.ts` (new) | state, counts and times of a line |
| `web/src/chat/WorkLine.tsx` (new, replaces `ToolGroup.tsx`) | the line and its list |
| `web/src/chat/ToolActivityCard.tsx` | the row, borderless, in words |
| `web/src/chat/toolLabel.ts` (new) | a tool's name in words |
| `web/src/i18n/resources.toolnames.ts` (new) | the built-in tools' names |
| `internal/agui/approval_policies_tools.go` | `title` on each tool |

---

### Task 1: The approval card

**Files:**
- Create: `approvalArgs.ts`, `ApprovalValues.tsx`, `ApprovalAnswers.tsx`, `useApprovalAnswer.ts` under `web/src/approvals/`
- Modify: `InlineApprovalCard.tsx`, `web/src/questions/QuestionCard.tsx` (only if the frame needs a compact variant), `web/src/i18n/resources.approval.ts`
- Test: `web/src/approvals/__tests__/approvalArgs.test.ts` (new), `InlineApprovalCard.test.tsx`, `InlineApprovalCardValues.test.tsx`

**Interfaces:**
- Produces:
  - `argPairs(args: string): readonly { name: string; value: string }[]`; a text with no `name: value` line gives one pair with an empty name.
  - `useApprovalAnswer(props: Omit<InlineApprovalCardProps, 'isStreaming'>): { submit(action: ResolveAction, content?: string, shown?: string): void; busy: boolean; error: Error | null; outcome: 'answered' | 'declined' | 'cancelled' | undefined; given: string }`
  - `<ApprovalValues approval />` and `<ApprovalAnswers approval answer={useApprovalAnswer(...)} armed?: boolean />`; `armed={false}` disables every answer.

- [x] **Step 1: Write the failing tests for the split**

```ts
it('reads one pair per argument and keeps a value’s own lines', () => {
  expect(argPairs('to: a@x.test\nsubject: Re: listino\nbody: Ciao\n  to: b@x.test\n  \n    rientro')).toEqual([
    { name: 'to', value: 'a@x.test' },
    { name: 'subject', value: 'Re: listino' },
    { name: 'body', value: 'Ciao\nto: b@x.test\n\n  rientro' },
  ]);
});
it('keeps an empty and a masked value', () => {
  expect(argPairs('note: \ntoken: ••••')).toEqual([
    { name: 'note', value: '' },
    { name: 'token', value: '••••' },
  ]);
});
it('shows arguments that are not an object as one value', () => {
  expect(argPairs('solo testo')).toEqual([{ name: '', value: 'solo testo' }]);
});
```

- [x] **Step 2: Run them, see them fail:** `npx vitest run src/approvals/__tests__/approvalArgs.test.ts`. Expected: `argPairs` is not defined.
- [x] **Step 3: Implement `argPairs`.** It is `parseGatewayArgs` of `internal/approvaltext/presentation_gateway.go` in TypeScript: same rules, same results. Run the tests: PASS.
- [x] **Step 4: Write the failing card tests** in `InlineApprovalCard.test.tsx`:
  - `one click approves once`: a card with the three scopes; clicking `Approve once` posts `{action:'accept', content:'gateway_scope:once:mail__send_message'}`.
  - `the longer scopes are in the menu, naming what they cover`: opening `Other durations` shows both labels of today; choosing "always" posts the always value.
  - `a card offering only once has no menu`.
  - `shows the title, the code name under it, and none of the machine words`: `Send a message` and `mail__send_message` present; `WITHHELD`, `risk=` and `Review the scope` absent.
  - `keeps the target and what was left out under the values`: both `tail` lines present.
  - `an approval whose options are not scopes keeps its rows and the grey button`, `one with no options keeps the free reply`: the present tests, kept.
- [x] **Step 5: Write the failing values tests** in `InlineApprovalCardValues.test.tsx`: each name is a `dt`, its value the matching `dd`; a value with line breaks keeps them (`whitespace-pre-wrap`) and every line is in the text; an HTML body is text. The existing `approval-args` test id moves to the `dl`.
- [x] **Step 6: Implement the card,** moving the logic out of `InlineApprovalCard` without changing the attempt lifecycle (`onResolutionStarted` before the request, the same `attemptId` through success and failure). "Annulla esecuzione" goes to the top corner through `CancelControl`, confirmation included. Shell, plugin, consent, cancel-task and remove-server approvals keep their present text as the body.
- [x] **Step 7: Run** the three files plus `ScheduledConsentCard.test.tsx` and `ThreadApprovalCards.test.tsx`; typecheck; lint; knip. Expected: PASS and clean.
- [x] **Step 8: Playwright on mocks:** update `web/e2e/approval-card-reach.spec.ts` and `approval-card-placement.spec.ts` to the new buttons and run both, desktop and phone projects.
- [x] **Step 9: Build, commit** ("Shorten the approval card").
- [x] **Step 10: VM.** One mail of 24 lines to the operator's own address: every line readable, card's top in view, its height measured; decline it. A shell approval: its command and scope text readable; decline it. Record in `docs/superpowers/verification/2026-12-22-compact-cards.md`, then stop with the operator.

---

### Task 2: Several approvals in one card

**Files:**
- Create: `web/src/approvals/approvalGroup.ts`, `web/src/approvals/ApprovalGroupCard.tsx`
- Modify: `ThreadApprovalCards.tsx`, `leadCard.ts`, `web/src/chat/ExternalStoreChat.tsx`, `web/src/chat/useApprovalFocus.ts`, `resources.approval.ts`
- Test: `__tests__/approvalGroup.test.ts` (new), `__tests__/ApprovalGroupCard.test.tsx` (new), `__tests__/ThreadApprovalCards.test.tsx`, `web/e2e/approval-group.spec.ts` (new)

**Interfaces:**
- Consumes: Task 1's `ApprovalValues`, `ApprovalAnswers`, `useApprovalAnswer`.
- Produces:

```ts
type LineState = 'waiting' | 'approved' | 'declined' | 'gone';
interface ApprovalLine { readonly approval: Approval; readonly state: LineState }
interface ApprovalGroup {
  readonly lines: readonly ApprovalLine[];
  readonly open: string | undefined; // a token
  readonly lead: string | undefined; // the last line that opened by itself
  readonly opened: number;           // counts those openings: a new one re-runs the hold
}
type GroupEvent =
  | { type: 'listed'; approvals: readonly Approval[]; callIds: readonly string[] }
  | { type: 'decided'; token: string; state: 'approved' | 'declined' }
  | { type: 'toggled'; token: string };
function approvalGroup(group: ApprovalGroup, event: GroupEvent): ApprovalGroup;
function useApprovalGroup(approvals: readonly Approval[], callIds: readonly string[]): {
  group: ApprovalGroup; decided(token: string, state: 'approved' | 'declined'): void; toggle(token: string): void;
};
```

- [x] **Step 1: Write the failing reducer tests.** With calls `c1 c2 c3` in the thread and rows listed as `b, a, c`:
  - `lists in the order of the calls`: tokens for `c1, c2, c3`; `open` and `lead` are the first; an approval without a known call goes last, in server order.
  - `a decision marks its line and opens the first one waiting`: `decided` on the first gives `declined`, `open` the second, `opened` one more.
  - `keeps a decided line when the server drops it`: `listed` without it leaves `declined`, never `gone`.
  - `a line closed elsewhere stays, and nothing opens by itself`: `listed` without the open one gives `gone`, `open` unchanged, `lead` unchanged, `opened` unchanged.
  - `an approval that arrives later joins at its place and does not steal the open line`.
  - `the group empties when nothing waits`, and `the next approval starts a new one`.
  - `toggling opens another line, or closes the open one, without a new lead`.
- [x] **Step 2: Run, see them fail; implement `approvalGroup`; run: PASS.** Only rows of `kind === 'approval'` and not `terminal` enter; a `terminal` row in the list becomes `gone`.
- [x] **Step 3: Write the failing card tests:**
  - `one approval draws the single card, two draw one card with two lines`.
  - `a double click decides one call`: with fake timers and a resolve that answers at once, two clicks on `Approve once` give one POST; after 600 ms the next line's button is enabled.
  - `focus goes to the next line’s button, not to Approve`.
  - `a line opened by hand takes an answer after its 600 ms` (it was "at once" until Task 2's review: a double click on a closed line approved the call unread).
  - `a decided line opens on its values with no answers`.
  - `a failed decision says why on its line, stays open and keeps the others`: 409 gives the busy text.
  - `Cancel run appears once and cancels with the first waiting token`.
  - `an ask_user question stays outside the card`.
- [x] **Step 4: Implement `ApprovalGroupCard` and wire it.** `data-lead-card` and `data-approval-token` sit on the open line's element; `ExternalStoreChat` passes the thread's tool call ids and gives `useHeldCard` the lead as `` `${lead}:${opened}` `` while anything waits. The announcement region of `ThreadApprovalCards` stays as it is. Read `useApprovalFocus.ts` before touching the focus: it finds a card by its token.
- [x] **Step 5: Run** the four files, `useThreadApprovals.test.tsx`, `useHeldCard.test.tsx` and `ExternalStoreChat.approvals.test.tsx`; typecheck; lint; knip.
- [x] **Step 6: Playwright on mocks,** `approval-group.spec.ts`, desktop and phone: three approvals with 40-line bodies; decline the first from its buttons at the bottom; the second line's top is in view within 1 px; a real `dblclick` on Approve posts once; a poll that drops the open row leaves the scroll where it was.
- [x] **Step 6a: The shell card in pairs, test first** (operator, 2026-12-22). `ApprovalValues` draws a shell approval (`approval.shell.command`) with the same `dl` as a gateway call, from `presentation.params`, never by splitting its text.
  - Pairs, in order: `cwd`, `command`, then `env`, `background`, `timeout_ms` when present. Under them, as the tail: the sha256 line and `approval.question.shellScope`.
  - Labels, under `approval.question.shellFields`: `cwd` "cartella" / "directory", `command` "comando" / "command", `env` "variabili d'ambiente" / "environment variables", `background` "in background" / "in the background" with the value "sì" / "yes", `timeout` "timeout_ms" in both.
  - Heading: `approval.frame.shell`, "Comando nella shell" / "Shell command", with `shell_exec` as the caption.
  - Tests: a command of several lines, one of them `directory: /etc`, stays whole in the command's value; each option shows only when set; without `cwd`, `command` or `digest` the card shows the server's own question.
  - `approvalQuestion` keeps its shell text: other places still show it as one string.
- [x] **Step 6b: Task 1's minors.**
  - A committed test for `armed={false}`: the answers and the menu are disabled and send nothing.
  - The footer classes repeated in `ApprovalAnswers.tsx` and `QuestionCard.tsx` live in one place.
  - The comments in `ScheduledConsentCard.tsx` and its test say where the buttons are now (`ApprovalAnswers`).
  - The destructive icon has a name for screen readers: `approval.frame.destructive`, "Azione distruttiva" / "Destructive action".
  - A scheduled task's goal shows whole: the fold and its `showMore` / `showLess` copy go.
- [x] **Step 6c: The pause covers a card that arrives alone.** Rows may arrive one poll apart. A test: the only approval is decided, another arrives 100 ms later as a new group, and a click inside its first 600 ms sends nothing. A second row that joins while the first one's answer is in flight does not remount the first card: one POST, and its outcome is kept.
- [x] **Step 7: Build, commit** ("Put a turn's approvals in one card").
- [x] **Step 8: VM.** Three parallel mails to the operator's own address: decline the first in the cockpit, the second from Telegram (Telegram Web in the operator's Chrome), the third in the cockpit. Check order, the "Non più in attesa" line, that the run resumes once, and that nothing was sent. Record, then stop with the operator.

---

### Task 3: A turn's work in one line, in words

**Files:**
- Create: `web/src/chat/workSummary.ts`, `web/src/chat/WorkLine.tsx`, `web/src/chat/toolLabel.ts`, `web/src/i18n/resources.toolnames.ts`
- Modify: `internal/agui/approval_policies_tools.go`, `web/src/chat/toolGrouping.ts`, `ToolActivityCard.tsx`, `ReasoningPill.tsx`, `ExternalStoreChat_messages.tsx`, `useApprovalPolicies.ts`, `resources.chatactivity.ts`
- Delete: `web/src/chat/ToolGroup.tsx` and its test
- Test: `internal/agui/approval_policies_tools_test.go`; `web/src/chat/__tests__/` `toolGrouping.test.ts`, `workSummary.test.ts` (new), `WorkLine.test.tsx` (new), `toolLabel.test.ts` (new), `ToolActivityCard.test.tsx`, `ExternalStoreChat.compactTools.test.tsx`

**Interfaces:**
- Produces:
  - `workRun(content: readonly unknown[], index: number): { start: number; end: number } | null`: the consecutive reasoning and tool parts around a part, running ones included; null for a part that is drawn in the thread.
  - `workSummary(parts, { messageRunning, isLast }): { state: 'running' | 'waiting' | 'done'; steps: number; failed: number; unknown: number; refused: number; notRun: number; startedAt?: number; finishedAt?: number }`
  - `useToolLabel(): (toolName: string) => string`
  - JSON `title` (omitted when empty) on `GET /api/approvals/policies/tools`; `PolicyTool.title?: string`.

- [ ] **Step 1: Go, test first.** `TestListPolicyToolsTitle`: a registry with a tool whose `Spec.Title` is `Send a message` and one without; the first item has `"title":"Send a message"`, the second has no `title` key. Run from WSL, see it fail, add `Title string \`json:"title,omitempty"\`` filled through `SanitizeString`, run: PASS.
- [ ] **Step 2: Names, test first.** `toolLabel.test.ts`: a built-in gives its i18n name; an MCP tool its title; an unknown one its raw name; and `every built-in tool has a name in both languages`, over the list below. Names, Italian / English:

  | Tool | Name |
  |---|---|
  | `web_search` | Ricerca sul web / Web search |
  | `web_fetch` | Lettura di una pagina / Page read |
  | `document_search`, `document_open` | Ricerca nei documenti / Document search; Lettura di un documento / Document read |
  | `read_file`, `write_file`, `patch`, `search_files`, `send_file` | Lettura di un file / File read; Scrittura di un file / File write; Modifica di un file / File edit; Ricerca nei file / File search; Consegna di un file / File delivery |
  | `shell_exec`, `shell_poll`, `shell_kill` | Comando / Command; Controllo di un comando / Command check; Arresto di un comando / Command stop |
  | `tool_search`, `tool_poll`, `read_tool_output` | Ricerca di strumenti / Tool search; Controllo di un lavoro / Job check; Lettura di un risultato / Result read |
  | `skill`, `skill_manage`, `plugin_pack`, `mcp_server` | Competenza / Skill; Gestione delle competenze / Skill management; Plugin / Plugin; Server MCP / MCP server |
  | `task`, `todo_write`, `board`, `mail_follow` | Attività pianificata / Scheduled task; Lista di cose da fare / To-do list; Bacheca / Board; Attesa di una risposta / Reply follow-up |
  | `swarm_spawn`, `swarm_status` | Avvio di agenti / Agents started; Stato degli agenti / Agents status |
  | `image_generate`, `video_generate`, `current_time`, `ask_user` | Creazione di un'immagine / Image creation; Creazione di un video / Video creation; Data e ora / Date and time; Domanda per te / Question for you |

  The memory tools are not in the table: they are an MCP server's and declare their titles (`cmd/arcadedb-mcp/tool_*.go`). A memory tool found without one gets it there.
- [ ] **Step 3: Grouping, test first.** In `toolGrouping.test.ts`: reasoning and tools together are one run; the running tool is a member; answer text, `system_event`, `local_artifact`, `swarm_report` and a deferred generation end it; a blank text part does not; a settled reasoning part with no text is not counted as a step. Tests of the old three-member threshold are removed, named in the commit.
- [ ] **Step 4: Summary, test first.** One test per outcome over `toolStatus` values: `error` counts as failed, `interrupted` as unknown, `refused`, `notRun` and `canceled` as themselves (`canceled` with `notRun`); `awaitingInput` gives `waiting`; a running message whose last part is in the run is `running` even between two steps; no times on history gives no `startedAt`.
- [ ] **Step 5: `WorkLine`, test first:**
  - `closed by default, with steps, duration and every outcome that is not a success`: text `Worked for 20 s · 6 steps · 1 failed · 1 with no known result`.
  - `while running shows the current step under it`, by its label and argument.
  - `a single step draws its row and no line`.
  - `stays open, and so does an opened row, as steps arrive and when it finishes`.
  - `form receipts stay visible while closed`.
  - `history says the steps without a duration`.
- [ ] **Step 6: Implement.** The line is drawn by the run's first part, whether a reasoning or a tool one; `ReasoningPillPart` and `ToolFallback` return nothing for the other members. The row loses its border, takes its label from `useToolLabel`, keeps `data-testid="tool-row"`, its body, its status word for assistive technology and the code name in the opened body. `summarizeArgs` treats a name with `__` as an MCP tool: its test for `.` names no tool any more.
- [ ] **Step 7: Run** the touched vitest files, the Go test, typecheck, lint, knip. Then `e2e/support/toolRow.ts` opens the line before the row; run `displays`, `replay`, `native-tool-displays`, `tool-mcp-displays`, `tool-native-displays` specs that can run on mocks, and name in the report those that need the real server.
- [ ] **Step 8: Build, commit** ("Show a turn's work in one line").
- [ ] **Step 9: VM.** One turn with a web search, a page that answers 403 and a command: watch the line while it runs, open it midway, check it stays open, the failure on the closed line, then reload and compare. One MCP read (calendar) to see its server's title. At 390 px in an iframe, rows 44 px on touch. Record, then stop with the operator.

---

## After Task 3

- [ ] Final whole-branch review (`opus`), one fix wave, scoped re-review.
- [ ] prd.md §12: a dated paragraph with what was measured and what it does not prove.
- [ ] Push once, from WSL, after the peers have cleared their commits. CI green on the pushed SHA; the calm-prism pictures are redone from CI's own `-actual` files.
- [ ] Spec status updated, workspace deleted.
