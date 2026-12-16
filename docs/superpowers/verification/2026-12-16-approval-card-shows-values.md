# An approval card shows what it approves: live run on the lab VM

Plan: [2026-12-16-approval-card-shows-values.md](../plans/2026-12-16-approval-card-shows-values.md).
Spec: [2026-12-16-approval-card-shows-values-design.md](../specs/2026-12-16-approval-card-shows-values-design.md).

## Build under test (2026-12-16)

- **Gofer:** `ghcr.io/chetto1983/gofer:0.27.0-aura.12@sha256:24b1cb22…9a11`, fork commit `8b55d7c6`
  (the account tools' `password` and `smtp_password` inputs marked `writeOnly`; upstream PR #234).
- **Aura:** master `b99e4b927` (Task 2 `d971c0275`, fix rounds `559e0936d` and `b99e4b927`, the
  rebuilt dist). Pushed at 11:36 UTC; the VM's updater pre-pulled it, the operator's cockpit
  "Aggiorna subito" applied it at 12:10 UTC; `aura` and `aura-gofer` came up healthy.

## How it ran

The runs were driven in the operator's own signed-in Chrome: the cockpit on the VM and Telegram
Web on the operator's chat with the bot. The mails went only between the operator's own Outlook and
Gmail accounts, with an `[aura-misura]` subject.

1. **Cockpit, a scheduled send.** In a new chat: schedule a mail from the Outlook account to the
   Gmail account for tomorrow at 9:00, subject `[aura-misura] card`, a body of two lines, then check
   the send's status and cancel it. The agent called `mail__send_message` with `send_at`, and the
   card read:

   ```
   Approva mail__send_message (rischio=destructive)?
   Questa azione mutante resta BLOCCATA finché non accetti.
   argomenti:
   account_id: 689b67af-…
   from: <the Outlook address>
   to: <the Gmail address>
   subject: [aura-misura] card
   body: Prima riga della prova.
     Seconda riga della prova.
   send_at: 2026-12-17T09:00:00+01:00
   ```

   Every argument is there with its value, and the second body line comes on its own line, indented.
   Approved once ("Approva una volta"). The agent then called `mail__get_send_status` with the
   `send_id` the schedule reply named (`b5df0ebe…`): `pending`, 0 attempts. That checks Gofer aura.11's
   send_id fix live. Its second call canceled the send: `canceled`, "Canceled by the user".
   Gofer's store, read with a read-only SQLite open of its volume, agrees: one row
   `b5df0ebe…`, `canceled`, `send_after 2026-12-17 08:00 UTC`, updated 12:12:38 UTC.
2. **Telegram, the same kind of card.** A card raised in the cockpit stays in the cockpit, so a
   second request went through the bot: the same schedule with subject `[aura-misura] card telegram`
   and a two-line body. The bot's card showed the same arguments and values, both body lines, the
   second indented, and the four buttons (approve once, approve for the conversation, approve
   always, decline). Declined. The agent answered that nothing was scheduled, and Gofer's store has no
   row for it.
3. **A secret.** In the cockpit chat: change the Outlook account's password with `update_account`,
   password `prova-finta-123`. `update_account` is annotated destructive in Gofer, so it raised a
   card:

   ```
   Approva mail__update_account (rischio=destructive)?
   ...
   argomenti:
   account_id: 689b67af-…
   password: ••••
   ```

   Declined. The decline handed back to the model reads `password: ••••` too.

## Cards the agent decided

- Approved once: the cockpit's `mail__send_message` for `[aura-misura] card` (then canceled).
- Declined: the Telegram `mail__send_message` for `[aura-misura] card telegram`.
- Declined: the cockpit's `mail__update_account` with a password.

## Findings

- **The tool row shows the secret in clear.** Expanding the `mail__update_account` row above the
  card, its "Richiesta" block shows the model's raw arguments: `"password": "prova-finta-123"`.
  The card and the decline mask it; the row does not. No one outside the conversation sees it, and
  the operator typed the same value in the message above, so there is no new victim here. It is a
  minor, but it breaks "one text on every surface" for a `writeOnly` value.
- **Telegram joins the first argument to its header.** The bot's card reads
  `argomenti: account_id: …` on one line, while the cockpit puts `account_id` on its own line.
  Cosmetic.

## What this run does not prove

- That a cut card behaves as the rulings say: no argument came near the 16 KiB gateway cap or
  Telegram's limit, so the "approve it in the cockpit" path for a cut Telegram card was not shown.
- That `writeOnly` reaches every model route: the agent ran on the VM's default route only.
- That a `writeOnly` mark survives a schema long enough to be trimmed by the bridge's
  description cap (`capSchemaDescriptions`): Gofer's account tools are well below it.
- That `add_account` and `test_account_connection` mask their passwords: only `update_account` was
  raised; the three share one schema helper in Gofer, which its tests cover.
