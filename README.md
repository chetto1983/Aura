<div align="center">

<img src="public/brand/aura-3d-idle.webp" alt="Aura, the 3D A-shaped mascot" width="160" height="160" />

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="public/brand/aura-logotype-reversed.svg" />
  <img src="public/brand/aura-logotype.svg" alt="Aura" width="282" height="91" />
</picture>

**A self-hosted AI assistant for office work, written in Go.**

It reads and drafts mail, answers from your documents, keeps a CRM and a board up to
date, remembers what it is told, and asks before it sends or deletes anything for good.
It runs on a machine you control, with the model provider you choose.

[![CI](https://github.com/chetto1983/Aura/actions/workflows/ci.yml/badge.svg?branch=master)](https://github.com/chetto1983/Aura/actions/workflows/ci.yml)
[![CodeQL](https://github.com/chetto1983/Aura/actions/workflows/codeql.yml/badge.svg?branch=master)](https://github.com/chetto1983/Aura/actions/workflows/codeql.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go)](go.mod)

[What is Aura?](#what-is-aura) · [What it does](#what-it-does) · [Architecture](#architecture) · [Quick Start](#quick-start) · [Docs](#documentation) · [Development](#development) · [Community](#community)

<a href="https://buymeacoffee.com/chetto983">
  <img src="https://media3.giphy.com/media/TDQOtnWgsBx99cNoyH/giphy.gif" alt="Buy me a coffee" width="60" height="60" />
</a>

</div>

---

## What is Aura?

Aura is a multi-user AI assistant you host yourself. One Go binary holds the agent,
its tools, the CLI, the Telegram channel and the web app (called the cockpit in the
code and the docs). Each person signs in to their own identity, with their own memory
database, files and sandbox. Docker Compose runs Postgres, ArcadeDB, Garage, the
embedder, document ingestion, web search, voice, mail and the CRM alongside it.

You pick the model in the web app's settings: OpenRouter (the default), a ChatGPT
plan, the bundled llama.cpp server, or Ollama. Keeping the data local does not keep a
cloud model offline: a cloud provider receives the context Aura sends it. With a local
model, nothing leaves the machine to produce an answer.

> **Hardware:** a mini PC with 16 GB of RAM is enough. On a 4-core, 16 GB host the
> default stack, Gofer and the CRM included, used 4.4 GiB idle and at most 5.4 GiB while
> it chatted, transcribed, spoke and indexed a document; the host's own use peaked at
> 6.0 GB. Speech-to-text and text-to-speech are about 3 to 4 GiB of that: with speech and
> embeddings routed to the cloud, the stack held 1.1 GiB idle and stayed under 1.7 GiB while
> working. A person's agent browser adds about 0.4 GiB (2026-12-25,
> [measurement](docs/superpowers/verification/2026-12-25-default-stack-ram.md)). No local
> LLM runs by default: inference goes to the provider you choose.

<div align="center">

<img src="public/demo.gif" alt="Aura's web app: the agent stores a birthday in its memory graph and schedules a reminder, then a new chat answers from memory" width="820" />

<sub>A real run on a local stack: Aura stores the fact in its memory graph, loads the deferred
<code>task</code> tool and schedules the reminder; a new chat then answers from memory, with
provenance. Model replies were written by Claude through an OpenAI-compatible endpoint;
waiting time is trimmed.</sub>

</div>

## What it does

What the people using it see:

- **Mail, calendar and contacts.** Gmail, Microsoft 365/Outlook, iCloud, IMAP and JMAP accounts in one inbox, through the bundled Gofer. Aura summarises, searches and drafts replies, and tells you when something important arrives.
- **A morning summary.** Mail to read, deadlines and the day's tasks, at the hour you choose. Reminders and recurring jobs run on their own through one `task` tool (`at | every | cron`), and each result goes back to the conversation that asked for it.
- **Documents with their source.** Uploaded contracts, price lists and quotes are indexed; answers cite the file and the passage. The library suggests type, counterparty and labels, finds duplicates, and has a trash you can empty. `document_open` hands the whole file to the agent for sums and conversions.
- **Memory.** Facts about customers, contacts and agreements, each with its source and the time it holds from, in a graph you can browse. A wrong fact is corrected by saying so.
- **CRM and board.** Companies, people, deals and tasks in a CRM (Relaticle), and a column board for each person's work. Aura updates both while you talk.
- **Office files, photos and video.** The agent creates and edits spreadsheets, Word documents, decks, PDFs, photos and video through the Craft apps, inside the person's sandbox. Pages and files it makes open beside the chat; point at a part to ask for a change, or share a page by link.
- **The web.** Search through a bundled 4get, page reading, and a browser you can watch live (preview).
- **Studio.** Image and video generation over OpenRouter, paid per use with your own key ([docs/STUDIO.md](docs/STUDIO.md)).
- **Channels.** The web app installs on a phone with notifications, and has a voice mode with the 3D Aura. Telegram takes voice notes, photos and documents. WhatsApp sends only, through an unofficial client.
- **Confirmation before what cannot be undone.** Sends (mail, invitations, RSVPs), permanent deletions and unsubscribes wait for a card that shows every value it approves. Reads, edits of your own data, moves to the trash and memory changes run without asking. Stop halts a run, and says what became of a message it held.

How it works underneath:

- **Agent loop.** Streaming turns with shared step and time budgets, steering mid-turn, context compaction, and a router that sets the reasoning effort the active model supports.
- **Deferred tools.** Large tool schemas, mounted MCP servers' tools included, load on demand through `tool_search`, so the manifest stays small.
- **One sandbox per identity.** Shell and file tools always run in the person's own box, which has no host mount and no Docker socket, behind an egress floor. Files come back over the channel (`send_file`), never as a path.
- **Graph memory.** ArcadeDB holds facts, sources and validity windows; historical paths return their supporting facts. Conversations live in Postgres, with a derived recall index.
- **Multi-user.** Authula sign-in (a password, plus an authenticator-app step for accounts that turn it on), one ArcadeDB database per identity enforced by the server, capability grants, and an admin audit view.
- **Extension.** Skills the agent can write and run, plugins, and further MCP servers, each connected per identity.
- **Operations.** Nightly Postgres backups kept 14 days, hourly ArcadeDB backups, a restore drill, optional Cloudflare remote access, and edge appliances that install new builds on an admin's request or once idle.

Where Aura sits next to Open WebUI and LibreChat: [docs/COMPARISON.md](docs/COMPARISON.md).

## Architecture

```text
Transport & UX     cmd/aura (CLI) · channels (+telegram) · agui (SSE) · webui (embedded SPA) · webauth (Authula) · setup · askuser
Agent runtime      agent (LlmAgent, Budget, Events, hooks, workflow Seq/Par/Loop) · runner · swarm · steer
Tools & MCP        agent/tools (registry, deferred, tool_search, fs/shell/web/skill/board) · agent/mcptools · mcp (+manager) · mcpoauth · sandbox · gateway (approvals)
Intelligence       llm (+openai_compat) · chatgptplan · semindex (embed-index core) · reasoningtrace · scoring · multimodal · mediagen
Capabilities       web · browsercontrol · skills · cron · onboarding · documents · board · gofermail · mailfollow · push · share · retention
Persistence        db (Postgres+sqlc) · arcadedb (memory + retrieval) · conversations · identity · objectstore · secret · settings
Observability      obs · agent/panicobs · reasoningtrace · toolinvocations · cachemetrics
```

## Tech stack

| | |
|---|---|
| **Language** | Go 1.27 |
| **Persistence** | Postgres (sqlc, pgx) + ArcadeDB (graph memory, full-text + LSM vector index) + Garage (S3 object store) |
| **Models** | Default DeepSeek-V4 Flash via OpenRouter; also a ChatGPT plan, the bundled llama.cpp server (Gemma 4 12B QAT, `localllm` profile) or Ollama. The active profile (provider, model, budgets) is hot-reloaded from the web app's settings, no restart |
| **Web app** | React SPA embedded in the binary, served behind Caddy and the Authula sign-in |
| **Tests** | Unit, property, race, leak, mutation, live integration, and browser tests; owned-surface coverage **≥85%** |
| **CI** | build/vet/lint · CodeQL · `-race` + goleak · db/ArcadeDB/embed integration · MUSR two-identity E2E · web lint/test/mutation/Playwright · critical mutation ≥70% killed |
| **Distribution** | Docker Compose appliance; `edge` tracks master, `v1.2.0` is the latest tagged release (checked 2026-12-25) |

## Project structure

```text
cmd/aura/                CLI entry and subcommands
cmd/arcadedb-mcp/        Aura's own ArcadeDB memory MCP server
cmd/aura-*/              sidecar binaries (Cloudflare and ingest supervisors, media index, file cards)
internal/                the runtime, one package per concern (see Architecture)
web/                     React web app, embedded into the binary from internal/webui/dist
services/ingest/         document ingestion sidecar
packages/create-aura/    the npx installer (create-aura-appliance)
docker/ deploy/ caddy/   image builds, systemd units and the updater, Caddy front door
scripts/                 install, smoke, restore drill, coverage, file-size cap
docs/                    install, architecture, capabilities, release and backup guides
docs/superpowers/        specs, plans, the roadmap and the dated verification runs
.planning/               archive of the planning before 2026-10-09
```

## Quick Start

You need Docker on the target (4 CPU cores, 14 GiB usable RAM, 20 GiB free disk) and
Node.js 22.13+ on the workstation. The installer generates `.env`, downloads the Compose
assets and starts the stack, locally or on a Linux host over SSH:

```bash
npx create-aura-appliance                 # local
npx create-aura-appliance --mode remote   # Linux target over SSH
```

Then open `https://<host>`, create the first user (the operator), and let the first-run
setup pick the model route, the OpenRouter key and the optional Telegram bot.

Windows (Docker Desktop), the curl installer, release channels, the local CA, updates
and WhatsApp pairing: [docs/INSTALL.md](docs/INSTALL.md).

## Documentation

| Doc | For |
|---|---|
| [docs/INSTALL.md](docs/INSTALL.md) | Install and run it on Linux, macOS or Windows: release channels, first access, updates, sidecars |
| [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | How the system is built: layers, turn lifecycle, invariants |
| [docs/TECHNICAL_OVERVIEW.md](docs/TECHNICAL_OVERVIEW.md) | For a CTO or due diligence: the problem, what differs, maturity |
| [docs/CAPABILITIES.md](docs/CAPABILITIES.md) | What ships, what is in progress, what is planned |
| [docs/STUDIO.md](docs/STUDIO.md) | Image and video generation, photo and multi-track video editing |
| [docs/COMPARISON.md](docs/COMPARISON.md) | How Aura compares with Open WebUI and LibreChat |
| [docs/CLI.md](docs/CLI.md) | Every `aura` subcommand |
| [docs/BACKUP-RESTORE.md](docs/BACKUP-RESTORE.md) | Backup schedules, restore drill, manual restore, recovery scope |
| [docs/release-readiness.md](docs/release-readiness.md) | How a release is cut: the eleven-report exact-SHA gate, operational checks |
| [CLAUDE.md](CLAUDE.md) · [prd.md](prd.md) | Engineering guidance · product requirements (source of truth) |

## Development

Go from [`go.mod`](go.mod), Docker and a POSIX shell (Linux, or WSL on Windows):

```bash
git clone https://github.com/chetto1983/Aura.git
cd Aura
cp .env.example .env
make tools && lefthook install
make quality                    # vet + lint + deadcode + race + vuln + build, no containers
make db-migrate memory-up       # bring the stack up
make quality-full               # quality + coverage gate
```

Source builds, the local image, make targets and the review discipline:
[CONTRIBUTING.md](CONTRIBUTING.md). Report vulnerabilities privately per
[SECURITY.md](SECURITY.md), never in a public issue.

## Community

Questions, ideas and setups live in
[GitHub Discussions](https://github.com/chetto1983/Aura/discussions), which the web
app's header also links to.

| Where | For |
|---|---|
| [Q&A](https://github.com/chetto1983/Aura/discussions/categories/q-a) | Install, configuration and "how do I…" questions |
| [Ideas](https://github.com/chetto1983/Aura/discussions/categories/ideas) | Capabilities you would like, before they are a scoped feature request |
| [Show and tell](https://github.com/chetto1983/Aura/discussions/categories/show-and-tell) | Your Aura deployment, skills and workflows |
| [Announcements](https://github.com/chetto1983/Aura/discussions/categories/announcements) | Releases and changes worth knowing about |
| [Issues](https://github.com/chetto1983/Aura/issues/new/choose) | A reproducible bug or a scoped feature request |

## License

[MIT](LICENSE) Copyright 2026 Davide Marchetto.
