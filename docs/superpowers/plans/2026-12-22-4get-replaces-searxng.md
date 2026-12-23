# 4get replaces SearXNG: Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `web_search` answers through a self-hosted 4get container, with a second engine behind the
first, and SearXNG leaves the stack.

**Architecture:** A `fourget` service on `aura-web`. `internal/web` keeps `Client.Search`; behind it, a
pure function picks two routes (engine + parameters) for a search, and the client tries them in order.
SearXNG stays installed and unused through Task 1 and is removed in Task 2.

**Tech Stack:** Go 1.27, `net/http`, Docker Compose, bash (updater), React (result card).

**Spec:** [docs/superpowers/specs/2026-12-22-4get-replaces-searxng-design.md](../specs/2026-12-22-4get-replaces-searxng-design.md)

## Global Constraints

- Image: `luuul/4get:1.0.69@sha256:cf8a433dbea61d1f92aea1e46d8f62b3983526813eb4e0051df138da8bdf4b65`.
- Service `fourget`, container `aura-4get`, network `aura-web`, published on
  `127.0.0.1:${AURA_FOURGET_PORT:-18081}:80`, label `autoheal: "true"`, no secret, no mounted file.
- `FOURGET_URL` is the base URL (`http://fourget:80` in compose, `http://127.0.0.1:18081` on the host).
  Empty means "not configured" when a search runs, never a boot error.
- Only `status == "ok"` is an answer. Any other `status` is a failed engine, and its text never reaches
  the model or a log line above debug.
- Reasons: `search_not_configured`, `search_unreachable`, `engines_unresponsive`.
- Both engines share `AURA_WEB_SEARCH_TIMEOUT_SEC`; the first gets at most half.
- No file above 600 lines. No provider switch.
- Commit by pathspec: other sessions work in this tree.

## Review Focus

- A query with a quoted phrase, a colon or the word "email": it must not go to DuckDuckGo first.
- The first engine hangs instead of failing: the second still gets its half of the deadline.
- 4get answers from another engine than the one asked for: it counts as a failure, not as results.
- A last-week news search where the fallback returns old or undated articles: they are not shown.
- The person stops the turn during the first engine's call: no second call is made.

Each has a named test in Task 1.

## Decisions taken while writing this plan

- **The soak gates Task 2, not Task 1** (operator, 2026-12-22). SearXNG is not removed until the
  72-round soak passes and the operator says go.
- **Task 1 can ship alone.** A peer session's push would carry it to appliances. That is safe: the
  updater's `docker compose up -d` creates `fourget`, and SearXNG keeps running, unused.
- **No retry on the same engine.** The fallback replaces today's second attempt.
- **One day of slack on news periods** (week = 8 days), because engines round relative dates.
- **`lab_vm_deploy.sh` learns to bring up a compose service.** Today it changes only images, and the
  VM's compose file does not know `fourget`.

## File structure

| File | Responsibility |
|---|---|
| `internal/web/search.go` (new) | `SearchParams`, `Result`, `ResultMetadata`, `Client.Search`, cache, domain and period filters |
| `internal/web/fourget.go` (new) | routes, language table, HTTP call, decoding one engine's answer |
| `internal/web/searxng.go` (deleted) | its generic helpers (`siteRewrite`, `validHostname`, `domainAllowed`) move to `search.go` |

---

### Task 1: web_search answers through 4get

**Files:**
- Create: `internal/web/search.go`, `internal/web/fourget.go`, `internal/web/search_test.go`,
  `internal/web/fourget_test.go`, `internal/web/fourget_integration_test.go`
- Delete: `internal/web/searxng.go`, `internal/web/searxng_test.go`, `internal/web/searxng_integration_test.go`
- Modify: `internal/web/errors.go`, `internal/web/doc.go`, `internal/config/config.go`,
  `internal/config/config_web.go`, `internal/agent/tools/web_search.go`, `internal/agent/display/web.go`,
  `internal/obs/catalog.go`, `cmd/aura/web.go`, `cmd/aura/main.go`, `cmd/aura/exit_codes.go`,
  `compose.yaml`, `.env.example`, `.github/workflows/ci.yml` (job `web-integration-test`),
  `scripts/web_search_smoke.sh`, `scripts/lab_vm_deploy.sh`, `scripts/payload_manifest.txt` (generated), `prd.md`
- Test: `internal/config/config_test.go`, `internal/agent/tools/web_search_test.go`,
  `internal/agent/tools/web_fetch_test.go`, `internal/agent/tools/testdata/deferred_manifest.json` (generated),
  `cmd/aura/compose_autoheal_test.go`, `cmd/aura/container_artifacts_test.go`,
  `cmd/aura/image_pin_artifacts_test.go`, `cmd/aura/cli_inventory_test.go`, `cmd/aura/cli_smoke_rows_test.go`

**Interfaces:**
- Consumes: `config.Config.WebSearchTimeoutSec`, `Client.cache`, `Client.userAgent()`.
- Produces: `config.Config.FourgetURL string`; `func (c *Client) Search(ctx context.Context, p SearchParams) ([]Result, error)`
  (unchanged); `ResultMetadata` without `Score`; `ReasonSearchNotConfigured`, `ReasonSearchUnreachable`.

Routes, with the exact parameters 4get reads:

| Search | First | Second |
|---|---|---|
| general | `web`, `ddg` | `web`, `startpage` |
| general with a valid domain, or a query containing `:`, `"`, `@` or `email` | `web`, `startpage` | `web`, `ddg` |
| news | `news`, `ddg` | `news`, `brave` |
| news with a valid domain | `web`, `startpage` | `web`, `ddg` |

| Parameter | `ddg` web | `ddg` news | `startpage` web | `brave` news |
|---|---|---|---|---|
| period | `newer=YYYY-MM-DD` | `date=d\|w\|m`; year: none | `time=d\|w\|m\|y` | none |
| `country` for it, en, de, fr, es, pt, nl, pl | `it-it us-en de-de fr-fr es-es pt-pt nl-nl pl-pl` | same | `it_IT en_US de_DE fr_FR es_ES pt_PT nl_NL pl_PL` | `it us de fr es pt nl pl` |

`language` is matched on its first subtag, lower-cased (`it-IT` → `it`). A language outside the table
sends no `country`.

- [x] **Step 1: Amend the PRD.** In `prd.md` §12, one dated paragraph (`2026-12-22`): the ten-query
  comparison, the CAPTCHA on operator queries, the routes above, and what the measurement does not
  prove (one address, one day). It cites the spec. Commit it alone.

- [x] **Step 2: Write the route tests** in `fourget_test.go`, over a pure function:

```go
type route struct {
	endpoint string // "web" or "news"
	engine   string // 4get's scraper name
	params   url.Values
}

func routes(p SearchParams, now time.Time) [2]route
```

`TestRoutes`, table-driven at `now = 2026-12-22T10:00:00Z`; it compares endpoint, engine and the full
`params.Encode()` of both routes:

| Case | First | Second |
|---|---|---|
| `meteo Torino`, language `it-IT` | web ddg `country=it-it` | web startpage `country=it_IT` |
| `Go generics`, language `xx` | web ddg, no `country` | web startpage, no `country` |
| `"hybrid search" ArcadeDB` | web startpage | web ddg |
| `email marketing` | web startpage | web ddg |
| `C++ std::move` | web startpage | web ddg |
| `manovra`, domains `ansa.it`, `corriere.it`, week | web startpage `s=manovra (site:ansa.it OR site:corriere.it)`, `time=w` | web ddg, same `s`, `newer=2026-12-15` |
| `manovra`, domains `https://x/y` (invalid) | web ddg `s=manovra` | web startpage |
| news `manovra`, week | news ddg `date=w` | news brave, no period |
| news `manovra`, year | news ddg, no period | news brave |
| news `manovra`, domains `ansa.it`, day | web startpage `time=d` | web ddg `newer=2026-12-21` |

Every route also carries `s` and `scraper`.

- [x] **Step 3: Write the search tests** in `search_test.go`, against an `httptest` server that answers
  per `scraper`. Port `TestValidHostname`, `TestDomainAllowed` and `TestConvIDFrom` unchanged. New tests:

| Test | Set-up | Assertion |
|---|---|---|
| `TestSearch_MapsResults` | `date: 1797673440`, `include_metadata` | `published_at == "2026-12-19T09:44:00Z"`, `engine == "duckduckgo"`, `category == "general"`; without metadata, `Metadata == nil` |
| `TestSearch_DropsResultsWithNoHost` | urls `f`, `http:///go/v1/x`, `https://a.it/1` | only `https://a.it/1` |
| `TestSearch_FallsBackWhenAnEngineFails` | ddg: HTTP 200, `status: "DuckDuckGo returned an image captcha"` | startpage's results; two calls |
| `TestSearch_FallsBackWhenAnotherEngineAnswered` | asked `ddg`, `npt: "startpage2.x"` | falls back; `npt: null` and `npt: "ddg22.x"` are accepted |
| `TestSearch_NoResultsIsAnAnswer` | ddg: `ok`, empty list | `[]`, one call |
| `TestSearch_BothEnginesFail` | both CAPTCHA | `engines_unresponsive`, message without "captcha"; a repeat calls the server again (not cached) |
| `TestSearch_Unreachable` | closed server; and a 502; and an HTML body | `search_unreachable` |
| `TestSearch_NotConfigured` | empty `FourgetURL` | `search_not_configured` |
| `TestSearch_SlowFirstEngineLeavesTimeForTheSecond` | 2 s deadline, ddg never answers | startpage's results in under 2 s |
| `TestSearch_CancelledCallMakesNoSecondCall` | cancel during the ddg call | error; one call |
| `TestSearch_NewsKeepsOnlyThePeriod` | week; ddg fails; brave has dates 3 days, 20 days, null | only the 3-day article |
| `TestSearch_NewsWithoutPeriodKeepsUndated` | no period, one null date | it is kept |
| `TestSearch_DomainPostFilter` | domains `ansa.it`; urls on `ansa.it`, `www.ansa.it`, `notansa.it` | the first two |

Reason rule: `engines_unresponsive` when at least one engine answered with a 4get `status`, otherwise
`search_unreachable`.

- [x] **Step 4: Run them and see them fail.** From WSL:
  `time go test -race -count=1 -run 'TestRoutes|TestSearch_|TestValidHostname|TestDomainAllowed|TestConvIDFrom' ./internal/web/`
  Expected: build failure, `routes` undefined.

- [x] **Step 5: Implement** `search.go` and `fourget.go`, and delete the three `searxng*` files.
  `func (c *Client) ask(ctx context.Context, r route) ([]fourgetResult, error)` makes one call; keep
  today's 4 MiB body limit, `DisableKeepAlives` and User-Agent. Cite `scraper/ddg.php` in the comment on
  the operator-query rule, and `lib/frontend.php` on the `npt` check.

- [x] **Step 6: Run them again.** Same command. Expected: `ok`. Then `go vet -tags web_integration ./internal/web/`.

- [x] **Step 7: Move the callers.** Config field and tests; `aura web doctor` prints `FOURGET_URL` and
  "4get probe failed"; the smoke script reads `FOURGET_URL`; `Score` leaves `display/web.go`. In the
  tool spec, "score" leaves the metadata description and these texts are exact:
  - Summary: `Search the public web.`
  - Description opening: `Search the public web and get back a ranked list of {title, url, snippet} results, about 10 for a general search. `
  - `max_results`: `Optional cap on the number of results returned. A general search returns about 10 to 20, a news search up to 25.`

  Regenerate `deferred_manifest.json` with the command its test prints.

- [x] **Step 8: Add the service.** `compose.yaml`: `fourget` beside `searxng`, healthcheck
  `curl -fsS -o /dev/null http://127.0.0.1/ami4get` (interval 10s, timeout 5s, retries 10,
  start_period 20s), `FOURGET_PROTO: http`; `aura` gets `FOURGET_URL: http://fourget:80` in place of
  `SEARXNG_URL`. Update `composeServices`, the autoheal lists (120 s window) and the pin test
  (`^luuul/4get:\d+\.\d+\.\d+@sha256:[0-9a-f]{64}$`). `.env.example`: `FOURGET_URL`,
  `AURA_FOURGET_PORT`. Regenerate the payload manifest.

- [x] **Step 9: Move the live tier.** `fourget_integration_test.go` keeps `TestMain` and
  `TestFetch_Live`. `TestSearch_Live` runs one general, one `domains` and one news search: it passes on
  results or `engines_unresponsive`, and fails on `search_unreachable`. The CI job starts `fourget`,
  waits for `aura-4get` healthy and exports `FOURGET_URL=http://127.0.0.1:18081`.

- [x] **Step 10: Teach the lab deploy.** `lab_vm_deploy.sh aura|ingest|all [service...]`: it ships the
  commit's `compose.yaml` to `/opt/aura/lab/compose.yaml`, uses it in place of `/opt/aura/compose.yaml`,
  and runs `compose up -d --no-deps --pull missing <service...>` before restarting aura. With no service
  named, only the compose file used changes. Check with `bash -n` and `shellcheck`.

- [x] **Step 11: Run the touched tests**, two commands side by side from WSL:
  `go test -race -count=1 -run 'WebSearch|WebFetch|Manifest|Golden' ./internal/agent/tools/` and
  `go test -count=1 -run 'Autoheal|ComposePins|ThirdPartyImages|AuraServiceCanResolve|ProductionContainerArtifacts|RetiredEnvKeys|CLI' ./cmd/aura/`,
  then `./internal/config/`, `./internal/obs/` and `./internal/agent/display/`. Expected: `ok`.

- [x] **Step 12: Commit** by pathspec: `Answer web_search through 4get`.

- [x] **Step 13: E2E on the lab VM.** `bash scripts/lab_vm_deploy.sh aura fourget`, then in the cockpit
  through Claude in Chrome:
  - the spec's ten queries, asked as questions: note engine, relevance and one opened link each;
  - one question limited to a site, and one with a quoted phrase: Startpage answers;
  - "notizie dell'ultima settimana su …": every cited article is from that week;
  - `docker stop aura-4get`, one search: the agent says search is unavailable; then `docker start`.

  Write `docs/superpowers/verification/2026-12-22-4get-web-search.md`, with what it does not prove.
  Stop and go through it with the operator.

---

### Task 2: SearXNG leaves the stack

**Started on 2026-12-22 on the operator's word, without the soak** ("già adesso funziona meglio"): 2 of its
72 rounds had run, with 30 of 30 searches answered. It was to start only once the soak had passed.

**Files:**
- Delete: `searxng/settings.yml`, `searxng/limiter.toml`
- Modify: `compose.yaml`, `.env.example`, `.dockerignore`, `.goreleaser.yaml`, `lefthook.yml`,
  `.github/workflows/ci.yml`, `.github/workflows/skills.yml`, `.github/dependabot.yml` (comments),
  `scripts/install.sh`, `scripts/install_env.sh`, `scripts/payload_manifest.txt` (generated),
  `scripts/security_scan/pins.sh` (comment), `internal/obs/catalog.go`, `deploy/aura-image-update.sh`,
  `deploy/aura-update-consent.sh`, `web/src/chat/displays/WebResultDisplay.tsx`,
  `web/src/chat/displays/types.ts`, `internal/webui/dist` (rebuilt), `prd.md`, `README.md`,
  `SECURITY.md`, `docs/INSTALL.md`, `docs/CAPABILITIES.md`, `docs/TECHNICAL_OVERVIEW.md`,
  `docs/dependency-updates.md`, `.claude/skills/babysit/SKILL.md`,
  `.claude/skills/aura-model-in-the-loop/env.e2e.sh`
- Test: `cmd/aura/compose_autoheal_test.go`, `cmd/aura/container_artifacts_test.go`,
  `cmd/aura/distribution_artifacts_test.go`, `cmd/aura/image_pin_artifacts_test.go`,
  `internal/stackhealth/observer_test.go`, `web/src/chat/displays/__tests__/WebResultDisplay.test.tsx`
- Create: `cmd/aura/searxng_retired_artifacts_test.go`, `scripts/aura_update_searxng_retire_test.sh`

**Interfaces:**
- Consumes: Task 1's `fourget` service.
- Produces: `retire_searxng` in `deploy/aura-update-consent.sh`, called after `retire_pim`.

- [x] **Step 1: Record the soak.** Add `soak.py report` to the verification file, amend `prd.md` §12 with
  the numbers, commit.

- [x] **Step 2: Write the failing tests.**
  - `TestSearxngIsRetired`: `compose.yaml`, `.env.example`, `scripts/install.sh`,
    `scripts/install_env.sh` and `.goreleaser.yaml` contain no `searxng` in any case.
  - `aura_update_searxng_retire_test.sh`, on `aura_update_pim_retire_test.sh`'s docker stub: with
    `aura-searxng` and its image present, both go; with neither, docker removes nothing; when docker
    refuses, the function still returns 0 and logs it.

- [x] **Step 3: Run them and see them fail.**

- [x] **Step 4: Remove SearXNG** from the files above. `retire_searxng` removes the container
  `aura-searxng` and the images of `ghcr.io/searxng/searxng` and `searxng/searxng`; it has no volume to
  name. It shares `pim_remove`, renamed `retired_remove`. Add its stub wherever a test script stubs
  `retire_pim`. An appliance's leftover `SEARXNG_SECRET` stays in its `.env`.

- [x] **Step 5: Drop the relevance meter** (done in
  [2026-12-22-sources-like-openbot.md](2026-12-22-sources-like-openbot.md), Task 2) from the result card and its type: nothing sends `score` since
  Task 1. Check first that no other session holds `web/src` or `internal/webui/dist`, then rebuild from
  `D:\Aura\web`.

- [x] **Step 6: Run the touched tests**: the two new ones, the updater's three stub scripts, the
  artifact tests in `cmd/aura`, `internal/stackhealth`, and vitest on the touched spec file. Then
  `git grep -il searxng`: only history (`docs/`, `CHANGELOG.md`, `prd.md`, `.planning/`), the spike skill
  sources and the retirement step itself may remain.

- [x] **Step 7: Commit** by pathspec: `Remove SearXNG`.

- [x] **Step 8: E2E on the lab VM.** Deploy, run `retire_searxng` as the updater would, check that
  `aura-searxng` is gone and one search still answers. Remove the soak: crontab line, container
  `spike-4get`, `~/spike-4get`. Update the verification file.

- [x] **Step 9: Final whole-branch review, then push** with the WSL recipe in CLAUDE.md, and watch CI on
  the pushed SHA.
