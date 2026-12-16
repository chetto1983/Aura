# document_search result size: five documents, no repeated text

Operator, 2026-12-16: "sì, vai con 5 documenti e niente doppioni".

## Why

Measured on the lab VM on 2026-12-16, 38 EnterpriseRAG-Bench questions asked to the real
agent (claude-sonnet-5-5, Anthropic route) over a 20,035-document library:

- **Where the money goes.** Over 319 model calls, new tool output was 69% of the input billed at full
  price (median 15.7k tokens a call). `document_search` was 3,257 KB of the 3,826 KB of tool output
  in those conversations, and `read_tool_output` paging its overflow 496 KB more.
- **Results overflow.** 112 of 130 `document_search` results passed the 30,000-character preview
  cap. The model saw a median of 4 of the 8 documents and paged the rest with `read_tool_output`,
  30,000 characters a page.
- **What the bytes are.** Passage text 63% (median 4,028 characters a passage, up to 8,215). The
  document `card` 19%: it restates the start of the file, which the passage of a short file already
  holds. Per-passage metadata 17%. Lists and fields 1%.
- **Where the right document was.** When the gold document appeared in a result, its best rank
  was 1 (26 questions) or 2 (5). It never appeared for the 4 questions with no answer in the
  library, nor for the 3 the agent got wrong or lost (qst_0121, qst_0209, qst_0285).
- **Two runs ended unanswered** when the conversation passed the 200k working window after
  20-24 searches (qst_0209, qst_0489). The window was raised to 400k on the VM the same day.

Raw data: `D:/tmp/vmq/erb_turns.json`, `erb_out.jsonl`, `erb_final.json` (outside the repo).

What this does not prove: that five documents are enough for the completeness questions
(they can pass `limit`), nor any effect on answer quality. The rerun below measures that.

## Goals

- A default search returns at most 5 documents, and fits under the preview cap in the common case.
- No text or field in the result that another field of the same result already carries.
- No information the model reads today is lost: what is dropped is repeated, not removed.

Non-goals: changing ranking, chunk size, the store (ArcadeDB keeps every field), the HTTP
document API, or the listing's default (a listing carries no passages).

Anti-goal: an answer that was right on the 2026-12-16 run and is wrong after the change.

## LibreChat / Hermes

Read 2026-12-16: Hermes `NousResearch/hermes-agent` at fe8f6d84f0, LibreChat at b3701195 and
its agents SDK `danny-avila/agents` main.

- **LibreChat `file_search`** (`packages/api/src/files/rag/search.ts:101-173`): `k: 5` a file,
  then the top 10 passages overall, each as full chunk text; identical passages deduplicated by
  `[file_id, page, content]` (`:144-172`). Over-long results are truncated once at execution
  time, with a cap derived from the context window, and the truncated text is what is kept, so the
  cached prefix never changes (`agents` `docs/prompt-cache-benchmark.md`).
- **Hermes** has no document search. Its `session_search` returns 3 sessions, hydrates only the
  top one, deduplicates by lineage, and shows a window around the matched terms
  (`tools/session_search_tool.py:5, 484-515`). Oversized results spill to a file with a
  1,500-character preview (`tools/results.py:953-1030`). `web_search` returns titles, URLs and
  snippets, 5 by default (`tools/web_tools.py:530-548`).

Aura takes: a small default hit count (LibreChat 5 a file, Hermes 3-5) and no repeated text
(LibreChat's dedup). It does not take Hermes's term window yet: a passage the dense leg found by
meaning may hold the answer away from the query's words, so that is a separate, measured step.

## Approaches

1. Drop repeated text only: about -30%, cannot lose information, but alone it does not get
   under the cap.
2. **Chosen:** 1, plus 5 documents by default instead of 8. The model already sees about 4;
   the result fits under the cap, so the `read_tool_output` pages go away.
3. 1, plus a window of about 1,500 characters around the query terms: about -70%, with the risk
   above. Kept for later, only if 2 is not enough.

## Design

The change is in the tool's view of the answer (`internal/agent/tools`), not in
`documents.RetrievalResponse`, which the HTTP API, the ingest checks and the stores keep whole.

- **Default limit.** A search without `limit` returns at most 5 documents. A listing keeps 8.
  The schema's `limit` description says so.
- **Card.** A document that carries at least one passage carries no `card`. A document with no
  passage (`requires_open`, card-only degradation) keeps it: there it is the only content.
- **Passage fields dropped**, each because another field of the same result holds it:
  - `passage_id`: the document id and `ordinal`;
  - `citation_locator`: the `#chars=` span inside `citation_token`;
  - `locator.char_start` and `locator.char_end`: the same span; `heading_path` stays;
  - `original_sha256`: the document's own `original_sha256`, and the hash prefix in the token;
  - `normalized_text_sha256`: identifies the text the model already holds.
  The same holds for a neighbour (`context_before` / `context_after`): it keeps its text,
  `ordinal`, `citation_token` and `heading_path`.
- **Kept:** document id, title, score, source kind and key, `original_sha256`, size, passage
  count, index time, `requires_open`, document and passage `evidence`, and every top-level field.
- **Description.** The sentence that lists what a passage carries names what it carries now: a
  citation_token (which holds the hash prefix and the character span) and a locator with the
  heading_path.

## Acceptance

- Unit: a passage-bearing document has no card; a passage-less one keeps it; the dropped
  fields are absent and the kept ones present; a search defaults to 5 and a listing to 8.
- VM: the 38 ERB and 18 Italian questions run again, through the same `ask.py`, graded fact by
  fact on the full answer text against the same grader re-run on the 2026-12-16 answers. Pass:
  no question right before and wrong after; median `document_search` result under 30,000
  characters; input tokens a question measured against the 2026-12-16 run.
- Cost of the rerun: about $5-7 on the Anthropic route, approved by the operator 2026-12-16.

## Left to the builder

The view type's name and file, and whether the card rule reads `Passages` or `RequiresOpen`.

## Follow-up after the first rerun (2026-12-16, afternoon)

**What the rerun measured** (lab VM at `817ecd810`, the first 20 ERB questions; the rerun was
stopped there by the operator to fix what follows):

- Cost on the 19 questions both runs answered: $3.21 before, $2.08 after (-35%); uncached input
  1.19 M to 0.74 M tokens (-38%).
- 41 of 60 `document_search` results still passed the 30,000-character cap. The model set
  `limit` itself in 49 of 60 calls (8 or 10 in 39), and an ERB document is one passage of
  3,000-8,000 characters, so even 5 documents fill the cap half the time. Each cut result cost a
  `read_tool_output` round; qst_0329 went from $0.21 to $0.41 with 17 tool calls.
- One call failed outright: `"counterparty": "Bank"`, a string where the schema asks for a
  list, refused with a Go decoding error.
- 16 searches in 11 minutes logged `document filter count 230 exceeds maximum 100`: the title
  lookup for documents only the passage leg found refuses more ids than one statement may carry,
  so every such document fell back to its key's tail for a title.

**Threat before defence.** The first two cost money and rounds on every search, for every
identity; the third mislabels documents (a chat attachment's key is a uuid). Nothing contains
them today.

**Design.**

1. **Fit to the cap.** After the search, the tool drops whole documents from the bottom of the
   ranking until the result fits the tool-call preview cap, and lists each dropped one in
   `omitted_documents` with its `document_id`, `title` and `score`. The description says how to
   read them: the same query with `document_ids` set to those ids. A single document that does
   not fit on its own is still cut by the cap, as today. A listing is left alone: it pages with
   `next_offset`. LibreChat truncates over-long results once at execution time; Aura cuts at a
   document boundary instead, so the model never reads half a passage and always knows what it
   did not see.
2. **A name or a list.** `type`, `counterparty` and `tags` accept a single string as a
   one-name list. The schema still says array.
3. **Titles in batches.** `DocumentNames` asks in statements of at most the configured filter
   ceiling, instead of refusing a longer list.

**Acceptance.** Unit tests for each; on the VM, the stopped rerun resumes and the comparison
above is redone on all 56 questions: results past the cap, `read_tool_output` calls, cost a
question, and no question right before and wrong after.
