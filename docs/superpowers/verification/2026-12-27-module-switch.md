# The module switch, the licence and the page "Moduli": the run on the lab VM, 2026-12-27

- **Plan:** `docs/superpowers/plans/2026-12-27-module-switch.md`. **Spec:** `docs/superpowers/specs/2026-12-27-module-switch-design.md`.
- **What ran:** `aura:lab-9466e9772`, migration 0201, on the stack of the published 649ac8b2f. The updater's functions as of
  `ed65b205f`, sourced on the VM against the lab's compose files.
- **How:** the cockpit in the operator's Chrome, signed in as an administrator; Aura asked in the chat with a real model;
  times from Aura's log and from Docker, UTC. No approval card was raised.

## The switch

| What was done | What happened |
|---|---|
| nothing: the update made the installation's row | the CRM stayed on, "In prova fino al 25 gennaio 2027" |
| off, at 14:40:36.723 | the 39 tools gone 1 ms later; the three containers stopped by 14:40:49; CRM gone from the menu; available memory from 12,152 to 12,618 MiB |
| "Quante aziende ho nel CRM?" while off | she said that she has no CRM tool and cannot tell the number |
| `aura mcp enable crm` while off | refused, no tool |
| `docker compose up -d` while off | it ended without an error after 27 s; the loop had stopped the three again 67 s after its start |
| Aura restarted while off | healthy after 10 s, no CRM tool, the containers left stopped |
| `pg_dump` of `aura_crm` as its own role, from Aura's container, while off | 315,714 bytes, no error |
| on, at 14:47:46.894 | the 39 tools back after 32 s, worker and scheduler started after `aura-crm` was healthy, all three healthy after 38 s; the CRM's stages as before |
| "Quante aziende ho?" in the same chat | "0 aziende", which is right |

## The licence and the trial's end

`aura.installation.created_at` was moved back by hand, and put back to its own value afterwards.

| What was done | What happened |
|---|---|
| day 25 of the trial | one line under the top bar: "CRM: la prova finisce il 31 dicembre 2026. Per tenerlo serve una licenza. Apri Moduli" |
| day 31, nobody touching anything | tools gone 40 s later, the containers 11 s after them; the page: "La prova è finita: serve una licenza", the switch disabled |
| a licence for another installation, from its file | refused: "Questa licenza è di un'altra installazione. Controlla il codice qui sopra" |
| the VM's own licence, signed with the real key | accepted, "Intestata a Aura, VM di prova"; the CRM came back on by itself |
| a licence for the VM dated the day before | refused: "Questa licenza è più vecchia di quella attiva, che resta al suo posto" |

The VM keeps its licence, which has no end, and the CRM is on.

## The updater with the CRM off

Reading `deploy/aura-image-update.sh` showed two faults, fixed in `ed65b205f`: a container the loop stops while the updater
waits for it would have failed the tick after ten minutes, and a stopped one was skipped, so a module turned on after months
started the version of the day it was turned off.

| What was done | What happened |
|---|---|
| a new image under the CRM's tag, the CRM off | the three containers on the new image, state `created`, none started; the same back to the real image |
| the three started, then the updater's sidecar step 14 times in a row while the loop stopped them | every step ended well; in the sixth the worker was stopped between the updater's two looks at it |

## With data inside, and on the phone

Later the same day, on `aura:lab-547c2f7a1`, with 220 synthetic records marked `[aura-misura]`.

| What was done | What happened |
|---|---|
| off, then on, comparing a digest of every company, person, deal, task and note before and after | stopped after 18 s, answering again 33 s after the switch, the five digests equal |
| Impostazioni, Moduli in Aura installed on the operator's Android phone | the switch, the licence's holder, the installation's code and the box for a new licence, nothing cut |
| off and on again by finger | the switch follows, and says "Si sta accendendo: ci vuole un minuto o due" |

## Off through a restart (`aura:lab-cca28e1b9`, the CRM off)

| What was done | What happened |
|---|---|
| Docker restarted, then the machine rebooted | Compose starts the three containers, Aura stops them within a minute; the page says off |
| the updater's first tick after the boot, 20:21 to 20:24, nothing new to install | "the appliance is healthy", the CRM still off |

## A whole update with the CRM off (`43814a0ef`, 21:37 to 21:40)

The operator rebooted the VM with the module off and a published version waiting, so the updater installed it at the boot
and not at 03:00. It is the same run: `compose.yaml` replaced, the whole stack brought up, every sidecar passed through.

| Moment | What the journal and Docker say |
|---|---|
| 21:38:15 | Compose starts the worker and the scheduler; both stopped at 21:38:46 |
| 21:38:49 | the updater's bring-up starts `aura-crm`, healthy at 21:39:21, stopped at 21:39:39 |
| 21:39:45 | "aura-crm: stopped, and stays so; its container is on the current image", the same for the other two |
| 21:40:13 | "the appliance is healthy"; the three containers stopped |

The images had been pulled a few minutes before, so in this run no image changed under the CRM. That case is the test above,
"a new image under the CRM's tag, the CRM off".

## What this does not prove

- The old updater failing: the fault was read in the code and shown by a test, not waited for on the VM.
- One run in which the CRM's image changes while the module is off and the updater's own timer applies it: the two halves were
  seen apart.
- That `aura-crm` stops politely: it ended with 137, killed and not by itself.
- A paid licence reaching its last day and its 30 days after: the rules are unit tests.
- The line about the trial's end on a real phone: it was drawn at 360 px with made-up answers.
- A second administrator, and a member who has the CRM open when it goes: tests only.
- A CRM the size of a real team's.
