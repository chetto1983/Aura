# SearXNG 2026.11.29 and the DuckDuckGo removal (2026-11-29)

Commits: `4069f4c14` (pin `ghcr.io/searxng/searxng:2026.11.29-254cb8159`, `general.contact_url`),
`89c3afac6` (the seven DuckDuckGo engines removed), `40a7a7fe0` (web_search reads
`unresponsive_engines`).

## Why

On the lab VM, with `2026.10.23-629368e40`, three web searches in one turn came back
`{"results":[]}` after about 3.2 s each. Every engine SearXNG asked was in
`unresponsive_engines`, and the model read the empty list as "nothing was found".

## What was measured

- **Old image against new, same network.** Six queries ran in parallel batches of three,
  against both images on the workstation:
  - `2026.11.29` answered in 0.3–1.6 s;
  - `2026.10.23` answered in 0.5–3.1 s;
  - the new image listed fewer unresponsive engines.
- **DuckDuckGo is suspended, whatever the version.** After a few queries DuckDuckGo
  suspended the instance on both images. This happened on the lab VM and on the workstation
  alike, so the cause is the network or DuckDuckGo's rate limit, not the version. The
  engines only added timeouts.
- **Without DuckDuckGo, on `2026.11.29`.** Twelve queries ran in parallel batches of three:
  - general searches listed no unresponsive engine, except wikidata once;
  - news searches still saw google news and reuters time out.
- **Correction, same evening, on the lab VM after the update.** "No unresponsive engine" did
  not mean "results".
  - In this image DuckDuckGo was the only general web engine enabled by default. Google, Bing,
    Brave, Yahoo, Qwant and the rest ship `disabled: true`.
  - After the removal, general searches had only wikipedia, wikidata, google cse and the
    translation engines left. Three of four lab VM queries returned 0 results (meteo Torino,
    cambio euro dollaro, ArcadeDB release), each after about 3.5 s of google cse and wikidata
    timeouts. News searches still answered: 5 to 38 results.
  - Probed one engine at a time from the lab VM, two queries each:

    | Engine | Results | Time |
    |---|---|---|
    | bing | 10 / 10 | 0.6–0.7 s |
    | brave | 20 / 19 | 1.4 s |
    | yahoo | 7 / 7 | 1.0–1.5 s |
    | yandex | 10 / 15 | 0.9 s |
    | google | none: timed out, then suspended | |
    | qwant | none: access denied | |
    | mwmbl | none: timed out | |

  - bing, brave and yahoo are now enabled in `searxng/settings.yml`. Eight workstation queries
    in a row then returned 26–54 results each.
  - Brave rate-limits early. In that run it answered "too many requests" from the fifth query
    on. In the review's run, minutes later, it did so from the first. bing and yahoo carried
    every query both times. wikidata timed out on most queries on both networks, adding one
    3 s wait before it is suspended.
  - All three engines are scraped, not called through an API. A change to their pages can
    break one without notice, which is why there are three. Every general search now goes to
    these three third parties.
- **The contact.**
  - Without `general.contact_url`, the new image refuses to load wikipedia, wikidata and
    openstreetmap. The log says `wikipedia engine requires general.contact_url
    (SEARXNG_CONTACT_URL)`.
  - With the project's address it boots with no engine load error.
  - Re-run on the same image:
    - `SEARXNG_CONTACT_URL=https://example.org/mine` boots clean;
    - `SEARXNG_CONTACT_URL=` (empty) brings the refusal back;
    - compose's bare `SEARXNG_CONTACT_URL:` leaves the variable unset in the container when
      `.env` does not set it.
- **The engine list.** The task review loaded the image's settings:
  - 348 engine definitions remain after the removal, and `/config` lists 253 loaded;
  - none of them is ddg, duckduckgo, ahmia, torch or radio browser;
  - wikipedia is loaded;
  - the User-Agent reads `SearXNG/2026.11.29+254cb8159 https://github.com/chetto1983/Aura`.

## What this does not show

- **Latency.** The measurements are small samples on two networks, not a benchmark. They do
  not predict the latency of another appliance's network.
- **The model's reading.** The agent reading `engines_unresponsive` as "unavailable" on the
  lab VM is a separate check, owed after this push.
- **The JSON shape.** The shape of `unresponsive_engines` comes from the image's source
  (`searx/webutils.py`), not from a captured response under real engine failures.
- **The updater.** The updater pulling the new pin onto an appliance was not observed here.
