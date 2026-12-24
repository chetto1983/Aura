# Settings redesign, part 1: live checks

Spec: `docs/superpowers/specs/2026-12-23-settings-redesign-design.md`. The plan of part 1 closed
with this file. Lab VM and an Android phone with Aura installed as an app, driven over ADB. Settings changed during
a check were put back as they were.

## Task 1: the list and Notifiche (2026-12-23, image `aura:lab-16852b581`)

| Check | Result |
|---|---|
| From the chat to the notifications switch | Four taps: menu, Altro, Impostazioni, Notifiche |
| Back | From Notifiche to the list, from the list to the chat |
| The bar | The page's name on every page, an arrow on every page but the list |
| Row "Notifiche" in the list | "Attive"; "Spente" after the switch went off |
| This device off, then on | The box "Aura non può avvisarti quando è chiusa" appeared; "Attiva" registered the device again |
| Quali mail contano, Promemoria e risultati | Open from Notifiche; the channel changed to the conversation and back to Telegram, the tick moved each time |
| "Non disturbare" off, then on | **Failed**: the hours came back as 22:00-07:00, the person had 07:30. Fixed: with `aura:lab-bbaeac9fb` off and on again keeps 22:00-07:30, and the page no longer moves sideways |
| The other nine pages opened from the list | Each opens with its name in the bar; their content is still the old one until its task |
| `?settings=notifications` from outside | Opens Notifiche; the arrow goes to the list |

## Task 2: Aspetto e lingua (2026-12-23, images `aura:lab-b85bc614a`, then `aura:lab-bbaeac9fb`)

| Check | Result |
|---|---|
| Come il dispositivo, phone in light | Aura turned light at once; the phone turned dark and light again, Aura followed while open |
| Posta with "Come il dispositivo" on a light phone | **Failed** on the first image: Posta stayed dark under a light bar. Fixed: Posta follows, also while it is open |
| English, then Italiano | The whole page and the bar at once |
| The list in English | **Failed** on the first image: "Appearan / ce". Fixed: the row says "Automatic", and a label never breaks inside a word |
| Aura's animations off, then on | The switch moved and stayed |

## Task 3: Il tuo profilo (2026-12-24, image `aura:lab-d5de657de`)

| Check | Result |
|---|---|
| The three cards, "Altro su di te" closed | As drawn; it opens on a tap |
| "misura, prova" typed in Interessi, then Back | The keyboard closed, then the question came |
| Back on the question, "Resta" | The page and the text stayed, and the next Back asked again |
| "Esci senza salvare" | The list; the profile opened again showed the saved text |
| Saved, then the arrow | "Profilo salvato.", no question |
| The words removed and saved again | The profile's row in the database has the same md5 as before the check, its dates apart |
| Two Backs 150 ms apart | The question opened and closed, the text stayed |
| Two Backs in the same instant (one `adb` command) | Aura closed and the text was lost. No hand does this; the router loses its place, and Documenti has the same limit |

## Task 3's fixes and Task 4 (2026-12-24, image `aura:lab-89e3c965a`, a computer's Chrome over the public address)

| Check | Result |
|---|---|
| Two windows on the profile, "Tono" typed in one while "Lunghezza risposte" is saved in the other, then the first saved | Both values kept |
| Both fields emptied and saved | The profile's row has the md5 of before the check, its dates apart |
| Another page chosen with unsaved text, on a computer | The question; "Resta" kept the page and the text |
| Posta e calendario | The way to the accounts, "Quali mail contano" with "Attivi", the provider apps inside "Dettagli tecnici" |
| Permessi di Aura | The two cards; the rule "Chiedimi sempre" on `web_search` added and removed |
| Link condivisi | One test chat shared with an internal link: its row, the question, then the empty page again |
| Sicurezza | The two steps "Disattivata", the password form. Neither was used: they would sign the operator out |

## The joint build (2026-12-24, image `aura:lab-e6c79f6a9`)

One image with master `a451038fd`, the phone frame at `7a5988bae` and these settings, so the three plans are
checked together.

| Check | Result |
|---|---|
| Vitest on that commit | 5783 of 5783. A run ten minutes earlier, while the lab VM on the same computer was updating itself, had 6 reds in CRM and documents; their reasons were not kept, and the same files passed alone and in the full run |
| The ChatGPT sign-in button on a phone | Was 42.6 px high (2.75rem on a 15.5 px root), now the shared 44 px; found by measuring the frame, not on the phone itself |
| Every page opened from the list on a computer, as an admin | Notifiche, Aspetto e lingua, Il tuo profilo, Posta e calendario and Permessi hold the controls the spec's "What moves where" gives them; Modelli, Spesa e limiti, Persone and Servizi open under their new names with their old content, which is part 2 |

## The branch as it lands (2026-12-24, replayed on the frame, before the push)

| Check | Result |
|---|---|
| Vitest | 5783 of 5783 |
| The four calm-prism pictures of the chat, on Linux | Equal, desktop and phone, dark and light |
| Every browser test against a real `aura serve` with its own Postgres | 426 passed, 146 skipped, 20 failed: all 20 need the object store, a real MCP server or Linux pictures, which that stack lacks, and are red there without the settings too |

## The last pages and the acceptance, on the phone (2026-12-24, image `aura:lab-e6c79f6a9`)

| Check | Result |
|---|---|
| From the chat to the notifications switch | Four taps: menu, Altro, Impostazioni, Notifiche. The switch is the first thing on the page, with no swipe |
| Posta e calendario | "Quali mail contano" opens and Back returns; "Dettagli tecnici" opens and closes; the way to the accounts opens Posta's own page, and Back returns |
| Permessi di Aura | The list of tools opens above the keyboard; the rule "Chiedimi sempre" on `current_time` was set, appeared as a row, and was removed |
| Link condivisi, Sicurezza | Open as drawn. Nothing was changed in Sicurezza: it would sign the operator out |
| Notifiche, Aspetto e lingua, Il tuo profilo | Same controls and values as before the check |
| A sideways swipe on Notifiche and on Posta e calendario | The page does not move |
| Back | From each of the seven personal pages to the list |

Two small things found and left for part 2: the row "Quali mail contano" says "Attivi" (the alerts), which does not
agree with its own words; the way to the accounts leaves Aura's bar, as it did before this work.

**Back after an outside link.** With no tap on the page, Back leaves Aura; after one tap it shows the list. Chrome
skips on Back the entries a page adds without a user activation, and a scroll is not one. It is the browser's guard
and stays; the arrow always reaches the list.

**Not a settings fault.** At 23:14 the VM's disk was full (the updater keeps every edge image it pulls while an
update waits for consent) and Postgres stopped, so the phone showed the sign-in page. After the updater's own
`docker image prune --force` Postgres came back and the session was still valid. The updater's fix is a separate item
of the roadmap.

**What this does not prove.** An iPhone, a phone with another browser, a person who is not an admin on the real VM
(their view is covered by tests and by pictures with invented data), and a browser other than Chrome.
