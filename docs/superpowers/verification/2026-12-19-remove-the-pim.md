# Remove the PIM: live runs on the lab VM

Plan: `docs/superpowers/plans/2026-12-19-remove-the-pim.md`. Runs: 2026-12-20, on the lab VM,
driven through the operator's Chrome (Claude in Chrome) and over SSH. Every mail written was
`[aura-misura]`, between the operator's own addresses, and moved to Trash afterwards.

## Task 1: provider apps in Impostazioni, accounts only in Posta

Image `aura:lab-c64004557`.
- **Impostazioni → Posta e calendario** shows three things:
  - the mail-alerts switch;
  - "Gestisci gli account in Posta";
  - the panel "App OAuth dei provider · 3 su 3 configurati".
- **Re-saving the Google app with an empty secret** answered "Salvato.", and the aura logs show no
  "Gofer did not take" error.
- **Posta → Impostazioni → Account** lists the three accounts, each with Email ATTIVO:
  - the IMAP account, with calendar off;
  - the Gmail account, with calendar on;
  - the Outlook account, with calendar on.

## Task 2: the PIM watch goes

Images `aura:lab-2b540046f`, then `aura:lab-3df9d3607`. A peer redeployed mid-run, and the
`mail_alert` path did not change between the two.
- **Database:** schema 183, not dirty. There are no `pim_watch_*` tables and no `pim_*` task, and
  the kind CHECK no longer lists `pim_watch` or `pim_digest`. The three `pim_provider_app` rows
  are kept.
- **Mail alerts:** the ticks report `failing=none`.
  - Test mail 1 was judged quiet at 0.48, under the 0.5 threshold.
  - Test mail 2 was alerted at 0.84. It reached Telegram at 12:41 in Italian with the Utile and
    Non utile buttons, read in Telegram Web.
- **Pianificazione** shows no PIM row.
- **In chat,** `tool_search "mail_watch"` finds no tool.
- **Cards the driver approved:** two `mail__send_message` and one `mail__delete_messages` (a move
  to Trash, checked).

## Task 3: the `calendar` recipe and everything keyed on it

Image `aura:lab-4e162fc8d`.
- **Database:** schema 185, not dirty.
  - The `mcp_server` rows are broker-analysis, browser, gridcraft, mail, maps and whatsapp; there
    is no calendar row.
  - Calendar OAuth rows, `calendar__` grants and policies: 0 each.
  - The 57 rows of `message_drafts` history are kept.
- **Governance → MCP** lists no calendar server. Mail shows "Integro · 70 strumenti".
- **"Che appuntamenti ho domani?"** went through `mail__list_events` and `mail__list_calendars`.
  The answer, from Gofer, was that there are no appointments on 21 December.
- **A self-mail `[aura-misura] calendario`:** the card showed from, to, subject and body. It was
  approved once and sent, then moved to Trash with one approved `mail__delete_messages`.

## Task 4: the container goes, and the updater cleans the machine

The cockpit's "Aggiorna subito" installed edge `df026102a` over `aura:lab-9dc85ef68` at 16:17 UTC.
- **The update itself.** The updater ended "Aura image update completed; the appliance is
  healthy". Its log shows `pim: image ghcr.io/chetto1983/aura-pim-mcp:b6d1db6c… removed.` and
  `pim: volume aura_aura-pim-data removed.`
- **What is left:** no `aura-pim-mcp` container, no volume named `*pim*`, and no image named
  `*pim*`. Before the update, all three were present.
- **Database:** schema 188, not dirty. Migration 0187 left 0 scheduler-task consents to
  `calendar__` tools; there were 5 before.
- **Mail alerts:** the first run after the update, at 16:18 UTC, completed with no error.
- **In chat,** "the last 3 mails and tomorrow's appointments, read only" went through
  `mail__list_messages` and `mail__list_events`. It listed the three latest mails and no
  appointments for 21 December.
- **Impostazioni → Posta e calendario** is as in Task 1.
- **The tool corpus:** `aura toolpipe --manifest-json` on the VM lists 318 tools: 0 `calendar__`
  and 70 `mail__`. Its deferred `mail__` specs replaced the 29 `calendar__` ones in the
  tool-search gate's corpus (`03abb4097`).
  - That refresh showed "reminder" in a `select:` loading `mail__update_event` in place of `task`.
  - It is fixed in the same commit: a capability word now loads the tool Aura's own vocabulary
    declares for it.
- **Full coverage gate** (`coverage_docker.sh`, on an export of `f61707df9`): 88.5% owned
  coverage (58857/66510), and the package-local policy passes. That includes the
  `internal/webauth` pin of 318/473.

## What this does not prove

- **The mini PC (the other appliance) was not checked,** by the operator's decision: it is off
  site, and "se funziona con la VM funziona anche lì". Its PIM volume goes at its next update,
  with no check there that Gofer holds its accounts.
- **Memory tidy's "Esegui ora" was not run.** The task is off, and running it means switching it
  on.
- **The `sidecar` image tag no longer moves,** for whatsapp too. No live reader of it was found.
- **The image removal was seen only on the VM**, with the image tag the VM had. An image the
  updater does not name as `aura-pim-mcp` would stay.
- **Two Playwright specs have not run locally.** The restored self-issued live check
  (`web/e2e/mcp-self-issued-live.spec.ts`) and the rewritten `tool-mcp-displays.spec.ts` first run
  in CI web-e2e.
- **The briefing baseline's port to Gofer's tools** is checked against the fork's Go structs, not
  against a recorded run.
