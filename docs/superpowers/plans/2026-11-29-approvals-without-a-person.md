# Approvals in runs without a person: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans (native). Steps use checkbox (`- [ ]`) syntax.

> **Withdrawn in part (2026-11-29, before any push).** The spec's rule 2 was withdrawn the same day
> (spec, "Amendment 2026-11-29: rule 2 is withdrawn"; commit 511a5f019): `destructiveHint: false`
> means "additive" in the MCP SDK, so a third-party send would have run unattended. Everything
> below that names `Precautionary`, `precautionaryRisk` or precaution-tier tools is not built and
> must not be: the goal's second half, the Architecture's bridge sentence, the `Precautionary`
> constraint and Review Focus line, the spec.go and bridge files, and the Task 2 cases and
> implementation step that name it. Rule 1 (the `always` grant holds unattended) and Task 3's copy
> stand. The shell approval, which the Global Constraints list as unchanged, was changed by the
> spec's later "always" amendment (that command text in that directory).

**Goal:** An `always` grant holds in runs with nobody on them, and a tool that is Destructive only by
precaution runs there.

**Architecture:** `gateway.gatedNeed` reads the `always` grant before it decides there is nobody to
ask. The MCP bridge sets a new `tools.Spec.Precautionary`, which the same function honours when no
person is present. Card and panel copy say that "always" includes tasks.

**Tech Stack:** Go 1.27, go-sdk MCP annotations, React + Vitest cockpit, telebot.

**Spec:** [docs/superpowers/specs/2026-11-29-approvals-without-a-person-design.md](../specs/2026-11-29-approvals-without-a-person-design.md)

## Global Constraints

- Only `single_user_hardened` changes. `server_production` refuses as today; `dev`, `local_trusted` do not gate.
- `deny`, `ask`, `needs_person`, the outbound message review and the shell approval are unchanged.
- Session grants and parked-call accepts are read only under a responder.
- `Precautionary` is never set for a trusted-recipe tool, a tool with no annotations, no
  `destructiveHint`, or `destructiveHint: true`.
- Label copy: `Always approve {subject}, tasks included`; Italian `Approva sempre, anche nei task: {subject}`.
- No migration. Commit with explicit paths: another session has staged files in this tree.

## Review Focus

- A job context with no identity: the grant is not read, the call is denied.
- A grant store that errors while headless: denied, not allowed.
- An MCP server that changes its annotations on reconnect: `Precautionary` follows.
- A person in the chat calling a precaution-tier tool: still gets the card.
- An `ask` policy set after an `always` grant: denied headless.

## Decisions taken while writing this plan

- `precautionaryRisk` is its own predicate in the bridge; `classifyToolRisk` keeps its signature.
- `TestHeadlessWithAnAlwaysGrantStaysDenied` asserts the behaviour this change removes, so it is
  replaced, not adjusted.

## File structure

- `internal/agent/tools/spec.go`: the `Precautionary` field.
- `internal/agent/mcptools/bridge_risk.go`, `bridge.go`: set it at mount and on refresh.
- `internal/gateway/review.go`: the order in `gatedNeed`.
- `internal/gateway/review_headless_test.go` (new): the unattended cases.
- `internal/gateway/scope.go`, `internal/channels/telegram/hitl.go`, `web/src/i18n/resources.{approval,settings}.ts`: copy.
- `prd.md` §5, `docs/adr/0041-tool-consequence-policy.md`, `CHANGELOG.md`.

## Task 1: Record the measurement and the decision

- [ ] Add to `prd.md` §5 a paragraph "A person's `always` reaches runs without a person (2026-11-29)":
      the three ledger rows of the spec, the two rules, what is not shown.
- [ ] Add to ADR 0041 an amendment section dated 2026-11-29 with the two rules.
- [ ] Commit spec, plan, `prd.md`, ADR.

## Task 2: The gate

**Interfaces:** Produces `tools.Spec.Precautionary bool` and
`precautionaryRisk(policy bridgePolicy, t *sdkmcp.Tool) bool`.

- [ ] Test `TestPrecautionaryRisk` (`mcptools`): true for `{DestructiveHint:false, IdempotentHint:false,
      OpenWorldHint:true|nil}`; false for nil annotations, nil hint, hint true, idempotent, closed world,
      read-only, and a `recipe:calendar` policy.
- [ ] Test that `specFromToolDefWithPolicy` and the reconnect refresh both set the field.
- [ ] Tests (`gateway/review_headless_test.go`), no responder unless said:
      `always` grant → Allow, scope `always`, one reservation;
      no grant → Deny `no_approver`;
      session grant only → Deny;
      no identity on ctx with a grant → Deny;
      grant store error → Deny;
      precautionary → Allow, one reservation, no operator, tier destructive;
      precautionary or grant under `ask` → Deny;
      `server_production` with grant and precautionary → Deny;
      sync worker, precautionary → Allow;
      person present, precautionary → `Review.Needed`.
- [ ] Run them, see them fail.
- [ ] Implement. `gatedNeed` order: production refuses; under `responderPresent` read the accept, then
      the session grant; read the `always` grant unless `ask`; then `personPresent` → `needApproval`,
      `Precautionary` without `ask` → `needNone`, else `needNoApprover`.
- [ ] Remove `TestHeadlessWithAnAlwaysGrantStaysDenied`; update the WR-01 comment in `review.go` and the
      stale "GateRecommended" comments in `cron/handlers/handler.go` and `cmd/aura/serve_dispatch.go`.
- [ ] Test (`cron/handlers`): a job whose identity holds the `always` grant runs the gated call.
- [ ] `go test -race ./internal/gateway/ ./internal/agent/mcptools/ ./internal/cron/handlers/` passes. Commit.

## Task 3: The copy

- [ ] Update the expected strings in `telegram/hitl_scope_test.go` and `hitl_tool_approval_test.go`, add a
      label assertion in `gateway/scope_test.go`; run, see them fail.
- [ ] Change the labels in `scope.go`, `hitl.go`, `resources.approval.ts`; add to the standing-approvals
      `body` (en, it): "This includes scheduled tasks and workers running without you." /
      "Vale anche per i task programmati e per i worker che girano senza di te."
- [ ] Go tests of `gateway` and `telegram`, vitest for the approval and panel specs pass.
- [ ] CHANGELOG entry under Unreleased. Commit.
- [ ] Rebuild the cockpit bundle from `D:\Aura\web` (uppercase drive) and commit it on its own.

## After the tasks

One fresh reviewer reads the diff. Push and the VM run (spec acceptance 7) need the operator's word.
