# F-1, what the tunnel sidecar can reach: implementation plan

**Status:** v2, 2026-12-27. V1 [measured](../verification/2026-12-27-f1-tunnel-reach-vm.md). The operator chose option (b).
T3 with T2 is built and
ran live on the VM, and the updater released it there. Left: V4's restart and reboot.

> **For agentic workers:** REQUIRED SUB-SKILL: superpowers:executing-plans, task by task. V1 and V4
> run on the lab VM; T1-T3 run in Aura on `master`. Steps use checkbox syntax.

**Goal:** From the `aura-cloudflared` container only `caddy:8080` and the internet are reachable, on every
installation, and stay so after a Docker restart and a host reboot (spec
`2026-10-27-remote-access-from-phone-design.md`, decision 8 and acceptance 7). `verifyTunnelNetwork()`
proves it unweakened.

**Architecture:**
- **Two paths, not one.** The 2026-09-21 review (§F-1) measured the direct path: a container on
  `aura-tunnel` reached the container IP of every published port. The 2026-11-26 local measurement
  (`verification/2026-11-26-f1-tunnel-reach-local.md`) found that path closed by Docker 29.9.3 itself, a
  `raw` `PREROUTING` drop for traffic to a container from any other interface, and found a second path open:
  the tunnel bridge's gateway, at any port published on all host addresses. On the appliance that is
  `caddy`'s `0.0.0.0:443`, `postgres` when `POSTGRES_HOST` is not loopback, and any host service listening on
  all addresses, which the host's `INPUT` chain decides and Docker does not.
- **Both paths are closed in the tunnel's own network namespace** (T3). A small container owns it, filters it and stays up;
  `aura-cloudflared` joins it.
- **The live check probes both paths** (T2).

**Tech Stack:** Compose (`compose.yaml`), `nft` from the `docker/aura-egress` image, bash
(`deploy/aura-image-update.sh`), TypeScript Playwright (`web/e2e/support/remoteAccessLive.ts`).

**Spec:** `docs/superpowers/specs/2026-10-27-remote-access-from-phone-design.md` (decision 8, acceptance 7).
Finding: `docs/superpowers/verification/2026-09-21-cloudflare-remote-access-review.md` §F-1. Docker:
https://docs.docker.com/engine/network/port-publishing/ (gateway modes, direct routing),
https://docs.docker.com/engine/network/firewall-iptables/ (`DOCKER-USER`, the `raw` drop),
https://docs.docker.com/engine/network/firewall-nftables/ (experimental in 29.x, no `DOCKER-USER`).

## Global Constraints

- **Measure on the VM before writing a rule.** The two measurements so far disagree, and neither ran on the
  appliance (Docker Desktop on 2026-09-21, a cloud container on 2026-11-26).
- **Nothing narrows what the sidecar needs:** `caddy:8080` on its own network, DNS through Docker's
  resolver, and the internet for the tunnel's edge connections.
- **No weakened assertion.** `verifyTunnelNetwork()` only gains probes.
- **No unpublishing of the data-plane ports.** The operator and the local tooling reach the stack through them
  (review §F-1, remedy (a), rejected there as a large appliance change). Their `127.0.0.1` binds are already
  out of the tunnel's reach on the 2026-11-26 measurement.
- **Release through the updater.** The VM is changed only by an update, as acceptance 7 says.
- **Commits.** One atomic commit per task, with no AI attribution (CLAUDE.md, 2026-12-07).

## Review Focus

1. **A rule that blocks cloudflared's own needs.** DNS (`127.0.0.11`), `caddy:8080` and the edge must still
   answer; T2 probes all three positively.
2. **A rule that does not survive.** Docker rewrites its own chains on restart; a host rule is lost on reboot
   unless something reinstalls it. Acceptance 7 restarts both.
3. **An interface name that moves.** A bridge is named `br-<network id>` and the id changes when the network is
   recreated. A rule that names the interface must name one Aura fixes.
4. **The filter restarted without the tunnel.** The tunnel must follow, or be left closed and never open.
5. **An appliance installed before this.** Its updater must know the image, or `up` fails for the whole stack.

## File structure

| File | Responsibility |
|---|---|
| `deploy/aura-image-update.sh` | the image key, for an appliance that lacks it |
| `web/e2e/support/remoteAccessLive.ts` | `verifyTunnelNetwork()`: the gateway probes and the positive ones |
| `compose.yaml` | `aura-tunnel-floor`, and `aura-cloudflared` joined to it |
| `docs/superpowers/verification/<date>-f1-*.md` | V1 and V4 |

---

### Task V1: Measure on the lab VM

- [x] **Step 1: The engine.** `docker version`, `docker info` (`Firewall Backend`), `/etc/docker/daemon.json`.
- [x] **Step 2: The direct path.** The review's probe block, from a throwaway container on the appliance's
  `aura-tunnel`, against the container IP of every published service (`docker compose ps`, then
  `docker inspect`). Read `iptables -t raw -S PREROUTING` for each of those IPs.
- [x] **Step 3: The host path.** From the same network: its gateway at every published port
  (`docker compose port`), and at every port the host listens on (`ss -ltn`).
- [x] **Step 4: What the sidecar needs.** `caddy:8080`, a name through `127.0.0.11`, and the tunnel's edge
  (`nc -z -w 5` to the address `cloudflared` logs on connect).
- [x] **Step 5: Persistence.** Repeat steps 2-4 after `systemctl restart docker` and after a reboot.
- [x] **Step 6: Record** `docs/superpowers/verification/<date>-f1-tunnel-reach-vm.md`: counts and
  reachable/blocked, no address beyond the appliance's private ones, and what it does not show.

### Task D: The remedy

**Option (b), chosen by the operator on 2026-12-27:** a filter in the tunnel's own network namespace. The two left out: (a) a
rule in the host's firewall, which is host state outside Compose and needs a second rule for the local network; (c) nothing,
which V1 ruled out.

### Task T1: The engine floor: dropped

It refused a Docker Engine without the `raw` drop that closes the direct path (28.2.0, moby/moby#49829). The filter drops every
private address inside the tunnel's namespace, before a packet reaches the host's tables, so it closes the direct path on any
engine. A check for harm that is already contained is not built (CLAUDE.md, "Threat before defence").

### Task T3, with T2: The filter, and the live check that proves it

**Threat.** Whoever gets into the Cloudflare account adds a route to the host's SSH or to a machine beside it. Nothing else
contains it: the container's own limits do not say where it connects.

- [x] **Step 1: Compose.** `aura-tunnel-floor` on `aura-tunnel`, `NET_ADMIN` alone, with the rules V1 tried and the network's own
  addresses read from `/proc/net/route`. `aura-cloudflared` gets `network_mode: service:aura-tunnel-floor` and `depends_on` with
  `restart: true`.
- [x] **Step 2: The operator's page,** `docs/cloudflare-remote-access.md`.
- [x] **Step 3: Tests.** The rules in order, the capabilities and the one network (`cmd/aura/cloudflared_artifacts_test.go`), the
  service catalog, the updater's new key.
- [x] **Step 4: `verifyTunnelNetwork()`.** The tunnel shares the floor's namespace. The host, at the gateway and at its local
  address, answers a probe outside the floor and not behind it. `caddy:8080` and the edge answer behind it.
- [x] **Step 5: Live on the VM,** and the review.

### Task V4: Close on the VM

- [x] **Step 1:** Release through the updater.
- [ ] **Step 2:** V1's steps 2-5 and `verifyTunnelNetwork()`, all green, before and after a Docker restart and a
  reboot.
- [ ] **Step 3: Record** the verification file, and amend the spec's decision 8 and the review's §F-1 with
  date and evidence.

## Decisions taken while writing this plan

1. **The plan starts from a measurement, not from the review's remedies.** The review's remedy (b), a
   `DOCKER-USER` drop between bridges, answers the direct path; on the 2026-11-26 engine that path is already
   closed, and `DOCKER-USER` never sees the host path, which goes through `INPUT`.
2. **The addresses are read, not written.** Docker assigns the tunnel's network, and a fixed one could collide with the local
   network of an appliance. So the floor reads its own when it starts.
3. **The script is in `compose.yaml`, not in the image** (the review, 2026-12-27). An operator may pin the egress image by digest, as
   `compose.yaml` recommends for the boxes. A filter that needed a newer one would fail `up` for the whole stack, tunnel in use
   or not.
4. **The floor is not in the updater's `SIDECARS`.** Replacing it alone cuts the tunnel's network. Its image gives it `nft` and
   a shell, and a new one is taken at the next payload or boot, together with the tunnel.
5. **`aura-cloudflared` is not labelled for autoheal.** Compose and Docker restart the two together. The case left, a person
   restarting the floor alone, is closed, and a restart of the tunnel ends it.
6. **The nftables backend of Docker is out of scope** while Docker calls it experimental. The filter does not depend on it.
