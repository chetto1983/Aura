# A mail notification opens inside Aura: live check

2026-12-24. The operator reported it on their phone: a tapped mail notification opened the mail client as a whole page,
with no bar and no way back to Aura.

**Cause.** The notification is Gofer's, not Aura's. Its worker opens `/MailClient/folder/<id>` when no page of Gofer is
loaded, and the installed app shows that address like any other of its own origin. When Posta was already loaded, the
worker moved its hidden frame and nothing on the screen changed.

**Fix.** The edge sends a mail, calendar or contacts page that a browser opens on its own to `/mail/...`, an address of
the cockpit that shows Posta on that page. Gofer's worker says when it has moved a frame, and the cockpit shows it.

## On the operator's phone

09:49-09:59, Chrome 159, the installed app, real taps over ADB. `aura:lab-bfe7a2d26` on the lab VM with the new
Caddyfile, Gofer 0.28.0-aura.10 for the first two rows and 0.28.0-aura.11 for the others. The notifications were raised
by the test through Gofer's own worker, titled `[aura-misura]`, and removed.

| Check | Result |
|---|---|
| Tapped on the chat, Posta never opened | Aura on Posta, on the notification's folder, with its bar |
| Back after that | Leaves the app: the tap has replaced its page |
| Tapped on the chat with the conversation's sheet open, Posta loaded behind | Posta in front, no sheet. Back, twice, is the chat |
| Tapped from the home screen, Chrome in the background | Aura on Posta. No sign-in asked |
| Impostazioni, "Gestisci gli account in Posta" | The accounts inside Posta. Back is the settings page, then the conversation is still there |

## At the edge

On the VM, signed out, with a browser's headers: `/MailClient/folder/x` alone answers 302 to `/mail/folder/x`, a
calendar address keeps its query, a frame and the accounts page are served as before. `/mail/folder/x` from outside is
asked again from Aura's own origin, as the other cockpit pages are. `scripts/cloudflare_caddy_origin_test.sh` checks
the rule on a real Caddy, for both Caddyfiles, in CI.

## Not proven

- A notification sent by a real mail: these were raised by the test, with the same worker and address.
- A calendar or a contacts notification on the phone: the edge and the browser tests cover their addresses.
- Adding a Google or a Microsoft account from the framed page on the phone.
- An iPhone.

**Left.** With Posta never opened, the tap loads Aura again: the conversation on screen, and a text not sent yet, are
gone from it. A page that already has the old worker keeps it until it is reloaded.
