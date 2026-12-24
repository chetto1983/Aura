# Nothing typed is lost: live checks

Spec: `docs/superpowers/specs/2026-12-24-nothing-typed-is-lost-design.md`. The plan is closed and read from git.
2026-12-24, `aura:lab-c94c0b006` on the lab VM: the operator's Chrome at 1920 px, and the operator's Android phone
(Chrome 159, the installed app, 360×726 CSS px) with real taps and Back over ADB. No approval card was raised or
decided. The test chat is `[aura-misura]`.

## Texts and pins

| Check | Where | Result |
|---|---|---|
| Text typed, then Impostazioni, Documenti, another conversation, and back | Desktop | There; the other conversation shows none of it; Documenti, then Chat, is the same conversation |
| The same text about an hour later, the tab gone elsewhere and back | Desktop | There |
| "Nuova chat" with a text in the new chat | Desktop | The text goes with it |
| A text sent, another typed while Aura answers | Desktop | The sent one does not come back, the other stays |
| A pin with its note, another conversation, back | Desktop | There |
| Text typed, Posta never opened, a mail notification tapped | Phone | The mail opens inside Aura; Chat returns to the same conversation with the text |
| Pins sent | Phone | In the message box, and not in the page when it is opened again |
| A send with the run's request refused, as with no signal, and the page left | Phone | The text is back in its conversation |

## A file edited and not saved

| Check | Where | Result |
|---|---|---|
| Back over an edited sheet | Both | It stays open and says that the edits are not saved |
| Back again, a minute later | Phone | "Chiudere senza salvare?", with "Esci senza salvare" and "Resta" |
| Back again, a second later | Desktop | It closes, as the notice says it will |
| A tapped notification for another conversation, sent to the page by the test | Desktop | "Chiudere senza salvare?" over the sheet; "Esci senza salvare" goes there |

## What the phone's frame had left

| Check | Result |
|---|---|
| Yesterday's decisions | Folded under "IERI · 48"; the row is 44 px on the phone |
| `min-h-11` on the phone | 44 px (42.6 before) |
| An artifact's bar on the phone | The file's name is readable; the buttons are icons of 44 px |
| Main headings on the phone | One in the chat, in Documenti and in Studio |
| The header at 1280 px, the cockpit in a frame that wide on the VM | **Failed**, then fixed: with "Aggiornamento disponibile" in the header, "Impostazioni" was out of sight behind a scroll. Below 1600 px the button is now its icon |

## In the browser specs

On the real server in WSL, 147 passed. Five failed for one reason: Playwright's own Chromium has no push service, so
the notifications' switch is not there. `phone-frame`, `phone-panel` and `phone-drawer` with the installed Chrome: 92
passed. The header with a waiting update, in Italian, hides no page name at 1280, 1360 and 1600 px: measured there after
the fix, not on the VM. The cards that do not move with the scroll bar are measured there too.

## Not proven

- An iPhone.
- A real mail's notification: the one tapped was shown by the test through Gofer's worker.
- A real loss of signal: the request was refused in the page.
- What the spec lists under "What this does not do".

## Seen on the way

On the phone the first start of GridCraft took more than the 30 seconds after which Aura says "L'app non si è avviata",
then it opened. The operator ruled the same day that on a phone those files are only downloaded.
