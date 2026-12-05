# Changelog

Notable changes to Aura, newest first. Each section is also the text of its
[GitHub release](https://github.com/chetto1983/Aura/releases); the full history is in git.

## Unreleased

### A team CRM the agent writes as each person

- Relaticle 3.14.1 now runs on the appliance as one CRM the whole team shares. Install `crm` from
  the cockpit's catalog. The agent reads and writes contacts, companies, deals, tasks and notes as
  the person it works for, and Relaticle names that person as the writer of each record. Creates
  and updates run without asking; a delete waits for your card, which names the record it
  removes. Relaticle's email tools are left out.
- Each person is signed in with the token Aura already gives its own sidecars. The first time a
  person is seen, the CRM creates their user and makes them a member of the team workspace.
- The CRM speaks Italian: field names, pipeline stages and validation errors. A few "not found"
  messages are still in English, because Relaticle writes them in its code.
- Before it adds a contact or a company, the agent looks it up by email, website or name, so asking
  twice does not make a second record.
- A person you add can use their memory and the CRM from their first message. Until now their
  agent waited up to five minutes, answering that the person had not authorized the server.
- Its data is a database of its own in Aura's Postgres, and the nightly backup dumps it beside
  Aura's own. [Backup and restore](docs/BACKUP-RESTORE.md) says how to restore it. Files uploaded
  to the CRM are not in the backup yet. Its image is updated like the others, and on an appliance
  installed before the CRM, the first update creates the CRM's secrets.

### Memory speaks MCP 2026-07-28

- The memory server now answers the stateless 2026-07-28 protocol, as calendar, mail and whatsapp
  already did; clients still on the 2025-11-25 handshake keep working.
- An external MCP client (Claude Code, say) no longer has a session id, so the facts it writes are
  attributed to its OAuth client rather than to one session. Aura's own writes are unchanged.

### Craft apps updated

- GridCraft 0.20.0, PdfCraft 0.23.2, WordCraft 0.20.0 and DeckCraft 0.20.0 replace 0.19.1,
  0.21.1, 0.18.1 and 0.18.1, in the cockpit and as the agent's tools. PdfCraft skips 0.23.0 and
  0.23.1: a PDF opened in the cockpit was no longer saved back to the library
  ([storytold/pdfcraft#9005](https://github.com/storytold/pdfcraft/issues/9005)), and 0.23.2
  saves it again. FilmCraft stays at 0.17.1: from 0.19.0 its web build refuses H.264 exports,
  0.21.0 included. PhotoCraft has only release candidates.
- WordCraft now offers a free download when a document uses a font it lacks, with a box to stop
  asking.

### Sidecar images say when they fall behind

- Dependabot now proposes a new version of every third-party image the stack runs (SearXNG,
  Postgres minors, ArcadeDB, Garage, kokoro, docker-socket-proxy, Prometheus, Tempo, Grafana and
  the speech-to-text server), one pull request each, every Monday. Its first run, on 2026-11-30,
  opened one for each of the eight that had a newer release; ArcadeDB and Tempo were already on
  theirs. Before, it watched only the speech-to-text server, and SearXNG stayed a month on one
  version until web searches came back empty. A Garage major, like a Postgres one, is never
  proposed.
- SearXNG and Postgres run under new pins, `latest@sha256` and `18.N-alpine@sha256`, which
  Dependabot can move; the first moves took SearXNG to 2026.11.30-ac80ddb03 and Postgres to
  18.7. A Postgres major still needs a data-directory upgrade and is never proposed.
- Garage, the object store, moves to v2.6.0. There is no way back: once it has run on your
  data, older Garage versions refuse that data, as upstream states. Your documents carry over
  unchanged.
- An update that fails no longer leaves the replaced images on disk. Each update check now
  removes them before it downloads anything new; before, only a successful update did, so a
  large update on a nearly full disk could fill it and keep every later update failing.
- The speech-to-text server no longer reports to its upstream's anonymous usage counter each
  time its version changes. It still looks up the appliance's public address at startup, only
  to print it in its log; that lookup has no switch.
- The WhatsApp sidecar runs a pinned fork release instead of the moving `latest`, as the PIM
  does since November: a change to the fork reaches your appliance only with an Aura release
  that ran it. An `AURA_WHATSAPP_MCP_IMAGE` line in `.env` is removed by the next update, so it
  cannot hold the old tag.
- The box's preinstalled Python packages (playwright, pandas, openpyxl, defusedxml) are pinned
  at the versions the box already ran, and uv is a pinned build stage, so Dependabot proposes
  both.
- The weekly security scan reports what Dependabot cannot see: a new llama.cpp release, and new
  commits in the projects the PIM and WhatsApp sidecars are forked from. Its first report
  (2026-11-30, issue #330) listed llama.cpp v1.1.0 against the v0.8.0 the stack runs, new commits
  in the PIM's parent, and a newer whatsmeow than the WhatsApp fork pinned.
  `docs/dependency-updates.md` lists what watches each pin, and the tools left to a check at
  each release.

### News searches find Italian sources

- Web search now also asks ANSA for news. Google News answers the appliance's search engine with
  a CAPTCHA and Reuters with an error, so a news search limited to the last week rested on Bing
  alone: about 10 results, and 3 on a morning Bing answered empty. With ANSA it found about 20 in
  a measurement on 2026-12-01. ANSA can time out when searches come in a quick burst; it is then
  skipped for a few seconds, and the other sources still answer.

### WhatsApp keeps receiving after an update

- The WhatsApp sidecar connected your account only when Aura first used a WhatsApp tool, so each
  update or reboot left it offline until then: on the lab appliance no message had been stored for
  a week, and the first read after a restart showed old chats. From fork release 0.3.3 it
  reconnects every paired account as soon as it starts, and checks every 5 minutes that each one
  is still connected. Messages sent while it was offline still arrive when it reconnects.

### An unanswered question says why in your language

- Where a run ended with no answer, the cockpit showed an English line in brackets ("[run
  interrupted before it produced an answer: …]") even in Italian. It now says why in the
  cockpit's language: the run was stopped, the model did not answer in time, the provider was
  unavailable, refused or rejected the request, or an internal error stopped it, and that you
  can send the question again. Regenerate stays on that turn; Copy and Read aloud do not, since
  there is no answer to copy.
- A shared conversation says the reason in its reader's language too, without the "send it
  again" part, which a reader of a share cannot do. This holds for shares created or updated
  from this release on. A share made before keeps the English line until its owner updates it.
- Conversation search (in the cockpit, Telegram `/search` and the CLI) no longer returns that
  line, since it is not something anyone wrote or would search for.
- The reason is now stored as a code next to the turn (migration 0164). Turns written before
  this release keep their English line, in the chat, in shares and in search, because the
  reason they record is only in that text. The model still reads the English line in its
  history, unchanged.

### Telegram no longer goes deaf after a network hiccup

- A request for new messages that never got its answer blocked the bot for good: it kept sending
  scheduled messages but read nothing, and logged nothing. Requests now time out and are asked
  again, and the bot waits for messages with long polling instead of asking in a tight loop. A
  failing request is logged and retried after a pause that grows to 30 seconds.

### Scheduled tasks use what you already allow

- Under `single_user_hardened`, an "Always approve" now holds in scheduled tasks and in workers
  running without you, not only in a chat. Grants you gave before this release apply there from
  the first run after the update: revoke any you do not want unattended, in the cockpit or with
  `aura gateway grants revoke`.
- The card of a destructive shell command offers "Always approve" for that command text in that
  directory. It holds in tasks too. The approval covers whatever the text points to when it runs:
  a variable, a `$(...)`, a glob or a script the command calls can reach other files on a later
  run. The card says so. A command written differently, or another directory, asks again.
- `rm` no longer asks, in a chat or in a task. Aura's shell runs in your box, which holds only its
  own workspace and caches and nothing of the host, so an `rm` can damage that workspace and
  nothing else; your documents' originals stay in the document store. Wiping a device
  (`mkfs`, `dd` onto `/dev/…`, a redirect into a disk) and the fork bomb still ask. A pattern
  list of your own in `AURA_SHELL_DESTRUCTIVE_PATTERNS` works as before.
- A scheduled job whose goal names `rm` is no longer graded as a deletion. When Aura schedules
  it, it still waits for your approval, as every agent job does. When you schedule it yourself
  with `aura task schedule`, it starts active like any other job you schedule there, and its
  completion notice can wait for the end of quiet hours. A goal that names delete, drop, purge
  or truncate is graded as before.
- An `ask` or `deny` tool policy, `server_production`, and real deletions with no "Always
  approve" behave as before. Email and WhatsApp sends still go through their own message review,
  which an "Always approve" does not skip. WhatsApp `send_file`,
  `send_audio_message` and `send_reaction` have no such review: an "Always approve" on one lets a
  task use it.
- A background worker that fails after asking for a call that changes something (a shell command
  included) is no longer retried: you get the failure, so a retry cannot run the call a second
  time. A worker that only read is retried as before. A worker whose lease is taken back still
  runs again from the start: an Aura restart or update while it runs, a missed heartbeat, or a
  pause or report it could not write.

### One approval card for a gated call

- Under `single_user_hardened`, a call the gateway gates (a Destructive tool, or a tool an `ask`
  policy names) no longer asks the model to relay an approval question. Aura holds the call
  before it runs and shows one card with the scope options in the cockpit and on Telegram.
  After an accept it runs the original call once, as the first step of the continuation. A
  decline or an expiry answers the call with a text the model reads, and nothing runs.
- An approval question left open by an earlier version resolves as expired on any answer, and
  the model reads that it came from an earlier version and was not run. A cancel still ends the
  turn with the cancel text.
- On the lab VM a Destructive call that had taken 7 model calls and about 80 s with two
  approvals took 3 calls and about 28 s with one.

### Approval cards after the first lab runs

- An approval card is answered only by one of its own options, on every surface: the cockpit,
  Telegram, the CLI and a resume sent to `/agent/run`. A "no", an empty reply or a request
  that both answers a card and sends a message no longer runs the call; it is refused.
- In the cockpit a call that never ran says so after a reload: declined reads as refused;
  expired, closed by a new message or cancelled reads "Not run"; a call that may have run but
  whose result never arrived reads "Interrupted" instead of "Error". A tab that reconnects
  to a running continuation keeps the text of the turn whose call already ran.
- After a Stop, the calls left in the same batch are answered "not run" and no card is shown
  for them, instead of an approval question. A call left running by a crash or a restart is
  closed by the approval-expiry sweep as "outcome unknown" and never run again.
- A conversation is not woken for a background result it already read, and a wake waits while
  a message draft waits for your review. When a card cannot be answered because its conversation
  is busy, the cockpit says to try again.
- Setting an `ask` policy with `aura gateway policy set` now revokes the "Always approve"
  grants it suspends, as the cockpit already did.
- Under `server_production` the standing-approvals panel says that the grants it lists are
  saved but not applied.

### Reverting the unified approval

- A release that reverts the unified approval must first close every open `tool_approval`
  pause. A Go data upgrade (the `aura.data_upgrades` mechanism of migration 0159, run by
  `aura db migrate`) moves each `pending` record to `expired`, each `accepted` record to
  `not_run` and each `running` record to `unknown`, and appends a text written for the revert
  on its call id, before the reverted binary serves. The legacy text does not fit, since it
  names an earlier version, and `accepted` cannot move to `expired`.
- If a revert forgets it, migration 0160's trigger still guards the pending records.
  `CheckMigrationHead` refuses to boot a binary whose newest embedded migration is not the
  database's version, so any reverting release that can boot keeps 0160 embedded, and with it
  the trigger on `aura.paused_states`. The reverted binary's resolve of a parked call whose
  record is still `pending` then fails (SQLSTATE 55000) and the record stays pending, instead
  of answering the call as if it had run. Measured on a disposable database on 2026-11-29 by
  `TestTriggerRefusesResumingAToolApprovalPauseWithAPendingRecord`. The trigger does not guard
  an `accepted` record, whose pause is already resolved: only the data upgrade closes it.
- What else fails in a reverted binary while such a record is pending, read from its code: the
  approval-expiry sweep stops at the first such pause past its expiry on every run, so the
  approvals listed after it are never expired; and a Stop, a cancel or a delete of that
  conversation fails, because each resolves the conversation's pauses all at once and the
  trigger refuses the whole statement. The data upgrade avoids all of it.

## v1.2.0 — 2026-10-24

About 780 commits since v1.1.0 of 2026-10-08. The documents get a workspace of their own,
the agent gets a work board and per-identity tool policies, the six Craft apps open in the
cockpit, and the object store is backed up every night.

### Upgrading from v1.1.0

- **Back up first.** The release adds 4 database migrations (0139 to 0142), applied when Aura
  starts. See [Backup and restore](docs/BACKUP-RESTORE.md). v1.1.0 refuses a database at the
  new schema, so going back means restoring the pre-upgrade dump into a new database.
- **A manual embedding endpoint needs its own key.** Enter it in the embedding settings under
  *Endpoint API key* (`AURA_EMBED_CLOUD_API_KEY`, stored sealed, or set in the environment), then
  save. Until it is set, the route is refused, the preview names the missing key, and memory and
  documents are served by keyword search.
- **Browser logins are signed in again once.** The logged-in browser now runs in its own box.
  A profile left in the shell box by v1.1.0 is deleted when Aura starts, and nothing is copied:
  sign in again from the live view.
- **Deployment administration is for admins.** Writing a setting, `/api/admin/*`, installing,
  trusting, enabling or removing an MCP server, installing a skill and editing the house skills
  now need an admin. A member sees and manages only their own scheduled tasks, keeps
  authorizing their own MCP accounts and keeps writing their own skills.
- **gVisor is retired.** The installer no longer provisions it and the aura container runs on
  runc. A box created on gVisor is recreated on runc at its next start. On a host installed with
  `--gvisor`, runsc stays registered with Docker and nothing selects it. An `install.conf` from
  create-aura-appliance 0.2.10 or earlier still installs: `gvisor=true` only warns.
- **The Video Studio and the photo editor are gone from the cockpit.** The agent edits images
  and video with PhotoCraft and FilmCraft in its box.

### Documents

- **A Documenti view** beside the file manager's folders: the library as a grid with type,
  counterparty, document date, tags, the custom fields the operator switches on and the review
  state, filtered and sorted on the server. It has an inbox of documents a suggestion waits on,
  saved views, and thumbnails rendered by the Craft apps.
- **Fields the operator owns.** Lists and matching rules suggest a document's type,
  counterparty and tags, and an invoice's header lines suggest them too. The detail shows each
  suggestion with what it rests on. The operator's value always wins, a rejected suggestion is
  never offered again, and the history keeps every change. A bulk edit sends only the
  difference and names what it will change first.
- **The agent filters by those fields.** `document_search` takes type, counterparty, tags (any
  or all), a date range and whether unreviewed suggestions count. Every result names the
  library's types and tags with how many documents carry each, and each returned document's
  own fields, marked reviewed or suggested. With no query it lists the documents the filters
  admit, most recently added first, in pages. Asking for all of several tags, one of which is on
  no list, admits nothing and names the closest tags.
- **A document that carries the question's identifiers ranks first**, such as the report that
  holds `RC-2026-040`.
- **Workbooks are searchable by their rows.** Each sheet's rows become passages headed by the
  sheet's name.
- **Source files are documents.** Code and `.txt` files are read as text, and the cockpit, the
  CLI and Telegram accept them. A file Aura does not read is refused with its type named.
- An image or a scan is described or read once per content, not again on every re-index.
- An indexed document whose file left the bucket is removed after two cycles.
- pplx-embed's document floors are measured. `AURA_DOCUMENT_DENSE_MAX_DISTANCE_RATIO` and
  `AURA_DOCUMENT_MIN_RELEVANCE` override them on one `aura docs search` process, to measure
  another space.

### Craft apps in the cockpit

- The cockpit serves GridCraft, PdfCraft, WordCraft, DeckCraft, PhotoCraft and FilmCraft from
  `AURA_APPS_DIR`. A workbook previews in GridCraft and a deck in DeckCraft. **Edit** opens the
  others, where a save can be stored: the file manager and the Documenti detail.
- A save under the file's name replaces it, and any other name lands beside it. An unsaved
  edit is flagged, and the first close is held. Every app has a full-screen control.
- The agent drives the same six apps as built-in box servers, on by default, with one skill
  each.

### Agent and tools

- **A work board.** A Board mode beside Chat, on SVAR Kanban: columns with limits, cards, tags
  and saved views. The agent reads and edits it through a deferred `board` tool. Deleting a card
  asks the operator, and the approval names the card.
- **Tool policies.** An identity can set `ask` or `deny` on a tool or one of its actions. They
  outrank standing approvals and risk tiers: `deny` refuses even a read, `ask` always prompts.
  Set them in Settings under standing approvals, or with `aura gateway policy list|set|clear`.
  Under the `dev` and `local_trusted` profiles the cockpit says they are not applied.
- A refused tool call shows as Refused, and a failed one turns red as it happens.
- An approval prompt names what the call acts on when the tool can say it.
- Plugin connectors run in the sandbox box. `aura pack install` puts a plugin's stdio
  connector in each identity's box, never in the Aura container, whose environment holds the
  database credentials. Its first start may take up to 120 seconds. A plugin that passes a key
  to its stdio connector is refused at install, and the error names the key.
- The embedding picker offers only the cloud models that answer at the stored width, and the
  preview refuses the rest.
- A skill's instructions reach the agent whole, however close to the size cap they are.

### Cloud services read their key from the settings

- Cloud embeddings, cloud speech-to-text and text-to-speech, and vision through an OpenRouter
  primary model read the services key (`OPENROUTER_API_KEY`) from the settings on every call,
  never from the chat route. With the chat on ChatGPT they used to get no key: memory and
  document search ran on keywords only, and the embedding settings reported "the hosted route has
  no credential".
- A rotated services key reaches the running embedders and speech clients on their next call,
  with no restart.
- The services key goes only to OpenRouter. A manual embedding endpoint no longer receives it,
  and vision through a primary model on any other host sends no key.

### Browser

- The logged-in browser runs in its own box, `aura-browser-<identity>`, with its own egress
  sidecar. The shell's tools cannot read its cookies. Downloads cross into the shell's
  `/workspace/downloads`, regular files only, up to 50 MiB each.
- The browser box stays up, so the first browser call answers at once.
- The operator can take the browser in the live view. The agent's writes are refused while
  the operator drives, and **Let Aura drive** hands it back.

### Scheduled jobs

- A job that fails on a network or model error before it calls a tool that changes anything is
  fired again 2, 5, 15 and 30 minutes later, and a failed notice backs off for about an hour. An
  internet outage no longer loses a one-shot job.
- A task whose conversation was deleted opens a conversation of its own and keeps recording
  its runs.

### Backups

- The object store is copied every night at 01:30 (Europe/Rome) into `AURA_BACKUP_DIR/objects`,
  each identity's bucket with its own key. Only what changed is downloaded, and a deleted or
  replaced version is kept for 14 days. The job shows on the board and can be run now.
- `aura objectstore restore [--as-of RFC3339] [--bucket name]` puts back what a bucket lacks.
  It never overwrites a key, and it checks every file's hash first.
- Garage syncs metadata and data before it acknowledges a write.
- A fresh install's first database backup no longer fails on the login tables.

### Install and operations

- **Appliance updates wait for the night.** An edge appliance no longer restarts into a new
  build after 15 quiet minutes, which could catch someone working in the cockpit. With nobody
  asking, it installs at 03:00 host time (`AURA_UPDATE_AT`), once no task is running, and a night
  a running task fills moves it to the next night. **Update now**, postponing and the 24-hour
  limit work as before, and the admin's dialog says when the install comes.
- The stack comes back when Docker restarts, not only at boot.
- An update restarts every service whose mounted config file changed, and retries a stalled
  image pull once.
- The appliance images are on ghcr.io again. An edge host that moved to the GitLab copy in
  October comes back on its own.
- The aura and aura-ingest images install their Debian packages afresh every week, so a fix
  Debian ships reaches the next build. Every image the stack runs is scanned weekly.
- Telegram's commands act as the chat's linked identity: `/clear`, `/search`, `/cost` and
  `/whoami` used to act as the local operator.

### Financial analysis plugin (prototype)

- The read-only financial analysis MCP server for market analysis on Yahoo Finance data, with
  five skills that teach the agent to read each result, now lives in its own repository,
  [chetto1983/broker-analysis-mcp](https://github.com/chetto1983/broker-analysis-mcp). It ships
  as one plugin that Claude Code, Codex and Aura install as it is. It places no orders and gives
  no personalised advice.
- In Aura: `aura pack install chetto1983/broker-analysis-mcp/broker-analysis`, then
  `aura pack trust chetto1983/broker-analysis-mcp/broker-analysis --class sandboxed_local --reason "..."`.
  The server runs in each identity's sandbox box.
- yfinance reads unofficial endpoints, so production use needs a licensed data source.

## v1.1.0 — 2026-10-08

About 1,700 commits since the previous prerelease, v1.0.2-rc1 of 2026-08-30. Aura is now a
multi-user appliance: every person has their own identity, memory, sandbox, skills and model key.

### Upgrading from v1.0.2-rc1

- **Back up first.** The release adds 26 database migrations (0113 to 0138), applied when
  Aura starts. See [Backup and restore](docs/BACKUP-RESTORE.md). That backup is also the
  way back: v1.0.2-rc1 refuses a database at the new schema, so rolling back means
  restoring the pre-upgrade dump into a new database, not just changing the image.
- **The model key and the Telegram token moved to the cockpit.** `compose.yaml` no longer
  passes `OPENROUTER_API_KEY`, `TELEGRAM_BOT_TOKEN` or `AURA_LLM_*` to Aura. An admin sets
  the route, the model, the OpenRouter management key and the bot token in the first-run
  setup or in Settings. They are stored encrypted in Postgres and kept out of the process
  environment. A key that lived only in `.env` must be entered again.
- **The strict profile is the default.** An unset `AURA_PROFILE` now means
  `single_user_hardened`: stricter config validation, fatal sample credentials, and shell
  and file tools routed through the per-identity sandbox. Set `AURA_PROFILE=dev` to keep the
  old behaviour on a development machine.
- **The installer config changed.** `install.conf` is now format 2 and only asks for the
  infrastructure. A format 1 file is refused rather than half-applied.
- **Removed settings.** Several memory tuning knobs are gone from `compose.yaml`
  (`AURA_MEMORY_*_MAX_*`, `AURA_MEMORY_LEXICAL_MIN_SCORE`, `AURA_REASONING_FIFO_RUNES`,
  `AURA_VISION_CLOUD`, `AURA_PROFILE_DIR` and others). Values left in `.env` are ignored.

### Multi-user

- Each identity gets its own memory database, sandbox box, skills folder and OpenRouter key.
- Admins mint each person's key from one management key, with a credit cap, and see spend
  on a credit dashboard. Web and Telegram turns are billed to the person's own key.
- Two roles. Admins create and remove identities from a roster, and set the OAuth client
  for each mail and calendar provider. Members only connect their own accounts.
- Skills belong to an identity and can be shared with a named person. The house library
  stays readable by everyone and editable only by admins.
- Removing an identity tears down its sandbox, key and memory, and a failed removal can
  be finished later.

### Memory

- One recall over facts, past conversation turns and the agent's own reasoning traces.
- Entities are typed as person, object, location or event, and recall follows a second hop
  through shared mentions.
- The agent receives the part of the graph a question lands on, not a list of sentences.
- Every vector records the embedding model that produced it. Changing the embedding route
  goes through a preview and a confirmation, then re-embeds memory and documents without
  extracting them again.
- Each turn decides once how much effort it needs and preloads the tools it used before.

### Documents

- Hybrid search is reranked and can answer that the corpus holds nothing relevant.
- A hit can bring the passages around it, and the search reports how far ingestion has got.
- When dense search cannot run, documents are answered from the full-text index.

### Images, video and audio

- **Studio**: generate images and video clips through OpenRouter, with the price shown
  before you spend.
- Photo and video editors open from Studio results, chat media and attachments.
- **Video Studio**: a timeline editor with transitions, audio lanes, voice recording,
  text to speech, in-browser noise removal and automatic ducking under speech.
- Telegram receives generated images and clips as native media.
- Hands-free voice mode in the cockpit.

### Agent and tools

- A real browser runs in each person's sandbox, with a live view in the cockpit.
- Stdio MCP servers can run inside each identity's sandbox (`aura mcp add --box`), and
  streamable HTTP servers can be added with `aura mcp add --url`.
- MCP servers can ask the user a question mid-run, answered in the chat. The run's time
  limit stops while the user answers.
- A tool call that outlives its window, or a shell command that reaches its cap, moves to
  the background instead of being killed.
- Outbound messages are saved as drafts and reviewed before they are sent.
- Web fetch reads PDFs and hands script-only pages to the browser.
- Scheduled tasks can be paused and resumed. A task that fails three runs in a row pauses
  itself (`AURA_SCHEDULER_PAUSE_AFTER_FAILURES`, 0 disables).
- A ChatGPT subscription can be connected through the sandbox browser.

### Cockpit

- Tool results render as what they are: terminal output, patches, file text, search
  results, images, memory reads and todo lists.
- Conversations can be archived and deleted in bulk.
- Inline and full-screen previews for HTML artifacts.
- Several files can be selected and handled at once on a phone.

### Install and operations

- One-command installer: `npx create-aura-appliance`, local or on a remote host over SSH. It detects
  CUDA, Vulkan or CPU for the embedding model.
- The appliance can update itself from the edge channel. An admin can apply or defer a new
  build from the cockpit; otherwise the appliance restarts into it once nobody has used Aura
  for 15 minutes. (Corrected on 2026-10-24: this line used to say that it asks an admin first.)
- Remote access through Cloudflare, configured from the cockpit.
- Optional trust for the Caddy local certificate authority.
