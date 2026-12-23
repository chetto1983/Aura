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

## Task 2: SearXNG removed (2026-12-22)

Commits `5877e7cdf` and `a7df2ae4f`. The operator dropped the 72-round soak as a gate; it was stopped after 3
of 72 hourly rounds, with 39 of 39 calls answered:

| Engine | Page | Answered | Median | Slowest |
|---|---|---|---|---|
| DuckDuckGo | general | 22 of 22 | 0.91 s | 2.35 s |
| DuckDuckGo | news | 6 of 6 | 0.58 s | 0.66 s |
| Startpage | general | 5 of 5 | 0.98 s | 1.04 s |
| Brave | news | 3 of 3 | 0.72 s | 0.72 s |
| two DuckDuckGo calls at once | general | 3 of 3 | 1.26 s | 1.50 s |

- **The updater's own `retire_searxng`,** sourced from `deploy/aura-update-consent.sh` at `a7df2ae4f` and run
  as root on the lab VM: `aura-searxng` and its one image are gone, no other container or image is. A second
  run does and prints nothing. The disk went from 92% to 91%.
- **With SearXNG gone,** on `aura:lab-82aed878a`, a general search and last week's news on ansa.it answered from
  inside the container.
- **The soak is gone too:** its container, its files and its crontab line.
- **The independent review** walked through an existing appliance's next update by reading the scripts. Search
  is down from aura's restart until 4get's image, about 57 MB, is pulled; the next tick retries a failed pull.
  It found the empty news answer that `a7df2ae4f` corrects.

**Not proven:** a whole update on an appliance, from the pull to `retire_searxng`: only its script tests and the
function itself ran. DuckDuckGo over days: three hours were measured.

## A real update removes a running SearXNG (2026-12-23)

The operator asked for this proof. On the lab VM, the four shipped files that changed since `0a8c56629`, the
release before the removal, were put back (`compose.yaml`, the updater, its library, `scripts/install_env.sh`).
`aura-searxng` was started from that `compose.yaml` and turned healthy; `aura-4get` and its image were removed.
Then `aura-image-update.service` ran, with nothing else done by hand, against the published edge image
`9d915b676`.

| From the start of the update | What happened |
|---|---|
| before | web search answers `search_unreachable` |
| 102 s | `aura-4get` pulled and running |
| 105 s | web search answers |
| 197 s | `aura-searxng` removed, then its image |
| 205 s | the update ends with success |

- The old updater installed the new files and re-executed the new one, as on an appliance.
- Afterwards every shipped file matches the new manifest, `.env` is byte-identical with `SEARXNG_SECRET` still
  in it, and the only other running container replaced is `aura-4get`.
- An hour earlier the VM had updated itself to the same image, aura included, in 5 min 31 s.
- `aura.service`, failed since the morning because an older edge image refused the newer database, starts again.

**Not proven:** the two in one run, a new aura image and a running SearXNG. aura already ran `9d915b676`, so its
restart is not in the 105 s. The download time is this network's.
