# F-1, what the tunnel's network can reach: the lab VM

Plan: `docs/superpowers/plans/2026-11-26-f1-tunnel-reach.md`, Task V1, steps 1 to 4. 2026-12-27, the lab VM, Docker Engine
29.10.2 with the iptables backend and no `daemon.json`. A throwaway container on `aura-tunnel`, the network of
`aura-cloudflared`, tried one TCP connection to each address and port below. No request was sent.

| From the tunnel's network | Tried | Reached |
|---|---|---|
| Other containers, at their own address | every TCP port their images declare | none but Caddy's own (80, 443, 8444), which shares the network |
| The host, at the network's gateway | every port the host listens on | **22** (SSH), **443** and **8444** (Caddy), **9090** (Ubuntu's web console) |
| The host, at its address on the local network | the same | the same four |
| The local network's router | port 53 and a ping | **both** |
| What the sidecar needs | `caddy:8080`, a name through Docker's resolver, Cloudflare's edge on 7844 | all three |

- **The direct path is closed by the engine,** on the appliance too: 37 drops in the `raw` table, one for each container
  address and one for each port published on `127.0.0.1`.
- **The host path is open,** as on 2026-11-26, and reaches further than the plan supposed: the whole local network, not only
  the host. Decision 8 of the spec allows `caddy:8080` and the internet alone.
- **Who could use it.** The tunnel's routes live in the Cloudflare account (`PutTunnelConfig`), and `cloudflared` applies what
  the account says. Whoever gets into that account can add a route to the host's SSH, or to any machine beside it, without
  touching Aura. The container is locked down (no capability, read-only, not root), which does not limit where it connects.

## Option (b) of Task D, tried

Two throwaway containers on the same network. The holder owns the network namespace and applies the filter: the image of
`docker/aura-egress`, with `NET_ADMIN` alone, and rules that allow port 8080 on the tunnel's network and drop its gateway
and every private address. The other container joins that namespace with no capability, as `cloudflared` would.

| | The 12 addresses above | `caddy:8080` | A name | The edge, TCP 7844 |
|---|---|---|---|---|
| With the filter | **0 reached** | yes (Aura's 401) | yes | yes |
| The same container, rules removed | 12 reached | - | - | - |
| Holder restarted, the other left running | 0 | **no** | **no** | **no** |
| Then the other restarted too | 0 | yes | yes | yes |

- **It fails closed.** With the holder stopped, the other container does not start. With rules that do not parse, the holder
  exits and nothing can join it.
- **It costs** 0.5 MiB and no CPU.
- **Its weak point is a restart of the holder alone:** the tunnel stays up with no network until it is restarted too.
- The dashes are the test's own doing: removing every rule also removed Docker's, which its resolver needs.

## What this does not prove

- Step 5, the same probes after a restart of Docker and after a reboot, was not run: the VM was in use.
- UDP, IPv6, and ports that no image declares.
- The filter with the real `cloudflared` behind it, and QUIC, its UDP way to the edge.
- What starts first when Docker restarts or the host reboots, with the two containers joined.
- Option (a), rules in the host's own firewall, was not tried.
- An appliance other than this VM, whose host may listen on other ports.
