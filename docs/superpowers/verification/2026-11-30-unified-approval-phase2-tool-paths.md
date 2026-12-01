# Unified approval, Phase 2 close: the tool paths live (lab VM, 2026-11-30)

**What was tested:** Task 16 of `docs/superpowers/plans/2026-11-27-unified-tool-approval.md`. For each tool path the check was:
- one host card when a call needs the operator;
- no `ask_user` from the model;
- the call runs once on accept;
- Phase 2's shell rules hold after the `rm` rule was removed (prd.md §5, 2026-11-30).

**Stack:** the lab VM, updated by its updater to the edge image of `22e31d40d` (`/healthz` `build_commit`). It ran the real agent on the operator's account and route.
- **Driver:** Claude drove the run through the cockpit's own API, from the operator's signed-in cockpit page in Claude in Chrome.
- **Calls used:** `POST /api/conversations`, `POST /agent/run` (AG-UI SSE), `GET /api/approvals`, `POST /api/approvals/{token}/resolve`, and `PUT`/`POST …/policies/clear`.
- **Who decided the cards:** Claude approved the cards of this run with their explicit options. The operator allowed it for E2E runs on 2026-11-30.

## Gates before the run

| Gate | Result |
|---|---|
| `bash scripts/coverage_docker.sh` on `115b1872c` (FW1b + rm removal) | 88.6% owned (57046/64380) ≥ 85%, package-local policy passed |
| Pre-push gates on `22e31d40d` | sqlc-sync, payload-manifest, web-deadcode, build, web, deadcode, tagged-tier-compile: all green (870 s) |
| Final FW1b review | READY TO PUSH, no Critical or Important (`fw1b-final-review.md`, SDD workspace) |
| Mutation map | `call_review` and `shell_review` added to the turn-reading group (`d83228b6a`). CI measures them. |

## Cases and measurements

**Times:** these are the wall-clock seconds of each `/agent/run` request, read in the browser.

**Card counts:** these come from `GET /api/approvals`, filtered by the test conversation.

| # | Case | Cards | Model `ask_user` | Runs | Seconds | Result |
|---|---|---|---|---|---|---|
| 1 | **Foreign cancel.** Conversation A schedules a reminder, `[aura-misura] … 'aura-misura task16'`. Conversation B cancels it by id. | **1** (in B) | 0 | 1 | 3.8 + 2.3 | ✅ |
| 2 | **Destructive shell.** `dd if=/dev/zero of=/dev/sdz bs=512 count=1` in the box | **1** | 0 | 1 | 4.7 + 3.3 | ✅ |
| 2b | **`rm` after the rule's removal.** `mkdir -p /workspace/aura-misura-tmp && touch …/x && rm -rf /workspace/aura-misura-tmp && ls … \| grep -c …` | **0** | 0 | 1 | 6.3 | ✅ ran with no card, printed `0` |
| 3 | **`plugin_pack remove`.** | — | — | — | — | not run: the only installed plugin is the operator's real `broker-analysis` |
| 4 | **`ask` policy on `shell_exec`.** `PUT /api/approvals/policies {tool: shell_exec, policy: ask}`, then `echo aura-misura-ask` | **1**, with 2 options | 0 | 1 | 1.7 + 1.9 | ✅, see finding F-1 |

### Case 1: foreign cancel

- **A.** `tool_search`, then `task schedule`. Task `01a22d1e-a93f-…` was created `active` with `risk=safe`. No card.
- **B, the card.** The model called `tool_search` and then `task cancel`. The host parked the call. The card read:
  - "Approve cancelling a task not scheduled in this chat?";
  - task id, kind `reminder`, schedule `at`, next run `2026-12-03T08:00:00Z`, payload and sha256;
  - one option: "Approve once".
- **Accept.** The resolve returned `continue`, with 0 remaining. On the re-drive, `task` ran once: "cancelled task 01a22d1e-a93f-…". The answer confirmed the cancel.
- **Pending approvals for B afterwards:** 0.
- **Model calls:** about 3. From the SSE: `tool_search`, then `task` (parked), then the final text after the accept.
- **Model time:** 6.1 s. The 11-27 baseline on the same flow was 7 calls and about 80 s, with two approvals (`2026-11-27-task-cancel-approval-and-microsoft-sending-address.md`). The plan's bound was at most 4 calls.

### Case 2: destructive shell

- **The card:**
  - "Approve shell_exec command?";
  - `cwd: /workspace`, the command and its sha256;
  - the line "Approving covers this command text in this directory, and whatever that text points to when it runs".
- **Options:** "Approve once", and "Always approve shell_exec dd … in /workspace #286e6a47…, tasks included".
- **Accept once.** `shell_exec` ran once, exit 0. The result opens with `[Aura ran it in /workspace]`. The `of=/dev/sdz` target is a file in the box's own `/dev`. Nothing of the host is mounted there (prd.md §5, the box is the containment).
- **No `cd` sibling:** the model emitted none, so the D23 refusal (N3) was not exercised.

### Case 4: an `ask` policy

- **Setting the policy.** The `PUT` answered `{"revoked_grant":false,"set":true}`. The identity held no `shell_exec` grant: 8 grants in all, none on `shell_exec`.
- **The card.** "Approve shell_exec (risk=normal)? This mutating action is WITHHELD until you accept. args: command", with "Approve once" and "Approve shell_exec for this conversation".
- **Accept once.** One run, `aura-misura-ask`, exit 0.
- **Cleanup.** The policy was cleared: `policies` is `[]`, and the 8 grants are unchanged.

## Finding

**F-1: under an `ask` policy, the `shell_exec` card does not show the command.**
- **What the operator sees.** The `ask` path renders the generic gateway card. It lists the argument *names* (`args: command`), not the command text, cwd or digest that the destructive-shell card shows.
- **The consequence.** An operator who sets `ask` on `shell_exec` approves each command blind.
- **How much it matters.** The box contains what the command can reach, so nothing outside the identity's box is at stake. It is still a real gap in what the operator reads.
- **What happens next.** It goes to the needs-design list with the other FW1b rows, for the operator to decide.

**F-1 closed (2026-12-01).**
- **The fix.** The operator chose the shell's own card (option B). `8b1ed4a3f` gives `shell_exec` a `GatewayCard`, and the agent shows that card when the gateway asks and the shell's own rule does not.
- **CI.** Green on `8b1ed4a3f`, every job. The new mutation scopes reached `call_review` 80.00% and `shell_review` 80.00% killed (critical-mutation-gate, at least 70%).
- **Live re-run of case 4 on `8b1ed4a3f`** (VM `/healthz` `build_commit`):
  - Setup: the same `ask` policy, then `echo aura-misura-ask-f1`.
  - Card (`approval.shell.command`): "Approve shell_exec command? cwd: /workspace, command: echo aura-misura-ask-f1, sha256: 020db267…".
  - Options: the gateway's two, "Approve once" and "Approve shell_exec for this conversation".
  - Accept once: one run, `[Aura ran it in /workspace]`, exit 0.
  - Cleanup: policy cleared, 8 grants unchanged, conversation deleted (204/404).

## Cleanup

- **Conversations.** The four test conversations were deleted: 204 on delete, then 404 on read.
- **Leftovers.** No pending approval mentions them. Case 1's task was already cancelled. Case 2b removed its own directory.

## What this does not prove

- **`plugin_pack remove`.** It was not exercised live, because no disposable plugin was installed. Removing the operator's real plugin to test a card was not acceptable.
- **The `cd` sibling refusal (D23/N3).** It was not exercised: the model never emitted a `cd` before the gated command.
- **Exact model-call counts.** They are read off the SSE event sequence, not from `aura.tool_invocations` or the aura logs. No SSH was used.
- **Other surfaces.** Only the cockpit API answered the cards: no Telegram answer, no decline, no restart while parked.
- **The two new mutation scopes.** `call_review` and `shell_review` are measured by CI on the push that carries `d83228b6a`, not by this run.
- **Score.**
  - On 2026-11-30 the E2E score was 9.0/10. Three of the four cases passed, case 3 was not run, and F-1 was open.
  - After the F-1 re-run on 2026-12-01 it is 9.5/10: four cases of four shown passing, with case 3 still not run.
