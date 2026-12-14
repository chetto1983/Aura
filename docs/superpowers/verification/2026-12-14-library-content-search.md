# The library's content search, before plan 4 (2026-12-14)

Plan 4 of [the library at 100,000 documents](../specs/2026-12-12-library-page-scale-design.md)
starts by measuring today's content search on natural texts. This file records that measurement,
the variants compared, and the operator's decision. The plan's own results are added when it
closes.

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

## What this does not establish

- A customer's library: the texts are English and synthetic, from one company, the labels are
  generated, and the passages are cut about as the ingest does.
- More than one person: every figure is one request at a time, on the development host.
- Why a long `IN` list costs what it does: the `EXPLAIN` of the page with 70,550 keys was not read.
- The first figures of each run: a request above 20 s was timed once, cold.
