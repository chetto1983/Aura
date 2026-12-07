# Scheduled tasks are born from a trial: consent to what the operator saw

Date: 2026-12-01.

**Status.**
- **The direction:** approved by the operator in chat on 2026-12-01 ("si", to the proposal "il task nasce da una prova in chat"), after the measurement in `docs/superpowers/verification/2026-12-01-scheduled-tasks-measured.md`.
- **Revised the same day,** on the operator's request ("corregi le specs ed integra le correzzioni"). Three corrections from a review of whether the design is industrial, plus the habits note:
  - egress tools are bound to domains;
  - the consent has an append-only audit log;
  - the card shows ✓/⚠ instead of gating on log evidence;
  - the habits note.

**Supersedes** `2026-11-30-scheduled-task-consent-design.md` and its plan `docs/superpowers/plans/2026-11-30-scheduled-task-consent.md`. Neither was implemented (`grep DeliverCard internal cmd` finds nothing).

**Audience.** Written for the builder who plans and implements it.

**Evidence:**
- **Code recon:** `.superpowers/sdd/2026-12-01-scheduled-task-trial-consent/recon.md`, read-only, with file:line, on master `2995d9946`. Every code claim below without its own citation comes from there.
- **Measurement:** the verification file above, tests T1-T8 on the lab VM, and 30 days of history.
- **Reference products:**
  - LibreChat `D:/tmp/LibreChat` at `b59574c6`;
  - Claude Cowork, from its public docs, both read on 2026-12-01.

## Threat before defence

- **What it protects.** A scheduled run reads content nobody vetted: mail, web pages, documents. A run steered by that content can do two kinds of harm:
  - call any tool in the registry;
  - carry the operator's private data out through a tool's arguments (a URL, a recipient).
- **From whom.** Whoever wrote that content.
- **What contains it today:**
  - **The box:** shell damage stays in the identity's box, but the box has full public internet by design (`usersandbox/egress.go:1-6`).
  - **Sends:** every send is refused in a run, the operator's own address included (`agentjob_outbound.go:11`).
  - **Destructive tools:** a Destructive-tier call is refused with nobody present, unless an identity-wide "always" grant exists.
- **What nothing contains:**
  - **Normal and Risky mutating tools** run with no ask at all (`decide.go:29`, `gated` = Destructive only);
  - **any URL-taking tool** reaches any public host: `web_fetch`, the browser.

**So the consent does three jobs:**
- **Closes the tool path:** a run calls only what the operator approved on the card.
- **Closes the argument path where an argument names the destination:**
  - recipients for outbound tools;
  - domains for URL-taking tools.
- **Opens the one path the operator asked for:** a send to a recipient the operator saw.

**Where arguments cannot bind the destination,** the card says so instead of pretending: a shell command in the box, and in-page browser actions.

**Amended 2026-12-03 (operator: "io lascerei libero tutti i tool non distruttivi", then "Only destructive bound"): the consent binds destructive calls only.** The operator asked what is really needed "senza rendere aura una prigione per l'utente".
- **Measured on the lab VM (2026-12-03, read-only):**
  - 5 `refused` events had no listed subject. One was `calendar__get_calendar_events`, a read of the operator's own calendar: refusing it protects nobody.
  - The other four were `web_fetch` (3) and `calendar__send_email` (1).
  - All 25 agent_job tasks on the VM are cancelled, so no live task depends on the old rule.
- **Reference:** Hermes denies, in a run with nobody present, only the calls that would need an approval (`tools/approval.py` `_unattended_deny`). Everything else runs.
- **The rule from now on.** In a scheduled run the consent is checked only for a call whose gateway tier is Destructive: the call the chat would stop and ask a person about. That covers mail and WhatsApp sends, the reply to an invitation, deletes, moves, unsubscribing and `memory_forget`.
  - **A destructive call:** it runs only if its subject is on the card, and a send only to the recipients on the card. Otherwise it is refused as before: `outside_consent` or `recipient`, the run fails, an event is written.
  - **Every other call runs:** reads, writes to the operator's own data, `web_fetch`, the browser, `shell_exec`, an event with attendees. It needs no card entry.
- **What the operator accepts by this:** a run steered by injected content can carry data out through a URL or the shell. The box contains the shell's damage, not its reach. Network-layer egress filtering stays a later spec (non-goals).
- **What it removes.** The card lists only the destructive subjects, with ✓/⚠ and recipients. Everything else becomes dead code and is removed:
  - domains: the egress subjects, the redirect-hop check (Task 4a), `*` "qualunque sito";
  - the open-egress line (Task 4c);
  - the `domain` refusal code;
  - the `domains` and `definition_digest` columns.
  Goals 2-4, the anti-goals and the sections below that name domains, egress or open egress are superseded by this paragraph.
- **What this does not prove:** five refusals on test tasks are not a miss rate. The audit log on real tasks remains the measure, as before.

**Amended 2026-12-03 (operator: "questo è da fare adesso"): there is no trial.** The model schedules an agent_job directly, and the card is the control.
- **Measured.**
  - **The ⚠ told the operator nothing.** On the lab VM (2026-12-03, Task 4b's E2E) the weekly-report task was scheduled with no trial: the model went straight to `task schedule`, and its card showed `⚠ non provato calendar__send_email` with the recipient. Run now completed and sent. The ⚠ added nothing that the tool and recipient line did not already say.
  - **The trial costs a real send.** On 2026-12-02 the operator asked "cazzo serve una mail di prova?": the trial sends a real mail, or a draft to review, before every task can exist.
- **Reference:** Cowork and Claude Code ask once for the action and its target. They do not run it first.
- **The rule from now on.**
  - **The card:** the goal, the cadence, and the destructive subjects with their recipients. It carries no ✓/⚠ mark.
  - **The recipients** of a send come only from the declaration, which `requireBindings` already demands.
- **What it removes.** Everything the trial needed becomes dead code and is removed:
  - the description's "do its work once now";
  - the trial-evidence read: its sqlc query, the `cmd/aura` adapter, `consent.Evidence`, `consent.Mark` and the 24 h window;
  - the merge of a trial's recipients into the declared ones;
  - the `tried` columns of `aura.scheduler_task_consents` and `aura.scheduler_task_consent_events`, dropped by a migration;
  - the ✓/⚠ marks on the Go card, on Telegram and in the cockpit card.

  The sections below that describe the trial, its evidence or the marks ("The trial and the card", step 2; "What the description tells the model", first bullet) are superseded by this paragraph. The spec keeps its title, which matches its file name.
- **What this does not prove:** one live run does not show whether operators approve cards more carelessly with no trial. The audit log on real tasks remains the measure.

**Narrowed 2026-12-03 (operator: "io farei 1,3,4").** Of the work this spec still had open, three items are built (plan `docs/superpowers/plans/2026-12-03-agent-job-consent-cleanup.md`) and the rest is dropped.
- **The CLI refuses an agent_job** instead of taking `--tools`. `aura task schedule --kind agent_job` answers that an agent_job is scheduled from chat, the way it already refuses a message. §CLI is superseded.
- **There is no re-approval, so approve goes.** Nothing creates a non-message `pending_approval` task once the CLI refuses agent_job, and an upgraded task comes back only by being scheduled again from its consent card. `aura task approve`, `POST …/{id}/approve` and the board's approve button are removed. The re-approval bullet of §Edits and re-approval, the `reapproved` writer and the last line of §CLI are superseded.
- **The upgrade notice** replaces "ask Aura in chat to do it once" in §Upgrade. One notice per task that 0166 paused, on its notify route:
  `Il task «<goal>» è fermo dall'aggiornamento di Aura: ora un task programmato fa solo le azioni che approvi sulla sua card. Per riattivarlo chiedi ad Aura in chat di programmarlo di nuovo, poi annulla questo.`
  - It is owed while the task has an `upgraded_paused` event, no `upgrade_notified` event, and is still paused with reason `consent`. The step records it as an `upgrade_notified` event (source `upgrade`, actor `aura`), so a second start sends nothing.
  - A notice is pushed and never queued. `aura.pending_notifications` needs a run or a steer row as its owner (`num_nonnulls(run_id, steer_queue_id) = 1`, migration 0109), and a notice has neither. How a delivery failure settles:
    - **Partial.** One push landed, for example on one of a task's Telegram accounts: the notice is recorded, and the accounts it missed are logged.
    - **Permanent.** Every account it missed is gone for good (unlinked, or the bot is blocked): the notice is recorded and the failure is logged, as a run's push gives up on such an account.
    - **Transient.** Nothing landed and a retry could help (Telegram unreachable, the WhatsApp or email tool not mounted yet): the notice stays owed. The start tries again a minute apart, ten attempts in all, then the next start tries again.
    - **Pushed but not recorded.** The record or its commit failed after a push landed: that start does not push it again, so the next start sends one duplicate at most.
  - The conversation the task answers in gets one copy of the notice per start, written at its first attempt. A push that missed for good carries Aura's `Not delivered via <route>: <error>` note, as a run's record does. A push a retry may still deliver carries `Not delivered via <route> yet, Aura will try again: <error>`, since the copy is not rewritten when a later attempt lands. A route-none task is recorded with nothing sent and no copy, since a run's record on route none stays silent too.
  - The open creation pauses of the agent_jobs 0166 cancelled close at start, before the approval-expiry sweep's first pass, with the model-facing answer `This task was cancelled when Aura was upgraded: an agent_job is now scheduled from its consent card. Ask the operator whether to schedule it again.`
- **Dropped:** [Aggiungi al task] (§Settlement, notice and [Aggiungi al task]: its button, callback, handler and board action), the goal edit that suspends a task (§Edits and re-approval, first bullet), approve from the board, pause expiry, the job-context prompt line (§Prompts and descriptions, third bullet), and the trial send stopping at a draft.
- **What this does not prove:** that operators read the notice, or that they schedule the tasks again. The count of `upgrade_notified` events against the tasks still paused for `consent` a week later is the measure.

## Why (measured)

- **The summary to yourself cannot be sent.** A task cannot send the operator their own summary by email (T4); the refusal even says "a message to someone else" (finding 2).
- **Refused runs look green.** A run whose only action was refused shows "completed" (T3, T4, T7b; finding 1).
- **An "always" grant is too wide.** A gated tool runs in a task only under an "always" grant, which also covers every chat. The one real failure in 30 days was that gap (2026-11-29), already closed by `f53b672f9`.
- **Creation approval is a machinery of its own.** It runs to about 1,100 lines across 14 files (recon §1.2): a row written at park time, a resume decision, a sweep, a synthetic pause minted after 60 s, hourly reminders, the one-shot lapse.
- **Edits go unchecked.** Editing a task's goal needs no approval (T6).
- **The agent can name its tools.** In T8 the agent named, before scheduling, every tool its runs then used: 5 tasks of 5.

## Goals

1. **The trial.** An `agent_job` is scheduled after the agent has done the work once, in the same conversation, with the operator present. Cards in the trial are the chat's ordinary cards. A send in the trial is the chat's message-draft card, which the operator sends or declines.
2. **One card.** The schedule call parks one card showing:
   - the goal and the cadence;
   - every subject the agent declared, each marked **✓ provato** (the trial ran it) or **⚠ non provato**;
   - the recipients of each outbound subject, and the domains of each egress subject;
   - an **apertura** line for every open-egress subject (below).

   The button is **[Pianifica]**. The task row, its consent and the first audit events are created only when it is pressed, in one transaction. Decline creates nothing.
3. **During a run:**
   - **In the consent:** a call runs with no card, whatever its tier.
   - **Outside the consent:** a call is refused at once.
   - **Outbound calls** run only to recipients in the consent; **egress calls** only to domains in it.
   - **No consent, no run:** a run whose task has no consent refuses every call.
4. **After a refusal:** the run settles `failed`, naming what was missing. The operator gets the failure notice with **[Aggiungi al task]**, which adds the missing tool, recipient or domain.
5. **Edits.** A goal edit suspends the consent: the task pauses with reason `consent` until the operator re-approves the same list in the cockpit, or re-schedules it from a new trial. A cadence or notify edit keeps it.
6. **Audit.** Every change to a consent, and every refusal against it, is an append-only event naming what changed, who caused it and from which card, button or run. A metric counts refusals.
7. **Deletion.** The agent_job half of the creation-approval machinery is deleted. The `kind=message` half stays (recon §1.3).

## Non-goals

- **"Ask me first" in the middle of a run.** No measurement asks for it: runs never park, so the 24 h window, server-side continuation, run conversations and the waiting run state of the 11-30 design are not built.
- **A lifetime on the consent, and a send rate limit.** Both are controller's calls; the operator may overturn them.
  - The consent is per task, bound to recipients and domains, and cancel is one click; an expiry would need renewal machinery nothing measured asks for.
  - The task's step budget already bounds a sending loop.
- **Network-layer egress filtering per run.** It is the real containment for the shell and the browser, but the box's FQDN allowlist was removed on 2026-11-25 (`egress.go:5-6`). This design labels open egress on the card and leaves the network layer to a later spec.
- **Learning the operator's habits.** A later spec, after 2-3 weeks of this design's audit log on real tasks (see "Habits").
- **Scheduled messages (`kind=message`), reminders and system tasks.** Unchanged.

## Anti-goals (failures even if it "works")

- **A run executes a call outside its consent,** through a grant, a policy, a profile short-circuit or a fallback.
- **A task row exists before the operator pressed [Pianifica].**
- **The card hides something:** a subject is in the consent but the card did not show it, a ⚠ subject is shown without its mark, or an open-egress subject is shown without its line.
- **An outbound call reaches a recipient, or an egress call a domain,** that is not in the consent.
- **A consent changes with no audit event,** or an event is updated or deleted.
- **Two creation mechanisms live side by side** for agent_job after the upgrade.
- **A learned signal widens a consent.** Habits may propose; only the operator grants.

## LibreChat / Hermes / Cowork

| Question | LibreChat (`b59574c6`) | Hermes (`0e389af6`, read 2026-11-30) | Cowork (docs, 2026-12-01) | Aura takes |
|---|---|---|---|---|
| What is approved at creation | The agent's fixed tool list, whole or tool by tool, with an ask-first subset and a lifetime (`packages/api/src/schedules/README.md`) | Nothing; "created paused" optional (`cron/jobs.py`) | Name, prompt, cadence and an approval mode; no tool list | The agent's declared list, each subject marked tried or not by the trial, with recipients and domains |
| A call outside it | Refused (`tool_policy_denied`) | Denied at once (`tools/approval.py` `_unattended_deny`) | Pauses on a prompt; declined after about 48 min or at the next run | Refused at once, with a notice and [Aggiungi al task] |
| How the list grows | Edit the schedule (re-grant) | — | "Allow for all scheduled runs", per task, run by run | [Aggiungi al task] from the failure notice |
| Edits | Any edit but pause/resume ends the grant | — | — | Goal edits suspend it; cadence and notify do not |
| Ask during a run | "Ask me first" pauses the run | Impossible | Default | Not built (non-goal) |
| Audit | Grant stored with the schedule | — | — | Append-only consent events, linked to card, button or run |

## Design

### The consent

**A subject** is the gateway's `(tool, action)`: `subjectFor`, `gateway/scope.go:61-71`. `action` is present only for the tools in `multiplexedClassifiers` (`classify.go:32-39`). Some subjects also carry a destination binding.

**Outbound subjects** deliver to a person, whatever their tier, and are bound to a recipient set:

| Tool | Recipient field(s) |
|---|---|
| PIM `send_email` | `to`, `cc` |
| PIM `create_event`, `update_event` | `attendees`; empty means no outbound |
| WhatsApp `send_message`, `send_file`, `send_audio_message`, `send_reaction` | `recipient` |

`respond_to_event` and `delete_event` notify people their arguments do not name, so they are ordinary subjects.

**Egress subjects** take a URL and are bound to a domain set:

| Tool | URL field |
|---|---|
| `web_fetch` | `url` |
| browser `agent_browser_open`, `agent_browser_read`, `agent_browser_tab_new` | `url` |

- **Redirects:** `web_fetch` re-checks every redirect hop's host against the set, so an open redirect on a consented site cannot leave it. The fetcher already refuses to auto-follow and revalidates each hop for SSRF (`internal/web/transport.go:44,80`); the domain check joins that hop check.
- **`web_search` is not an egress subject.** Its query goes to SearXNG's engines, not to a host the content's author controls.
- **Browser calls with no url, and bare hosts (operator, 2026-12-02 and 2026-12-03).** `agent_browser_read` and `agent_browser_tab_new` with no `url` act on the box's own tab, whose navigation was checked when it happened: they pass the domain check. `agent_browser_open` with no url is refused. A `url` with no http or https scheme (`go.dev`) is refused: Aura's browser bridge already refuses one before the call (`mcptools/bridge_browser_arguments.go:73-77`), so reading it as https in the gateway was code no call could reach (measured 2026-12-03, `7476e7f5b`).
- **Any site (operator, 2026-12-02).** The operator's case: "se chiediamo all'agente di riassumere tutte le notizie come fa?" A task whose goal needs sites the trial cannot list (the day's news, open research) would have every new site refused.
  - **How it is declared:** such a task declares the egress subject with the single domain `*`, meaning any site.
  - **What the card shows:** the subject reads "qualunque sito", and it is listed on the open-egress line ("può inviare dati a qualunque sito"), as `shell_exec` is. The operator approves it knowing that.
  - **What it changes at run time:** the domain check and the redirect-hop check pass for any host. The other checks still apply: subject listed, SSRF, the run's other subjects.
  - **What `*` may and may not be:**
    - It is valid only alone, and only on an egress subject.
    - A recipient is never `*`.
    - The trial's fetched domains do not narrow a declared `*`.
  - **The default stays bound:** an egress subject with no `*` keeps the domains of its trial and declaration.
  - **Threat:** a run that reads private data (mail) and holds `web_fetch` on any site can carry that data out in a URL after an injected instruction. That is the harm the binding contains. The label makes the trade visible on the card instead of filtering it, as for every open-egress subject.

**Open-egress subjects** can reach any public host in a way no argument names:
- `shell_exec` and the other box tools: the box has full public internet;
- the browser's in-page actions: `agent_browser_click`, `fill`, `type`, `eval`.

They are ordinary subjects, but the card adds a line in Italian, in substance "può inviare dati a qualunque sito", so the operator approves them knowing that.

**One Go map** beside `mcptools/bridge_risk.go` holds the three tables. The builder re-reads the mounted schemas at implementation.

**MCP servers added for the task (revision 2026-12-01, operator: "l'utente può aggiungere MCP all'esigenza").** The operator, or Aura through self-extension, can mount a new MCP server during the trial, precisely because the task needs it. The tables above cannot know its tools, and a tool's name does not identify its server. So every MCP subject, known or new, gets two more properties.
- **A definition pin.** The bridge computes `Spec.DefinitionDigest`, a SHA-256 over:
  - the mount namespace and the mount's endpoint or command identity, as the registry row gives it to the bridge;
  - the tool's name, description, input schema (canonical JSON) and annotations.

  It does so where it builds the spec (`specFromToolDefWithPolicy`, `mcptools/bridge.go:162`). The consent stores the digest of each MCP subject. A run whose tool's current digest differs is refused with reason `definition_changed`. The server may have been replaced, or the tool redefined: LibreChat's `binding_mismatch`.
- **An honest destination label.** An MCP tool in none of the three tables is classified from its annotations:
  - `readOnlyHint` false and `openWorldHint` true (the MCP default when absent, already read by `annotationOpenWorld`, `bridge_risk.go:310-318`) means it can carry data to destinations no argument names Aura knows: it is an **open-egress subject**, and the card shows its line;
  - a read-only tool that is not open-world is an ordinary subject.

  `Spec.OpenWorld` carries the bit from the bridge.
- **Built-in tools are not pinned:** they change only with an Aura release, which is reviewed code.

The three tables then stay a list of precise bindings for tools Aura knows. A new MCP is never silently "ordinary": either a table binds its destination, or the card says it is open.

**The definition pin is dropped (operator, 2026-12-03: "allora non facciamolo").** Threat before defence, written out before Task 4b was built:
- **What it would protect:** a mounted MCP server that redefines a tool between the card and a run (an MCP "rug pull").
- **What it does not protect:** a server that changes what a tool *does* behind an unchanged definition, which is the harm that matters. This spec already said so (open items).
- **What already contains the rest:** a run's destructive calls run only for subjects on its card; a server that runs in the box is contained by the box. ~~An MCP tool no table binds carries the open-egress line on its card (Task 4c).~~ Struck 2026-12-03: the destructive-calls-only paragraph above removed that line, and a call that is not destructive is not held to the consent at all.
- **What it would cost:** every update of a recipe sidecar (calendar, WhatsApp, browser, Gofer) changes tool descriptions, so every task using one would stop with `definition_changed` until plan 2's re-grant button exists.

So there is no `Spec.DefinitionDigest`, no `definition_changed` refusal and no digest on the card. ~~The honest destination label stays.~~ Struck 2026-12-03: the label went with the open-egress line (the destructive-calls-only paragraph above). The `definition_digest` columns that migration 0165 created, and `consent.Subject.DefinitionDigest`, have no writer and are removed. The bullets above and below that name the digest are kept as the design that was weighed, not built.

**Canonical form.** `messagedrafts` does not canonicalise (`validation.go:230-255`), so the consent defines it:
- **email:** trimmed and lowercased;
- **WhatsApp:** a phone number or `<digits>@s.whatsapp.net` reduces to its digits; other JIDs (`@g.us`, `@lid`) are kept verbatim, trimmed;
- **domain:** the URL's host, lowercased, reduced to its registrable domain (eTLD+1, e.g. `blog.go.dev` → `go.dev`), through `golang.org/x/net/publicsuffix`. The module is already a dependency (`go.mod`: `golang.org/x/net v0.63.0`).

A call matches only if every recipient or domain it names, canonicalised, is in the set.

**Storage.** New tables, created in one migration:
- **`aura.scheduler_task_consents`,** the consent in force, one row per subject:
  - `task_id` (FK, cascade), `tool`, `action` (default `''`);
  - `recipients text[]`, NULL when not bound (`domains text[]` and `definition_digest text` were dropped by migration 0168, 2026-12-03);
  - ~~`tried boolean`, which records the card's ✓ or ⚠;~~ dropped by migration 0169 with the trial (2026-12-03);
  - PK `(task_id, tool, action)`;
  - owner-isolation RLS like `gateway_approval_grants` (0099).
- **`aura.scheduler_task_consent_events`,** the audit log, append-only with a trigger rejecting UPDATE, DELETE and TRUNCATE, like `tool_invocations` (0011/0016):
  - `id`, `task_id`, `identity_id`, `at`;
  - `kind`: `granted`, `added`, `suspended`, `reapproved`, `refused` or `upgraded_paused`;
  - `tool`, `action`, `recipients` (`domains` and `definition_digest` dropped by 0168, `tried` by 0169);
  - `code` (migration 0167, 2026-12-02): on a `refused` event, the refusal's code (`outside_consent` or `recipient`; `domain` stays accepted for the rows written before 2026-12-03), NULL on other kinds;
  - `run_id` (nullable FK to `agent_job_runs`);
  - `source`: the approval pause token of the card, `button:<run id>|<index>`, `cli`, `migration`, or `run` for a refusal;
  - `actor`: the operator id, or `run`.
- **`paused_reason`** gains the value `consent`, with 0150's two CHECKs redefined.

The migration number is `ls internal/db/migrations | tail -1` plus one at landing (0165 on 2026-12-01).

**The metric.** A refusal against a consent increments a counter labelled by reason (`outside_consent`, `recipient`, ~~`domain`, `definition_changed`~~) on the existing metrics registry, named by the registry's conventions. Struck 2026-12-03: the domain binding and the definition pin were dropped (Task 4b), and the metric's catalog allows only `outside_consent` and `recipient` (`internal/obs/catalog.go:218`).

### The trial and the card (`task schedule`, kind `agent_job`)

**The schema.** `task`'s schema gains `tools` for `kind=agent_job`: an array of `{tool, action?, recipients?, domains?}`, required for an agent_job. Amended 2026-12-03: `domains` is gone (Task 4b) and `tools` is optional; it lists only the destructive actions, and an empty or missing list makes the card that says its runs take none. It stays a flat object property, with no root enum or oneOf (`task.go:148`, DeepSeek 400s on them).

**The review.** The `task` tool implements `tools.CallReviewer` (`call_review.go:20`) for `schedule` with kind `agent_job`. It replaces `hostReviewApproval` for agent_job, so the parked-call path carries it on every profile (`llm_agent_approval.go:86,128`). `ReviewCall`:
1. **Validates** the schedule as today (`validateSchedule`, delivery, cadence), and the declared list:
   - every tool exists;
   - every action belongs to its tool;
   - every outbound subject names its recipients and every egress subject its domains, either declared or found in the trial;
   - the list is not empty.

   A failed validation is an error, so the call is refused with a reason the model can act on, like any invalid schedule.
2. **Marks each subject ✓ or ⚠** from this conversation's last 24 h:
   - **An ordinary or egress subject** is ✓ when an `end` row in `aura.tool_invocations` for that tool has `status='ok'`. For a multiplexed tool the action is re-derived from `args_raw`. An egress subject takes the domains of those rows' `url`s, merged with the declared ones.
   - **An outbound subject** is ✓ when a `message_drafts` row for that tool in this conversation was resolved by the operator, sent or declined. Its recipients come from the effective args (`Draft.Review()`, `review.go:84-87`). For a tool with no draft card, such as a calendar invite, an `ok` end row whose `args_raw` gives the recipients counts.
   - **Only chat rows count.** A scheduled run writes its ledger rows into the same origin conversation (`handlers/handler.go:192-196`). The job's end rows therefore carry `meta.scheduled_run_id`, a new key in its ledger metadata, and the query excludes them.
   - **Anything else is ⚠.** A ⚠ subject's recipients or domains are the declared ones.

   A new sqlc query selects by `conversation_id` and time window; none exists today (recon §4.2). The marks are information for the operator, not a gate: a truncated `args_raw` or a transient error can only turn a ✓ into ⚠, never block the schedule.
3. **Parks the card.** It returns `Needed` with:
   - **Question and Presentation:** kind, cadence, first run, goal; then one line per subject with its mark, its recipients or domains, and the open-egress line where it applies, rendered through `approvaltext`;
   - **ExecuteArgs:** the model's arguments plus a top-level `consent` field carrying the subjects, bindings and marks. It sits outside `payload`, so `classifyTask`'s keyword scoring of the payload (`scoring.go:80,95`) cannot move the tier, which a `CallReview` may not change. The model-facing schema does not offer `consent`;
   - **Binding:** a digest of `ExecuteArgs`;
   - **StandingAction:** `""`, so no "always" is offered.

**The accept** executes `actionSchedule` with `ExecuteArgs`. In one transaction it creates the task `active`, its consent rows, and one `granted` event per subject, with the card's pause token as source.
- **`consent` is trusted only on an accepted call.** `actionSchedule` reads the field only when `tools.ApprovedCallFor(ctx)` authorizes exactly these arguments. Otherwise it refuses an agent_job, so a model that writes `consent` itself gains nothing, and a headless caller cannot create one.

**The decline** creates nothing. **The pause** expires like any approval pause (the generic TTL sweep, `approval_expiry.go`, kept).

**What the description tells the model:**
- **The trial comes first:** do the work once now, including a send to its real recipient, which drafts to the operator; schedule only after it.
- **`tool_search` is the loader, not a capability.** It is never a subject, and is always allowed in a run.
- **A conditional step:** a step that runs only sometimes, such as a send that fires only when an alert fires, is declared anyway with its recipients. The card shows it ⚠.

**From a scheduled run.** A run that calls `task schedule` for an agent_job is refused (`OperatorRequiredError`), because nobody can approve a card there.

### A run

**The consent on the context, always.** `AgentJobHandler.Run` loads the task's consent and puts it on the run's context: a new gateway ctx value carrying task id, run id and subjects, beside `WithResponder` and friends (`gateway/message_draft.go:13-19`).
- **Every agent_job run carries one.** An empty consent is still a consent: ~~every call is refused, `tool_search` excepted~~ every destructive call is refused, and every other call runs (amended 2026-12-03: the consent binds destructive calls only).
- **A failed load fails the run** before the first model call.

**The check in `Decide`.** It runs **before** the profile short-circuit (`decide.go:79-81`), as `decideReviewedMessage` already does, so it holds on every profile:
1. **Subject not in the consent:** deny, recorded as a deny fact with `reason: outside_consent` and Refusal=true. The reason the model reads: "`<tool> <action>` is not in this scheduled task's consent: it was not run. Report it; do not retry."
   - ~~An MCP subject whose current `Spec.DefinitionDigest` differs from the stored one is denied the same way, with reason `definition_changed`.~~ Dropped 2026-12-03 (the definition pin, above).
2. **Outbound subject in the consent:** allowed only if every recipient of the call, canonicalised, is in the set. Otherwise deny, with reason `recipient` naming it.
   - **The draft-reviewed targets** (`send_email`, `send_message`) skip `decideReviewedMessage`'s claim when allowed, and are reserved Destructive like a reviewed send (`message_draft.go:39-49`).
   - **The others** go through the ordinary reservation.
3. **Egress subject in the consent:** allowed only if the URL's registrable domain is in the set. Otherwise deny, with reason `domain` naming it. `web_fetch` applies the same check to each redirect hop.
4. **Any other subject in the consent:**
   - a deny policy still wins (`needDeniedByPolicy`);
   - a `needsPerson` subject (`mail_watch add_rule/correct`) is still refused;
   - otherwise the call is allowed with no card, whatever its tier, recorded as `approval_scope: consent`.
5. **Every refusal** writes a `refused` event, with `run_id` and the denied tool, recipient or domain, and increments the metric.

**No consent on ctx** keeps today's path. That is chats and the tasks that are not agent_job, never an agent_job run.

**Tool reviewers.** A tool's own reviewer (`CallReviewer`: `shell_exec`'s destructive patterns, `plugin_pack`) still refuses in a run with `OperatorRequiredError`. The consent answers the gateway's need, never a tool's own (11-30 spec ruling 3, kept).

**Unchanged in a run:**
- **The roster.** Tools outside the consent stay visible to `tool_search`, so a refusal names what the run reached for.
- **`ask_user`** keeps today's auto-reject (`agentjob.go:131-155`).

**The outbound refusal line** (`agentjob_outbound.go:11`) names the recipient and says it is not in the task's consent. It no longer says "someone else".

### Settlement, notice and [Aggiungi al task]

- **Failed when something was refused.** A run in which any call was refused by the gateway settles `failed`. This covers `outside_consent`, `recipient`, `domain`, `no_approver`, `message_review` and tool-reviewer refusals. Its `last_error` names each one.
  - The model's summary is kept as the run's summary.
  - The refusal is already in the drain (`ToolInvocation.Refused`, `agentjob.go:232`); settlement reads it instead of returning `nil`. This fixes finding 1.
  - It counts toward `AURA_SCHEDULER_PAUSE_AFTER_FAILURES`, so a task that keeps missing the same thing pauses itself (reason `failures`).
- **The notice** is the existing failure notice on the task's notify route (`dispatch_tell.go` `failureText`).
- **Telegram buttons.** The notice carries one **[Aggiungi al task]** inline button per refusal of kind `outside_consent`, `recipient` or `domain`, at most 3 and then "…in cockpit".
  - **For an MCP subject,** the notice repeats the open-egress line when it applies.
  - **The callback** uses a new unique `aura_task_add` with data `<run id>|<index>`, the index into that run's `refused` events in order (the 64-byte cap, `hitl.go:~455-466`).
  - **The handler** checks that the linked account owns the task, then upserts the consent row (a new subject, or a recipient or domain appended) and writes an `added` event with source `button:<run id>|<index>`.
  - **Other refusals** get no button: adding to the consent would not change them.
- **Cockpit.**
  - The scheduler board's run row shows the refused events with the same action: `POST /api/governance/scheduler/{id}/consent` with `{run_id, index}`.
  - The board shows the consent, each subject with its mark, its bindings and its source, and the task's event history.
- **No automatic rerun.** The next fire uses the widened consent. The board's existing "run now" (`RunTaskNow`) is the way to try at once.

### Edits and re-approval

- **PATCH** (`governance_write_scheduler.go:183-222`) keeps its fields:
  - **a changed goal** (the payload) sets `status='paused', paused_reason='consent'` and writes a `suspended` event, in the same transaction;
  - **a schedule or notify change** keeps the consent and the status.
- **`POST …/{id}/approve`** on an agent_job paused with reason `consent` re-activates it with its stored consent, and writes `reapproved` events. The board shows the list, with marks, before the button. On a task with no consent rows it answers 409 "re-schedule it from a chat trial".
- **Resume never clears a `consent` pause.** `ResumeTaskRow` (`scheduler_tasks.sql:226-229`) re-activates any paused task today. It gains `AND paused_reason IS DISTINCT FROM 'consent'`. The cockpit's `/resume`, the CLI's `task resume` and the model's `task resume` then answer that the task needs re-approval.
- **No cockpit route edits the list,** other than [Aggiungi al task]. A different list is a new trial in chat: the agent schedules a new task, and the old one is cancelled.

### CLI

`aura task schedule --kind agent_job` requires `--tools`, repeatable, in the form `tool[:action][=recipient,...][@domain,...]`.
- It creates the task `active` with consent rows marked ⚠ and `granted` events with source `cli`.
- The operator typed the list, so there is no trial and no approve step.
- `aura task approve` remains only for re-activating a `consent` pause.

### Habits (constraint now, design later)

The operator asked how the agent learns their habits over time.
- **The data.** The audit log is designed to be that data: every grant, addition, suspension and refusal, with task, subject, bindings, ✓/⚠, source and time. It is the outcome record Aura's adaptive loop lacks today: its third leg, outcome, is wired only in the benchmark.
- **What this design adds:** nothing that learns, and one constraint: no learned signal ever writes a consent row. A later habits spec may only **propose**, and each proposal is the operator's press. For example:
  - a subject pre-marked "suggerito" on a card;
  - "vuoi che lo pianifichi?" after a repeated chat request;
  - "rimuovere X, mai usato da settimane?".
- **When it is built,** each learned piece must beat its dumb baseline out of sample or be dropped (CLAUDE.md, BASELINE OR DROP). It starts in shadow, like the urgency centroid.

### Deleted (each confirmed by a grep over callers at the time, not from this list)

These go for agent_job; `kind=message` keeps its half (recon §1.3):
- **Park and resume:** the park-time row and `hostReviewApproval`'s agent_job branch (`task_approval.go:86-125`), `scheduledTaskDecision` (`runner/scheduled_task_resume.go`) and `ResolveChatTaskApproval`.
- **Card text:** the agent_job part of `approvaltext` `derive*Scheduled*`.
- **Sweeps:** `sweepApprovalReminders`, `approvalMintGrace`, `MintApprovalPause` and `approvalPauseEnsurer`'s non-message branch; the agent_job branches of `deliver_lapsed.go`.
- **The Telegram push:** `DeliverApproval` and `approvalPromptText`, if no message path uses them.
- **Schema:** `approval_reminded_at` (column, selects and sqlc); `AURA_SCHEDULER_APPROVAL_REMINDER_SEC` and `AURA_SCHEDULER_APPROVAL_GRACE_SEC` (compose, `.env.example`, code).
- **The board:** the pending-approval badge for agent_job.
- **Tests:** the tests that pin those behaviours (recon §9.1) are deleted with their code, or rewritten when the behaviour changes. Each such commit says which and why.

### Prompts and descriptions

- **`task`'s description** (`task.go:163,181,183,187`) drops these sentences:
  - "resolves its own tools when it runs";
  - "cannot send a message to anyone other than the operator";
  - "waits for approval … reminded".

  It says instead:
  - do the work once now, so the operator sees it;
  - then schedule with `tools` naming what the task uses, with recipients and domains;
  - a run may use only those, and may reach only those recipients and sites.
- **The system prompt's** "Delegating is not doing" paragraph (`prompt.go:61`) gains one exception: a scheduled agent_job is first done once, now. Hand-offs and swarm delegation are unchanged.
- **The job's own context** (`agentjob.go:42-45`) adds: "Only the tools, recipients and sites this task was approved for will work; a refused call is reported, not retried."
- **English only** (operator rule).

### Upgrade

- **In the migration:**
  - **`active` and `paused` agent_jobs** become `paused` with reason `consent`, with one `upgraded_paused` event each, source `migration`. They have no consent rows.
  - **`pending_approval` agent_jobs** become `cancelled`.
- **In a one-time step at the first start after the upgrade,** recorded so it never runs twice. SQL cannot do this part: expiring a pause writes an answer through the Runner (`runner_expire_approval.go`).
  - The open creation pauses of the cancelled tasks are expired with an explanatory answer.
  - The operator gets one notice per affected task, on its notify route. It names the goal and says the way back is to ask Aura in chat to do it once and schedule it again.
- **No consent is derived from past runs:** they ran with nobody watching.
- **Nothing runs on the old rules after the upgrade.** An upgraded task has no rows, so approve answers 409 and resume refuses. If one ran anyway, its empty consent would refuse every call.

## What done means

Measured on the running stack, then on the lab VM, with a file in `docs/superpowers/verification/`:
1. **Trial and card.** In chat, the agent:
   - fetches a page, drafts a mail to the operator's own address (the operator approves it), and schedules;
   - gets one card showing `web_fetch` ✓ with its domain, `send_email` ✓ with the recipient, and a declared-but-untried subject ⚠.
   - [Pianifica] creates the task `active` with that consent and its `granted` events, and no row existed before.
   - **Decline** leaves no row.
2. **The summary mail.** The run sends the summary to the operator's address, with no card, and the mail arrives (T4 inverted).
3. **Outside the consent.** A run reaches for a tool outside its consent:
   - the call is refused;
   - the run reads `failed`, naming it;
   - a `refused` event exists, and the metric moved;
   - the Telegram notice carries [Aggiungi al task];
   - pressing it adds the subject with an `added` event, and the next "run now" uses it.
4. **Destinations.** Each of these is refused, and the refusal names it:
   - a send to an unlisted recipient;
   - a `web_fetch` to an unlisted domain;
   - a redirect from a listed domain to an unlisted one.
5. **Open egress on the card.** A task declaring `shell_exec` shows the open-egress line on its card.
6. **An MCP mounted for the task.** In the trial, an MCP server is mounted and one of its open-world tools used:
   - the card lists the tool ✓ with the open-egress line.
   - (The digest and the `definition_changed` refusal were dropped on 2026-12-03, the definition pin above.)
7. **Edits.**
   - A goal edit pauses the task with reason `consent` and writes `suspended`.
   - Approve re-activates it and writes `reapproved`; resume is refused.
   - A cadence edit changes nothing.
8. **Every profile.** The consent check holds on `dev` as on `single_user_hardened`: a unit test per profile.
9. **Fail closed.** Tests pin it:
   - a run of a task with zero consent rows refuses every call;
   - a subject whose only evidence is a row written by a scheduled run is shown ⚠, not ✓.
10. **Audit.** The events table rejects UPDATE and DELETE: an integration test.
11. **Upgrade.** The VM's existing agent_jobs come up paused with reason `consent` and an `upgraded_paused` event, and the operator is told once. Approve answers 409, resume refuses, and re-scheduling from a chat trial brings one back.
12. **Deleted code.** A grep for the deleted symbols returns nothing.
13. **Gates** (prd.md §18):
    - coverage ≥ 85% on the matrix;
    - mutation ≥ 70% on the new gateway rule, the canonical forms and settlement;
    - race clean, no goroutine leak.

## Decisions taken by the controller (the operator may overturn them)

- **The card shows the declared list with ✓/⚠ marks from the trial, and the operator approves what they see.** The marks inform; they do not gate.
  - **First version:** a declared subject with no trial evidence blocked the schedule with a directive.
  - **Why it changed:** a heuristic over redacted logs can trap the agent in a loop, while the consent itself is an explicit record created at the press.
- **No lifetime, no ask-first, no send rate limit.**
- **A run with any gateway refusal** settles `failed`, and counts toward the pause-after-failures counter.
- **The consent allows a listed Destructive subject** with no card. A deny policy and a tool's own reviewer still win.
- **Storage:** two side tables, the consent in force and its append-only events.
- **The CLI** creates an agent_job with its consent and no approve step.
- **A goal edit** suspends the consent; re-approval reuses the stored list.
- **Destinations:**
  - recipients and domains are bound wherever an argument names them;
  - open egress is labelled on the card, not filtered;
  - network-layer filtering is a later spec.

## Decisions after the builder check (2026-12-01, controller's calls; the operator may overturn them)

The builder check asked 6 questions and found 2 claims the code contradicted. Both claims are corrected above, and the rulings are folded into the design:
1. **Fail closed.** Every agent_job run carries a consent, even an empty one, and resume never clears a `consent` pause.
2. **Recipient binding by delivery, not by draft support.** It covers the WhatsApp file, audio and reaction sends, and calendar invites.
3. **Canonical recipients** are defined by the consent, because `messagedrafts` does not define them.
4. **Trial evidence is chat-only.** A scheduled run's rows carry `meta.scheduled_run_id` and never count.
5. **The consent travels in a top-level `consent` field outside `payload`,** so the tier cannot move. It is trusted only on an accepted call. The directive loop of the first version is gone: see the ✓/⚠ decision above.
6. **Upgraded tasks come back only through a chat trial.** Pause expiry and the notice run in a one-time startup step, not in SQL.

## Open for the builder

- **The exact sqlc queries** for the ✓/⚠ marks (window, multiplexed action from `args_raw`, URLs from `args_raw`).
- **Rendering:** how the card renders long recipient and domain lists inside `approvaltext` limits.
- **The metric's name,** per the registry's conventions.

## What this design does not settle

- **The miss rate.** How often real runs reach for something the card did not list. T8 measured declarations on 5 tasks, not real workloads. The audit log answers it after two weeks on the VM: the `refused` and `added` events.
- **Network-layer egress filtering** for the shell and the browser (a later spec; the box's FQDN allowlist was removed on 2026-11-25).
- **Habits.** A later spec on the audit log's data, under the constraint above.
- **Retention** of the audit log.
- **An MCP server that changes behaviour or definition after the card.** Not pinned (the definition pin was dropped on 2026-12-03). ~~An open-world MCP tool is labelled open egress on the card for that reason.~~ Struck 2026-12-03: there is no open-egress line. Only a destructive call is held to the consent, and the box contains the rest.
