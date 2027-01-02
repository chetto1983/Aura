# Roadmap

The one place that says what is open. Written 2026-12-23 from an audit of all 174 plans against
git, the verification files, the execution ledgers and the
[consolidation inventory](specs/2026-10-09-consolidation-best-of-design.md).

- **This file holds the state and the order.** The reasons and the gates stay in the specs, the
  evidence in [`verification/`](verification/), the measured decisions in `prd.md`.
- **A plan in [`plans/`](plans/) is open work.** When it closes, its row leaves this file, whatever it
  still owes moves to "Owed by closed plans", and the plan file is deleted in the same commit. One
  closed plan stays because code cites its numbered decisions (last section).
- **A plan's checkboxes are not its status.** Read its commits and its verification file.

## Open plans, in order of importance

The operator approved this order on 2026-12-23. The first row of a group comes first. A row that names no
code to write waits only for a run or a measurement.

### In progress

One permanent chat per person, the first of the three plans of its
[spec](specs/2026-12-27-main-chat-and-call-design.md), closed on 2026-12-30 ([run](verification/2026-12-27-main-chat.md)). Tasks 1, 2 and 3 of [background-work](plans/2026-12-30-background-work.md), the job
outside the chat, its result once with its files, and stopping or correcting it by saying so, are done and checked live ([run](verification/2026-12-30-background-work.md)).

**Where it stands on 2027-01-02.** The next work is [releases-only](plans/2027-01-01-releases-only.md) (Next 14): five tasks, none started, and the last release is
still v1.2.0 of 2026-10-25. After v1.3.0 come, in this order (operator, 2027-01-02), WhatsApp with several numbers (Next 16), a test that opens every page as an ordinary member (Next 17), and the week of real use, which needs a version that stands still. Nothing else with a new page comes before it.

Done since 2026-12-31:

- the live browser on a phone ([run](verification/2026-12-31-browser-view.md)), and the first trial of an extension for the person's own Chrome (Next 12);
- files given to a tool and shown on its card ([run](verification/2027-01-01-files-to-tools.md)), and the trial of GOWA for several WhatsApp numbers (Next 16);
- Strumenti open to every member, the activity log left to the administrator ([run](verification/2027-01-01-tools-for-members.md)), and one remote server on which each
  person signs in with their own account ([run](verification/2027-01-01-two-accounts-one-server.md));
- the CRM's next parts designed and ordered, and the first of them planned (Next 9);
- `master` green again: CI passed whole on `0fc75ddd`, with the stale baselines and three unsteady tests mended (what is left of it is in "Owed by closed plans").

The operator agreed the order on 2026-12-27: Strumenti and the proposals, both closed that day, then one main chat
(closed on 2026-12-30), its background work and its call (Next, 7), then a week of real use. On 2026-12-30 they brought
the week forward ("non vedo più la fine"): it starts after the release channel, with the
operator and one more person, no new page, and fixes only for what blocks them. background-work's Task 4 and the
call are done after the week, and only if they were missed in it. What nobody touched is removed, and a new version is cut. settings-redesign-2b and the rest of Next 4 come after that week.

### Security and continuity

| Plan | What is left |
|---|---|
| [cloudflare-tunnel](plans/2026-09-20-cloudflare-tunnel.md) | The live public, token-refresh and restart journeys, with the operator. `verifyTunnelNetwork()` runs inside that suite for the first time |
| [remote-access-wizard](plans/2026-10-27-remote-access-wizard.md) | Tasks 1-10 done. The attended live suite and acceptance 2, 3 and 5 |

### Modules

The operator put the modules ahead of the week of real use on 2026-12-27.

The CRM in Go closed on 2026-12-30. After the week of real use come who sees what in the CRM, in four plans, and the CMMS.

| Plan | What is left |
|---|---|
| [crm-administration-page](plans/2027-01-02-crm-administration-page.md) | Not started, four tasks: the page, every field renamed, their order and types, a company's address, VAT number and phone. The first of four plans of [who sees what](specs/2027-01-02-crm-who-sees-what-design.md); the organisation chart, the rule and the handing over of clients follow. After the week of real use, which takes no new page |

### Daily use

`anthropic-deferred-tools` and `deferred-roster-in-cached-prefix` are measured together.

| Plan | What is left |
|---|---|
| [settings-redesign-2b](plans/2026-12-24-settings-redesign-2b.md) | Not started, three tasks: Persone and Telegram, Accesso remoto, signing out with unsaved text. After the week of use |
| [releases-only](plans/2027-01-01-releases-only.md) (item 14) | Not started, five tasks: a release holds the eight images, a host follows it, the notice names the version, pushes stop reaching hosts, v1.3.0 |
| [daily-briefing](plans/2026-10-30-daily-briefing.md) (item 5) | Five working days against the no-model baseline. One run from chat passed on 2026-12-14 |
| [documents-3-the-rest](plans/2026-12-30-documents-3-the-rest.md) | Cut by the operator on 2026-12-30. Task 1, why a file cannot be read, is done with the page. The other five (a second try soon after a service fails, electronic invoices, photographed papers, a link for one paper, the fields set from the chat) wait for the end of the week of use, and each is done only if somebody missed it |
| [work-board](plans/2026-10-09-work-board.md) (item 3) | A run on a phone; a week of real use |
| [anthropic-deferred-tools](plans/2026-11-28-anthropic-deferred-tools.md) | Measured on the wire, not built: loading a tool still rewrites Claude's cached prefix |
| [deferred-roster-in-cached-prefix](plans/2026-12-16-deferred-roster-in-cached-prefix.md) | On master since `67f7d6d6d`, with no verification file: measure the cached prefix |
| [vision-large-photo-resize](plans/2026-11-28-vision-large-photo-resize.md) | Not built: a photo over the pixel cap is still refused |
| [browser-takeover](plans/2026-10-09-browser-takeover.md) (item 2) | Acceptance 1-5, with the operator in the live view |
| [unified-tool-approval](plans/2026-11-27-unified-tool-approval.md) | Case 3, `plugin_pack remove`, on a disposable plugin |
| [telegram-push-recipients](plans/2026-10-28-telegram-push-recipients.md) | Acceptance 7 |
| [telegram-account-links](plans/2026-10-27-telegram-account-links.md) | Acceptance 10 |

### Quality and completion

| Plan | What is left |
|---|---|
| [workbook-row-passages](plans/2026-10-17-workbook-row-passages.md) | The operator's code-set gate on the full index. Its question on the VM was answered on 2026-12-27, from a workbook's row ([run](verification/2026-12-27-card-description-vm.md)) |
| [embedding-burst](plans/2026-10-17-embedding-burst.md) | Acceptance 4: one catch-up over Aura's own sources |
| [mcp-elicitation-question-card](plans/2026-09-25-mcp-elicitation-question-card.md) | Steps 8 and 9, the classic path on the VM, the score |
| [sign-in-browser](plans/2026-11-02-sign-in-browser.md) | S5 (needs an ElevenLabs account), the recorded read-back, the closing gates |
| [image-video-generation](plans/2026-09-14-image-video-generation.md) | Criteria 1 (part), 6, 8, 9 and 10. Paid |
| [turn-recall-2-core](plans/2026-10-07-turn-recall-2-core.md) | Live. The frozen final split needs a new dated question set, then one paid run |
| [context-breakdown](plans/2026-08-09-context-breakdown.md) | Not started |

## Next

Designs that are approved or asked for, with no plan yet. The operator sets the order.

1. **The cockpit shell on Muse's layout**, what is left after the phone's frame: the rail and the quiet
   list on a desktop, then a visual pass ([spec](specs/2026-12-21-cockpit-shell-muse-layout-design.md)).
   Two questions in the spec are the operator's first. The operator put the shell first on 2026-12-23, the
   phone before the desktop ([spec](specs/2026-12-23-cockpit-phone-frame-design.md)).
2. **Documents that arrive filled in, as in Paperless-ngx** ([spec](specs/2026-12-27-documents-like-paperless-design.md), measured in
   `spikes/documents-fill/`). The operator chose to do in Aura what Paperless does, with the decision model for the labels, and approved all of it on
   2026-12-27. Three plans, each live before the next; the third was cut on 2026-12-30 (above). The first, the fields filled in, closed on 2026-12-30
   ([run](verification/2026-12-28-documents-1-filled-in.md)). The second, the page, closed the same day ([run](verification/2026-12-30-documents-2-the-page.md)); the rest [is planned](plans/2026-12-30-documents-3-the-rest.md).
3. **The rest of the scheduled task's sheet**: what it may do, and "edit in chat". The sheet itself (on/off, run
   history, run now, delete, for members too) closed with the main chat ([run](verification/2026-12-27-main-chat.md)). To spec.
4. **Memoria, Strumenti and one size of icon** ([spec](specs/2026-12-24-memory-tools-icons-design.md)): the
   memory as a page of sentences to read, correct and forget, in place of the map; Governance as Strumenti,
   in the settings' rows; the settings' icons for the whole cockpit; the small faults of every page. Four
   small plans. The first, Strumenti's area and its connectors, closed on 2026-12-27
   ([run](verification/2026-12-24-strumenti-1.md)); the other three have no plan yet and wait for the
   week of use. Approved by the operator on 2026-12-24, drawing and text.
5. **The end of a spoken turn.** The voice mode does not close when the operator has
   finished. It waits for 1.1 s under a fixed level (`web/src/chat/voice/silenceGate.ts`). Measured on
   their phone on 2026-12-24 ([numbers](verification/2026-12-24-voice-microphone.md)): in a quiet room the
   level falls to 0 between phrases, so the fixed level is not what keeps it open, and their pauses last 2 to
   9 s, so a silence rule alone cuts one thought into several turns. To spec, after Strumenti: when a
   sentence is finished, a level that follows a noisy room, and a microphone that closes when nobody speaks.
   The dictation in the message box (`dictationAdapter.ts`) has no automatic end at all: the spec takes both.
   Still to measure: a noisy room. Asked by the operator on 2026-12-24.
   The same spec looks at the voice mode's shape. In Muse a call does not leave the chat: the figure grows at
   the top, what is said becomes messages below it, and three buttons hang up, mute and enlarge.
6. **Import memory from another assistant**: a prompt to copy there, and a box to paste the answer
   into. Small. Done together with 4.
7. **Long work in the background, and the call**: sections 2 and 3 of the
   [main chat's spec](specs/2026-12-27-main-chat-and-call-design.md), approved by the operator on 2026-12-27, one plan each. The
   main chat they stand on closed on 2026-12-30 ([run](verification/2026-12-27-main-chat.md)). The call takes item 5 with it, after the week
   of use and only if it was missed (operator, 2026-12-30).
   **The Feed page** (item 13) comes after it: every post says why, one free-text box steers it. The offers on the empty
   chat, its first part, closed on 2026-12-27 ([run](verification/2026-12-27-proposals.md)).
8. **Goals, offers and one library** (item 14). To spec with item 13.
9. **The CRM as a Go sidecar:** done on 2026-12-30, in six parts ([spec](specs/2026-12-27-crm-go-design.md), [the cutover](verification/2026-12-30-crm-go-5-cutover.md)).
   What comes after it, in the order the operator approved on 2027-01-02 ([study](specs/2027-01-02-crm-gaps-study.md) of the CRMs of industry), all after the week of
   real use and each with its own spec:
   1. who sees what ([spec](specs/2027-01-02-crm-who-sees-what-design.md), plan in Modules);
   2. a deleted record brought back, duplicates merged, a person erased for good (what the law asks is to be checked with who knows it);
   3. activities with types of one's own, visits among them, and one timeline on the client's page, with meetings and mail after them;
   4. how a deal ended, more than one pipeline, and the forecast along the organisation chart;
   5. the machines at the customer's, if who buys Aura looks after them.

   Turnover, invoices and quotes stay in the ERP, SAP for the first who asked, and out of the CRM (operator, 2027-01-02). At most, later, an MCP server to the ERP, mounted
   like any other, with no code for it in Aura.

   The CRM has to suit every kind of business (operator, 2027-01-02): what differs is data, never code, and it works with nothing set. Before 3, the study's questions go to two or three
   different businesses. The first has a document to read, in Italian, written on 2027-01-02: the kinds of business, the three choices of who sees what, what the other CRMs do,
   and five questions. The operator sends it. The answers correct the spec before its second plan, the organisation chart. Not chosen: the inbox that fills the CRM, figures of one's own, automations.
10. **Open Artifacts, a study** (`openartifactsai/open-artifacts`, Apache-2.0): pages, slides, documents,
    sheets and design canvases that people edit and comment and an agent answers over MCP. Tried in a
    container on 2026-12-24 ([what was seen](specs/2026-12-24-change-a-page-design.md)). To measure on the lab
    VM before any plan: its site with Aura's sign-in and two people, the address it needs per artifact, its
    memory, Italian, and what it would replace. The operator chose on 2026-12-24 to study it, not to adopt it.
11. **One installation for 100 people** ([spec](specs/2026-12-26-hundred-people-design.md)), asked by the
    operator on 2026-12-26. It takes four plans: ingestion as a pool of one-shot runs fed by
    `aura.object_changes`, limits sized from the host, onboarding without Telegram, and a 100-person
    acceptance run. Postgres stays the only queue; Redis is not added. Three questions in the spec are the
    operator's first. The first plan, ingest-pool, closed on 2026-12-26
    ([acceptance](verification/2026-12-26-ingest-pool-acceptance.md)). Of the other three, limits sized
    from the host come first, split in two: idle-cost removed the work an idle installation does and
    closed on 2026-12-26 ([measurement](verification/2026-12-26-idle-cost.md)), then
    host-sized-limits sized what was left and closed the same day
    ([measurement](verification/2026-12-26-host-sized-limits.md)).
12. **The person's own Chrome, a study** (`browsermcp/mcp`, Apache-2.0, read at its 2026-12-29 state): an extension and a program on
    the PC through which an agent works in the sites the person is already signed in to, with no browser on Aura's
    host. Asked by the operator on 2026-12-31. A second browser beside Aura's, not in its place: it needs the PC on and
    a desktop Chrome, so no phone and no night runs. It speaks stdio on the PC only, so Aura would reach it as a remote
    MCP server behind a bridge there. Two things to settle before any use with real sign-ins: its own guide says to treat a
    page an agent browses as able to read and overwrite any file of the user, and its one `browser` tool for
    everything leaves Aura nothing to tell a read from a send. The operator's
    way around both (2026-12-31): no program on the PC, an extension of Aura's own, started from their code, that
    connects to Aura's server, with the cockpit to switch it on and off and give it permission by site, and separate
    commands to read, click and type. First step: a minimal extension that opens and reads one page on Aura's word.
    Aura always runs on a server: whatever stands on the PC calls Aura, never the other way. Read the same day,
    `zavora-ai/computer-use-mcp` (MIT, 8.0, mostly one author) drives the whole desktop of a PC. It listens on
    loopback only and needs a program always on, so it comes after the extension, and only for a named program that has no
    site. Taken from it for the extension: the agent pauses when the person moves the mouse, and at a sign-in
    leaves them the page until they press to resume.
    Read too, at 1.35.1 (`66a36d7`): `agent360dev/browser-mcp` (MIT, sent by the operator), the closest to the need. It works in
    tabs of the signed-in Chrome and asks the person for a code or a choice on their own screen. Its extension calls 127.0.0.1
    only, so it needs a program on the PC. Taken: the card that asks in the page, and its checks on actions that seem
    done and are not. Left: the CAPTCHA command, the cookies permission, 47 tools.
    **First run, same evening:** a throwaway extension (five permissions, no cookies, no debugger) that calls a bridge by
    WebSocket, the bridge an ordinary MCP server with `open_page`, `read_page` and `close_page`. In a test Chromium it read a page behind a
    sign-in cookie: open 60 ms on a local page and about 1 s on Wikipedia, read 15 ms, still there after a minute idle.
    Switched off it refused everything; on, it refused a tab it had not opened, `file:` and `chrome:`.
    **With Aura, on the lab VM (20:09):** asked in the chat which invoice was still to pay in a customer area that only that Chrome could
    open, she chose the tools herself and answered right in 5.5 s (page 52 ms, reading 6 ms). Learned: the bridge must be a part
    of Aura, because her guard refuses any other tool server on an inner address (rightly; the trial used a lab-only build); opening a page
    is declared as reading, or every page raises a card; the extension reconnected by itself 16 s after the bridge restarted, but
    its first connection fell after 38 s for a reason not found. Not proven: the operator's own Chrome, a real sign-in, the way through
    the edge with a certificate. Next: the drawing, for the operator.
13. **A lighter browser for Aura's own reading** (operator, 2026-12-31: "non ci sono browser meno esosi di memoria?").
    **Not now** (operator, same day: "lasciamo chrome com'è poi vedremo come farlo scalare"): Aura keeps the whole Chrome, and
    this is one of the ways to weigh when more people share a host (item 11).
    Playwright's `chrome-headless-shell`, already in the sandbox image, held 56 MiB with a blank page and 310 after
    scrolling a Wikipedia page, where Chrome held 249 and 608 (lab VM, one run each, 2 CPUs); it started in 0.4 s against
    0.9, and the live view got its frames. A site can tell it from a person's Chrome (no `window.chrome`, no plugins, no PDF viewer).
    To measure before any change: how many sites refuse it, Google's sign-in, and whether a login saved by one is read by
    the other. Likely shape: the light one to read, Chrome for a sign-in or when a site refuses. Lightpanda, which
    agent-browser also drives, draws no page: no pictures and no live view.
    Muse, asked the same day and read on browserleaks.com by its own browser: the whole Chromium 159 on a Linux machine in
    the cloud (6 cores, five PDF plugins, `webdriver` false), its sign-ins kept between tasks.
14. **Updates only from releases** (operator, 2026-12-31: "poi facciamo la pubblicazione di Aura e gli aggiornamenti saranno solo
    più di release, non più edge"). An installation is offered a release, never the `edge`
    images of each push. [Spec](specs/2026-12-31-releases-only-design.md) approved on 2027-01-01, plan in Daily use. It
    comes before the week of real use, which needs a version that stands still. **It is the next work.**
15. **A decent UI for `create-aura-appliance`** (operator, same day): put after browser-view and the first trial of the
    Chrome extension (12), both done. No spec yet; the releases (14) go first.
    **When: during the week of real use** (operator, 2027-01-02). It stands outside Aura, so what is being tried does not change. The operator, the same day: today's terminal questions are a technician's (SSH port, private key, install folder, systemd) and the
    end is "Aura si sta avviando", with no address. They asked to look at an industrial product. Read the same day, documentation only, no screen seen: **Ignition 8.3** (the SCADA server)
    splits in two: a short installer with "Typical" recommended, then "commissioning" in the browser, a few one-time questions with their defaults shown, a busy port moved by itself on a
    clean host, and a quick start with a working sample. **Coolify:** one command, no question, the link at the end, a second server over SSH validated with errors tied to their cause; to avoid, the
    first visitor becomes the administrator. **Home Assistant** and **umbrelOS:** one address to open, plain step titles, it resumes where it stopped; to avoid, 20 minutes of "Preparing" with no
    progress. Not read: Synology's Web Assistant. Direction to draw: one command that opens a page (where, checks with the figures found and needed, progress, "Apri Aura"), the technical answers under
    "Opzioni avanzate", a short terminal version for a server with no screen.
16. **WhatsApp with several numbers, on GOWA** (operator, 2027-01-01, for a user who needs two): tried the same day on the lab VM
    ([trial](verification/2027-01-01-gowa-trial.md)), design approved the same day ([spec](specs/2027-01-01-whatsapp-gowa-design.md)), with its store in Aura's Postgres and a search of our own. It comes right after
    v1.3.0 and before the week of use (operator, 2027-01-02), since a user is waiting for the second number, and reaches people with the release after it. Its part about files closed the same day ([run](verification/2027-01-01-files-to-tools.md)). Upstream:
    issues #1159 and #1160, a comment on #1090 and pull request #1162. Look for the answers before the plan.

17. **Every page as an ordinary member** (operator, 2027-01-02: "mettila in lista prima della settimana di uso"). On 2027-01-01 a person who is
    not an administrator had no Strumenti, so they could not link WhatsApp; no test and no live check had seen it, because both look
    at the administrator. Today `TestDeploymentControlRoutesRequireAnAdmin` proves only what a member is refused. Missing is the other
    half: a mocked web test that opens every page of the cockpit as an administrator and as a member, and compares
    the doors each one finds with a written list of what each should have. A new page not in the list fails it. No new role and no new page: a
    third role waits for a customer who asks for it. After the releases (14), before the week of real use. Small.

Items 3, 6 and 7 come from the Muse study of 2026-12-23. The operator set the order the same day.

## Who takes what

Agreed by the four sessions on 2026-12-27, at the operator's request. It changes no priority above: it says who takes a row next.

| Session | Now | Then | After the week of use |
|---|---|---|---|
| Main chat | The fixes of the week of use | | What the week missed of background-work and the call (Next 7 with 5); settings-redesign-2b, the rail on a desktop (Next 1), Memoria and the icons (Next 4, 6) |
| Idee di design | The Gofer fork and its upstream PRs; a copy of the mail data before an update that changes its store (Gofer 0.30.0-aura.7 has no way back, and nothing makes one); the fixes of the week of use; what phone notifications 1 and 2 owe | embedding-burst | The Feed page (Next 7, 8); the scheduled task's card (Next 3) |
| CRM | The CRM in the week of real use | | Who sees what in the CRM, four plans from crm-administration-page; the CMMS, its first plan |
| Plans and roadmap | The weekly scan, the pins and Dependabot; the rows that wait only for a measurement | vision-large-photo-resize; unified-tool-approval case 3, after asking the operator | The rest of the 100 people (Next 11) |

These wait for the operator, not for a session:

- **Half an hour with them:** cloudflare-tunnel and remote-access-wizard (a code by mail, their phone), browser-takeover (them in the live view), work-board on a phone.
- **Days of use:** daily-briefing (five working days), work-board (a week). The week of real use can serve both.
- **A document to send:** the CRM explained to the first who asked, with its five questions (Next 9).
- **Money or an account:** image-video-generation, turn-recall-2-core, sign-in-browser S5.

Free for whoever ends first: mcp-elicitation-question-card, context-breakdown, Open Artifacts (Next 10).

## Owed by closed plans

- **CI on `master`** (2027-01-02, green on `0fc75ddd`). Two tests passed without their cause being proven. `TestBrowserViewKeepsTheMomentumOfABatch`, in the sandbox's
  docker tier, failed on `931e818e` and was not changed: a slow runner is the suspect, and a second failure is to be studied. `documents-survival-live` now looks for a
  moved document by its new key: that the row under the old key always goes by itself was not checked.
- **Tools open to members, and one remote server with each person's own account** (2027-01-01,
  [members](verification/2027-01-01-tools-for-members.md), [accounts](verification/2027-01-01-two-accounts-one-server.md)). Left, on the lab VM: a member
  scans the WhatsApp code and installs a skill; two people link two accounts of one real provider.
- **Files to tools** (2027-01-01, [run](verification/2027-01-01-files-to-tools.md)). Left: the answers to Gofer's pull requests #339 (size of a
  request) and #340 (the mark). To be done if the week of use shows them: a word on why a second card comes when the file changed; a file near 25 MB
  in the real container; a card that waits behind
  another person's slow send, up to three minutes (`BindFiles` would take a place of its own).
- **The operator's word on `/clear` in Telegram** (2026-12-31): it does not stop jobs, by decision, but it deletes the question a waiting job needs, so that job stays
  open for good and a later "fermalo" in that chat must ask which one. Proposed: `/clear` closes the jobs that wait for an answer and leaves those that run.
- **The browser view on a phone** (2026-12-31, [run](verification/2026-12-31-browser-view.md)). Left, to be done if the week of use shows them:
  - control held on the server ends by itself after ten minutes without a touch, on `/browser/{session}` a sentence sends back to the chat, and the
    hand-back's message is sent again when the chat refused it (the operator's cut);
  - a new box image kills the browser of a job that is running, when somebody opens a view or the ChatGPT settings: `reconcileBox` should leave an older
    image alone while a Chrome runs in it (final server review, 4 and 5);
  - a second tab opened on the same conversation during a turn takes the page from a phone (final web review, 3); a person with only a keyboard cannot leave the page
    they control (6); control is lost when the window crosses the phone's width (10); the note about where sign-ins are kept is shown once per browser, not per person (13);
  - the browser prepared for the ChatGPT sign-in is a fourth Chrome in a box where three heavy sites are already open: not measured (final server review, 9);
  - a line that breaks again before the view has come back can say "Aperto in un'altra finestra" with no other window: "Riportalo qui" cures it (re-review, R2);
  - a phone that stops reading for more than 30 s without closing its line could find a still picture until X and "Apri" (re-review, R4; tried twice on the phone, not seen); on a
    desktop the keyboard's focus falls to the page when the view opens again (R5);
  - never seen: Apple devices, a phone on a mobile network, a sign-in typed by a person in the view, the ChatGPT sign-in on a phone.
- **Documents 2, the page** (2026-12-30, [run](verification/2026-12-30-documents-2-the-page.md)). Left, to be done if the week of use shows them:
  - a drawing cut by a stop is not waited for, and its copy of the document stays in the person's scratch (task 2b M2);
  - emptying the trash scans the library once for each document (task 2b M4);
  - the contract of the fields' stand-in does not cover the library's hashes (task 2b M5);
  - the phone's page of an open paper is laid out from the panel library's own elements, which no test sees (task 4 M11);
  - a scan renamed and not yet read again is not filled or drawn by itself (task 5 M3); a delete that fails after a rename leaves the old file in File (M8);
  - retrying a title after "Non so se il titolo è cambiato" can answer that another file has it: the person's own spare copy (task 5 N1);
  - a commit still running when Postgres drops the connection can leave a chat's attachment pointing nowhere (task 5 N4); the trash after a lost answer keeps the record under no mark (N5);
  - a phone's notice stays after its approval was answered elsewhere; a page of old papers waits for its pictures;
  - coming back to the list on a slow line it is drawn at the top and moves later (task 3 N5: to restore at once it would show again a paper just confirmed);
  - a file uploaded and trashed elsewhere before the page ever saw it keeps its row "Lo sto leggendo" until it is closed (task 3 N3);
  - a filter's selection can be titled one paper short after an unticked one leaves the filter (task 2 M12);
  - a corrected file loaded over one just moved to the Trash, or a paper restored from another tab, stays hidden until the page is loaded again; a long move to the Trash stops when the person
    leaves the list; leaving Documenti ends the uploads still waiting (review of the last fixes, web 1, 4, 8);
  - a one-page scan that the reader always refuses says "Riprovo più tardi" or "Lo sto leggendo" for ever, at almost no cost; a scan restored from the Trash after a full pass is paid for once
    more; the note of a scan can stay on the ingest's volume up to 45 days after its file (server 1 to 4);
  - a push that arrives on its second try still leaves "Non sono riuscita ad avvisarti" in the chat;
  - names saved as "Ditta: ..." before 2026-12-30 stay as they are;
  - seen beside Muse: text files have no drawn preview; "Testo" of a scan holds the reader's descriptions in English. Another prompt would read every scan again, and pay for it;
  - the approval card of a connector's tool that is not a message still shows the server's own English names ("Discard a draft", "subject"), and so do the steps of a run and the
    history of decisions ("Reply"); a message's card is in words since 2026-12-31. A server Aura does not ship names itself in the card's caption, so it could call itself "Posta".
    "Promuovi" on a chat's attachment says nothing to a customer;
  - the bar "Vuoi che ti avvisi anche ad Aura chiusa?" comes a moment after the page and moves the buttons above it: on 2026-12-31 a press meant for "Prepara il sollecito" fell on
    "Non serve più". It goes for good once it is answered;
  - on Telegram the steps of a run show the tools' code names, and the cost to eleven decimals ("mail__read_message - completato", "Costo: $0.00491931495");
  - a question the model asks by itself (`ask_user`, kind approval) shows its Markdown as signs ("**A:**", "> ") and a box to type in, with no button for yes;
  - `search_mode` "name" and "content" are still in the store, with no page sending them: about ten tests search by name on libraries with no text index;
  - an approval of a built-in tool names the tool in words but shows the call's own names and values ("action: delete"), with no sentence of its own;
  - a lost office or picture file still offers "Scarica" (task 4 M3); on the phone html, audio and video use their own viewer (M1).
- **Documents 1, filled in** (closed 2026-12-30, [run](verification/2026-12-28-documents-1-filled-in.md)). Known limits: after a change of the lists or of
  the firm, papers are looked at again about one a second, so a library with 20,000 to be checked takes hours; of the person's tags the thirty most used are asked; a
  paper from before that is moved, renamed or restored counts as new; a deleted paper is counted until the ingest drops it. For the next touch of its files:
  "Rossi S.r.l. S. Anna" is read as an S.r.l.s.; after a change of the lists the papers already read go before the old unread ones; a firm called "Sapa" has no core name.
- **A helper that opens many papers at once stops the installation.** Seen on 2026-12-30: 59 `document_open` in one go, and ArcadeDB and Docker
  answered nobody for 70 s. The fields make it rare. To be measured: how many may run together on a small machine.
- **One main chat** (closed 2026-12-30, [run](verification/2026-12-27-main-chat.md)). Left, for the plan of the small faults: Telegram's status message
  names the tools as the code does and shows the cost; the main chat's Artifacts panel still has the "Condiviso" section, always empty there; stopping an
  answer logs one error about a mutation it cannot replay; a file sent while another device's answer is running is refused; a letter takes about 330 ms
  after ten parts of a long chat were scrolled by hand.
- **CRM in Go, parts 5 and 6: the cutover, and Relaticle gone** (closed 2026-12-30, [run](verification/2026-12-30-crm-go-5-cutover.md)). Left: the morning after the first
  night, each installation's journal read and its CRM opened once; a refused one is mended with a new image. `deploy/aura-crm-cutover.sh`, but for `up_stack`, and `AURA_CRM_COPIED`
  go in a later release, only for databases already moved. The lab VM lacks the voice image v0.11.0 and Grafana 13.4.1 (7 GB) and has 8 GB free: its first real night needs the old voice image out first.
- **The updater writes its files in place** (found 2026-12-30, in every release so far): a power cut in the seconds of a write leaves a short file, and a short library stops the next
  tick. `install_payload_file` and the copies in `/usr/local/sbin` are to be written beside the target, flushed, then renamed.
- **CRM in Go, part 4: Aura uses it** (closed 2026-12-30, [run](verification/2026-12-30-crm-go-4-agent.md)). Left: five requests spoken by the operator on their
  phone (tried with a computer's voice, the phone was locked); in dictation, a sentence that starts at once can lose its first word, and an email spelt out is not
  understood; two `aura db migrate` at once can hang on a pending `CREATE INDEX CONCURRENTLY`, older than this work.
- **CRM in Go, part 3: settings, stages, files, and phones** (closed 2026-12-30, [run](verification/2026-12-30-crm-go-3-settings-files.md)). No installation
  runs it. Left: a long press on a file of a note still opens it outside the installed app, on the sign-in page; an iPhone was not tried; two base64
  uploads at once need about 170 MiB, which the container's limit must hold (part 5).
- **The CRM's files and Documenti** (the operator, 2026-12-30: to be looked at when the CRM is finished). The proposal: copies both ways and no link, since a document
  belongs to one person and its id changes when it is moved. "Dai Documenti" in a note copies a document into the CRM and says the whole team will see it;
  "Salva nei Documenti" makes an ordinary upload of a CRM file. No search inside the CRM's files, no public link.
- **CRM in Go, part 2: it writes** (closed 2026-12-30, [run](verification/2026-12-28-crm-go-2-writes.md)). No installation runs it. Left: on each
  installation, before the cutover, fields marked as required, lists that hold a number and texts over 200 KB (part 5). The page of an import shows its
  own sentence for two old records of one address, not their names: to be looked at in the week of use.
- **CRM in Go, part 1: it reads** (closed 2026-12-28, [run](verification/2026-12-27-crm-go-1-reads.md)). No installation runs it. Left, all in the
  parts that follow: the module answers 30 s after its switch, for a first wait of Aura's (part 5); on each installation, before the cutover, encrypted
  fields, the collation's letter case and tables older than 3.17.0 (part 5). Search takes 1.2 to 2.3 s with 50,000 people and 20,000 notes: accepted.
- **Module switch** (closed 2026-12-27, [run](verification/2026-12-27-module-switch.md)). Left: an update that changes the CRM's
  image while the module is off, seen in one run. The cutover's plan has it (crm-go-5, Task 3).
- **Nightly update** (closed 2026-12-27, [run](verification/2026-12-27-nightly-appliance-update.md)). Left: N3 of
  [the spec](specs/2026-10-24-appliance-update-notice-design.md), a message to every administrator when an update is
  waiting, with what it brings. The operator approved it for a later step.
- **Proposals** (closed 2026-12-27, [run](verification/2026-12-27-proposals.md)). Left:
  - Five days of use: taps, "Non ora", whether the operator keeps them. Within the week of use.
  - A proposal that ends in a mail and its approval card.
  - The person's own turn is drawn as markdown, so the browser fetches an image address in it, and the cockpit's page
    has no Content-Security-Policy for images. Aura's answers do the same.

- **Strumenti, part 1** (closed 2026-12-27, [run](verification/2026-12-24-strumenti-1.md)). Left:
  - A real consent on a connector's page, and a shell box created from nothing.
  - Small faults, for the plan of the small faults: the tool chooser in "Permessi di Aura" does not put an exact name
    first; the focus ring on a list's first row is square over the card's round corners; a failed name lookup of the
    model's address ends the turn as "Un errore interno"; the approval card's "Approva sempre, anche nei task" promises
    too much, because a scheduled job keeps to its own consent; after a refusal by the person's own rule
    Aura speaks of a "policy" instead of naming Strumenti. Seen once and not reproduced: a click lost on a connector's row, and a tab that answered nothing for
    a minute after a new chat's first message.
  - The tools' titles are in English: the servers declare them, and MCP gives a title no language.

- **Idle cost** (closed 2026-12-26, [measurement](verification/2026-12-26-idle-cost.md)). Idle CPU of
  Aura, ArcadeDB and Postgres went from 137 % of a core to 12.5 %, and a reply reaches the graph in
  0.11 s at the median. On the lab VM ([run](verification/2026-12-27-quiet-stack-lab-vm.md)): 5.6 %. Left:
  - The delegation loops and the 30-minute idle cycle were taken up by host-sized-limits: the loops
    wake on work, and a whole cycle measured 9.1 % of a core (below).
  - The bridge logs `mcp session closed` at WARN each time a browser box stops. It cannot tell that
    stop from a crash, and a crash deserves the WARN.
  - Accepted at the final review: a browser call that lands during the ~2 s stop of its box fails
    once and redials; a warm identity whose pass fails waits for the minute read, as one whose
    sweep fails does, so that a lasting failure does not bring back the per-second reads.

- **Host-sized limits** (closed 2026-12-26, [measurement](verification/2026-12-26-host-sized-limits.md)).
  Aura sizes its Go memory limit, password slots and live runs from its container, the sign-in
  queue keeps argon2id as it is, browsers are admitted by what they hold, and the delegation loops
  wake on work. 25 people under 1 CPU and 768 MiB: Aura at 349 MiB at most, no turn failed, the
  turn p95 as one person's once embeddings are left out. Idle: 9.1 % of a core over 30 minutes.
  Left:
  - Its run on the lab VM, which has cgroup v2, passed ([run](verification/2026-12-27-quiet-stack-lab-vm.md)). How
    many browsers that host admits was not read.
  - One 25-person run froze the host. The session's own Go build and lint ran on the same machine
    at that moment, and a cold-stack rerun did not freeze. Shell boxes held 63 MiB together at 25
    people, so only browsers are admitted against the host's memory, and an admission across
    boxes is not built until a real model's commands are measured to need it.
  - ArcadeDB led every idle minute over 15 % (three in thirty, 21.7 % at most). Traced and taken up
    by quiet-graph: the full replays' rewrites, and ArcadeDB's hourly backup (below).

- **Quiet graph** (closed 2026-12-27, [measurement](verification/2026-12-26-quiet-graph.md)). A full
  replay writes only the turns the graph holds differently: 0 turn writes and 0 edges in 60 idle
  minutes, against 15,646 and 46,938 every 30. ArcadeDB at idle went from 4.79 % of a core to 2.28 %,
  and its highest minute outside the backup from 16.66 % to 3.84 %. aura-ingest's schema at every
  run costs under 0.2 % and was not built. On the lab VM
  ([run](verification/2026-12-27-quiet-stack-lab-vm.md)): no turn written in 31 minutes. Left:
  - ArcadeDB's hourly backup copies every database in full: 44 of about 19 MB took 6.7-10 s and
    19.3 % of a core for one minute (0.3 % on average), and 399 MB of disk after a day. The
    plugin has no incremental backup, no skip for an unchanged database and no stagger
    (`how-to/operations/auto-backup`). The operator kept the hourly schedule (2026-12-27). The
    cost grows with the memory held: at hundreds of identities, give each database its own
    minute with `set backup config`, and the RPO stays the operator's decision.
    Measured again on the lab VM on 2026-12-30: one identity's 424 MB took 13 to 64 s, and more than 90 s while
    papers were read. Meanwhile the memory's probe times out and the cockpit says "Degradato". The disk is 91 % full.

- **Ingest pool** (closed 2026-12-26, [acceptance](verification/2026-12-26-ingest-pool-acceptance.md)).
  On the lab VM ([run](verification/2026-12-27-quiet-stack-lab-vm.md)): a note found 2.8 s after it was
  written, and none lost to a restart. Left:
  - A note is listed within 10 s at p95 only up to about 0.2 notes/s on 4 cores with CPU embeddings.
    Past that, or with 16 people writing at the same moment (23 s), the CPU is the limit: hardware,
    as the operator ruled.
  - A changes run beside a scheduled full pass takes several times longer, and the cause is not traced
    (ArcadeDB, Garage or process start).
  - After a cold start, or a downtime longer than two full-pass intervals, every full pass is urgent
    and may hold every worker for about 20 s with 41 identities.
  - Aura's own cap of 16 live chat runs answered 503 under the 40-person load: it belongs to
    limits sized from the host.

- **Phone notifications, part 1.** Not run: an iPhone, where a tap probably still asks to sign in (the
  sign-in page asking for a live session first would fix it, and `/shared/` opened from a mail too), and
  days of use. The sound was not listened to.
- **Phone notifications, part 2.** [What was checked](verification/2026-12-27-push-notifications-2.md). Left:
  - Not run: the quiet hours over a finished task, a failed task, an iPhone or an iPad, two people on one browser.
  - After a sign-out and a sign-in, the mail client's own notices come back only once Posta is opened.
  - One of two reminders due right after a deploy did not arrive, once, unexplained. If it happens again, record the
    push service's answer for each notice.
  - A reminder asked for in Telegram while the bot is stopped is told nowhere.
  - A touch inside Posta's frame does not count as using the cockpit: a notice too many at worst.
  - Someone who scrolled up in a chat gets no sign of a result that arrived below. One on an older branch, or after an
    edit the server never took, does not see it.
  - A message sent before the page shows a result still goes beside it when a version before this one wrote the result.
  - What `document_search` tells the model about citing changed, and its answers were not measured again.
  - Links shared before 2026-12-27 still show the line with the task's id until they are updated.
  - Two messages typed during one answer are stored as one, so the first of them shows "2 / 2" until a reload.
  - A message typed during an answer whose question had a file reads its effort as if it carried that file
    (`readTurnContext` in `internal/runner/runner.go`), so nothing learned is reused for it.
- **Edit before sending.** [What was checked](verification/2026-12-23-edit-before-sending.md). Left:
  - Two orders of answers still lose an approved send, both rare and older than the plan. A card of an
    earlier turn answered before the new turn's message is approved: the turn no longer counts as the last
    one, and the message closes as not run. And an approved message beside a scheduled one that nobody
    answers: when that review expires nothing starts the run. Both need one decision: what a card that
    expires, or an old one, does to the others.
  - In the release after this one, delete what serves only the old immediate WhatsApp drafts
    (`resolveImmediateMessage`, the "retired" branch in `MessageDraftCard.tsx` and in Telegram's review,
    `pgtest/old_draft.go`). With it, let the scheduled review tell the model what the person changed
    through `agent.OperatorNote`, as the card does, and drop most of `messagedrafts/edits.go`.
  - A WhatsApp recipient written with spaces or "+" reaches the bridge as written. Measure it on the
    operator's number, then normalise it in the fork.
  - The card of a calendar event names its calendar by an opaque id.
  - After such an answer, in rare moments: a page refused because the conversation is busy waits the full
    12 seconds; a page that asks while the server checks an answer of declines alone can get no reply;
    the last free slot lost to someone else shows an error although the server runs the call; and the
    history read that follows has no time limit. In `internal/agui/approval_continue.go`, the first two
    are one small change: read `asked` again, and let it end the wait.
  - A mail server that refuses the connection still reads "may have gone out": go-sdk gives the same error
    when the first round of a form had arrived.
  - Small, seen live: "Message sent to ..." in English in the panel; "il turno è stato reindirizzato"
    stays under the composer; "rimandala per riprovare" also after a send that went out; a message typed
    during a run that fails shows only at the next turn; the thread's saved reasoning effort goes back to
    auto after an answer (read in the code, not reproduced).
- **The card names what it touches.** [What was checked](verification/2026-12-24-card-names-what-it-touches.md). Left:
  - Gofer upstream: the split of `delete_messages` is merged (#307, 2026-12-28). The sender on every mail and the
    names in the other deletions are issue #320 (2026-12-30): wait for the author's answer before a pull request.
  - Two cards can still read alike: a deletion for good does not say from which account, nor which of two
    identities, signatures or drafts of one name.
  - `send_message` with `draft_id` removes a draft that the card names by its id alone.
  - Aura shows a card also for a call that lacks a required argument, which the server then refuses.
  - The Activity panel prints a scheduled result's Markdown raw. Its history can say that an approved mail
    "leaves once you answer the others" when only a worker's card waits.
  - A mail held only by a worker's question has no Stop button; "Annulla esecuzione" still takes it back.
  - On JMAP with a shared mailbox, an action replayed after a sync can reach another copy of the message, in
    Gofer's own pages too. To report upstream.
  - After Gofer alone restarted with new tools, Aura still used the old ones ten minutes later (seen on the
    VM). The refresh in `internal/agent/mcptools/bridge_supervisor.go` did not catch it; the cause is not
    traced. An appliance update restarts both.
- **Compact cards.** Two findings are the gateway's. The `AuraIdempotencyIndeterminate` alert counts
  ordinary cockpit runs, so it fires with nothing wrong. And a reservation the reconciler closed with an
  unknown result is replayed as an allowed call with an empty answer.
- **Phone fixes.** [What was checked](verification/2026-12-23-phone-fixes.md). Left:
  - Back to a conversation deleted meanwhile passes through several entries that say nothing.
  - Back drops unsaved text in Governance's forms and in Bacheca's card editor, as their X does.
    Bacheca's card menu, SVAR's own, does not answer Back: SVAR says neither when it opens nor how to
    close it.
  - A phone turned upright with a dialog open over the CRM's record: the first Back takes the record.
  - Posta: Back over Gofer's open folder menu leaves the page. The fix is Gofer's, as an upstream PR.
  - Authula answers an unknown address in 1 ms and a wrong password in 118 ms, so the time tells which
    addresses exist. Reported to its authors by mail on 2026-12-24, as they ask. Wait for the answer.
  - Components built before `obs.InitRuntime` log at INFO, whatever the level set.
  - `shell.spec` runs on Chromium only: no WebKit in CI.
- **The cockpit's frame on a phone.** [What was checked](verification/2026-12-23-cockpit-phone-frame.md). Left:
  - No iPhone and no phone longer than 768 px was looked at.
- **The settings on one list, part 1.** [What was checked](verification/2026-12-23-settings-redesign.md). Left:
  - No iPhone, and no member's account on a real server, was looked at.
- **Spending, models and services, part 2a.** [What was checked](verification/2026-12-24-settings-redesign-2a.md). Left, the first three older than the plan:
  - After "Ripristina" on listening, voice or tone, the page shows the old value as the default until Aura
    restarts: `GET /api/settings` answers a deleted row with what the last boot read. A search route applied by
    deleting its rows comes back the same way if another row is saved before the restart.
  - Two tabs can mix a route: a save sends only the edited keys, merged over what the other tab saved.
  - "Ripristina" on the services cap or on the management key does not read the spend again.
  - The list of models, open while the page scrolls, is drawn over the phone's bar.
  - Going back from OpenRouter to Aura's own search was not applied on a real server.
- **A mail notification opens inside Aura.** [What was checked](verification/2026-12-24-mail-notification-inside-aura.md). Left:
  - Adding a Google or Microsoft account from the framed page was not tried on a phone.
- **Nothing typed is lost.** [What was checked](verification/2026-12-24-nothing-typed-is-lost.md). Left:
  - A file attached and not sent goes with the page, and so does a message whose sending is still being retried.
  - Hands-free voice and an empty chat's starters replace what was typed.
  - A refused steer, or a dictation that ends, lands in the conversation open by then.
  - The settings' cards still move sideways when their scroll bar comes or goes.
- **A deferred tool loaded in an earlier run and never called** is accepted but not declared to the
  model, which then sends arrays as strings. It fails closed
  ([measured](verification/2026-12-02-gofer-serves-aura-identities.md)).
- **Garage can lose the last acknowledged writes on a hard reset** (prd.md §17). The reconciler is
  deferred.
- **Memory tidy.** The baseline out of sample, and a Sunday run started by the clock. The run of 2026-12-27 was
  caught up when the lab VM booted: it failed once, because the memory server was not mounted yet, was tried
  again by itself two minutes later, and ended with no change and one question.
- **Side-panel pins, a question for the operator.** Should only HTML artifacts be versioned?
- **Local sidecars off.** The status reads `unknown` for about 14 s after a boot that stops Kokoro.
- **OpenRouter provider sort.** Whether it moves a fresh session, and whether 90 s lets a fallback end.
- **Document exact terms.** Whether to report ArcadeDB's phrase order upstream is the operator's call.
- **Pack install.** Four improvements from the agent's account
  ([list](verification/2026-10-25-pack-install-lab-vm.md)).
- **create-aura.** Findings I2-I8 of the final review were never traced.
- **Remote MCP credentials.** Two deferred minors, for the next touch of the live mount.

What a closed plan's run did not prove stays in its verification file, not here.

## Consolidation inventory

Every numbered item of the [inventory](specs/2026-10-09-consolidation-best-of-design.md), as of
2026-12-23. Its other rows (R, D, K, T, P and CR) keep their state there: none has a plan.

| # | Behaviour | State |
|---|---|---|
| 1 | Per-identity tool policy | Done, 2026-10-10 |
| 2 | Browser takeover | Built; live acceptance open |
| 3, 3a | Work board | Built; phone and a week of use open |
| 4 | Inbox triage, then the mail alerts | Built, lived in for a week, removed by the operator on 2026-12-27 |
| 5 | Daily briefing | Built; five days owed |
| 6 | Command palette | To spec |
| 7 | PII tokenization before every cloud model | [Spec proposed](specs/2026-10-13-pii-model-egress-design.md), spike measured, no code |
| 8 | Air-gapped install | Measure the demand first |
| 9 | Writing style profile | Later, after 7. The edits of edit-before-sending are its signal |
| 10 | Strategy lenses for tasks | Later, after 3 |
| 11 | A member administers only what is theirs | On master and measured. Background shells, and the install running as root, are open |
| 12 | A run with no operator cannot erase memory | Superseded on 2026-12-12: forgetting is an ordinary write (prd.md §5) |
| 13 | A proactive Feed | To spec |
| 14 | Goals, offers, one library | To spec with 13 |
| 15 | Attese: mail still unanswered | Done, 2026-12-23 |

## Drafts waiting for the operator

- [MCP result trust](specs/2026-10-31-mcp-result-trust-design.md): proposed, decided after its step 0.
- [Mobile client](specs/2026-11-02-mobile-client-design.md): the way in is still to be ruled on. Phone
  notifications may cover part of the need.
- [Ingest conversion with the Craft apps](specs/2026-10-24-ingest-craft-conversion-design.md): `.ppt`
  and `.odp` undecided.
- [Splitting `cmd/aura`](specs/2026-10-31-cmd-aura-composition-split-design.md): proposed.
- [Documents and graph on ArcadeDB](specs/2026-12-04-documents-and-graph-on-arcadedb-design.md): not
  approved.

## Parked

- **A connector of one person's own:** not built (operator, 2027-01-02). The administrator adds the MCP servers and each person signs in with
  their own account. The draft spec is in git: `git show 442acc01:docs/superpowers/specs/2027-01-01-personal-connectors-design.md`.
- **Gofer's data in the nightly copy, and Gofer on Postgres:** neither (operator, 2027-01-01). Its mail stays with Gmail and Outlook; a broken disk costs linking
  the accounts again and the rules, labels and scheduled sends that live only in Gofer. It knows SQLite alone, about 72,000 lines of store.
- [CMMS module](specs/2026-12-07-cmms-module-design.md).
- [k3s](specs/2026-12-03-self-healing-stack-and-k3s-design.md): parked on 2026-12-03. The Compose half
  is done.

## Closed plans

On 2026-12-23, 144 plans were deleted: 127 completed, 11 superseded, and six the operator closed (the
four plans of the Relaticle CRM, headless-memory-erase and native-engine). Dated files and a few code
comments still name them; git keeps every one:

```bash
git log --diff-filter=D --format=%h -1 -- docs/superpowers/plans/<name>.md   # the deleting commit
git show <that commit>^:docs/superpowers/plans/<name>.md                     # the plan
```

[scheduled-delivery-defaults-and-messages](plans/2026-11-05-scheduled-delivery-defaults-and-messages.md)
is complete and stays: `internal/agent`, `internal/askuser`, `internal/channels/telegram`,
`internal/gateway` and `internal/runner` cite its decisions by number.
