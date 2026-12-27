# F-1, what the tunnel's network can reach: the lab VM

Plan: `docs/superpowers/plans/2026-11-26-f1-tunnel-reach.md` (closed 2026-12-27, in git), Tasks V1 and V4. 2026-12-27, the lab VM, Docker Engine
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

## The filter with the real tunnel behind it

The appliance's own tunnel was stopped and the same image started behind the filter, with the same token volume.

- **It connects.** Promoted in about a second, healthy after 15 s, no packet dropped. It uses QUIC: 166 packets to UDP 7844 in
  22 s.
- **It serves.** Aura's sign-in page loaded from outside, at the public address.
- The appliance's tunnel was put back, healthy after 15 s.

## After a restart of Docker, and after a reboot

The pair stayed in place with `restart: unless-stopped`, outside Compose, so what brought it back is Docker's own restart
policy. `systemctl restart docker` at 11:15 UTC, then a reboot at 11:17. The probes of the first table, plus every port the
other images declare:

| | From the tunnel's network, no filter | Behind the filter | `caddy:8080`, a name, the edge |
|---|---|---|---|
| Before | 12 of 12 reached, 0 of 43 containers' ports | 0 of 12, 0 of 43 | yes |
| Docker restarted | 12 of 12, 0 of 44 | 0 of 12, 0 of 44 | yes |
| Host rebooted | 12 of 12, 0 of 43 | 0 of 12, 0 of 43 | yes |

- **The order holds.** Both times Docker started the holder first, 0.2 and 0.5 s before the tunnel, and the tunnel joined it
  and turned healthy. One run each.
- **The stack came back** by itself: a minute after Docker, and 100 s after the reboot was asked for.

## How Compose keeps the two together

Two throwaway containers in a project of their own, Compose 5.8.1 alone, the second with `network_mode: service:<first>` and
`depends_on` with `restart: true`.

| What was done | The joined container |
|---|---|
| `up -d` with a new image for the holder | recreated with it, has its network |
| `restart` of the holder | restarted with it, has its network |
| `up -d --no-deps` of the joined one | left running |
| `restart --no-deps`, or `up -d --no-deps`, of the holder alone | **loses its network** until it is restarted or `up -d` recreates it |

The last row is closed, not open: a tunnel with no network reaches nothing.

## As built

`aura-tunnel-floor` and `aura-cloudflared` from the repository's `compose.yaml`, brought up on the VM at 11:54 UTC in place of
the appliance's tunnel, with nothing else touched. The filter's script is in `compose.yaml` and reads the network's gateway and
range from `/proc/net/route`. The image is the published `aura-egress:edge`, of which only `nft` and a shell are used.

- **The tunnel** was healthy after 15 s, and again after `docker compose restart` of the floor, which took the tunnel with it,
  and of the tunnel alone.
- **Behind the filter** 0 of 12 host, router and Caddy addresses and 0 of 43 containers' ports answered. `caddy:8080`, a name and
  the edge did. The filter counted 110 dropped packets: it closes the other containers too, before Docker's own rule sees them.
- **The commands of `verifyTunnelNetwork()`,** run by hand: the host's HTTPS port answers at the gateway and at its address on the
  local network from outside the filter, and neither answers behind it.
- **It costs** 0.6 MiB, two processes, a read-only file system and `NET_ADMIN` alone.
- **Where it must fail, it does.** With no network, and without `NET_ADMIN`, the script exits with an error, so the tunnel has
  nothing to join.
- **A private DNS server given to Docker** (`--dns`, as `daemon.json` would) is out of reach behind the filter: the edge's name
  does not resolve. The VM's own resolver is private too and works, because Docker asks it from the host.

## Released through the updater

At 14:31 UTC the VM's updater applied `649ac8b2f`, whose `compose.yaml` carries the service, over an install that had the old one. Both
containers were recreated on the published images, the tunnel in the floor's namespace, healthy. The same probes at 14:33: 12
of 12 host, router and Caddy addresses answer from the tunnel's network and 0 of 12 behind the filter, 0 of 43 containers' ports, and
`caddy:8080`, a name and the edge answer.

## The released service, after a restart of Docker and a reboot

The same evening, on the published images of `cca28e1b9`: `systemctl restart docker` at 19:13 UTC, then a reboot at 19:17. Both
times `aura.service` recreated the whole stack.

| | From the tunnel's network, no filter | Behind the filter | `caddy:8080`, a name, the edge |
|---|---|---|---|
| Before | 12 of 12 reached, 0 of 34 containers' ports | 0 of 12, 0 of 34 | yes |
| Docker restarted | 12 of 12, 0 of 39 | 0 of 12, 0 of 39 | yes |
| Host rebooted | 12 of 12, 0 of 39 | 0 of 12, 0 of 39 | yes |

- **The order holds.** The floor started 1.2 s before the tunnel after Docker, and 0.9 s before it after the reboot. The tunnel was in the
  floor's namespace and healthy both times.
- **Aura was back** 63 s after Docker. After the reboot its container started 55 s into the new boot, and was healthy at the first
  look, three minutes in.

## What this does not prove

- Aura's page from outside through the service as built: it was loaded through the trial pair, with the same rules.
- `verifyTunnelNetwork()` itself, inside the attended suite. Its commands ran, the suite did not.
- UDP, IPv6, and ports that no image declares.
- A crash of the Docker daemon, as opposed to a restart.
- The few tenths of a second at boot between the tunnel joining the namespace and the filter being applied were not
  probed. `cloudflared` needs about a second to reach the edge, and no route works before that.
- A host with a public address of its own: that address is the internet to the filter.
- Option (a), rules in the host's own firewall, was not tried.
- An appliance other than this VM, whose host may listen on other ports.
