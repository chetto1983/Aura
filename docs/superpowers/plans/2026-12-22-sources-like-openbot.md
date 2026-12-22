# Web sources the way OpenBot shows them: Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A `[n]` in an answer opens the page it cites, a search step lists its results in place, and the
Sources window is gone.

**Architecture:** The server keeps owning the `[n]` → source map and numbers it the same way live, after an
approval and on a reload. The answer's text resolves `[n]` against its own turn's latest source list.
Everything that served the window is deleted.

**Tech Stack:** Go 1.27 (`internal/agent/display`, `internal/agui`), React/TypeScript, `radix-ui` Popover,
vitest, Playwright.

**Spec:** [docs/superpowers/specs/2026-12-22-sources-like-openbot-design.md](../specs/2026-12-22-sources-like-openbot-design.md)

## Global Constraints

- Results: the whole title, wrapping, as a link in a new tab; site and date ("16 dic 2026", cockpit
  language); at most four lines of excerpt; the number. Five results, then "Mostra altri N" / "Mostra meno".
- Page not opened: "Aura non è riuscita ad aprire questa pagina" / "Aura could not open this page".
- Thumbnails only through `/api/image-proxy`. `rehype-sanitize` stays the last rehype plugin.
- Links: `target="_blank" rel="noreferrer"`, and only for an address `safeExternalURL`
  (`chat/mcpapps/hostProtocol.ts`) accepts.
- Every string in Italian and English. No file above 600 lines. Commit by pathspec.
- Before touching `web/` or `internal/webui/dist`, check that no other session holds them.
- No migration, no env var, no new dependency.

## Review Focus

- A second question in the same chat, reloaded: its `[1]` opens its own page, not the first answer's.
- `[1]` inside a code block or inline code of the answer (`arr[1]`) stays text.
- A source whose address is `javascript:` or empty: preview without a link.
- An answer still streaming when a card is open: the card does not close at each token.
- A long unbroken title or address at 390 px: it wraps inside the list, with no sideways scroll.

Each has a named test in its task.

## Decisions taken while writing this plan

- **Citations first, removal second.** The numbering is the risky part, so it goes to the VM first.
- **Popover in place of the hover card.** Radix keeps a hover card's content out of the Tab order, so its
  link could not be reached by keyboard. `components/ui/popover.tsx` already exists. Hover opens it without
  moving focus; tap or Enter opens it and moves focus to the link. Focus alone no longer opens it.
- **The numbering restarts at each user message**, live and on a reload. A resumed run first re-reads the
  web results that follow the last user message, so it continues the turn's list.
- **A failed page read sends the turn's sources with no card of its own**: kind `sources`, which the
  router's default case already draws as the raw result. Emitted only when the page was a listed source.
- **The latest list of the turn wins**, not the first seen, since `unread` is set after the search.
- **The result row shows its number as text.** The row already has the title, the link and the excerpt.
- **`localDay` and `formatDay` move** from `crm/crmModel.ts` to `lib/day.ts`: chat would otherwise import
  the CRM.
- **Not covered:** a worker's pane (`WorkerPane`) keeps `[n]` as text, since its sources are its own.

## File structure

| File | Responsibility |
|---|---|
| `internal/agent/display/sources.go`, `web.go`, `preview.go`, `payload.go` | registry; `KindSources`; `cited` leaves |
| `internal/agent/llm_agent_display.go` | rebuild the current turn's registry when a run resumes |
| `internal/agui/server_display.go` | one registry per turn on a reload |
| `web/src/chat/displays/answerSources.ts` | the source list of the turn a message belongs to |
| `web/src/chat/AnswerText.tsx` (new) | the answer's markdown with its citations |
| `web/src/chat/displays/CitationBubble.tsx` | number button and preview card |
| `web/src/chat/displays/WebResultDisplay.tsx` | the flat list |
| `web/src/lib/day.ts` (new) | `localDay`, `formatDay` |

Deleted in Task 2: `SourceExplorerContext.tsx`, `SourceExplorerSheet.tsx`, `sourceExplorerControls.ts`,
`sourceExplorerData.ts`, `SourcesButton.tsx` and their tests.

---

### Task 1: A citation in the answer opens its page

**Files:** the Go files above with their `_test.go`; `web/src/chat/{AnswerText,ExternalStoreChat_messages}.tsx`;
`web/src/chat/displays/{CitationBubble,DocumentDisplay}.tsx`, `answerSources.ts`, `rehypeCitations.ts`,
`types.ts`; `web/src/i18n/resources.display.ts`; `web/e2e/displays.spec.ts`; `internal/webui/dist`.

**Interfaces — produces:**
- Go: `const KindSources Kind = "sources"`; `func (a *LlmAgent) seedSources(hist []llm.Message)`.
- TS: `turnSources(messages: readonly TurnMessage[], index: number): readonly DisplaySource[]` (a stable
  reference); `AnswerText()`; `CitationBubble({ number, source })`; `DisplaySource.unread?: string`.

- [x] **Step 1: Write the failing Go tests.**
  - `display.TestAFailedFetchOfAListedSourceCarriesTheSources`: after a search listing `https://rs.test/a`,
    a `web_fetch` preview `{"error":"http_error","status_code":403}` returns `ok`, `Type == KindSources`,
    no `Document`, and `Sources[0].Unread == "http_error status 403"`. This replaces the "keeps its raw
    card" assertion in `sources_test.go`: the card is still raw, but the payload now exists. An unlisted
    address still returns `ok == false`.
  - `agui.TestReplayNumbersEachTurnFromOne`: history user, search (A, B), answer, user, search (C), answer.
    The second search's payload has one source, `C`, with `Index == 1`.
  - `agui.TestReplayKeepsNumbersAcrossOneTurn`: two searches in one turn give indexes 1, 2, 3.
  - `agent.TestAResumedRunContinuesTheTurnsSources`: `UserTurns` ending in user, assistant `web_search`
    call, framed tool result (A, B). After a new search (C), `a.sources.RenderSourceList()` lists
    `[1] A`, `[2] B`, `[3] C`. With `UserTurns` ending in a user message, the list starts empty.

- [x] **Step 2: Run them.** From WSL:
  `go test -race -count=1 -run 'AFailedFetch|ReplayNumbers|ReplayKeeps|AResumedRun' ./internal/agent/display/ ./internal/agui/ ./internal/agent/`.
  Expected: FAIL on the assertions, or on the undefined `KindSources`.

- [x] **Step 3: Implement.** `rederiveDisplaysWithFacts` replaces `reg` at each `llm.RoleUser` message;
  correct its comment, which claims parity it did not have. `seedSources` runs in `NewLlmAgent`: for each
  tool result after the last user message, `display.NormalizeToolPreview` with the call's name, arguments
  and `PlainToolOutput(content)`.

- [x] **Step 4: Run them again.** Expected: `ok` for the three packages.

- [x] **Step 5: Write the failing web tests.**
  - `answerSources.test.ts`: the last list of the turn wins and carries `unread`; the list spans the turn's
    messages (a replayed turn is one message per model call); a list from before the user's message is
    never used; two calls on the same messages return the same reference.
  - `AnswerText.test.tsx`: `[2]` becomes a button named "Source 2: …"; `[9]` with no source stays text;
    `` `arr[1]` `` and a fenced `[1]` stay text; an open card stays open when the text grows.
  - `CitationBubble.test.tsx`: Tab, Enter, then the title link has focus and its `href`; Escape returns
    focus to the number; hover opens without moving focus; `unread` shows the sentence; `javascript:` and
    a missing address give no link; no "Cited" or "Consulted" text.
  - `DocumentDisplay.test.tsx`: a page's own `[1]` stays text even with a source 1.

- [x] **Step 6: Run them.** From `D:\Aura\web`: `npx vitest run` on the four spec files. Expected: FAIL.

- [x] **Step 7: Implement.** `AnswerText` is a top-level component, passed as `Text` to
  `MessagePrimitive.Parts`: the inline arrow used today remounts the text at each render.
  `rehypeCitations` skips text whose parent is `code`. `DocumentDisplay` loses the citation plugin and its
  `span` renderer. `CitationBubble` loses `onOpenSource`, the badge and the `cited` colours; the step rows
  keep using it until Task 2. New key `citation.unread`; `citation.cited` and `citation.consulted` go.

- [x] **Step 8: Run them again**, with `ToolGroup`, `DisplayRouter` and `WebResultDisplay` specs. Expected:
  PASS. In `web/e2e/displays.spec.ts` the citation test clicks `[1]` in the answer and expects the link.
  Then, at the same time: `npm run lint`, `npm run typecheck`, `npm run knip`. Then `npm run build`.

- [x] **Step 9: Commit** by pathspec: "Open a cited page from its number in the answer".

- [x] **Step 10: Lab VM.** `bash scripts/lab_vm_deploy.sh aura`, then in the operator's Chrome, on
  `[aura-misura]` chats:
  - a web question whose answer has `[n]`: card, title, right page;
  - a second web question in that chat, then a reload: the second answer's `[1]` opens its own page;
  - a page that refuses Aura, read last: its citation says so, live and after a reload;
  - keyboard only, and a 390 px window.
  Write `docs/superpowers/verification/2026-12-22-sources-like-openbot.md`, commit it, then **stop with the
  operator**.

---

### Task 2: Results in the step, and no window

**Files:** the deletions above; `WebResultDisplay.tsx`, `DisplayRouter.tsx`, `ToolActivityCard.tsx`,
`ToolGroup.tsx`, `ExternalStoreChat.tsx`, `ExternalStoreChat_messages.tsx`, `answerSources.ts`, `types.ts`;
`web/src/graph/{NodeInspector.tsx,nodeSources.ts}`; `web/src/lib/day.ts` and the CRM files that import the
two date helpers; `resources.display.ts`; Go `payload.go`, `sources.go`, `web.go` and the tests that name
`Cited`; `web/src/__tests__/AppShell.promptDrafts.test.tsx`; `web/e2e/displays.spec.ts`; `internal/webui/dist`.

**Interfaces — produces:** `Registry.Add(srcType Kind, title,
rawURL, snippet string) string`; `nodeAddress(node: GraphNode): string | undefined` in `nodeSources.ts`.

- [ ] **Step 1: Write the failing tests.**
  - `WebResultDisplay.test.tsx`: of 7 results, 5 show; "Show 2 more" shows 7 and becomes "Show fewer"; with
    5 there is no button; the title link has no `truncate` class and opens a new tab; the excerpt has
    `line-clamp-4`; `2026-12-16T09:44:00Z` in Italian reads "16 dic 2026"; a date that does not parse is
    not shown; the thumbnail keeps the proxy address; the number is text, not a button.
  - `NodeInspector.test.tsx`: a source node with an address has a link to it; without one there is neither
    link nor button.
  - `sources_test.go`: `Add` takes four arguments, and the JSON of a `Source` has no `cited` key.

- [ ] **Step 2: Run them.** Expected: FAIL.

- [ ] **Step 3: Implement the list, then delete the window** and every `onOpenSource` / `openSources`,
  `cited` and `score`. `DisplayPagination` stays: `TableDisplay` uses it. Remove the i18n keys that lose
  their last reader (`source.*`, `display.webResult.relevance`, `display.webResult.published`), add
  `display.webResult.showMore` and `showFewer`.

- [ ] **Step 4: Run them again**, with every spec file touched, and the Go packages `display`, `agui` and
  `agent` with `-run 'Source|Display|Registry'`. Expected: PASS. In `web/e2e/displays.spec.ts` the
  pagination test becomes "Show N more", and the "Sources (N)" test becomes "there is no Sources button".
  Then lint, typecheck, knip and the build.
  `git grep -nE 'SourceExplorer|SourcesButton|onOpenSource|openSources' web/src web/e2e` prints nothing.

- [ ] **Step 5: Tick Step 5 of Task 2 in the 4get plan**, with a pointer here: the relevance meter is gone.

- [ ] **Step 6: Commit** by pathspec: "List web results in their step and drop the Sources window".

- [ ] **Step 7: Lab VM**, same way: the train-strike question's step opens to five results with title, site
  and date, and "Mostra altri" shows the rest; no "Fonti" button; a source node in the graph; keyboard and
  390 px. Update the verification file, delete the test chats this plan created, then **stop with the
  operator**.

---

**Close:** one whole-branch review on `opus` with the Review Focus above. The push happens once, together
with the 4get plan's or before it, when the operator says so.
