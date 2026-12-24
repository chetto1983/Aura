# Settings redesign, part 2a: live checks

Spec: `docs/superpowers/specs/2026-12-23-settings-redesign-design.md`. The plan of part 2a closed with this file. Lab
VM, a desktop Chrome and an Android phone with Aura installed as an app, driven over ADB. Every setting changed during a
check was put back, and read back from `aura.settings`.

## Task 1: Spesa e limiti (2026-12-24, image `aura:lab-8ef007d61`, then `aura:lab-6d66c836f`)

| Check | Result |
|---|---|
| Figures against the old pane, minutes apart | The same: total 1.42, the two people 1.90 and 0.00, 42.2M tokens, 9.6% cache, 0.03 blended |
| Steps 25 → 24, "Salva", then "Ripristina" | "Salvato."; back to 25, no row left in the table |
| The answer's cap | Still 32768 after both |
| Amounts in Italian | **Failed** on the first image: "$1.42", "+3546.0%". Fixed: "1,42 $", "+3.546%" |
| Who has spent | **Failed** on the first image: a fragment of the key in view, a dot with nothing after it. Fixed |
| On the phone | Whole, same figures. **Failed**: the key's sentence squeezed into seven lines. Fixed in Task 3 |

## Task 2: Modelli (2026-12-24, image `aura:lab-6d66c836f`)

| Check | Result |
|---|---|
| Every value against the table | The same |
| Claude → OpenRouter → Claude, nothing saved | Each service's model and address came back; "Salva" stayed off |
| The image model changed and saved | Stored |
| Changed back, then another page | The question came; "Resta" kept the edit; saved, stored as before |
| A question to Aura after it | Answered |
| On the phone | Whole; the list of models opens above the keyboard |
| Words | **Failed**: "Cloud" and "Locale" for the services, "Salvala" beside a saved key, one sentence twice. Fixed in Task 3 |
| "Ripristina" on a key | Read, not pressed: it deleted the key at once. Now it asks first |

## Task 3: Servizi (2026-12-24, image `aura:lab-eaf1e3df7`; the last five rows on `aura:lab-e47673aa1`, with the final review's fixes)

| Check | Result |
|---|---|
| The four services against `docker ps` | The same: no local speech container, "Non serve: si usa in rete"; search and mail "In rete" |
| "Riavvia Aura", then "Annulla" | Nothing happened |
| "Riavvia Aura", then "Riavvia" | "Riavvio di Aura in corso…", then the page came back on Servizi by itself, within 90 s |
| "Dettagli tecnici" | Whole at 360 px: the search route's three choices, its space, the decision model, the five names |
| The key's sentence on Spesa and Modelli | Takes the card's whole width |
| Restart with an unsaved edit, "stay" in the browser's question | The overlay closed within six seconds, the page and the edit stayed. Pulling the page down to reload asked the same question |
| The image model changed on the phone and put back | Stored both times; leaving before the second "Salva" asked first |
| "Ripristina" on Claude's key | "Eliminare la chiave di Claude?"; refused, the key is still there |
| The restart overlay's words | **Failed** on the first image: left of centre. Fixed, seen centred |

## The voice mode's figure (2026-12-24, same image)

The operator found the old white and pink figure in the voice mode, with the blue one in 3D in the bar. They asked Aura a
question aloud on the phone, and 24 pictures were taken from listening to the answer.

| Check | Result |
|---|---|
| Listening, transcribing, thinking, speaking | Each has its own pose, in that order, with the words under it |
| The change of pose | A fade; the old pose stays for less than one picture (about a second) |
| "Aura si muove" off | Four pictures while listening, identical. Thinking and speaking: in the tests only |

## What this does not prove

- An iPhone, and a member's account on a real server: the pages are not mounted for one in the tests only.
- A new route for memory and search applied from the page: read, not run, because it embeds everything again.
- A key deleted with "Ripristina": the question was seen, and refused.
- The restart was fast here (Aura answered again within 30 s) and was asked from a phone only.
- A local listening or voice service starting: this machine uses the online ones.
