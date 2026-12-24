# Grafana and Tempo short of memory on the lab VM, 2026-12-24

Found while looking for the cause of the model calls that hung that morning (it is not their
cause: no health check timed out during the stalls).

## Before (lab VM, 8 CPUs, 15 GB, containers up for 27 hours)

| | Grafana (limit 384 MB) | Tempo (limit 512 MB) |
|---|---|---|
| times the limit was hit | 6,034,308 | 32,932 |
| pages read back after eviction | 391 million | 1.6 million |
| CPU time | 15,359 s, of which 14,035 s in the kernel | 4,111 s |
| resident + swapped out | 50 + 204 MB, the rest its own code | 417 + 79 MB |

- Grafana ran 15 data source processes; the dashboards use two, Prometheus and Tempo.
- 112 zombie `wget` processes, 71 under ArcadeDB and 41 under Grafana: health checks that timed
  out and that neither program, as PID 1, reaps.

## The change

- `GF_PLUGINS_DISABLE_PLUGINS` names the 13 unused modules (Grafana 13.4.0, `conf/defaults.ini`,
  section `[plugins]`). Grafana's limit stays 384 MB.
- Tempo's default limit goes from 512 MB to 1 GB: it holds about 600 MB, resident plus swapped.
- `init: true` on `grafana` and `arcadedb`.

## Tried first in a disposable container on the VM

Same image, same 384 MB, Aura's provisioning and dashboards, no network: healthy, the five
dashboards listed, 257 MB in use, the limit never hit in the first 34 seconds.

## On the running stack

Deployed at 12:09-12:12 UTC with `bash scripts/lab_vm_deploy.sh aura arcadedb tempo grafana`.
Read at 12:13:

| | Grafana (limit 384 MB) | Tempo (limit 1 GB) |
|---|---|---|
| data source processes | 2 | |
| in use | 237 MB, nothing swapped out | 146 MB, nothing swapped out |
| times the limit was hit | 0 | 0 |

No zombie process was left. Before the deploy, with both limits raised to 1 GB by hand and all 15
modules running, the machine's load had already gone from about 8 to 1.6.

The old Grafana container could not be stopped at first: Docker answered that its PID 1 was a
zombie and advised `--init`. The deploy stopped there and was run a second time; Grafana was then
started by hand with `docker compose up -d --no-deps grafana` and given its name back with
`docker rename`.

## What this does not prove

- The disposable container had an empty database and no data sources to query.
- The zombies can be judged only after a day of running.
- Tempo's 1 GB comes from this VM's traces; a busier installation may need more
  (`AURA_TEMPO_MEM_LIMIT`).
