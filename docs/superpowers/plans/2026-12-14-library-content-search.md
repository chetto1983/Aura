# One content search per request: implementation plan (part 4 of 4)

> **For agentic workers:** REQUIRED SUB-SKILL: use superpowers:subagent-driven-development or
> superpowers:executing-plans to implement this plan task by task. Steps use checkbox (`- [ ]`)
> syntax for tracking.

**Goal:** a content search of the Documenti page reads ArcadeDB's full-text index once, and Aura
keeps what it found for a few minutes, so the page, its counts, a page turn, a document's
neighbours and "select all" search no more than that.

**Architecture:** today the phrase is a sub-query inside the list's filter,
`source_key IN (SELECT source_key FROM Passage WHERE SEARCH_INDEX(…))`, which every statement of a
request runs again, plus a second search for each row's best passage. Instead, `libraryScope`
reads the matching passages once, best first, and keeps each document's first one. The filter
becomes `source_key IN :content_keys`, and the page's passages are read by their record id. A
`searchMemory` in the `Store` keeps that reading per identity and phrase for five minutes.

**Tech Stack:** Go (`internal/docfields`), ArcadeDB 26.12.1 native, `golang.org/x/sync/singleflight`
(already a dependency).

**Spec:** [`specs/2026-12-12-library-page-scale-design.md`](../specs/2026-12-12-library-page-scale-design.md),
"Plan 4: one content search per request" and its amendment of 2026-12-14. The measurement behind
every choice is [`verification/2026-12-14-library-content-search.md`](../verification/2026-12-14-library-content-search.md).

## Global Constraints

- Which documents a search finds does not change: the exact phrase, as written.
  `library_phrase_integration_test.go` passes untouched.
- The same rows, order, total, counts and each row's passage as today, in every view.
- One identity never reads another's remembered search.
- Logs and error messages carry no search text, document or person. An ArcadeDB fault reaches the
  caller without its detail (`withoutDetail`).
- Nothing changes in `compose.yaml`, in the web page, in the database's indexes or in the triggers.
- Files ≤600 LOC. Go runs in WSL, only the touched package, only the named tests.

## Review Focus

1. A search that matches nothing: an empty page, total 0, empty counts, no error (Task 1, step 1).
2. The same phrase searched by two identities: each gets its own documents, also while the other's
   is remembered (Task 2, step 1).
3. The person types on and the first request is cancelled while the same search is asked again:
   the second gets its answer, not "context canceled" (Task 2, step 1).
4. A document ingested while a search is remembered shows up once the memory expires; a deleted
   one leaves at once, because the rows still come from `IndexedDocument` (Task 2, step 1).
5. A phrase with quotes, a backslash or accents is one memory entry and finds what it finds today
   (Task 1, step 1; Task 2, step 1).

## Decisions taken while writing this plan

- **The reading** is `SELECT @rid AS rid, source_key, $score AS score FROM Passage WHERE
  SEARCH_INDEX('Passage[text]', :content_search) = true ORDER BY $score DESC`. A document's best
  passage is its first row: the order today's `bestPassagesStatement` already uses, so the same
  passage wins a tie. Measured: the order costs nothing, and the passages were today's.
- **The page's passages are read by record id**, `SELECT @rid AS rid, source_key, text, ordinal,
  char_start, char_end FROM Passage WHERE @rid IN :rids`, in about 5 ms. `bestPassagesStatement`
  goes.
- **No match is `1 = 0`**, the form `libraryScope` already uses when nothing was ingested.
- **`libraryScope` returns one value**, `scope`, so the matches travel with the client, the filter
  and its parameters to `List`, `Neighbors`, `Select` and `LibraryLists`.
- **The memory lasts five minutes and holds at most 200,000 keys** across every identity. The
  oldest entry goes first. A reading larger than that is used and not kept. 70,550 keys took
  about 12 MB.
- **It is not cleared by a write.** A label written in the cockpit does not change which documents
  hold a phrase, and the ingest does not pass through the `Store`. A document ingested meanwhile
  shows up within five minutes, as plan 2 already lets a total lag the ingest.
- **Concurrent readings of the same phrase by the same identity are one**, through `singleflight`.
  The reading runs without the caller's cancellation, so a request the person abandoned does not
  fail the one that replaced it. Its client keeps its own timeout. A failed reading is not kept.

## File structure

| File | Change |
|---|---|
| `internal/docfields/library_search.go` | the predicate loses its sub-query; `contentHits`, `readContentHits`, `withMatches` by record id |
| `internal/docfields/library.go` | `scope` and `libraryScope`; `Select` |
| `internal/docfields/library_page.go`, `neighbors.go`, `lists.go` | read `scope` |
| `internal/docfields/search_memory.go` (new) | `searchMemory` |
| `internal/docfields/docfields.go` | `Store.searches` |
| `internal/docfields/library_content_integration_test.go` (new) | Task 1's tests |
| `internal/docfields/search_memory_test.go` (new), `search_memory_integration_test.go` (new) | Task 2's tests |

---

### Task 1: One reading per request

**Risk:** a query of every content search; `sonnet` for the implementer and the review.

**Interfaces, produced:**

```go
// internal/docfields/library_search.go

// contentHits is one reading of a content search: the documents holding the phrase, by key, each
// with the record id of its best passage.
type contentHits struct {
	keys []string          // in the order of each document's best passage
	best map[string]string // source_key → @rid of its best passage
}

func readContentHits(ctx context.Context, c *arcadedb.Client, phrase string) (contentHits, error)

// withMatches gives each row of a content search the passage hits names for it.
func withMatches(ctx context.Context, c *arcadedb.Client, rows []DocumentRow, hits *contentHits) error

// internal/docfields/library.go

// scope is a query resolved against an identity's library: its client, its filter and the
// filter's parameters, and the content search's matches when it has one.
type scope struct {
	client *arcadedb.Client
	where  string
	params map[string]any
	hits   *contentHits
}

func (s *Store) libraryScope(ctx context.Context, identityID string, q ListQuery) (scope, error)
```

- [ ] **Step 1: The tests first.** In `library_content_integration_test.go` (tag
  `arcadedb_integration`, `indexedLibrary` with the full-text index created as
  `library_phrase_integration_test.go` creates it):
  - `TestContentSearchGivesEachRowItsBestPassage`: a document with two passages, "the pump feeds
    water" and "pump feeds pump feeds the tank", and one with a single passage "pump feeds".
    `List` with `"pump feeds"` returns both, each row's `Match` is the passage the score ranks
    first, and its `Locator` is the passage's.
  - `TestContentSearchCountsWhatItLists`: four documents, three holding the phrase. In the four
    count modes the total is 3 (and nothing for `none`), the facets count the three, the rows are
    the three in the list's order. `Neighbors` of the middle one names the other two and position
    1. `Select` returns the three ids.
  - `TestContentSearchFindingNothing`: a phrase no passage holds gives no row, total 0, empty
    facets and no error, in `List`, `Neighbors` and `Select`. So does a library with no
    `IndexedDocument`.
  - `TestContentSearchKeepsTheSearchOutOfAnError`: on a library whose `Passage` has no full-text
    index, `List`, `Neighbors` and `Select` each return an `*arcadedb.ServerError` whose `Detail` is
    empty, and whose text holds neither the phrase nor `Passage[text]`. This is the test owed by
    plan 2 for the three `defer withoutDetail`. If the server answers that library without a
    fault, the implementer reports what it answers instead and picks another fault the server
    raises with a detail.
  - A phrase `5" "pipe \ dn50 è` finds the one document holding it, as today.
  - Run: `time go test -race -count=1 -tags arcadedb_integration -run 'TestContentSearch|TestLibraryContentSearch' ./internal/docfields/`
    → the new ones FAIL where today's code differs; the error test may already pass, which proves
    today's baseline.

- [ ] **Step 2: Implement.**
  - `workspacePredicates` no longer writes the content predicate.
  - `libraryScope`, after the `IndexedDocument` check, calls `readContentHits` for a content search
    and adds `source_key IN :content_keys`, or `1 = 0` when it found nothing.
  - `List` passes `scope.hits` to `withMatches`. `Neighbors`, `Select` and `LibraryLists` read
    `scope`.
  - `bestPassagesStatement` and the `content_search` parameter of the list's statements go.
  - Run step 1's command, then `-run 'TestList|TestLibrary|TestNeighbors|TestSelect|TestStored|TestWorkspace'`
    with the tag → PASS.

- [ ] **Step 3: The adversarial self-test.** By hand, reported with its output: two passages of one
  document with the same score; a document deleted between the reading and the page; a phrase that
  matches 5,000 documents in a test library, with its page and counts equal to today's.

- [ ] **Step 4: Commit, review, measure, ship, prove it on the VM.**
  - Commit by pathspec: `Search a phrase once per request and pass its documents as keys`. Then
    the task review, and one fix round if it opens.
  - Bench on the EnterpriseRAG-Bench library (`adbt2-erb`), today's binary against this one, the
    eight searches of the verification file: rows, total, counts and each row's passage equal, and
    the times of `List` with counts, without, and `Neighbors` of a row in the middle. **Stop
    without pushing** if an answer differs.
  - Push, all jobs green, the VM updated.
  - In the operator's Chrome, 20 `[aura-misura]` documents, some holding a phrase in one passage and
    some in two: the content search lists the right ones with the right passage, the counts match,
    the page edge is crossed with the arrows, and "seleziona tutti" counts them. Cleanup
    afterwards. The verification file gets the section; **stop and evaluate with the operator**.

### Task 2: Aura keeps what a search found

**Risk:** concurrency and identity isolation; `opus` for the implementer and the review.

**Interfaces, produced:**

```go
// internal/docfields/search_memory.go

const (
	searchMemoryTTL     = 5 * time.Minute
	searchMemoryMaxKeys = 200_000
)

// searchMemory keeps each identity's content search readings for searchMemoryTTL, swept when it
// is touched (as internal/skills/loader.go does).
type searchMemory struct { /* mutex, entries by identity and phrase, singleflight.Group */ }

func newSearchMemory(ttl time.Duration, maxKeys int) *searchMemory

// hits returns the reading of phrase for identityID, from memory while it is younger than the
// ttl, otherwise from read, which runs once for concurrent callers.
func (m *searchMemory) hits(ctx context.Context, identityID, phrase string, now time.Time,
	read func(context.Context) (contentHits, error)) (contentHits, error)
```

`Store` gains `searches *searchMemory`, built in `New`; `libraryScope` reads through it with
`s.now()`.

- [ ] **Step 1: The tests first.**
  - In `search_memory_test.go` (no tag), with a clock and a counting `read`:
    - `TestSearchMemoryKeepsAReadingForItsTTL`: a second call within 5 minutes reads nothing; at
      5 minutes and 1 second it reads again.
    - `TestSearchMemoryIsPerIdentity`: the same phrase for two identities reads twice and each gets
      its own keys.
    - `TestSearchMemoryReadsOnceForConcurrentCallers`: 20 goroutines asking the same phrase at
      once cause one `read`, and all get its keys.
    - `TestSearchMemorySurvivesACancelledCaller`: the first caller's context is cancelled while
      `read` blocks; a second caller of the same phrase gets the keys, and so does a third after
      it.
    - `TestSearchMemoryForgetsAFailedReading`: a `read` that fails is not kept; the next call reads
      again.
    - `TestSearchMemoryDropsTheOldestOverItsKeys`: with a bound of 10 keys, readings of 4, 4 and 4
      keep the last two; a reading of 11 is returned and not kept.
    - Phrases that differ only in a quote or a backslash are two entries.
  - In `search_memory_integration_test.go` (tag `arcadedb_integration`):
    `TestContentSearchIsRememberedForFiveMinutes`. After a `List` of a phrase, the matching
    passage's text is changed in the database. A `List`, `Neighbors` and `Select` within five
    minutes (by the store's clock) still name the document, and a deleted document leaves the
    page at once. With the clock five minutes later the document is gone.
  - Run: `time go test -race -count=1 -run 'TestSearchMemory' ./internal/docfields/` and
    `time go test -race -count=1 -tags arcadedb_integration -run 'TestContentSearchIsRemembered' ./internal/docfields/`
    → FAIL.

- [ ] **Step 2: Implement** `searchMemory` and its use in `libraryScope`. The reading runs under
  `context.WithoutCancel`. The key holds the identity and the phrase as `lucenePhrase` writes it.
  Run step 1's commands, then Task 1's → PASS, with `goleak` quiet.

- [ ] **Step 3: The adversarial self-test.** By hand, reported with its output: two identities
  racing the same phrase under `-race`; a reading that times out while others wait on it; the bound
  crossed while a reading is being kept.

- [ ] **Step 4: Commit, review, measure, ship, prove it on the VM, close the plan.**
  - Commit by pathspec: `Keep a content search's documents for five minutes`. Then the task
    review, and one fix round if it opens.
  - Bench on `adbt2-erb`: a page turn, `Neighbors` and the counts of a remembered search, against
    Task 1, the eight searches; the 20-people opening of plan 2 with one shared phrase. **Stop
    without pushing** if an answer differs.
  - Push, all jobs green, the VM updated.
  - In the operator's Chrome, a content search turned through three pages, a document opened and
    its neighbours walked: in the network panel, the first request carries the reading's time and
    every later one answers in the page's time. Cleanup afterwards.
  - Whole-branch review (`opus`), fix wave. The verification file gets the final numbers and what
    they do not prove; prd.md §11's paragraph of 2026-12-14 gets the results. Then **stop and
    evaluate with the operator**.
