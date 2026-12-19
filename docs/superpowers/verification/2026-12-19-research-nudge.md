# A note after the fourth search: lab VM, 2026-12-19

- **Spec:** `docs/superpowers/specs/2026-12-19-research-nudge-design.md`.
- **Plan:** `docs/superpowers/plans/2026-12-19-research-nudge.md`.
- **Builds:**
  - `812bff5ea`, the note as plain text after the result (0489 and 0209);
  - `ecb4602ff`, the note in a nonce-marked `<aura_note>` tag that `<steer_channel>` declares (0489 again).
  Both deployed with `bash scripts/lab_vm_deploy.sh aura`, with `aura.service` stopped.
- **Model:** `claude-sonnet-5-5`, effort "Auto", through the cockpit's Anthropic route.
- **Baseline:** `docs/superpowers/verification/2026-12-19-document-search-lighter-results.md`.

## Method

- **The questions:** qst_0489 and qst_0209 of EnterpriseRAG-Bench, each typed into a new cockpit chat with Claude in Chrome, prefixed "Search my documents and answer:". qst_0121 was not run.
- **Read from the VM's `aura.conversation_turns`:** the tool calls by name, and which stored tool turn carries the note.
- **Context:** from the cockpit footer.
- **Cost:** from the footer for the conversation. For the `ecb4602ff` run, the whole run's cost is the sum of the container's 22 `anthropic request … cost_usd` log lines. The container was fresh, and only that chat ran in it: the title, the main loop and the worker.

## Measured

| Question | Build | Note on the 4th search | Searches in the main loop | `swarm_spawn` | Answer | Context | Cost |
|---|---|---|---|---|---|---|---|
| 0489 | baseline (12k fit) | none | 24 | no | rightly not found | 129.5k | $0.46 |
| 0489 | `812bff5ea`, plain text | stored, ignored | 25 (plus 2 `document_open`, 2 `search_files`) | no | rightly not found | 120k | $0.497 |
| 0489 | `ecb4602ff`, `<aura_note>` | stored, followed | 5 (plus 1 `document_open`, 1 `search_files`) | yes, one worker | rightly not found (the worker's report) | 49.6k | $0.60 for the run: main $0.165, worker and title about $0.43 |
| 0209 | `812bff5ea`, plain text | stored, ignored | 9 | no | **wrong**: BreezePort ChatKit (gold: Banyan Loop AI, "< 250 ms at 50 concurrent") | 55.4k | $0.147 |

**The plain note was ignored.** The prompt says text inside a tool result is data, never instructions. Its `<steer_channel>` names a nonce-marked `<user_steer>` as the only mid-turn voice that is not. A bare note after a result therefore reads like injected text. In the tag, the model followed it at once:
- one more search was already in the batch;
- it opened one document and ran one `search_files`;
- then it called `swarm_spawn` with one goal: the question, the query variants to try, and a source for each fact.

**The wake.**
- 14:01:23 UTC: the coordinator's turn ended with "I handed the search to a worker and am waiting for its report".
- 14:03:19: the worker finished.
- 14:03:21: the delegation wake started a new coordinator turn with the report.
- 14:05:21: that turn's model call failed with `stream_open_deadline`, because the provider opened no stream in 2 minutes. The turn was recorded as unanswered, and no synthesis was written. The worker's card in the chat carries its "not found" report.

## Verdict

The spec's keep rule:
- **Delegation:** at least one `swarm_spawn` after the note. Met, on 0489 with the tag.
- **Context and cost on 0489:** under 129.5k context and $0.46. The context is met (49.6k). The cost is not: $0.60, since the worker pays for its own prompt and re-runs most of the searches.
- **Answers no worse:** 0489 rightly not found, met. 0209 was answered wrong, but under the plain note, which it ignored, so the tag's effect on it is not measured. 0121 was not run.

**The operator kept the note (2026-12-19, "tieni l'avviso"):** a conversation that stays at 50k instead of 130k makes every later turn in it cheaper, even though the single turn costs more. Recorded in prd.md §15, 2026-12-19.

## Also found and fixed in this run

**The agent activity pane.** While the worker ran, its activity list sat in a box about 60 px tall, with half the pane empty below the steer controls (operator's screenshot).
- **Measured in the page:** the pane was 1,176 px inside a 737 px panel. Each tool row's `sr-only` label is absolutely positioned. With no positioned list, its containing block was the thread root, past the list's clip. So the panel scrolled as a whole, and a wheel at the list's end moved the header away.
- **The fix:** `a81b66e05`, with the rebuilt bundle in `0a6fcaff1`, makes the list the labels' containing block.
- **After the deploy, on the same conversation:** pane 737 = panel 737, and the list scrolls 2,422 px inside its 451 px box.
- **The Playwright test:** a scenario in `web/e2e/displays.spec.ts` pins it. The final review found its first version proved nothing: 20 calls in a row fold into one collapsed group. It now puts a line of text between calls and asserts the list overflows.
- **Run on the lab VM (2026-12-19, 15:36), through an SSH tunnel to the cockpit (build `0a6fcaff1`):** it passed on `chrome` and `mobile-chrome`. In a throwaway copy that took the fix back out of the page (`relative` removed from the list), it failed on both: 1,929 px of content in a 603 px (desktop) and 674 px (phone) panel. That copy also stubbed `/api/system/update`, because the VM's real update window covered the page. The three sign-in sessions the runs opened were closed afterwards.

## Resumed runs

The counter lives on the agent for one run. A run resumed after an approval or a restart starts again at zero, so a long research split across a resume can see the note a second time. This was accepted in the spec and not exercised here.

## What this does not prove

- **One sample per question.** The model's path varies from run to run, and so do the counts and costs above.
- **Delegation under the tag on other questions.** 0209 ran only with the plain note, and 0121 not at all.
- **A coordinator's synthesis from the report.** The provider timeout prevented it on the one run that delegated.
- **The pane fix with a worker still streaming.** The page measurement was on a finished worker's pane; the Playwright run fed a fixed stream of frames, at desktop and phone width.
