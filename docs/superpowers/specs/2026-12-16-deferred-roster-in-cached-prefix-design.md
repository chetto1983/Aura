# The deferred-tool roster moves into the cached prefix

Operator, 2026-12-16: "sì, fai B mentre aggiorno il VM".

## Why

Measured on the lab VM on 2026-12-16, from the `agent llm call end` log lines of the 38
EnterpriseRAG-Bench questions (claude-sonnet-5-5, Anthropic route): 319 calls, 25.94M prompt
tokens, 21.11M of them read from the cache, 4.83M paid at full price. 0.92M of those 4.83M
(19%) was the same 3,479-token tail paid again on every call after the first. That tail is the
`<deferred_tools>` block: the rubric and the names of 314 deferred tools (mail 65, crm 39,
browser 32, built-in 30, deckcraft 23, gridcraft 21, photocraft 20, pdfcraft 17,
broker-analysis 15, whatsapp 15, wordcraft 15, memory 13, filmcraft 9). The prompt builder
appends it to a copy of the history each round and drops it the next, so it always sits after
the last cache breakpoint.

Where it is today was decided on 2026-08-03: the roster had been in `tool_search`'s
description, at token ~0 of a 5.8k-token prefix, and a live turn called `shell_exec` without
loading it. Since then the dispatch gate answers such a call with the tool's schema and loads
it (`tools.NotLoadedRefusal`), so the cost of a miss is one round trip, not a failure.
Baseline on the VM, 2,064 tool results from 2026-10-12 to 2026-12-16: 4 such refusals, all on
`mail__` tools.

What this does not prove: that the model calls unloaded tools as rarely with the names further
from the decision. The VM run after the change measures that.

## Goals

- The roster is paid once per conversation at cache-write price, then read from the cache.
- The rule that tells the model to load before calling stays adjacent to the decision.
- Nothing about which tools are callable changes.

Non-goals: a size budget for the roster (3.5k tokens today, under the 4,000 Hermes allows);
the promoted-tool churn in the tools array; the budget and grounding lines of the tail.

Anti-goal: more unloaded calls than the baseline rate.

## LibreChat / Hermes

Read 2026-12-16: Hermes `NousResearch/hermes-agent` at fe8f6d84f0, LibreChat's agents SDK
`danny-avila/agents` main.

- **Hermes** puts the deferred roster in `tool_search`'s description, sorted and byte-stable,
  within min(4,000 tokens, 5% of the context), degrading from full entries to names to
  collapsed servers to groups (`tools/deferral.py:536-566`).
- **LibreChat** lists deferred tools as `server: tool1, tool2(…)` in the `tool_search`
  description (`src/tools/ToolSearch.ts:1106`) and keeps its volatile per-turn tail out of the
  cache.

Aura takes the place both use: the description of `tool_search`, which ships in the cached tools
prefix. It keeps its own short rule in the tail, because the 2026-08-03 miss was about distance.

## Approaches

1. **Chosen:** the full roster of deferred tools, loaded or not, in `tool_search`'s
   definition; a short rule in the tail. Stable for the life of a conversation unless an MCP
   server is mounted or removed.
2. The roster in the tail, but persisted in the history once per turn: cached after the first
   round, but it grows the history by 3.5k tokens a message.
3. Keep it as it is: 19% of the full-price input.

## Design

- `Registry.RenderToolDefs` appends the roster of every deferred tool to the definition named
  `tool_search`, after a fixed header. The roster is not filtered by the loaded set, so it does
  not change as tools load. The registry renders it from the specs it already holds, so
  `tool_search`'s `Spec()` stays a constant and nothing recurses.
- The tail's `<deferred_tools>` block keeps the rule and drops the names: the tools listed in
  `tool_search`'s description are deferred, calling one directly is refused, load them with
  `select:` in one call. It is shown while the registry holds any deferred tool.
- `tool_search`'s description and its no-match reply point at the list in the description
  instead of `<deferred_tools>`.

## Acceptance

- Unit: `tool_search`'s rendered definition carries every deferred tool, loaded or not, and
  the same bytes with any loaded set; the tail block carries the rule and no tool name; no
  tail block when there is no deferred tool.
- VM: rerun the ERB questions (with A, same run): the tail per call drops from ~3,479 tokens to
  under 200; unloaded-call refusals per tool result no higher than the baseline (4 in 2,064).
