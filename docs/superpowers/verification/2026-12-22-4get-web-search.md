# 4get behind web_search: live checks

Plan: [2026-12-22-4get-replaces-searxng.md](../plans/2026-12-22-4get-replaces-searxng.md). Run on the lab VM
through the cockpit in the operator's Chrome.

## Task 1: web_search answers through 4get (2026-12-22)

Commit `38e3d9346`, deployed with `scripts/lab_vm_deploy.sh aura fourget`. `aura-4get` was healthy,
`aura web doctor` passed inside the container. From the second turn on, aura ran a peer session's image,
`lab-55908dd9a`, which contains this commit.

| Asked in chat | What happened |
|---|---|
| The spec's seven general questions in one message, "without opening the pages" | 7 `web_search` calls in parallel, all ok in 0.56–1.95 s. Five answers right, two weak: see below |
| Last week's news on the EU AI Act, the budget law and Italian train strikes | 3 calls in 0.51–0.53 s, DuckDuckGo. Every article dated 15 to 22 December, with a link; the strikes are Italian (Italo, 16 December) |
| Last week's "manovra", only on ansa.it | 1.02 s, Startpage; seven ANSA articles, 15 to 21 December |
| The exact phrase "hybrid search" with ArcadeDB | 1.33 s, Startpage; two pages with the phrase |
| With `aura-4get` stopped: who won the 2026 Abu Dhabi Grand Prix | `web_search` failed; Aura said it was not reachable, read Wikipedia with `web_fetch` and answered from there. The log has one "engine failed, asking the next one" line |
| With 4get back: ArcadeDB's latest version, checked on the official source | 26.12.1, 8 December: right |

- **Links.** The first result of each of the 12 answered searches, read with `aura web tool web_fetch`:
  12 of 12 opened.
- **Fallbacks.** With 4get up, no search needed its second engine.
- **Cost.** The four conversations cost $0.74.

The two weak answers of the first message:
- **ArcadeDB:** 26.11.1 instead of 26.12.1. A repeat of the search listed
  26.12.1 ninth and a stale aggregator eighth; the model trusted the aggregator. Allowed to open pages, it got it
  right.
- **Euro/dollar:** no quote. The model searched the news of the day, whose first result was about
  Bitcoin, instead of a general search.

Seen on the way:
- The Sources window marks all 73 results "Consultata" although no page was opened. The operator wants
  that window redone (2026-12-22): its own spec.
- The VM's disk is 89% full, 57 of 67 GB, and aura logs "retention disk pressure".

**Not proven:** the second engine answering live, which only the unit tests show; DuckDuckGo over days,
which the soak measures (2 rounds by then, no failure); an appliance; Telegram.
