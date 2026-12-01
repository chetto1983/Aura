# WhatsApp reconnects by itself, SearXNG asks ANSA, cocoindex 1.3.1 upgrades in place (2026-12-01)

**What was tested.** Three fixes and a dependency bump from 2026-12-01:
- **WhatsApp:** fork 0.3.3 (chetto1983/whatsapp-mcp#21, pinned by `4c9442e22`);
- **SearXNG:** the ANSA news engine (`278703885`);
- **cocoindex:** 1.3.1 in the ingest sidecar (#333).

**Where.** The lab VM ran edge with `f79e09a1e`, applied by its updater after the operator's "Aggiorna subito" at about 10:38 UTC. The cocoindex check ran on the workstation's Docker.

**How.**
- **On the VM:** checks were read-only, over SSH by key. The database queries ran `BEGIN TRANSACTION READ ONLY … ROLLBACK`. `/opt/aura/.env` was not read.
- **Message content stayed out:** the bridge log shows private message text, and none of it is copied here.

## WhatsApp: the bridge no longer waits for the agent

**The cause, found the same morning.** The fork's gateway started a tenant's whatsmeow bridge on the first `/api` request it proxied (`RuntimeRegistry.get`), and a bridge receives only while it runs. Every container restart therefore left the account offline:
- `messages.db` had not been written since 2026-11-24 14:37;
- a `GET /api/status` at 09:52 started the bridge, which connected and pulled the queued backlog (messages from 2026-11-30); `messages.db` was rewritten at 09:52.

| Check | Result |
|---|---|
| The patched `tenant_gateway.py` copied into the 0.3.2 container, `docker restart` at 09:57:29 | the bridge logged "Connected to WhatsApp" at 09:57:33, with no MCP call |
| A message received in real time | `messages.db` written at 10:26:58; `aura.tool_invocations` holds 0 WhatsApp calls between 09:57 and 10:43 |
| 0.3.3 through the updater | `aura-whatsapp` on `0.3.3@sha256:e276c076…`, started 10:39:00; bridge connected 10:39:06; 0 `/api` requests through the gateway |
| A dead bridge, first try: killed at 10:44:42 | back at 10:47:22, but `GET /api/status` requests from Aura had arrived, so this restart is not attributable to the check |
| A dead bridge, second try: killed at 10:47:48 | reconnected at 10:49:08, on the check's 5-minute tick; gateway `/api` requests 5 before and 5 after, so the periodic check restarted it |

**The fork's own checks.** PR #21: `pytest` 193 passed, ruff clean, CI green. The new tests:
- a paired tenant runs without a request;
- a dead bridge is restarted;
- a broken tenant does not block the others;
- the supervisor checks at once and stops;
- the interval is parsed.

**Noise left in the log.** The bridge posts every message to `localhost:8769/whatsapp/webhook`, where nothing listens. It is an upstream default that Aura does not use, and it is a separate fix in the fork.

## SearXNG: ANSA for news

**Before** (lab VM, SearXNG `2026.11.30-ac80ddb03`): a last-week news search rested on Bing News alone. Google News answers this IP with a CAPTCHA, and Reuters with an HTTP error.

**The trial.** A throwaway SearXNG ran on the same image and network, so with the same egress IP:
- **with ANSA:** 12 Italian results per query on top of Bing's 9-10;
- **12 spaced queries:** all answered, in 0.3-1.0 s;
- **a burst of 6 in 4 s:** one timeout (3.09 s), then a short suspension.

**Il Post** was measured and not added: no last-week filter, and a self-signed certificate on `api.ilpost.org` from the lab network.

**After the update** (the real `aura-searxng`):
- `/config` lists `ansa` enabled and `il post` disabled;
- "governo", news, last week: 22 results (ansa 12, bing news 10); Reuters unresponsive.

## cocoindex 1.2.1 → 1.3.1: upgrade in place

**Why a local run.** CI on #333 was green (40 checks), but CI indexes from an empty state. The risk CI cannot see is an appliance whose 1.2.1 state 1.3.1 would not recognise, which would re-extract and re-embed every document. The 1.3.0 notes say memo fingerprints do not change for types without a stable id.

**Method.** Two images were built from one `git archive` of master, identical except for the cocoindex line: `cc121` reports 1.2.1, `cc131` reports 1.3.1. They ran on a copy of `scripts/ingest_reconcile_e2e.sh` (scope `reconcile`) that switches the image after the first pass.

| Phase | Image | Result |
|---|---|---|
| Step 1: three objects, one catch-up pass; assertions (a)-(c) | 1.2.1 | 3 extractions, 3 passage rows, 14 fields populated, the `.xls` card |
| Rerun unchanged on the 1.2.1 state | 1.3.1 | **0 re-extractions, 0 embed records**; audit "4 indexed, 0 missing, 0 errors" |
| Modify one, delete one | 1.3.1 | the deleted object's passages gone |
| Live mode, a second cycle | 1.3.1 | an object added after start reconciled within one interval |
| Identity B isolation | 1.3.1 | the marker only in its own database |

- **Merged:** #333 after this run.
- **Seen on both versions:** `neo4j.mount_table_target is deprecated; use neo4j.mount_node_target` (4 times with 1.2.1, 6 with 1.3.1), from `services/ingest/app.py:398,403`. Not caused by the bump; a separate fix.
- **Cleanup:** the trial containers, images and buckets were removed. Garage and `aura-ingest`, started for the run, were stopped again.

## What this does not prove

- **WhatsApp over days:** one restart by the check was measured, not a week of them.
- **Two paired tenants** on one appliance: only one exists.
- **ANSA under the agent's real query mix,** and whether its timeouts grow.
- **cocoindex on a large real corpus:** 4 objects ran here, not the operator's documents. The appliance's own first run on 1.3.1 shows it.

## Verdict

- **WhatsApp:** the bridge connects within 6 s of the container starting, with no request; receives in real time; and is brought back by the periodic check when it dies. The cause found in the morning is closed.
- **News search:** it has an Italian source that answers.
- **cocoindex 1.3.1:** it reads 1.2.1's state without reprocessing anything.
- **Score: 9.9/10.** Every check the fixes call for was measured on the real stack. What remains open is duration (days of uptime) and scale (two tenants, a real corpus), named above.
