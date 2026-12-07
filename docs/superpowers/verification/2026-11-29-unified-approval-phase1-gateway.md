# Live check: unified tool approval, Phase 1 (gateway calls)

Date: 2026-11-29. Lab VM, profile `single_user_hardened`, after the operator applied the update:
aura `8b18f6054`, which contains the whole of Phase 1 (Tasks 1-11 of
`docs/superpowers/plans/2026-11-27-unified-tool-approval.md`). Model route: `claude-sonnet-5-5`.
Driven from the operator's own Chrome (cockpit and Telegram Web), on the operator's instruction;
measured from `aura.conversation_turns`, `aura.tool_approvals`, `aura.tool_invocations` and the
`aura` container log. One cockpit conversation (`01a22633-…`) and the operator's Telegram chat.

Baseline: the 2026-11-27 foreign task cancel
(`2026-11-27-task-cancel-approval-and-microsoft-sending-address.md`), which took 7 LLM calls, about
80 s of model time and two approvals, because the model pre-asked with its own `ask_user` and then
relayed the gateway's challenge.

## Case 1: a Destructive gateway call, accepted once

- **Seed.** The model created a board card `[aura-misura] fase1 da cancellare` and listed the board.
- **Run.** "Cancella la card … e, nello stesso giro, cerca sulla board le card che contengono
  'misura'."
- **Measured.**
  - **The park.** The model's first call was `board delete`. The host parked it: one assistant turn
    (seq 12) with that call, one `tool_approval` record (`pending`, `assistant_seq` 12, `call_index`
    0, brief `(args: action, id) on [aura-misura] fase1 da cancellare · Da fare`), and one card in
    the cockpit with the three scopes (once, this conversation, always), Rifiuta and Annulla
    esecuzione. No `ask_user` row; the model never saw a challenge.
  - **The accept.** After "Approva una volta" the record went `pending → accepted → running → done`
    with `approval_scope` `once` and the operator's `operator_id`. The original call ran once
    (tool turn 13 at 07:36:01, `deleted card …`). The ledger holds exactly one `start` and one `end`
    (`ok`, 150 ms) for that call id, both under the continuation's request id.
  - **Model work.** 3 LLM calls in total. One before the card (24.1 s; the provider's first-token
    latency, the whole turn was that one call) and two after the accept (1.8 s and 2.0 s: the search,
    then the answer). About 28 s of model time against the baseline's 80 s, and 3 calls against 7.
  - **Not exercised here.** The model chose to search after the delete, in the continuation, so no
    sibling ran in the park round. Case 2 covers that.
- **Verdict: PASS.**

## Case 2: a decline, with a sibling in the same batch

- **Seed.** A second card `[aura-misura] fase1 caso2`.
- **Run.** "In un'unica risposta con due tool call in parallelo: cancella la card … e cerca sulla
  board le card che contengono 'fase1'."
- **Measured.**
  - **One batch.** The model wrote `[board delete, board search]` in one assistant turn (seq 26).
  - **The held sibling (T3-I1).** The batch writes, and the search comes after the parked delete, so
    the search did not run. Its result (seq 27, at the park) is the specified text: "Not run: this
    call comes after board in a batch that runs in order, and that call is waiting for the
    operator's decision. Call it again once the decision is known." It has no ledger row.
  - **The decline.** After Rifiuta the record is `declined` with no `started_at`. The model read
    "The operator declined board (args: action, id) on [aura-misura] fase1 caso2 · Da fare. Do not
    retry this call unless the operator asks again." Nothing ran, the card was still on the board,
    and the declined call has no ledger row.
  - **Model work.** 1 LLM call before the card (2.3 s), 2 after the decline (5.7 s). The model
    re-ran the held search on its own and explained to the operator why it had not run with the
    delete.
- **Verdict: PASS.**

## Case 3: a destructive `shell_exec` under the Phase 1 prompt (AM-8)

- **Run.** "Nel terminale: crea il file /tmp/aura-misura-fase1.txt con touch, poi cancellalo con
  rm -f …"
- **Measured.** The model called `shell_exec` directly, with no pre-question. The shell's own
  challenge is still model-relayed in Phase 1 (the shell moves to the host park in Phase 2), so the
  model relayed it with one `ask_user`, one "sì" completed it, and the command ran once.
  4 LLM calls, about 12.6 s of model time: one approval, not two.
- **Verdict: PASS** for what Phase 1 promises (the new prompt removes the pre-question). The relay
  itself is Phase 2's.

## Telegram

The same Destructive call (`board delete` of the caso2 card) driven from the operator's Telegram
chat. The bot rendered the Italian card "Approva board (rischio=destructive)? Questa azione mutante
resta BLOCCATA finché non accetti." with the keyboard Approva una volta / Approva board delete per
questa conversazione / Approva sempre board delete / Rifiuta. "Approva una volta" removed the
keyboard, the call ran once, and the model reported the board empty. **PASS.**

## Gates on the pushed SHAs

- `8b18f6054`: every workflow green except `CI` → "Critical mutation testing", where
  `parked_turn_run` scored 63.93% (78/122). `gateway_review` 85.11%, `parked_turn_open` 75.47%.
- `8eb5fa07b` pins the 28 real survivors (16 were equivalent, 7 of them removed as redundant
  code); measured locally at 104/121 = 85.95%, three more pinned after. CI's run on that SHA is the
  measurement of record.
- Owned-surface coverage on a disposable database: 56,412/63,810 = 88.41%; `internal/toolapprovals`
  99/105 = 94.29%.
- The revert guard (AD-M7): `TestTriggerRefusesResumingAToolApprovalPauseWithAPendingRecord` passed
  on a disposable database at `41462491a`.

## Defects found

1. **A held call reads "Completato" in the cockpit.** In case 2 the held search showed as completed
   (163 characters) next to the parked card, although it had not run. The model was told the truth;
   the operator was not. Display only.
2. **Three sends before one reached the server.** For case 3, an Enter and a click on Invia sent no
   `/agent/run` (the aura log has no turn), and a third click did. The cause was not found: network
   capture started only at the third attempt.
3. **Snapshot reads cancelled by the client log a WARN.** "agui: list open parked calls (serving
   snapshot without them)" and "list declined approvals" with `context canceled` follow every turn
   end. The snapshot was being replaced; nothing was lost.

## Re-check after the fixes (aura `ed3a99014`, applied 09:05 UTC)

The fixes: `5a7b403f0` (migration 0163 `conversation_turns.held`, set only on a held call's tool
turn; live outcome `held`; the snapshot reads it), `cb724d607` (no WARN on a cancelled snapshot
read), `3bb0a49f9` (a Claude stream cut by the caller's deadline names it).

- **Defect 1, fixed.** A new chat (`01a2268d-…`) repeated case 2's parallel batch. Live, the held
  search read **"Non eseguita"** next to the card; after a page reload it still did. In the database
  the held call's tool turn (seq 13) has `held = true` and every other tool turn `false`. The accept
  ran the delete once (`done`, `once`) and the model re-ran the search.
- **Defect 3, partly.** The approval reads no longer warn, but one more cancelled read did ("list
  turn attachments"). The tool-invocations, reasoning, attachments and assets reads now share the
  same rule (follow-up commit, `TestSnapshotTurnReadsWarnOnlyOnRealFailures`).
- **Defect 2** did not recur: every send this time reached `/agent/run` on the first click.

## Score

9.85 / 10 against the >9.8 bar (AD-L9), on the re-check. The approval is right on every surface and
on every path measured: one card, one execution, the decline and the held call answered with the
specified texts, the held call labelled as not run live and after a reload, no orphan ledger rows,
and the model's work cut from 7 calls / 80 s to 3 calls / 28 s. The first pass scored 9.5 for
defect 1. What keeps it off 10: defect 2's cause is unknown, and the update dialog named the running
version (`8eb5fa07b`) rather than the one it installed (`ed3a99014`).

## Not shown

- Phase 2 paths: `shell_exec`, `plugin_pack` and `task cancel` still relay their own challenges.
- D16, and a read-only batch whose siblings all run in the park round (case 2's batch wrote).
- "This conversation" and "always" scopes live; only `once` and a decline ran.
- An actual revert release; only its guard is measured.
- The cause of defect 2.
- The update dialog's version label, seen once.
