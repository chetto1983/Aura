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

## Bring-up finding

`aura-stt` could not start here: faster-whisper downloads its model from the Hugging Face hub
on first start, and the container did not trust this host's TLS-inspecting proxy. The model
was fetched once into the `aura-stt-models` volume with the proxy's CA mounted, and the
service then started healthy.

On a network that inspects TLS, the appliance's speech-to-text would hit the same wall. Its
first start also needs the hub to be reachable.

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
  - Studio and cloud speech were not used. They run off-host and would add no local RAM.
- **Not the lab VM and not a mini PC.** The results come from one host, a 5 s sampling
  interval (a shorter spike can be missed) and one identity.
- **Local LLM and OCR-VL** profiles were off. A local model needs its own sizing.
- **Cloud speech does not free the local sidecars.** A setup that routes speech to
  OpenRouter still starts `aura-stt` and `aura-tts` in the default stack, so the 3 GiB stays
  unless they are stopped. That stop was not measured.
