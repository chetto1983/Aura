# Gofer's sends declare their recipients — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** a scheduled run's consent binds the recipients of Gofer's sends, including a reply's,
with the recipient fields declared by Gofer and read by Aura generically.

**Architecture:**
- Gofer's send tools carry `_meta.recipient_fields`.
- `reply_to_message` takes a required `recipients` field and checks it against the addresses it
  computes.
- `save_draft` drops the open-world hint.
- Aura's MCP bridge copies the declared fields onto `tools.Spec`, and `consent` uses them before its
  hand-written table.

**Tech Stack:** Go; go-sdk v1.9.0 (`mcp.Tool.Meta`); the Gofer fork (`D:/tmp/gofer-mcp`, branch
`aura`).

**Spec:** `docs/superpowers/specs/2026-12-03-gofer-send-recipients-design.md`

## Global Constraints

**Order**
- This plan starts after the upstream merge (migration 156) is committed on the fork's `aura`
  branch and reviewed.
- The fork gets one tag for both, `v0.25.0-aura.3`.

**Names, exact**
- `_meta` key: `recipient_fields`. Value: a JSON array of argument names.
- `send_message`: `["to","cc","bcc"]`.
- `forward_message`: `["to","cc"]`.
- `reply_to_message`: `["recipients","cc"]`.
- The new reply argument: `recipients`, required, `[]string`, each `"Name <a@b>"` or `"a@b"`.
- **Calendar (spec amendment, 2026-12-03).**
  - `create_event`: `["guests"]`.
  - `update_event`, `delete_event` and `respond_to_event`: `["recipients"]`, required when the call
    would email anyone. Gofer checks the field against everyone it will email, cancellations to
    removed guests included.
- The new Aura field: `tools.Spec.RecipientFields []string` with `json:"-"`.
- The new consent field: `consent.Target.RecipientFields []string`.

**Fail closed**
- A reply whose `recipients` differ from the computed set is refused before anything is sent.
- The comparison uses lower-cased bare addresses, as sets.
- A malformed `_meta.recipient_fields` gives the tool no fields: it keeps its Destructive tier and
  has no recipient binding.

**Ownership**
- `internal/agent/tools/task_consent_subjects.go` belongs to the trial-consent session (aura-fc).
- This plan changes only `ConsentTarget` there, one line. Message aura-fc before that commit.
- Do not touch:
  - `internal/consent/subject.go`, `task*.go` other than that line, `task_consent*.go`;
  - `cmd/aura/serve_adapters*.go`, `internal/approvaltext/`, `web/src/approvals/`;
  - the `task` entry of `internal/agent/tools/testdata/deferred_manifest.json`.

**Gofer**
- No AI attribution in fork commits.
- Fork commands run in WSL (`/mnt/d/tmp/gofer-mcp`).
- Push and tag only after the task review.

**Aura's rules**
- Master-direct. Commit by pathspec from WSL with
  `LEFTHOOK_BIN=$HOME/go/bin/lefthook git -c core.hooksPath=.git/hooks commit -F <msg> -- <paths>`.
  Never amend, never `--no-verify`.
- Files ≤600 LOC. Go tests in WSL: `go test -race -count=1 -run '<names>' ./<pkg>/`.

**Live**
- Gofer is re-enabled on the VM only for the Task 2 E2E: `POST /api/governance/mcp/mail/enable`.
  The PIM state the trial-consent session set is left as it is.
- Writes are `[aura-misura]` on GreenMail only, and are deleted afterwards.

## Review Focus

1. **Reply-all with the user's own address on the original.** Gofer drops the user's own addresses
   from the computed set. `recipients` must match that same set, not the raw header. → Task 1,
   `TestMCPReplyRecipientsMatchReplyAll`.
2. **Display names and case.** `"Ann <ANN@x.it>"` equals `ann@x.it`. → Task 1,
   `TestMCPReplyRecipientsCompareAddressesOnly`.
3. **A declared tool called with no recipient.** Examples: `send_message` with only `draft_id`, or
   `delete_event` on an event with no guests. Gofer refuses any call that would email someone it
   does not name, so for declared fields Aura reads "no recipient" as "nothing outside the card"
   (spec amendment, 2026-12-03). The hand-written rows keep `errNoRecipient`. → Task 2,
   `TestRecipientsOutsideDeclaredFieldsNoRecipient` and
   `TestRecipientsOutsideTableRowNoRecipientStillRefused`.
4. **A server that declares `recipient_fields` on a read tool.** That declaration must not make a
   read gate. Fields only bind a tool that is already Destructive. → Task 2,
   `TestDeclaredFieldsDoNotRaiseTier`.
5. **A remount after Gofer drops a field.** The spec is rebuilt from the new `_meta`, and the old
   fields do not linger. → covered by building the spec per mount; Task 2 asserts that the fields
   come only from `t.Meta`.

## Decisions taken while writing this plan

- **`consent.Target` carries the fields** so that `IsOutbound`, `Recipients` and
  `RecipientsOutside` keep their signatures for aura-fc's callers. The table key becomes an
  unexported `struct{ recipe, tool string }`.
- **Declared fields win over a table row** for the same tool. No row exists for `recipe:mail`
  today.
- **Two tasks, not three.** The fork task cannot be checked live alone, because Gofer stays off
  until Aura reads the fields. Its live check is Task 2's E2E.

## File structure

- **Fork**
  - `internal/handler/mcp_tools_mail_write.go`: the `_meta` on the sends, reply `recipients`, the
    `save_draft` annotation.
  - Possibly the calendar tool files, if Task 1's measurement finds invitation sends.
  - Tests next to them.
- **Aura**
  - `internal/agent/tools/spec.go`: `RecipientFields`.
  - `internal/agent/mcptools/bridge.go`: read `t.Meta`. A new `bridge_recipients.go` if `bridge.go`
    would pass 600 LOC.
  - `internal/consent/destinations.go`: the generic read.
  - `internal/agent/tools/task_consent_subjects.go`: `ConsentTarget`, one line.
  - `compose.yaml`, `scripts/payload_manifest.txt`: the pin.
  - `docs/superpowers/verification/2026-12-03-gofer-send-recipients.md`.

---

### Task 1: Gofer declares and checks recipients (fork)

**Files:** listed under File structure.

**Interfaces:**
- Produces:
  - `_meta.recipient_fields` on `send_message`, `forward_message` and `reply_to_message`;
  - `mcpReplyIn.Recipients []string` (`json:"recipients" jsonschema:"the addresses this reply goes to, as get_message shows them; the reply is refused if they differ from the ones Gofer computes"`);
  - `save_draft` annotations `{OpenWorldHint:false, DestructiveHint:false}`.

- [ ] **Step 1: Measure whether calendar tools email people.**
  - Read the fork's calendar MCP tools and the code paths they call.
  - Find whether any of them makes Gofer send iTIP or email to attendees: create, update or delete
    with attendees, or an RSVP.
  - Record the answer, with file:line, in the report. Each one that does gets `recipient_fields`
    for its attendee or organizer field in Step 3.
- [ ] **Step 2: Write the failing tests** in the MCP handler test file.
  - `TestMCPSendToolsDeclareRecipientFields`: `tools/list` returns the three exact arrays above.
  - `TestMCPSaveDraftIsClosedWorld`: `save_draft`'s `OpenWorldHint` is false.
  - `TestMCPReplyRecipientsMismatchRefused`: the original is from `a@x.it`, and `recipients` is
    `["b@x.it"]`. The call errors and its message names `a@x.it`. No send is queued.
  - `TestMCPReplyRecipientsCompareAddressesOnly`: `recipients` `["A <A@X.IT>"]` against a computed
    `a@x.it` is accepted.
  - `TestMCPReplyRecipientsMatchReplyAll`: with `reply_all`, the original's
    `To: me@own, c@x.it` and `From: a@x.it`, `recipients` `["a@x.it","c@x.it"]` is accepted.
  - `TestMCPReplyRecipientsRequired`: a call without `recipients` is refused by the schema.
- [ ] **Step 3: Implement.**
  - Set `Meta: mcp.Meta{"recipient_fields": []string{...}}` on the tools.
  - Add `Recipients` to `mcpReplyIn`. After computing `to` and `cc`, compare the set of
    lower-cased bare addresses of `to ∪ cc(computed)` with `recipients`. On any difference, refuse:
    `recipients must be exactly the addresses this reply goes to: <computed list>`.
  - The caller's extra `cc` is not part of the comparison. It is checked by Aura through the
    declared `cc` field.
- [ ] **Step 4: Run the tests.**
  - The fork's MCP handler tests, then the whole `go test ./...` in WSL.
  - Expected: PASS.
- [ ] **Step 5: Commit on `aura`**, with a message in the repo's style and no attribution. Do not
  tag; the controller tags `v0.25.0-aura.3` after review.

### Task 2: Aura binds declared recipients; pin; live E2E

**Files:** listed under File structure.

**Interfaces:**
- Consumes: Task 1's `_meta` and the `v0.25.0-aura.3` image digest.
- Produces:
  - `tools.Spec.RecipientFields`;
  - `consent.Target.RecipientFields`;
  - unchanged signatures for `consent.IsOutbound(Target) bool`,
    `consent.Recipients(Target, json.RawMessage) ([]string, error)` and
    `consent.RecipientsOutside(Target, Subject, json.RawMessage) ([]string, error)`.

- [ ] **Step 1: Write the failing tests.**
  - `internal/agent/mcptools`:
    - `TestBridgeCopiesDeclaredRecipientFields`: a tool with
      `Meta{"recipient_fields": ["to","cc"]}` gives `Spec.RecipientFields == ["to","cc"]`.
    - `TestBridgeIgnoresMalformedRecipientFields`: `"to"`, `[1]`, `[""]` and `{}` each give nil
      fields. The tier is unchanged.
    - `TestDeclaredFieldsDoNotRaiseTier`: a ReadOnly tool with fields stays non-mutating.
  - `internal/consent`:
    - `TestRecipientsReadsDeclaredFields`: Target `{recipe:mail, send_message, [to,cc,bcc]}`, args
      `{"to":["A <a@x.it>"],"bcc":"b@x.it"}` gives `["a@x.it","b@x.it"]`.
    - `TestRecipientsParsesAddressLists`.
      - `"Ann <ANN@x.it>, b@y.it"` in one entry gives `["ann@x.it","b@y.it"]`.
      - An unparseable entry is an error, never an empty set.
      - Today `CanonicalRecipient` only lower-cases, so a display-name form never matches the card
        (found by the Task 1 review, 2026-12-03). Card recipients are canonicalised the same way.
    - `TestIsOutboundDeclaredFields`.
    - `TestRecipientsOutsideDeclaredFieldsNoRecipient`: Target with fields `[recipients]` and args
      `{"event_id":"e1"}` gives `nil, nil`.
    - `TestRecipientsOutsideTableRowNoRecipientStillRefused`: the PIM's `send_email` with no `to`
      still gives `errNoRecipient`.
    - The existing table tests stay green.
  - `internal/agent/tools`:
    - `TestTaskScheduleTakesRecipientsForDeclaredSend`: a registry tool with
      `RecipientFields: [to]` accepts declared recipients.
    - `TestTaskScheduleAcceptsDeclaredToolWithNoRecipients`: `delete_event` with fields
      `[recipients]` and no recipients on the card is accepted. A run with that card can then make
      only calls that email nobody, because any named recipient is outside the card.
    - `requireBindings` keeps refusing an empty list for the hand-written rows.
- [ ] **Step 2: Run them.** Expected: FAIL, because the fields do not exist.
- [ ] **Step 3: Implement.**
  - Add the spec field.
  - In the bridge, read `t.Meta["recipient_fields"]` as `[]any` of non-empty strings, else nil.
  - Re-key `outboundFields`.
  - Add a `fieldsFor(t Target) []string` that uses the declared fields, else the table.
  - Message aura-fc, then make two changes in `task_consent_subjects.go`:
    - `ConsentTarget` copies `spec.RecipientFields`;
    - `requireBindings` skips its empty-list refusal when the target has declared fields.
    Both are in aura-fc's file, so agree them first.
  - In `RecipientsOutside`, `errNoRecipient` applies only to table rows.
- [ ] **Step 4: Run the tests** of the three packages, then the gateway consent tests
  (`go test -race -count=1 -run 'Consent' ./internal/gateway/`). Expected: PASS.
- [ ] **Step 5: Tag and pin.**
  - The controller tags `v0.25.0-aura.3` on the fork and waits for its image.
  - Move `compose.yaml`'s Gofer image to that tag and its digest, and regenerate
    `scripts/payload_manifest.txt`.
- [ ] **Step 6: Commit.** One atomic commit, by pathspec.
- [ ] **Step 7: Push, CI green on the SHA, then the operator's update click.**
- [ ] **Step 8: Live, as the test identity, through the real agent.**
  1. Enable `mail`.
  2. Check the migration reached 156 on the existing Gofer database, from the container log or a
     read-only query.
  3. Schedule a task whose card binds `send_message` to a GreenMail test address.
  4. Approve the card with its explicit button, and record it.
  5. Run it: the send to the bound address goes out, and a send to another address is refused
     `recipient`.
  6. A reply whose `recipients` are not on the card is refused.
  7. `save_draft` in a run raises no card.
  8. Delete the `[aura-misura]` mail.
  9. Disable `mail` again unless the operator says otherwise.
- [ ] **Step 9: Write the verification file**, with its "what this does not prove" section, then
  stop for the operator.
