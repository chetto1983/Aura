# The approval card shows what it approves. Implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** the gateway's approval card shows the value of every argument, in the cockpit and on
Telegram. A value whose schema property is `writeOnly` shows as `••••`. Gofer marks its two
password fields `writeOnly`.

**Architecture:**
- **Fork (`chetto1983/gofer`, branch `aura`).** The MCP input schemas of the account tools set
  `WriteOnly` on `password` and `smtp_password`, wherever they appear, and a test pins it
  (Task 1). It is also proposed upstream.
- **Aura (Task 2).**
  - **Gateway:** `internal/gateway` renders the call's values for the card's `args` parameter and
    masks `writeOnly` properties found in `tools.Spec.Parameters`.
  - **Card text:** `internal/approvaltext` raises the `args` limit, and its Telegram renderer
    (`RenderItalian`) fits the 4096-character message.
  - **Cockpit:** the web card prints the multi-line `args` with line breaks kept.

**Tech Stack:** Go (Aura, the fork, `github.com/google/jsonschema-go`), React 19 + i18next
(cockpit card), Telegram Bot API (4096-character text limit).

**Spec:** [docs/superpowers/specs/2026-12-16-approval-card-shows-values-design.md](../specs/2026-12-16-approval-card-shows-values-design.md).

## Global Constraints

- No Aura code names an MCP server, a tool or a field (CLAUDE.md, "No per-MCP code in Aura"): the
  mask comes only from `writeOnly: true` in the tool's own input schema.
- The masked text is exactly `••••` (four U+2022).
- Nothing is cut silently: a cut value or card says how many characters it left out.
- Telegram's message text is at most 4096 characters, the whole card included.
- Files stay ≤600 LOC; fork-aligned rule: the fork is 0 behind upstream before Task 1 starts.
- Prompts, code and commits in English; the card's words in Italian through the existing
  i18n resources and `RenderItalian`.

## Review Focus

- A `writeOnly` property nested inside an object argument (Gofer's server settings may be nested):
  the nested value is masked, the rest of the object shows.
- A call whose arguments are not a JSON object (`null`, an array, malformed): the card still says
  `(nessuno)` or shows the raw text cut to the limit, and never fails open.
- A mail body with line breaks, quotes and HTML: printed as text, never rendered as markup in the
  cockpit.
- A body longer than Telegram's budget: Telegram cuts it with the count, the cockpit shows it whole.
- A schema whose `writeOnly` sits on a property the call does not send: nothing to mask, nothing
  breaks.

## Decisions taken while writing this plan

- The two tasks deploy together: Task 1 alone shows nothing live, so its E2E is Task 2's (CLAUDE.md,
  "a task that cannot be checked live on its own is merged into the task whose behaviour shows it").
  Task 1 is still committed and tagged on its own, before Task 2.
- The English fallback question (`gatewayApprovalQuestion`) carries the same rendered values, so
  every surface agrees.
- Key order: the order of the call's JSON object.

## File structure

- Fork: `internal/handler/mcp_tools_accounts.go` (schemas), its test file.
- Aura: `internal/gateway/approve.go` (`argKeySummary` replaced by the value rendering, possibly a
  new `internal/gateway/approve_args.go` to stay small), `internal/gateway/review.go` (comment, the
  call), `internal/approvaltext/presentation.go` (limit, Telegram fit), `web/src/approvals/
  InlineApprovalCard.tsx` or `approvalQuestion.ts` (line breaks), their tests.

---

### Task 1: Gofer marks its secrets `writeOnly`

**Files:**
- Modify: fork `internal/handler/mcp_tools_accounts.go`
- Test: fork `internal/handler/mcp_*_test.go` (the file that pins tool annotations or schemas)

**Interfaces:**
- Produces: in `tools/list`, every input-schema property named `password` or `smtp_password` of
  Gofer's MCP tools has `"writeOnly": true`.

- [x] **Step 1: Failing test** `TestMCPSecretsAreWriteOnly`: list the tools over the test MCP
  session, walk each input schema's properties at every depth, and require `writeOnly: true` on
  every property named `password` or `smtp_password`. It must find at least the two of
  `add_account` and the two of `update_account`.
- [x] **Step 2: Run it.** `go test -run TestMCPSecretsAreWriteOnly ./internal/handler/`. Expected:
  FAIL.
- [x] **Step 3: Implement.** Set `WriteOnly` on those properties of the inferred input schemas
  (the tools' `InputSchema` built from `jsonschema.For`, then marked), keeping their descriptions.
- [x] **Step 4: Run** Step 2's command and the annotation pin test. Expected: PASS.
- [x] **Step 5: Commit, tag `v0.27.0-aura.12`, push the fork.** The controller opens the upstream
  PR from a branch on upstream `master`.

### Task 2: The card shows the values

**Files:**
- Modify: `internal/gateway/approve.go`, `internal/gateway/review.go`,
  `internal/approvaltext/presentation.go`, `web/src/approvals/InlineApprovalCard.tsx` (or
  `approvalQuestion.ts`)
- Test: `internal/gateway/review_test.go`, `internal/gateway/approve_question_test.go`,
  `internal/approvaltext/presentation_test.go`, `internal/channels/telegram/hitl_tool_approval_test.go`,
  `web/src/approvals/__tests__/approvalQuestion.test.ts`

**Interfaces:**
- Consumes: Task 1's `writeOnly` marks, through `tools.Spec.Parameters`.
- Produces: `approvaltext.Presentation{Key: GatewayKey}` whose `args` is `name: value` lines.

- [x] **Step 1: Failing tests.**
  - `internal/gateway`: `TestReviewCardShowsArgumentValues`. A spec whose `Parameters` mark
    `password` `writeOnly`, called with `{"to":["a@example.net"],"subject":"Ciao","body":"riga 1\nriga 2","password":"s3cret"}`:
    `args` contains `to: a@example.net`, `subject: Ciao`, `body: riga 1\nriga 2` and
    `password: ••••`, and does not contain `s3cret`. The same with `password` nested in an
    object argument. The existing `review_test.go:61` assertion ("want the keys only") is
    rewritten, with the reason in the commit message.
  - `internal/approvaltext`: a body of 10 000 characters is a valid card; `RenderItalian` of it is
    at most 4096 characters and says how many characters it left out.
  - Web: `approvalQuestion` keeps the line breaks of `args`; the card shows the body's lines, and an
    HTML body as text.
- [x] **Step 2: Run** each package's tests by name with `-run`, and the touched web spec. Expected:
  FAIL.
- [x] **Step 3: Implement** to the spec's "Shape". Remove `argKeySummary` and the "NOT values"
  comments it leaves wrong.
- [x] **Step 4: Run** Step 2. Expected: PASS. Commit; rebuild `internal/webui/dist` if the web
  changed, as its own commit.
- [x] **Step 5: Controller.** Pin the fork's `v0.27.0-aura.12` by digest, `make payload-manifest`
  as its own commit, push, update the VM.
- [x] **Step 6: Live.**
  1. In chat: "programma una mail dal mio Outlook al mio Gmail per domani alle 9, oggetto
     `[aura-misura] card`, testo su due righe". The card shows the recipient, subject, `send_at`
     and both lines of the body, in the cockpit and on Telegram. Approve, then have the agent cancel
     the send with `get_send_status`, which returns the `send_id` (Gofer aura.11).
  2. A Gofer `update_account` call that names a password: the card shows `password: ••••`.
     Declined.
  3. Record in `docs/superpowers/verification/2026-12-16-approval-card-shows-values.md`, then stop
     and evaluate with the operator.
