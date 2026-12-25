# 2026-12-25 — RAM of the default stack, idle and under load

The README's hardware note rested on one measurement, 7 GB on a 16 GB mini PC on 2026-09-02,
taken before Gofer, the CRM and 4get joined the default stack. This run measures the stack
as `create-aura-appliance` installs it today.

## Tree and stack

- **Host:** a cloud container, 4 cores and 16,087 MiB of RAM, no swap. It is not the lab VM
  and not a mini PC.
- **Install:** an appliance installed with `create-aura-appliance`. It uses `compose.yaml` plus
  `compose.cpu.yaml` and no extra Compose profile, so neither a local LLM nor OCR-VL runs.
- **Aura image:** `ghcr.io/chetto1983/aura:edge`, digest `sha256:3f3ee0ec1477…`. Its revision
  label is `c63e57a3a`.
- **Containers up (18):**
  - Aura itself, plus Postgres, ArcadeDB, the ArcadeDB MCP server, Garage and Caddy.
  - The embedder, ingestion, speech-to-text (faster-whisper large-v3-turbo, int8) and
    text-to-speech (Kokoro).
  - 4get, Gofer, WhatsApp, the CRM and its worker and scheduler, cloudflared, autoheal.
- **Started on demand by Aura:** one person's box, the agent's browser and their two egress
  sidecars.
- **Model:** the model route is an OpenAI-compatible endpoint outside the stack, standing in
  for the cloud provider (the `aura-model-in-the-loop` hand endpoint). As with OpenRouter,
  its RAM is not on this host.
- **Data:** one operator, with sample data (mail, CRM, board, documents, memory).

## Method

- `docker stats --no-stream` is sampled every 5 s. It reports each container's cgroup
  memory without the reclaimable file cache.
- In the same loop, `free -m` reads the host's used memory. That figure includes dockerd and
  this session's own processes.
- The sampler and the analysis script are kept in the session scratchpad, not in the
  repository.

Phases:

1. **Idle:** 120 s, 4 minutes after `docker compose up -d`, every service healthy.
2. **Load:** 300 s.
   - A cockpit turn over `/agent/run`: `shell_exec` hashed 50 MB in the box, `tool_search`,
     `web_search` and `web_fetch`.
   - Three syntheses of about 1,500 characters each (Kokoro, voice `if_sara`).
   - Two transcriptions of the first clip they produced, 44 s of processing each.
   - A 40-article PDF uploaded through `/api/filemanager/upload` and extracted by ingestion.
3. **Browser:** 180 s. A cockpit turn loaded the browser tools and called
   `browser__agent_browser_open` and `browser__agent_browser_get_title`. Chromium started
   in the box.

## Results

| Phase | Containers, median | Containers, max | Without STT and TTS, max | Host used, max |
|---|---|---|---|---|
| Idle | 4,475 MiB | 4,478 MiB | 1,427 MiB | 5,178 MiB |
| Load | 4,829 MiB | 5,401 MiB | 1,625 MiB | 6,013 MiB |
| Browser | 5,203 MiB | 5,289 MiB | 2,067 MiB | 5,820 MiB |

Per-container peaks over all phases, in MiB:

| Container | Peak | Container | Peak |
|---|---|---|---|
| aura-tts | 2,097 | aura-crm | 113 |
| aura-stt | 2,090 | aura-arcadedb | 111 |
| aura-llama-embed | 501 | aura-postgres | 92 |
| agent browser (box) | 432 | aura-gofer | 39 |
| aura-crm-scheduler | 383 | person's box | 22 |
| aura-ingest | 221 | aura-4get | 19 |
| aura | 188 | aura-caddy | 14 |
| aura-crm-worker | 138 | aura-arcadedb-mcp | 12 |
| aura-whatsapp | 122 | garage, cloudflared, egress, autoheal | under 10 each |

**Reading:**
- **Measured peaks:** the containers never held more than 5.4 GiB together, and the host
  never used more than 6.0 GB of its 16 GB.
- **Upper bound:** adding up every container's own peak gives about 6.5 GiB, as if all of
  them peaked at once.
- **Where the memory goes:** speech is most of it. STT and TTS hold about 3 GiB idle and up
  to 4.2 GiB while working. Everything else stays at 1.4 to 2.1 GiB.
- **Each extra person who uses shell and browser** adds a box and a browser, about
  0.45 GiB at the peak seen here.

## Cloud only: speech and embeddings off the host

The same host and stack, with a second configuration:
- **Speech:** STT and TTS routed to cloud models (`AURA_STT_CLOUD_MODEL`, `AURA_TTS_MODEL`).
- **Embeddings:** routed through `POST /api/settings/embedding-route` to an OpenAI-compatible
  endpoint off the stack, after its preview. The endpoint was a stand-in on the host that
  answers 768-wide vectors in OpenRouter's catalogue shape; its RAM is not counted, as a
  provider's would not be.
- **Model:** the off-stack endpoint, as above.

What happened to the local containers:
- **Speech: Aura stopped `aura-stt` and `aura-tts` itself, but only after a restart.** The
  loop wants a sidecar while the boot route OR the saved route uses it
  (`cmd/aura/serve_sidecars.go`). With the rows saved and Aura still running, both stayed up.
  After `docker restart aura` both were stopped within a second of boot.
- **Embeddings: nothing stops `aura-llama-embed`.** `internal/localsidecars` manages only STT
  and TTS. With the cloud route applied it kept running, healthy and unused. It was stopped
  by hand for this measurement.
- **The cloud route was really used.** The stand-in endpoint logged requests from ingestion
  (a PDF uploaded and indexed), from Aura (`document_search`, `memory_recall`) and from the
  memory sidecar, all with `aura-llama-embed` stopped.

| Phase | Containers, median | Containers, max | Host used, max |
|---|---|---|---|
| Idle, 120 s | 1,130 MiB | 1,141 MiB | 2,087 MiB |
| Load, 300 s | 1,498 MiB | 1,716 MiB | 2,620 MiB |

**What the load ran:**
- A cockpit turn with `memory_recall`, `document_search`, `shell_exec` (an 80 MB hash in the
  box), the browser tools (Chromium started, navigation refused by the proxy's certificate),
  and a refused `memory_upsert_fact` (wrong arguments, nothing written).
- A second PDF uploaded and indexed during the turn.

**Peaks under load,** in MiB:
- The agent browser 375, ingestion 233, the CRM scheduler 208, Aura 191, ArcadeDB 160.
- The CRM worker and the CRM 138 and 122, WhatsApp 117, Postgres 94, Gofer 57, the box 33.
- Everything else under 20.

**Reading:** with speech and embeddings in the cloud, the stack holds about 1.1 GiB idle and
stayed under 1.7 GiB while working, the agent browser included. That is about a third of the
default stack's figure. The host's own use, dockerd and this session's processes included,
stayed under 2.7 GB.

## Bring-up finding, fixed

`aura-stt` could not start here: faster-whisper downloads its model from the Hugging Face hub
on first start, and the container did not trust this host's TLS-inspecting proxy. For the
first measurement, the model was fetched once into the `aura-stt-models` volume with the
proxy's CA mounted.

The installer now places the model itself (`ensure_stt_model`, `scripts/fetch_stt_model.sh`),
fetched with the host's curl and pinned by commit, size and SHA-256. It was checked on this
host:
1. The volume was removed.
2. `ensure_stt_model` placed the five files in 30 s.
3. `aura-stt` started healthy, with no restart and no CA added.
4. It transcribed the synthesized clip correctly.

## What this does not prove

- **No real model.** No real cloud model ran, and the stand-in endpoint's replies were
  canned. Aura's own memory under a long, real conversation is not measured.
- **The web legs failed on this network.** `web_search` answered `engines_unresponsive` and
  `web_fetch` answered `http_error`. The browser's navigation failed on the proxy's
  certificate. So 4get never served a result and no page was rendered: the browser figure is
  Chromium started, not Chromium on a heavy page.
- **The integrations were idle.**
  - Gofer synced no real account and WhatsApp was not paired.
  - cloudflared ran idle, with no tunnel enabled.
  - Studio was not used. It runs off-host and would add no local RAM.
- **Not the lab VM and not a mini PC.** The results come from one host, a 5 s sampling
  interval (a shorter spike can be missed) and one identity.
- **Local LLM and OCR-VL** profiles were off. A local model needs its own sizing.
- **No real cloud speech or embedding provider.** The speech models were never called, and
  the embedding stand-in's vectors carry no meaning. What is measured is the local side of a
  cloud setup, not the provider's latency or a retrieval's quality.
