# Phone notifications, part 2: runs on the lab VM and the phone, 2026-12-27

- **Plan:** `docs/superpowers/plans/2026-12-27-push-notifications-2.md`
- **How:** the operator's Android phone over ADB, only while Aura was the page in front, and the cockpit in
  the operator's Chrome on the computer. Times are Europe/Rome. Of the phone's notices only Aura's were read.
- **Questions decided by the agent:** three, all raised by its own `[aura-misura]` messages, answered "uno".

## See the devices, remove one, back after a sign-in (Task 1)

Aura `aura:lab-1432a16e1`: a throwaway merge of master `20241a1de`, `strumenti-1`, the proposals and this
branch at `5c198ac6d`, its migration as 0200.

| What was done | What happened |
|---|---|
| the list on the computer before the phone opened the new cockpit | "Dispositivo senza nome · Mai raggiunto": saved before names were kept |
| Aura closed and opened on the phone | "Chrome · Android" |
| a question from Aura, the phone on its home screen (13:40) | the notice on the phone about 20 s later; the list: "Raggiunto oggi, 13:40" |
| "Rimuovi" on the computer, confirmed | the question names the device and sends to Sicurezza; the row left at once |
| a second question (13:42) | no new notice in 50 s |
| Aura closed and opened on the phone | still off, "Spente", not in the list |
| "Attiva" on the phone (13:44) | on, one "Notifiche attive", the row "Questo dispositivo · Raggiunto oggi, 13:44" |
| signing out on the phone (13:45) | the sign-in page; the device left the list on the computer |
| the operator signed in again on the phone and touched nothing else | the device was back in the list, with no second "Notifiche attive" |
| a third question (13:58) | the notice on the phone, 13:58:18 |

**What this does not prove:** an iPhone or an iPad; two people on one browser; a push service that hangs
or refuses for seven days; a sign-out during a start. The last four are covered by tests only.
