# An update that waits for its hour, on the lab VM

2026-12-27, 14:19 to 14:37 UTC. Plan `2026-10-24-nightly-appliance-update` (closed, in git), Task 4. The build is the published
`649ac8b2f`, and the VM's own timer and updater applied it.

**The hour was moved for the run.** `AURA_UPDATE_AT=14:28` in `/etc/default/aura`, with the VM's recorded state set back to "current", so
the build was seen for the first time. At 03:00 the lab VM is usually switched off. The code is the same at any hour. The
file was removed afterwards, and the updater's library answers 03:00 again.

| When (UTC) | What was seen |
|---|---|
| 14:21 | The first tick downloads the build and records it as pending, `apply_at` 14:28. Aura keeps running the old one |
| 14:22 | The admin's dialog: "Si installerà da solo oggi alle 15:28", which is 14:28 UTC in the browser's time |
| 14:27 | A second tick, before the hour: "waits for an admin, or for 14:28 UTC with nothing running" |
| 14:30 | A tick started by hand at 14:29, after the hour and with nothing running: "applying 649ac8b2f: it is past 14:28, and nothing is running" |
| 14:30:54 | Aura starts on the new build, and `/readyz` answers at 14:31:11. It is restarted once more at 14:33:18, ready in 13 s, to mount again the memory and CRM servers replaced after it |
| 14:33:37 | "Aura image update completed; the appliance is healthy", 4 min 13 s in all |

**With a job running it waits.** A shell command was meant to be running at 14:29, but a turn of Aura ends at five minutes and had cut
it at 14:27, so that tick was right to go on. The rule was then asked again without installing anything: the VM's own
library and Aura's real activity report, with a made-up pending build whose hour was past.

| Aura | Report | Answer |
|---|---|---|
| idle | `live_runs=0` | would apply |
| running a shell command | `live_runs=1` | "waits for an admin, or for 15:35 with nothing running" |

**After it:** Gofer still 0.29.0-aura.1, and its pin now in the installed `compose.yaml`; the mail server mounted with 71 tools; the
proposals' task active; the CRM and the ingest healthy.

**Score: 9.9/10.** This closes the plan.

## What this does not prove

- A night with nobody watching, and the three-hour window: a run that fills it whole moves the install to the next night, by the
  unit tests only.
- A real install held back by a job and released by its end, in one go: the two halves were seen apart.
- A postponement past the hour, and the change of daylight saving time.
