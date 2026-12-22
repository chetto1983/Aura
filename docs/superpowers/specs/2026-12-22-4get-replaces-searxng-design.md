# 4get replaces SearXNG behind web_search: design (2026-12-22)

Status: approved by the operator on 2026-12-22, with approach 1 below and Parallel as plan B. The
soak (step 0) was to come before any code. The same day the operator decided not to wait ("se funziona
già meglio di quello attuale lo metterei"): it now runs beside the work and gates only SearXNG's removal.
Later that day the operator dropped that gate too: SearXNG goes with the soak at 2 of 72 rounds.

## Intent

`web_search` should return relevant, dated, openable results. Today part of them are not, and the
operator asked for a better backend, first naming Tavily and then a list of self-hosted ones.

## Goals

- `web_search` answers through a self-hosted 4get container, with no account and no per-search price.
- News searches return dated results from the period asked for.
- Every result has a link `web_fetch` can open.
- When no engine answers, the model reads "search unavailable", never an empty list.
- SearXNG, its settings, its secret and its container are gone, appliances included.

## Non-goals

- A provider switch or a second search service. Tavily can be added later, in its own spec.
- Image, video or music search; paging beyond the first page.
- Any change to `web_fetch`.

## What was measured (2026-12-22)

Ten queries: seven general, three news limited to the last week. SearXNG is the lab VM's own
container. 4get is `luuul/4get` 1.0.69 in a throwaway container on the same VM.

| | SearXNG | 4get |
|---|---|---|
| Queries answered | 10 of 10 | 10 of 10 via DuckDuckGo |
| Time per query | 0.28–2.59 s | 0.46–0.97 s |
| News results per query | 8–10, none of the top five dated | 27–30, all dated, all within 8 days |
| Memory at the time of the test | 229 MiB | 32 MiB |

- **Broken links.** 5 of SearXNG's 35 top-five general results were `http:///go/v1/…`, with no host.
  Minutes later Brave was rate-limited, and four of the same queries returned none. Brave is
  therefore the likely source; it was not proven.
- **Relevance.** SearXNG put two clock sites and a Reggio Calabria street among the top five for the
  Museo Egizio and PostgreSQL queries, and nothing about Italian trains for "sciopero treni dicembre
  2026". 4get's top five were on topic for all three.
- **DuckDuckGo and Startpage answer 4get and not SearXNG.** Tested with both in throwaway containers
  on the workstation that hosts the VM; the relevance comparison read 4get's answers from there too.
  DuckDuckGo gave SearXNG a CAPTCHA on every query. SearXNG ships Startpage `inactive` because of a
  proof-of-work CAPTCHA. 4get took bursts of 12 queries, 3 at a time, on both.
- **Fallbacks.**
  - General: Startpage answered 7 of 7 on the VM, 20 results each. Brave gave a CAPTCHA. Google is
    treated below.
  - News: Brave answered 3 of 3 on the VM, on topic and dated, but 3 to 12 results per query had no
    host and it ignored the period. After dropping both kinds, 13 to 42 were left. Startpage news was
    off topic in Italian. Google News returns `/resolver` links instead of the page's address.

**Google.** 4get reaches it in three ways, and none is used here:

- `google` drives a real Firefox through the 4play extension, on a machine with a screen.
- `google_api` needs a key for the Custom Search JSON API, which is closed to new customers and ends on
  2027-01-01 (developers.google.com/custom-search/v1/overview).
- `google_cse` works today: 7 of 7 general queries, 20 results each in 0.65–0.83 s, and a burst of 12,
  all on the workstation. It borrows a public search engine ID that is not ours. Google lets existing
  engines search the entire web only "until January 1, 2027"
  (support.google.com/programmable-search/answer/12397162) and does not say what they return after.

**SearXNG has the same exposure now.** Its `google cse` engine also borrows a public ID. With Brave
rate-limited, it took part in 80 of the 98 results of four general queries on the VM, so general search
may get much thinner after 2027-01-01 whatever is decided here.

**What this does not prove:** that DuckDuckGo keeps answering for days. These are a few dozen queries,
in one morning, from one public address, and DuckDuckGo suspended SearXNG "after a few queries" on
2026-11-29. Step 0 exists for this. The aura database on the VM holds 4 `web_search` calls in all,
so real use says nothing about load.

## Facts about 4get the client must respect

Read in the image's source or seen in its answers.

- **Errors come with HTTP 200.** The body's `status` is `"ok"` or an error sentence. Anything but `ok`
  is a failed engine. The sentence is backend text and never reaches the model.
- **An unknown engine name is replaced in silence** by the first one of the list
  (`lib/frontend.php`, `getscraperfilters`). Mojeek news "worked" this way: it was DuckDuckGo. The
  page token `npt` starts with the name of the engine that answered (`ddg1.…`), when there is one.
- **An unknown filter value is ignored in silence**, for example country `xx`.
- **Period filters differ.** DuckDuckGo: `newer=YYYY-MM-DD` for web, `date=d|w|m` for news. Startpage:
  `time=d|w|m|y`. Brave news has none.
- **`site:` belongs to Startpage.** A query holding `:`, `"`, `@` or the word "email" makes 4get read
  DuckDuckGo's plain HTML page (`scraper/ddg.php`, `web()`), which gave a CAPTCHA to 8 of 13 such
  queries, while ordinary queries beside them kept answering. Startpage took 24 of these
  queries, 3 at a time, and every `site:` result was on its site. On DuckDuckGo news `site:` returned
  nothing. All measured on the VM on 2026-12-22.
- **`date` is Unix seconds**, or null.
- **`MAX_SEARCHES = 100` applies only with `BOT_PROTECTION=1`**, which is off by default.

## Approaches

1. **4get in place of SearXNG (chosen by the operator).** One container, less memory, better results
   in the test. It depends on 4get continuing to get through to DuckDuckGo.
2. **4get first, SearXNG as fallback.** Survives 4get breaking, at the price of two services, two
   clients and two sets of failure modes for one job.
3. **Tavily with an API key.** An official API, so no scraping. 1,000 credits a month are free, then
   $0.008 each, and every query goes to one US company under an account. Not measured: keyless access
   answered 429 to all ten queries from our address.

**Plan B: Parallel's keyless search** (`https://search.parallel.ai/mcp`), if the soak fails or 4get stops
working later. OpenBot gives every Bot three such services with no key: Parallel, Exa and Firecrawl
(`CopilotKit/OpenBot` `10f50bb`, `docs/web-research.md`), and Hermes can use the same three
(`plugins/web/keyless_mcp.py`). The ten queries, from the workstation, with the news period written in
the query:

| | Answered | Time | |
|---|---|---|---|
| Parallel | 9 of 10 | 0.59–0.80 s | the tenth hit the free limit |
| Exa | 6 of 10 | 0.45–0.67 s | the free limit hit from the first query |
| Firecrawl | 10 of 10 | 2.2–5.4 s | less relevant: Facebook and a 2020 article for the museum's hours |

They are official services, so no CAPTCHA, but the free limits are per address and every query goes to
one company. That is why this is plan B and not the design.

Considered and left:

- **Whoogle:** archived. Its README says it has returned no results since 2026-07-24.
- **Crawl4AI:** the self-hosted server has no search endpoint (`deploy/docker/server.py`). It reads
  pages, so it would compete with `web_fetch`.
- **4get-hijacked:** runs 4get's engines inside SearXNG. It keeps SearXNG and adds a second container
  that a 17-star project maintains.
- **OrioSearch, AgentSearch, SearchForge, fastCRW:** seen in one ecosystem search, not evaluated.

**LibreChat / Hermes** (`b3701195`, `fe8f6d84f0`). Both offer SearXNG and Tavily behind a provider
switch (`packages/data-provider/src/config.ts`, `agent/web_search_provider.py`), and neither knows
4get. Aura does not take the switch: it has one backend and no user asking to choose.

**Muse:** not looked at. No screen changes.

## Design

**Container.** Service `fourget`, container `aura-4get`, on the `aura-web` network, published on
loopback only like SearXNG today, with a healthcheck that does not run a search and the `autoheal`
label. Image pinned as `luuul/4get:1.0.69@sha256:cf8a433d…`: the version tag is one Dependabot can
compare. No secret and no mounted settings.

**Client.** `internal/web` keeps the `Search` signature, `SearchParams` and `Result`, so the tool and
the cockpit's result card do not change shape. `FOURGET_URL` replaces `SEARXNG_URL`; empty still means
"not configured" at call time, not a boot error.

| Search | First | Fallback |
|---|---|---|
| general | DuckDuckGo | Startpage |
| general, with `domains` or a query holding `:`, `"`, `@` or "email" | Startpage | DuckDuckGo |
| news | DuckDuckGo news | Brave news |
| news with `domains` | Startpage web with `site:` and the period | DuckDuckGo web, same filters |

- The fallback runs when the first engine fails, not when it answers with no results. Both share the
  existing `AURA_WEB_SEARCH_TIMEOUT_SEC` deadline, and the first engine gets at most half of it.
- If both fail, the model reads `web_search_unavailable`. It is not cached.
- Results with no host are dropped, whatever the engine.
- When a period is asked for on news, results outside it or with no date are dropped in Go, because
  Brave ignores the filter and DuckDuckGo news has no "year".
- `language` maps to each engine's country value through a small table. A language that is not in it
  is not sent.
- `published_at` comes from `date`. `engine` is the engine asked for. `score` goes away: 4get has none.
- The reasons lose the product name: `search_not_configured`, `search_unreachable`,
  `engines_unresponsive`. The tool's description stops naming SearXNG and says a general search
  returns about 10 results.

**Removal.** SearXNG leaves compose, installer, payload manifest, CI, docs and tests in the same plan.
The updater does not use `--remove-orphans`, so it gets one idempotent step that removes
`aura-searxng`, as was done for the PIM. A leftover `SEARXNG_SECRET` in an appliance's `.env` is harmless.

**CI.** The live web tier runs from datacenter addresses that engines often refuse. It passes on a
decoded 4get answer, results or engine error, and fails when 4get is unreachable or not JSON. When an
answer has an `npt`, the test also checks that it names the engine asked for.

## Step 0: soak on the lab VM

4get alone, in a throwaway container on the VM, for 72 hours. Nothing in Aura changes. A script sends:

- every hour: 3 general and 2 news queries to DuckDuckGo, 1 plain and 1 `site:` or quoted query to
  Startpage, 1 to Brave news, 1 to Parallel (outside 4get, to know what plan B is worth). The first
  round, before the CAPTCHA finding, had 4 general queries and no `site:` one;
- every 8 hours: a burst of 12 general queries to DuckDuckGo, 3 at a time.

That is about 250 queries a day. The 72 hours are 72 hourly rounds that ran: a round missed because the
VM was off is made up, not counted as a failure. An answer with no usable link counts as not answered.
It passes when all of these hold:

- DuckDuckGo answers at least 95% of the queries, general and news counted separately;
- Startpage answers at least 95%, now that it comes first for some searches, and Brave news at least 90%;
- DuckDuckGo is never out for more than one hour.

Parallel has no threshold. If the soak fails, SearXNG stays, and the result goes to the operator with
plan B and approaches 2 and 3 reopened.

## Acceptance

On the lab VM, through the real agent, with SearXNG still installed but unused:

- the ten queries above, asked in chat, give on-topic answers with links that open;
- a last-week news question cites only articles from that week;
- with 4get stopped, the agent says search is unavailable and does not say nothing was found.

SearXNG is removed in the plan's last task, after this and the soak. The plan is pushed once, at the end.

## Risks

- **4get can stop working without notice.** It gets through by presenting itself as Firefox, down to
  the TLS handshake, to sites that try to refuse automated queries. The fallback covers one engine
  failing, not 4get breaking. The way back is a revert of the plan's commits, plus one line in
  `scripts/appliance_posture.sh` that generates `SEARXNG_SECRET`: a machine installed after them has no
  such key, and the old `compose.yaml` fails every command without it.
- **Third-party image.** `luuul/4get` is the image 4get's own docs and compose file use. It is
  published on Docker Hub, which limits anonymous pulls, and runs Apache's parent process as root. The
  digest pin fixes what runs, and Trivy scans it weekly. Building it ourselves is possible and is not
  proposed.
- **Privacy.** Queries go to DuckDuckGo, and to Startpage or Brave on a fallback, from the
  installation's own address. Today they go to Bing, Yahoo, Brave and Google.
- **Fewer general results.** About 10 instead of 24 to 59.

## Left to the plan

File layout in `internal/web`, the language table and the healthcheck command.
