# The browser limit and the old profile's removal, on the lab VM

2026-12-27, 12:10 to 12:40 UTC. Acceptance items 6 and 8 of `specs/2026-10-11-browser-sidecar-design.md`, as amended on 2026-10-15.
The fix pass of that day had left them for a run after its deployment. Questions asked in the operator's signed-in Chrome,
in a chat marked `[aura-misura]`.

## 6. The limit on open browsers

The VM has 16 GB, so with `AURA_SANDBOX_BROWSER_MAX_ACTIVE` unset Aura derives 12 (its own log line). Thirteen stand-in containers
named as other members' browser boxes each ran a process launched with `--remote-debugging-port`, which is what Aura counts.
They ended by themselves after seven minutes.

| | Aura, asked to open `https://example.com` |
|---|---|
| Slots full | refused: "browser capacity: the 12 browsers this host admits are open for other members; one closes 3 minutes after its last call". Aura repeated it and stopped |
| The other boxes, after the refusal | all 13 still running |
| Slots free again | opened it and read its title, in 14 s; the live view showed the page |

## 8. The browser profile left in a shell volume

A folder `/workspace/.agent-browser-home` with one text file was put in the operator's shell box while it ran.

- **At the next start of Aura** (12:34 UTC, `aura:lab-1432a16e1`) the folder was gone. The log says "legacy browser homes removed from the
  shell volumes", for 2 volumes.
- **Nothing else moved:** the box was not restarted, its other folders are there, and no `aura-sweep-` container is left.
- **Between starts it stays.** The removal runs once per identity in each run of Aura, and the box came back at 12:24 with the
  folder in it. Only something put there by hand can do that: `agent-browser` refuses to run in the shell box.

**Score: 9.9/10.** This closes the plan.

## What this does not prove

- Two real members at once. The other members were stand-ins, and the refused one was the operator.
- A real old profile of hundreds of megabytes: the folder held one small file.
