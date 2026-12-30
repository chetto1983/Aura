# Aura — Capabilities

Reviewed against the current source on 2026-09-07; rows for capabilities added since were
checked against the source on 2026-10-03, and the office-work rows below on 2026-12-25. **Implemented** means a production
path exists, not that every configuration has been independently accepted for launch.
Release evidence is governed by [Release readiness](release-readiness.md).

## Agent and operator surfaces

| Capability | Current behavior | Boundary |
|---|---|---|
| Conversations | Web, CLI and Telegram share the turn runtime and durable history | Channel-specific delivery and authentication still apply |
| Streaming and steering | Stream results, interrupt/cancel, and submit steering to a live turn | Disconnecting a browser is distinct from stopping the run |
| Context management | Reuse persisted compaction, compact when configured, and enforce a hard context budget | Compaction may call a model; fallback truncation is reported |
| Tools | Files, terminal, web, documents, image/video generation, scheduling, skills and MCP tools | Tool policy, granted capabilities and sandbox routing determine execution |
| Deferred discovery | Load large tool schemas through `tool_search` | A deferred tool remains discoverable; it is not a hidden/removed operation |
| Delegation | Bounded foreground/background workers, status and durable outcomes | Results belong to their originating conversation; external delivery is explicit |
| Scheduler | Reminders, agent jobs and maintenance; operator inspection and control | Job approval and notification behavior depend on the job and owning route |
| Voice | Spoken input and spoken replies in the web cockpit, and a voice mode with the 3D Aura; Telegram voice notes | Local faster-whisper STT and Kokoro TTS sidecars by default; a configured OpenRouter speech model replaces either |
| Studio | Image and video generation over OpenRouter media models, saving to the per-identity library | Generation is billed by the provider |
| Documents, photos and video | Spreadsheets, Word documents, decks, PDFs, photos and video sequences edited by the agent through the GridCraft, WordCraft, DeckCraft, PdfCraft, PhotoCraft and FilmCraft MCP servers, and by hand in the cockpit through the same apps' web builds | The servers run in the identity's box, write only in its workspace (landrun), and the result reaches the library through `send_file`. In the cockpit, a spreadsheet or deck opens in its app and a PDF, document, photo or clip has Edit; a save lands in the library only from the file manager and the Documenti detail |
| Cockpit | Chat, mail, Studio, documents, CRM, board, memory graph, scheduler, settings, approvals, integrations and skills; installable on a phone, with Web Push notifications | Administrative actions require the corresponding capabilities; a notification needs the person to turn it on in that browser |

## Office work

| Capability | Current behavior | Boundary |
|---|---|---|
| Mail, calendar and contacts | Gofer's mail client in the cockpit, and the agent's tools on the `mail` mount; the conversations a person asked Aura to follow, read every five minutes (`internal/mailfollow`) | Sends, invitations and RSVPs wait for a card; one Gofer per install, accounts per identity |
| Daily briefing | The built-in `briefing-aura` skill, run as a scheduled agent job: today's calendar, the board's overdue and due cards, the CRM tasks due, and the unread mail that asks for something | Every line comes from a tool result of the run, and a failing source is named; its baseline is `scripts/briefing_baseline.py` |
| Board | One board per identity with columns, cards and saved views, kept by the operator and the deferred `board` tool | Per identity: there is no shared team board |
| CRM | Aura's own team CRM (`cmd/aura-crm`): contacts, companies, deals, tasks and notes, in the cockpit's pages and in the agent's tools on the `crm` mount, each person signed in through Aura's MCP token | One CRM per install, shared by the whole team; a delete by the agent waits for a card |
| Document library | Labels, custom fields, suggested type and counterparty, duplicates and similar files, and a trash with multi-select and empty (`internal/docfields`) | Emptying the trash is a permanent delete |
| Live browser | The agent drives a browser in the identity's box through the `browser` mount; the operator watches it live and can take it over (`internal/browsercontrol`) | Preview; the browser runs inside the box's egress floor |
| Generated pages | Pages and files the agent makes open beside the chat; pointing at a part sends a change request; a page can be shared by link | A shared page is served whole from its own sealed route |
| Confirmation before acting | Sends, permanent deletions and unsubscribes pause on a card that shows every argument's value; a `writeOnly` value shows as `••••`. Stop halts a run and says what became of a message it held | Reads, edits of the identity's own data, moves to the trash and memory changes run without asking |

## Knowledge and memory

| Capability | Current behavior | Evidence or implementation |
|---|---|---|
| Durable facts | Typed entities, sources, validity windows, replay, precise supersession and forgetting | `internal/arcadedb/memory*.go` |
| Atomic memory batches | Ordered identity-scoped changes with replay receipts and final-state validation | `internal/arcadedb/memory_batch*.go` |
| Retrieval | Semantic/lexical/graph operations; independent fact/conversation rankings and quotas | `internal/arcadedb/memory_recall*.go` |
| Historical paths | Bounded native traversal with `as_of`, supporting facts and explicit consistency semantics | [Graph validation](memory-graph-validation.md) |
| Graph diagnostics | Stored connectivity, components, degree and coreness | Structural statistics; diagnostics reject temporal projection |
| Historical mention support | Native links preserve record identity after an active correction key closes | Complete sweeps retain history; incomplete inventories do not reconcile |
| Conversation recall | Derived search records hydrate bounded authoritative Postgres turns | Edits/deletions propagate; active-context sources are excluded where applicable |
| Explicit reasoning recall | Authorized provider-exposed traces are accessed through an explicit selector | Not ordinary recall, automatic context, or a source of memory facts |
| Memory MCP | 13 operations in the current server schema, with OAuth-derived identity | [Live tool schema](arcadedb-mcp-live-tools.json) |
| Document retrieval | Indexed passages, citation tokens, source hashes, locators and degradation status | [Document ingestion](document-ingestion.md) |
| Whole-file work | `document_open` materializes the original for computation and conversion | Use for aggregates, conversions and insufficient passage evidence |

## Identity and extension

| Capability | Current behavior |
|---|---|
| Authentication | Authula-backed multi-user web sign-in and sessions, with a TOTP step for enrolled accounts; identity-bound MCP OAuth |
| Memory isolation | A database and credential per identity; server-enforced access |
| Object isolation | Per-identity Garage bindings and protected credential resolution |
| Skills | Owned/shared skills, grants, install, use, archive and restore; builtins have a protected lifecycle |
| MCP | Managed registry in Postgres, HTTP and stdio connections, preparation and per-identity authorization |
| MCP views | Mounted servers can expose UI resources rendered through the cockpit |
| Integrations | Per-identity mail, calendar and contacts through Gofer (Gmail, Microsoft 365/Outlook, iCloud, IMAP/SMTP, JMAP, CalDAV/CardDAV), WhatsApp sends through an unofficial client, the team CRM, and private 4get web search |
| Share links | Conversation snapshot links with expiry, revocation and audit; the public tier is off by default |
| Recovery access | Audited operator recovery paths and controlled deprovisioning |
| Sandbox | Per-identity execution boxes and deployment-dependent egress/isolation controls |

## Operations

| Capability | Current behavior | Limit |
|---|---|---|
| Model configuration | Primary route on OpenRouter, a local llama.cpp server, Ollama, or a ChatGPT plan through per-identity OAuth; settings apply through the runtime/settings path | A model's advertised capabilities determine usable features |
| Local services | Embeddings, ingestion, speech and optional local model/media services | The default stack peaked at 5.4 GiB of container memory on a 16 GB host, speech about 4.2 GiB of it; with speech and embeddings in the cloud, 1.7 GiB ([measurement](superpowers/verification/2026-12-25-default-stack-ram.md)). Aura stops the speech sidecars after a restart onto a cloud route; nothing stops the embedder |
| Observability | Structured logs, metrics, traces, health/readiness and operator boards | A healthy process alone does not prove every dependency or exporter works |
| Postgres backup | Nightly dump, atomic completed-file promotion, 14-day retention | Include the resulting files in an off-host policy |
| ArcadeDB backup | Native per-database automatic ZIP backups every 60 minutes | A separate volume is still on the same host by default |
| Restore drill | Postgres, conversation sidecars, Garage and ArcadeDB | [Measured scope](BACKUP-RESTORE.md), not a complete host-loss rehearsal |
| Release checks | Exact-commit evidence, coverage authorities, mutation, security, recovery and rollback | Missing required evidence does not become a pass because a score is high |
| Remote access | Cloudflare named tunnel with Access OTP and Gateway posture, configured from Settings | Needs a registered domain; no live named-tunnel acceptance is recorded ([guide](cloudflare-remote-access.md)) |
| System update | Edge appliances fetch new builds and restart on an admin's request, after 15 idle minutes, or 24 h after the first pending build | Edge-channel Linux appliance installs only; an admin can defer up to that deadline |

The 18 guided Codex answer cases in the memory report are a bounded self-evaluation.
They do not replace the independent running-Aura answer suite or a public comparative
benchmark. See [Memory validation](memory-graph-validation.md).
