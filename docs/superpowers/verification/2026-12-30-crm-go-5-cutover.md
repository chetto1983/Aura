# The CRM in Go, part 5: the cutover

- **Plan:** [crm-go-5-cutover](../plans/2026-12-27-crm-go-5-cutover.md). **No way back** (operator, 2026-12-30): Relaticle, its containers, its volume, its images and
  the copy taken before the change all go. Part 6 is published with it.
- **State:** Task 2 is checked on a Docker of its own, below. The lab VM and the installations are still to do.

## What the night's update does

1. Before anything of the new version starts, with Relaticle still serving, it writes three files in the backup directory: `crm-before-go.dump` (the whole database),
   `crm-before-go-files.tar` (the files of Relaticle's volume, only if it holds any) and `crm-before-go.counts` (the rows of companies, people, opportunities, tasks,
   notes and users). The dump and the tar are read back whole before they get those names.
2. It asks the new image whether it takes the database: `aura-crm check`, which only reads. It refuses a structure it does not know, and anything that refers to a table that goes.
3. If the copy fails or the answer is no, nothing is replaced. The cockpit says why, in Italian, and the next night tries again with the image of that night.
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

## What this does not prove

- Aura was a stand-in: the updater's whole tick, with Aura's own containers, is run against a stub (`scripts/aura_update_crm_cutover_test.sh`) and still has to be run on the lab VM.
- Relaticle's rows were loaded from the recording, not written by people over months.
- The CRM had no bucket here: the files kept on Garage do not move in the cutover, and were not looked at.
- A machine that restarts after a failed copy or a refusal has the new `compose.yaml` already, so `aura.service` may start the Go service with no copy taken. The next update then copies
  before it removes anything of Relaticle, but by then the unused tables are gone: that copy stays, and the cockpit says that nobody knows whether they held something. The nightly
  dump of the night before has them.
