# The library's content search, plan 4 (2026-12-14)

Plan 4 of [the library at 100,000 documents](../specs/2026-12-12-library-page-scale-design.md)
starts by measuring today's content search on natural texts. This file records that measurement,
the variants compared, the operator's decision, and what the plan's two tasks measured.

## How the libraries were built

The bench lives outside the repository (`D:/tmp/library-bench`): the real `docfields.Store` and
its statements, built from master `691df9c9b` with test files overlaid, against ArcadeDB 26.12.1
native in a 3 GB container (`columnar.topMax=20000`, `maxPageRAM=1024`), through an ordinary tenant
user. Each library was completed by the plan 3 pass before it was timed.

- **Generated text.** 100,000 documents, 10 passages each (1,000,000 passages) of Italian words
  drawn on a Zipf curve over 30,000 words, with three phrases planted at 10%, 1% and 0.1% of the
  passages. The business words sit high on the curve, so "condizioni di pagamento" ended up in 88%
  of the documents.
- **EnterpriseRAG-Bench.** 100,000 of the 511,962 documents of release v1.0.0
  (`onyx-dot-app/EnterpriseRAG-Bench`, code and data MIT): the 723 gold documents of its 500
  questions, and the rest drawn at random in each folder's share of the dataset. The text is
  English, written by a model for one software company (Slack, mail, tickets, documents). Median
  4,295 characters. Passages are cut as the ingest cuts them, about: 8,000 characters with a tenth
  of overlap, on a space, which gave 110,373 passages. The labels (types, counterparties, tags,
  review dates) are the bench's generated ones.

The EnterpriseRAG library's records were written already stamped with the current triggers but
without their review date, so the completion did not copy it. No search below reads the inbox. The
bench's loader writes the date now.

## Today, on the generated text

The time of one request; a figure above 20 s is a single cold run.

| Search (documents found) | Page with counts | Page alone | One search of the phrase | All the words | Count from the keys found |
|---|---|---|---|---|---|
| "condizioni di pagamento" (87,903) | 83 s | 68 s | 29 s | 15 s | 5.1 s |
| "certificato di collaudo" (18,180) | 12.5 s | 15 s | 7.2 s | 5.1 s | 1.0 s |
| "penale per ritardo" (2,014) | 2.2 s | 2.1 s | 0.8 s | 1.1 s | 0.05 s |
| "cod01234" (5) | 5 ms | 6 ms | 1.2 ms | 1.6 ms | 0.6 ms |
| "pagamento" (98,931) | | | 8.1 s | 10.6 s | |

For "pagamento" the list with today's subquery took 57 to 95 s, while the search alone took 8 s:
the `IN (SELECT …)` costs more than the search.

## Today and the variants, on EnterpriseRAG-Bench

Medians of three runs after a first one; the rows, totals and counts of every variant were compared
with today's `List` and were the same in all eight searches.

| Search (in the default view) | Today, with counts | Today, page alone | One search for the keys | A: page and counts from the keys | B: `LET` once, page and counts | C: best 200 passages |
|---|---|---|---|---|---|---|
| "next steps" (24,069) | 33.9 s | 16.2 s | 5.6 s | 1.4 s | 9.6 to 9.9 s | 5.5 s |
| "action items" (20,283) | 11.8 s | 11.6 s | 3.6 s | 1.1 s | 6.7 to 9.7 s | 3.5 s |
| "root cause" (10,647) | 5.0 s | 5.2 s | 2.6 s | 1.1 s | 3.0 to 3.1 s | 1.8 s |
| "the customer" (8,230) | 37.2 s | 28.5 s | 8.5 s | 1.4 s | 14.0 to 14.9 s | 20.0 s |
| "rate limit" (3,338) | 37.3 s, cold | 4.0 s | 1.9 s | 0.32 s | 2.1 to 2.7 s | 1.8 s |
| "error budget" (1,318) | 2.1 s | 1.8 s | 1.1 s | 0.16 s | 1.0 s | 0.9 s |
| "gpu fleet" (213) | 0.93 s | 0.93 s | 0.41 s | 0.02 s | 0.42 to 0.46 s | 0.42 s |
| "thanks" (62,135) | 11.4 s | 12.0 s | 1.0 s | 7.7 s | 10.5 s | 12 ms |

- **A** is the keys of the one search passed back as a parameter, `source_key IN :content_keys`.
- **B** keeps them in the statement, `LET $hits = (SELECT source_key FROM Passage WHERE
  SEARCH_INDEX(…))`, which the engine evaluates once (sql-select.adoc, "LET Block"). Both spellings,
  `IN $hits` and `IN $hits.source_key`, gave the same answer at the same cost.
- **C** asks only for the best passages by relevance. It is fast for one word ("thanks", 12 ms)
  and as slow as the whole search for a phrase, whose check re-reads every candidate passage.
- Today's best passage of each row is a second search over the page's documents: 5.3 s, 4.0 s,
  2.4 s and 11.3 s for the first four phrases. One search per document, a sub-query per row ANDed
  with `source_key = $parent.$current.source_key`, took 340 to 560 s and was dropped.

## One reading for the keys and the passages

The search ordered by relevance, `SELECT @rid AS rid, source_key, $score AS score FROM Passage WHERE
SEARCH_INDEX(…) = true ORDER BY $score DESC`, keeps each document's first passage as its best one.
The page is then read with the keys, and its passages by record id.

| Search | The reading | Unordered | Page and counts | The page's passages by rid |
|---|---|---|---|---|
| "next steps" | 6.0 s, 29,849 passages | 6.2 s | 1.5 s | 5.3 ms |
| "the customer" | 7.1 s, 9,680 passages | 7.8 s | 0.45 s | 5.2 ms |
| "rate limit" | 1.1 s, 3,855 passages | 1.3 s | 0.18 s | 5.7 ms |
| "thanks" | 1.8 s, 75,689 passages | 1.1 s | 4.5 s | 4.3 ms |

The rows, the counts and each row's passage were today's in all four. ArcadeDB's peak memory stayed
under its 3 GiB in every run, with no OOM kill.

## Decided

The spec's stop was reached: no variant brings the first search of a common phrase under 2 s.
The operator (2026-12-14) kept the exact phrase and the exact counts and chose A, with Aura keeping
a search's matches for a few minutes. The rest waits for ArcadeDB's positional postings
(ArcadeData/arcadedb#13972; the writer is #13976, after 27.2.1; the underlying issue #12476 is
open). The amendment is in the spec's plan 4 section.

## Task 1: one reading per request (`d6e7db224`)

`libraryScope` reads the passages once, best score first, and every statement of the request
filters by the keys it found (`source_key IN :content_keys`, or `1 = 0`); the page's passages are
read by record id. Bench: the commit before (`f74483df1`) against this one, each built from a
`git archive` of its commit with the same bench files, on the EnterpriseRAG library.

**Answers.** For the eight searches of the variants table, every answer was equal: the page with
its counts and passages, the page alone, the neighbours on the page and by place, and "select
all".

**Times**, warm, the two binaries alternating on one container, one run each (stopped by the
operator after the fifth round; the host's load moved during the session):

| "next steps" (24,069 documents) | Before | Task 1 |
|---|---|---|
| Page with counts | 18.6 s, 19.7 s | 8.5 s, 14.5 s |
| Page alone | 28.2 s, 17.3 s | 8.4 s, 18.4 s |
| Neighbours on the page | 10.2 s, 10.1 s | 9.3 s, 9.4 s |
| Neighbours by place | 45.3 s, 106.8 s | 19.9 s, 17.2 s |
| Select all | 8.9 s, 17.0 s | 12.4 s, 8.5 s |

| "the customer" (8,230 documents), one round | Before | Task 1 |
|---|---|---|
| Page with counts | 18.6 s | 9.4 s |
| Page alone | 18.9 s | 9.0 s |
| Neighbours on the page | 9.0 s | 8.9 s |
| Neighbours by place | 45.4 s | 18.5 s |
| Select all | 9.2 s | 12.4 s |

"Select all" gets no faster and can be slower: it already read the index once, and now reads it,
then carries the key list.

The host's load was 1.2-2.9 in the first pair and up to 6.7 in the second. The same reading of
"the customer" took 7.3 s, 7.5 s, then 17.2 s, three times in a row: on this host a figure is a
range, and only alternating rounds compare. Ordering ties by `@rid` cost nothing: reading the
29,849 passages of "next steps" took 5.9-6.2 s with it, 5.9-6.7 s by score alone, 5.6-6.0 s
unordered.

**Self-test.** Two passages of one document with the same score gave the same best passage on
every reading. A document deleted after the reading dropped out of the rows; a best passage
deleted under its document left the row without a match, and no error.

**On the lab VM** (`d6e7db224`, in the operator's Chrome): 34 `[aura-misura]` documents, 24 with
"zorbatica flangia" in one passage, 6 long ones with it in two passages, 4 with the two
words apart. The library listed 30 ("1-25 di 30" at 25 rows a page), the 4 apart left out; each
long one showed its second passage. From `p4-25`, the last row of page 1, the next arrow opened
`p4-26` on page 2 and the previous one came back. "Select all" offered "seleziona tutti i 30 del
filtro" and selected 30. Page 2 read "26-30 di 30". Aura's log held no line with the phrase and no
warning from the library. The 34 documents were moved to the bin and purged; the library and the
phrase then counted 0.

## Task 2: five minutes of memory (`dcd29bbbe`, `777a9a267`)

The `Store` keeps each identity's readings by identity and phrase for five minutes, at most
200,000 keys (each reading weighing its keys plus one), one reading for concurrent requests.

**Answers.** A person's walk through one search, run on the Task 1 and the Task 2 binary for four
searches: every answer equal.

**Times** of the walk, quiet host except where noted (Task 1 → Task 2, two runs each):

| Step | "the customer" (8,230) | "next steps" (24,069), load 5-6 | "rate limit" (3,338) | "thanks" (62,135) |
|---|---|---|---|---|
| The search with its counts | 10.6-11.0 s → 10.3-10.7 s | 12.0-17.0 s → 12.4-13.8 s | 1.5-2.6 s → 1.4 s | 18.0-21.4 s → 16.2-24.3 s |
| Next page | 11.3-12.4 s → 0.45-0.50 s | 13.4-23.0 s → 2.0-2.5 s | 1.4-1.6 s → 0.20 s | 17.7-19.7 s → 5.4-8.4 s |
| Neighbours on the page | 11.6-12.0 s → 0.42-1.07 s | 11.8-14.1 s → 1.5-2.7 s | 1.4 s → 0.20 s | 19.4-23.5 s → 6.1-8.3 s |
| Neighbours by place | 15.1-16.5 s → 3.5-3.8 s | 28.0-30.2 s → 12.5-14.7 s | 2.4-2.5 s → 1.4 s | 64-78 s → 43-55 s |
| Total | 10.5-12.0 s → 0.90-0.99 s | 13.8-14.2 s → 2.4-4.4 s | 1.6 s → 0.34-0.38 s | 21.7-28.1 s → 10.9-14.1 s |
| Select all | 11.6-13.1 s → 0.46-0.50 s | 11.4-12.7 s → 1.4-2.2 s | 1.3 s → 0.17-0.21 s | 15.9-19.2 s → 5.6-6.9 s |

The "thanks" column is a second run on a quieter host: the first, during a peer's pre-push gates
(load 7-17), was discarded. Twenty requests for "the customer" at once on one store: 58-61 s with
Task 1, each reading the index; 18-21 s with Task 2, one reading shared, both runs with the host's
load at 9-14 (the twenty readings of Task 1 ran at load 2-3.5). All
twenty totals were 8,230.

After the first request a remembered search costs what its key list costs: under half a second at
8,000 documents, 2-4 s at 24,000, 5-14 s at 62,000, and the neighbours by place stay the
slowest step. The first search of a common phrase stays at its reading.

**Self-test.** Two identities × 20 callers on one phrase under `-race`: no wrong answer; an
identity could be read twice, by a caller that missed the memory just before the first reading was
kept; a second look inside the shared reading closed it (200 rounds, no second reading). A reading that
timed out under 10 waiters gave all ten the error and was not kept. A bound of 50 keys crossed by
200 concurrent readings kept its count exact.

**On the lab VM** (`5ba771d1e`, in the operator's Chrome): 64 `[aura-misura]` documents, 60 with
"zorbatica flangia" in one passage and 4 with the two words apart. At 25 rows a page the search read
"1-25 di 60", the next arrow "26-50 di 60", then "51-60 di 60", each row with its passage. From
`p4-05`, first row of page 3, the document's previous arrow opened `p4-28` on page 2 (offset 25),
then `p4-24`, and the next arrow came back to `p4-28`; every neighbours request answered 200. In
the browser every request to the library took 9-30 ms, the first search included: with 64
documents the reading itself takes milliseconds, so the VM cannot show the first request carrying
the reading's time; that difference is the bench's, above. Aura's log held no line with the phrase
and no warning from the library. The 64 documents were moved to the bin and purged; the library,
the phrase and the bin then counted 0.

**After the final review** (`d2c17a526`: a passage counts only for the document it was asked for;
a phrase over 256 bytes is not kept), on the lab VM over the API: 3 `[aura-misura]` documents, 2
with the phrase. The search listed those 2, each with an excerpt from its own text, twice in a
row; a 332-byte phrase answered 200 with nothing found, twice. Aura's log held no line with the
phrase and no warning from the library. The documents were purged and the library counted 0.

## What this does not establish

- A customer's library: the texts are English and synthetic, from one company, the labels are
  generated, and the passages are cut about as the ingest does.
- More than one person: every figure is one request at a time, on the development host.
- Why a long `IN` list costs what it does: the `EXPLAIN` of the page with 70,550 keys was not read.
- The first figures of each run: a request above 20 s was timed once, cold.
- That the memory helps a very common word much: with 62,135 documents found, every step still
  carries the key list, and the neighbours by place take 43-55 s.
- More than one Aura process: the memory is in the process; a second one would read again.
