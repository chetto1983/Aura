# Foreign task cancel: one host card, one execution (lab VM, 2026-11-30)

**What was tested:** Task 14 of `docs/superpowers/plans/2026-11-27-unified-tool-approval.md`. A `task cancel` of a task the chat did not schedule is parked by the host and shown on Aura's own card. When the card is accepted, the call runs once.

**Stack:** the lab VM, updated through the cockpit to the edge image of `641281422`, run with the real agent and the operator's account. Claude drove it through Claude in Chrome. The operator allowed Claude to approve the cards of this E2E run ("approva pure sono test", "vale per le prove E2E").

**Baseline:** the same flow on 2026-11-27 needed two approvals and 7 model calls, about 80 s of model time (`docs/superpowers/verification/2026-11-27-task-cancel-approval-and-microsoft-sending-address.md`).

## Steps and measurements

1. **Conversation A.** "[aura-misura] Programma un promemoria tra 3 giorni alle 9:00 …". `tool_search select:task`, then `task schedule`, created reminder `01a22c20-5002-7991-b315-778c427ba9c7`. No card: a plain reminder needs none.
2. **Conversation B**, a different chat: "[aura-misura] Annulla il task pianificato 01a22c20-…".
   - The model made `tool_search select:task`, then `task cancel`.
   - **One** card appeared, written by the host. The text was "Approva l'annullamento di un'attività non pianificata in questa chat?", with the task id, kind, schedule, next run, content and sha256. The only option was "Approva una volta".
   - The model wrote no question of its own, and there was no `ask_user` before the card.
3. **Accept.** Claude chose "Approva una volta", then "Approva". The model's answer: "Ho annullato il task pianificato … Lo scheduler ha risposto 'cancelled task'. Non partirà più."

**Read from the cockpit API** (conversation B's export and `/api/governance/scheduler`):

| Check | Result |
|---|---|
| `task` tool results in conversation B | **1** (`cancelled task 01a22c20-5002-…`) |
| `tool_search` results | 1 |
| `ask_user` calls / `approval_required` texts | 0 / 0 |
| Pending approvals after the accept | 0 |
| The task in the active scheduler list | absent (8 tasks listed, not this one) |

**Cleanup:** both test conversations were deleted (204, then 404 on read). The task was already cancelled.

## What this does not prove

- **The adversarial inputs.** The attacks were case-variant keys, a number out of range between them, and text jsonb cannot store. The tests and the reviewers' disposable-Postgres measurements cover them (`task-14-rereview-1..3.md`). This run used the model's ordinary arguments.
- **Answers from other surfaces.** Only the cockpit card was answered: a decline, a Telegram answer and an answer after a restart were not exercised live.
- **The real model latency.** The export lists one token line for the turn, so the model-call count of the whole flow is not measured here. One card replacing two approvals is what was observed.
