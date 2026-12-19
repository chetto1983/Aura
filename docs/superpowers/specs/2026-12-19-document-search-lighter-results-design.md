# document_search: lighter results, so a long search fits the conversation

Operator, 2026-12-18: "sì, scrivi la spec" (after the delegation runs below); 2026-12-19:
"sì, vai con il limite a 12.000 e scrivi il piano" — approach 1, 12,000 characters.

## Why

The goal of 2026-12-18 was to send long library research to a worker, as Claude Code does, so
the passages stay out of the conversation. Three attempts on the lab VM, each live through the
cockpit chat, did not move the model (claude-sonnet-5-5, Anthropic route):

| Build | What changed | qst_0489 searches | Context used | Cost | Worker |
|---|---|---|---|---|---|
| `aa57671d9` | tool descriptions say "delegate long research" | 31 | n/a (run on the API path) | n/a | no |
| `c26f70b87` | system prompt says it too | ~29 | 317k of 400k | $1.18 | no |
| `943d6df42` | `swarm_spawn` always loaded | ~15 + 1 shell grep | 226k of 400k | $0.79 | no |

The model does not know at the first search that the question will take fifteen; by the time it
does, it keeps going. What fills the window is each search's size, worker or not.

**Measured, 2026-12-19,** on the 52 `document_search` results of the three 2026-12-18
conversations (`01a288e1…`, `01a288eb…`, `01a288ff…`), read from `aura.conversation_turns` on
the VM, after the 2026-12-16 changes (five documents, no repeated text, fit to the cap):

- **A result is 26,088 characters at the median** (p90 29,391, max 29,703): it sits just under
  the 30,000-character preview cap because the fit-to-cap drops documents until it does
  (2.6 documents omitted a search on average, 4.6 kept).
- **Passage text is 75% of it.** A passage is 3,600 characters at the median, p90 6,950, max
  7,745 (one chunk, up to 2,048 tokens). Per-document metadata is 19% (the `card` of the 33 of
  240 documents with no passage is the biggest part, 43k of 223k), the top-level fields 5%,
  neighbours 1%.
- Fifteen searches at 26k characters are ~100k tokens of tool output; with the reasoning and
  the re-sent prefix that is the 226k measured.

What this does not prove: anything about answer quality at a smaller size, nor about questions
other than the ERB set, whose documents are mostly one passage each.

Raw data: `D:/tmp/vmq/ds_raw.txt` (outside the repo).

## Goals

- A search result small enough that fifteen of them leave most of the window free.
- The model always knows what it did not see, and can read it with one more call.
- No answer that was right on the 2026-12-18 runs is wrong after.

Non-goals: ranking, chunk size, the store, the HTTP document API.

Anti-goal: a passage cut so that the sentence holding the answer is not in it.

## LibreChat / Hermes

Read on 2026-12-16 for the result-size spec (`2026-12-16-document-search-result-size-design.md`,
LibreChat `b3701195`, Hermes `fe8f6d84f0`); nothing in that reading changes here. LibreChat's
`file_search` returns the top 10 full chunks and truncates the whole result once at a cap derived
from the window. Hermes shows a window around the matched terms and spills the rest to a file.
Claude Code's own search tools return file names and short line matches, and the model reads a
file when a match looks right.

## Approaches

1. **A smaller cap for `document_search` only** (for example 12,000 characters instead of
   30,000). The fit-to-cap already drops whole documents from the bottom and lists them in
   `omitted_documents` with title and score; a smaller cap keeps about the top 2-3. One constant
   and its test. On 2026-12-16 the gold document, when found, was at rank 1 (26 questions) or 2
   (5). Risk: a question whose answer is at rank 3-5 takes one more call.
2. **A window per passage** of ~1,500 characters around the best-matching part, with the
   passage's full span in its `citation_token` so `document_open` or a `neighbours` search
   reads the rest. About -60% per search. Risk: the dense leg finds a passage by meaning, so the
   window must be chosen by meaning too, not by the query's words (the anti-goal); that is new
   code in the retrieval path and its own measurement.
3. **Names first, passages on request**: a search returns titles, scores and one short excerpt
   each (Claude Code's grep shape); passages come from a second call with `document_ids`. The
   smallest results, but every answer costs at least two calls, and the description and its
   tests change throughout.

**Recommended: 1.** It reuses the fit-to-cap that is already live, changes one number, and
keeps exactly what the model reads today for the top documents. If the reruns show answers
lost at rank 3-5, approach 2 is the next step, measured on its own.

## Design (approach 1)

- `document_search` fits its result to its own cap, `documentSearchCap`, instead of the
  tool-call preview cap, whichever is smaller. The value comes from the reruns below; 12,000 is
  the starting point.
- The description's sentence on `omitted_documents` stays: the same query with `document_ids`
  set to those ids reads them.
- A listing is untouched: it pages with `next_offset`.

## Acceptance

- Unit: a result over the search cap drops documents from the bottom into `omitted_documents`;
  one under it is untouched; a single document over it is left for the preview cap, as today.
- VM, through the cockpit chat with Claude in Chrome, one question at a time: qst_0209,
  qst_0489, qst_0121. Pass: each answer right or rightly "not found", as on 2026-12-18
  (0209 and 0489 were); context used and cost a question below the 2026-12-18 runs.
- Cost: about $0.50-1 a question, asked for before the run.

## Left to the builder

Where the constant lives, and whether it is a knob (`AURA_DOCUMENT_SEARCH_RESULT_CHARS`) or a
constant; a knob only if the reruns show the right value differs by deployment.
