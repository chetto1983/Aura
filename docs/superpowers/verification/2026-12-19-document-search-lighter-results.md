# Document search fits 12,000 characters — lab VM, 2026-12-19

Plan: `docs/superpowers/plans/2026-12-19-document-search-lighter-results.md`, Task 1.
Spec: `docs/superpowers/specs/2026-12-19-document-search-lighter-results-design.md`.
PRD: prd.md §11, 2026-12-19.

## Tree and stack

- **Images:**
  - 0209 and 0489 ran on `aura:lab-9f679d91d`;
  - 0121 ran on `aura:lab-1803d3301`, which is `9f679d91d` plus peers' commits that do not touch `document_search`.
- **Deploy:** `bash scripts/lab_vm_deploy.sh aura`. The push of `1803d3301` happened before the 0121 run, with the operator's leave.
- **The VM booted on ghcr `aura:edge` (migration 177) against a database at 179.** After every boot, `aura.service` (`Restart=on-failure`, every 30 s) ran `docker compose up` without the lab overlay. That recreated aura on edge, which killed the first lab deploy at 12:49 UTC.
  - Each deploy was therefore preceded by `systemctl stop aura.service`. Per systemd, ExecStop is not run when ExecStart failed, and the stack stayed up.
  - The loop ends once the edge image built from `1803d3301` is on the VM.
- **Model:** `claude-sonnet-5-5`, effort "Auto", through the cockpit's Anthropic route.

## Method

- **The questions:** qst_0209, qst_0489 and qst_0121 of EnterpriseRAG-Bench (the same three as 2026-12-18). Each was typed into a new cockpit chat with Claude in Chrome.
- **Read from the screen:** the answer, the context and the cost (cockpit footer).
- **Read from the VM's `aura.conversation_turns`:** tool calls by name, and every `document_search` result's length with the retained-output footer cut off. For a result over 12,000 characters, the number of documents kept and omitted.
- **The comparison:** the 2026-12-18 runs, on `943d6df42` and `c26f70b87` for 0489, `98ec87c3e` for 0209, and the ERB grading view of 2026-12-18 for 0121. Their 52 `document_search` results had a median of 26,088 characters and a maximum of 29,703.

## Measured

| Question | Answer vs gold | `document_search` calls | Other tool calls | Largest result | Context | Cost |
|---|---|---|---|---|---|---|
| 0209 | right: "< 250 ms at 50 concurrent small sessions", Banyan Loop AI | 11 | 8 `document_open`, 3 `shell_exec` | 12,976 (1 kept, 4 omitted) | 82.5k | $0.25 |
| 0489 | rightly "not found" | 24 | 5 `document_open`, 2 `shell_exec` | 11,573 | 129.5k | $0.46 |
| 0121 | hedged: no due date found, five candidate customers listed, gold 2026-12-08 missed | 11 | 9 `document_open`, 8 `shell_exec`, 6 `search_files`, 1 `read_file` | 13,060 (1 kept, 9 omitted) | 70.7k | $0.19 |

Against 2026-12-18:

| Question | 2026-12-18 | 2026-12-19 |
|---|---|---|
| 0209 | right, 7 searches (`98ec87c3e`); context and cost not recorded | right, 11 searches, 82.5k, $0.25 |
| 0489 | rightly not found, ~15 searches + 1 shell grep, 226k, $0.79 (`943d6df42`); ~29 searches, 317k, $1.18 (`c26f70b87`) | rightly not found, 24 searches, 129.5k, $0.46 |
| 0121 | hedged, 24 tool calls, 141 s | hedged, 35 tool calls, 70.7k, $0.19 |

**Result sizes.** The 46 `document_search` results of the three counted runs reach at most 13,060 characters. Two are over 12,000 (12,976 and 13,060), and so is one in the 0121 run the restart cut (12,032). Each keeps one document whose own JSON is 11,337 to 11,922 characters and names the rest in `omitted_documents`. The document alone is under the cap; with the result's other fields it goes over. The fit never drops the last document (it stops at one), so such a result stays whole as the spec requires. Every result with two or more documents kept is at or under 12,000.

**0489, the question that motivated the cap.** Its context went from 226k to 129.5k and its cost from $0.79 to $0.46. The model ran more searches (24 against about 15), but each costs less than half.

## Runs that do not count

- **0121, first try** (`01a28e64`, `lab-9f679d91d`):
  - It was cut at 19 searches by the Windows host's restart, which restarted the VM.
  - No answer was given.
  - Its 12,032 result is counted above.
- **0121, second try** (`01a28e73`, `lab-1803d3301`):
  - At 13:19:00 the Anthropic request opened no stream within the 2-minute limit (`stream_open_deadline`).
  - The runner ended the turn at 13:21:01 with "Il modello non ha risposto in tempo".
  - The operator's "quindi?" re-ran the turn, and the answer in the table came from it at 13:22:00.
  - The table's context and cost are the whole chat's, both rounds included.
- **0121, third try** (`01a28e77`): the operator stopped it once the second try's answer had arrived.
- **0209, first try** (`01a28e5d`): it died at the first tool result. At 12:54 an `apt upgrade` run from the VM's console restarted Docker, and Postgres with it (SQLSTATE 57P01).

## What this does not prove

- **One sample per question.** The model's path varies from run to run: 0209 took 7 searches on 2026-12-18 and 11 here. A different run could go either way.
- **Three questions, one library, one model.** Nothing here measures a question whose answer sits in the third or fourth document. Such a document is now only named, and the model has to search again to read it. The spec accepts that cost; these runs did not test it.
- **0121's hedge is not a new regression.** It hedged on 2026-12-18 too, and the gold date stayed out of reach in both runs. Whether the cap helps or hurts that kind of question is open.
- **No worker was used** in any run (`swarm_spawn` was never called). The cap lowers the context per search; it does nothing to make the model delegate. That is the next proposal: a nudge after about four searches.
- **The docs MCP** (`cmd/aura/docs_mcp.go`) gets the same cap. It was not exercised here.
