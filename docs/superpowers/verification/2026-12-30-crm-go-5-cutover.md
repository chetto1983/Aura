# The CRM in Go, part 5: the cutover

- **Plans:** crm-go-5-cutover and crm-go-6-relaticle-goes, closed with this run and read from git. **No way back** (operator, 2026-12-30): Relaticle, its containers, its volume, its images and
  the copy taken before the change all go. The two parts are published together.
- **State:** checked on a Docker of its own and, with the real updater, on the lab VM. The other installations move by themselves at their next night.

## What the night's update does

1. Before anything of the new version starts, with Relaticle still serving, it writes three files in the backup directory: `crm-before-go.dump` (the whole database),
   `crm-before-go-files.tar` (the files of Relaticle's volume, only if it holds any) and `crm-before-go.counts` (the rows of companies, people, opportunities, tasks,
   notes and users). The dump and the tar are read back whole before they get those names.
2. It asks the new image whether it takes the database: `aura-crm check`, which only reads. It refuses a structure it does not know, and anything that refers to a table that goes.
   On a yes it writes `AURA_CRM_COPIED=1` in `.env`. Without it the Go service starts on no database that still has the tables it would drop, whoever starts it and whenever, and
   changes nothing there. While Relaticle still serves, every tick takes the line back.
3. If the copy fails or the answer is no, nothing is replaced. The cockpit says why, in Italian, and whether the CRM goes on or is stopped; the next night tries again with the image of that night.
4. It stops Relaticle's worker and scheduler, then brings the stack up: Compose stops Relaticle's own container before it starts the Go service.
5. Once the Go service answers `/health`, or is off with its module, the worker, the scheduler, the volume and the images go.
6. The copy goes when the service runs, each of the six tables has at least the rows written down, and no table that went held rows a person may have written. Otherwise it stays,
   and the cockpit says why.

**To read the copy again** while it is there, in a database beside the live one:

    docker compose exec postgres sh -c 'createdb -U "$POSTGRES_USER" crm_back && pg_restore -U "$POSTGRES_USER" -d crm_back --exit-on-error /backups/crm-before-go.dump'

An administrator who has what they need deletes `crm-before-go.dump`; the next tick takes the other two files and the notice away.

## On a Docker of its own (2026-12-30)

Docker 29.10.2 and Compose 5.8.1 in a container, Postgres 18.7, Relaticle's last image (`sha256:1009c218…`) with worker, scheduler and a logo in its volume, the 130 rows of
the recording, and this branch's `aura-crm` from `compose.yaml`. The functions of `deploy/` were called as the updater calls them.

| What was done | What happened |
|---|---|
| a backup directory with 200 KB free | `pg_dump: could not write to output file: No space left on device`; no dump and no counts left; the three containers are the same as before |
| a column with another name | refused: `companies.account_owner_id is missing`; the three containers are the same as before |
| somebody's table that refers to `imports` | refused: `somebodys holds imports`; still 84 tables |
| the cutover | worker and scheduler dead at 0.0 and 0.7 s, Relaticle at 12.0 s, the Go service started at 13.2 s; 84 tables become 19; the containers and the volume gone, the copy deleted, the nightly dump untouched |
| the counts written down say one table had more | the copy stays: "Nel nuovo CRM ci sono meno dati di prima del cambio (note: 23, prima 99999)" |
| the copy restored beside | 13 companies and 84 tables, as before the change |
| the module off | the new container is created and not started, Relaticle goes, the copy stays; once the service is started, the next tick deletes the copy |

**Again after the first review**, in the same way, with the Go service that waits for the copy. The first table was not run again on it.

| What was done | What happened |
|---|---|
| the tag still on Relaticle's image | "il nuovo non è ancora scaricato. Continua a funzionare come prima"; the database is not blamed |
| a refusal, then `docker compose up -d --pull missing`, which is what `aura.service` runs at boot | the Go service ends at once and says to copy first; still 84 tables, and no list of migrations of its own. The next tick says "Il CRM è fermo. I suoi dati non sono stati toccati" |
| the update after it, with the database mended | the service takes the database, 84 tables become 19, Relaticle and the copy go, no notice |
| the night after | no copy, no container made again |
| a new installation | it starts with no `AURA_CRM_COPIED`, and none is written |

## On the lab VM, with the real updater (2026-12-30, 19:36 to 20:10, `b928c4f22`)

The machine's own `aura-image-update.service`, installed on 2026-12-27, with the images of Aura and of the CRM fetched from a registry on the VM itself. Relaticle was running, module on,
with the synthetic team's records. Gofer, the document reader and the voice image were pinned in `.env`, so that nothing else changed.

| When | What was done | What happened |
|---|---|---|
| 19:48 | a tick in the day | 8 min 26 s of downloads, nothing touched: "waits for an admin, or for 03:00" |
| 19:58 | `systemctl restart aura.service`, with the new images there and the old `compose.yaml` | the Go service ends at once on the old settings, the database is not touched; the first `up` fails and the second, 30 s later, brings the rest: Posta and WhatsApp were away for about three minutes |
| 20:01 | the tick after the restart, with somebody's table that refers to `imports` | the updater installs its successor and hands over; the copy is taken (466 KB) and read back; refused: "misura_stranger holds imports"; the cockpit's notice says that the CRM is stopped and its data untouched |
| 20:05 | that table taken away, one more tick | 4 min 9 s. 66 tables dropped, in 5 s; worker, scheduler and volume removed; the copy deleted; no notice; "the appliance is healthy" |

**The same before and after**, by the digest of every row: 63 companies, 209 people, 95 deals, 22 tasks, 53 notes, 1,479 values, 17 options, 16 fields, 1,528 lines of history, 2 files, 73 links, 2 users.
What the dropped tables held was Relaticle's own doing: its cache, its list of migrations, a session, a token, credits, settings, one empty conversation.

| | Relaticle | Go |
|---|---|---|
| containers | 3 | 1 |
| image | 1.97 GB | 66 MB |
| memory at rest | not measured again | 14.4 MiB |
| tables | 84 | 19 |
| database | 20 MB | 17 MB |

**In the cockpit, on the moved database** (`b928c4f22`): the CRM's page opens with its figures and nothing in it says Relaticle; a PDF and a picture attached to notes open, one of them stored by
Relaticle; five requests to Aura, one of each kind of work, five done as asked; the module switched off answers that it is off, and answers again 6.8 s after it is switched on.

**The updater that is published** (20:52 to 21:02, `99195b812`), after the last review found that a failed cutover was tried again at every tick, over the cockpit:

| What was done | What happened |
|---|---|
| a tick in the day with a new image | "waits for an admin, or for 03:00" |
| Aura restarted on the new image, and a container in the CRM's way under its name | the apply fails on that name; the status keeps the image it failed on and the time of the next night |
| the next tick | it waits for the night, and touches nothing; before the fix it applied again |
| the container taken away and an administrator's request | 3 min 32 s, "the appliance is healthy"; the failure is off the record; the CRM has the same 63 companies, 209 people and 53 notes in 19 tables |

A payload stopped halfway, with the updater that is on the machines today, is run only in `scripts/aura_update_half_installed_test.sh`, which takes that updater from git.

**Coverage** on `99195b812`, `scripts/coverage_docker.sh`: 89.1% of `internal/`, every package within its own limit. A first run stopped because `internal/db` passed ten minutes on a busy PC;
this one had thirty.

## What this does not prove

- Any installation but the lab VM. The one other machine known did not answer: what its tables hold is read by the updater on the night itself.
- Records written by people over months: the lab's are synthetic, partly written by the Go service in the runs of parts 2 to 4.
- An `up` of `aura.service` between the new `compose.yaml` and the copy, which is run only against the stub, and a power cut.
- The published images: the lab's were made from the same commit, Aura's as a child of the image that was running.
- After a refusal or a failed copy, a restart leaves the CRM stopped until an update succeeds: Relaticle's container is gone, and the Go service waits.
- With the old CRM's volume but no tables in the database, the volume goes with no copy of its files.
