# Public exposure of the lab VM behind the named tunnel (2026-11-30)

The question: does `https://aura.chetto1983.it` (the Cloudflare named tunnel serving lab VM
192.168.101.158) expose any other port or service, Postgres, ArcadeDB, Garage and the rest of the
stack in particular. Measured from the outside (the workstation, through Cloudflare's edge) and from
inside the VM (`ss`, `docker ps`). Nothing was changed on the VM.

## From the internet

**DNS.** The hostname resolves only to Cloudflare anycast addresses (two A, two AAAA, read with
DoH). The apex has no A and no MX record; a random label and the common ones (`db`, `pg`,
`arcadedb`, `garage`, `s3`, `grafana`, `admin`, `api`, `ssh`, `vpn`, `mail`, `aura2`) are NXDOMAIN.
No origin address is published. crt.sh returned an empty list, so no certificate-transparency
inventory was read.

**Ports on the hostname** (`nc -z`, 3 s):

| Ports | Result |
|---|---|
| 2052, 2053, 2082, 2083, 2086, 2087, 2095, 2096, 8080, 8443, 8880 | open: the ports Cloudflare proxies for every zone |
| 22, 25, 2424, 2480, 3000, 3001, 3100, 3200, 3306, 3900, 3903, 4317, 4318, 5000, 5432, 6379, 6432, 7844, 8000, 8081, 8085, 8086, 8888, 9000, 9080, 9090, 9093, 9200, 11434, 27017 | closed |
| 21, 53, 80, 443 | not measurable from this network, see below |

A "closed" is real: the same ports reach `portquiz.net` from the same host, so egress is not
filtered. The office firewall answers 21, 53, 80 and 443 itself for any destination: `192.0.2.1`
(TEST-NET, unroutable) reads open on exactly those four. An external probe from this network must
carry that control.

**HTTP.** Every plain-HTTP Cloudflare port answers 301 to HTTPS; every HTTPS port, 443 included,
answers 302 to the Cloudflare Access login of the hostname. The edge certificate is Let's Encrypt
for `*.chetto1983.it`. Behind Access on 8443, 21 paths were tried: `/healthz`, `/readyz`,
`/metrics`, `/login`, `/api/settings/remote-access`, `/api/health`, `/agent/run`, `/threads`,
`/setup/`, `/oauth/callback`, both `/.well-known/oauth-*`, `/mcp`, `/garage/`, `/s3/`,
`/aura-docs/`, `/grafana/`, `/debug/pprof/`, `/arcadedb/`, `/studio/`, `/%2e%2e/healthz`. All 302 to
Access, as do POST and PUT. OPTIONS gets 400, or 403 with a foreign `Origin`, from the edge itself
(`server: cloudflare`). The only 200 is `/cdn-cgi/trace`, Cloudflare's own diagnostic page.

This matches the ingress Aura writes: the hostname to `http://caddy:8080`, everything else
`http_status:404` (`internal/remotetunnel/steps_access_dns.go`).

## Between the internet and the VM

The VM is a VMware guest on the workstation, behind VMware NAT (VMnet0, gateway `.2`).
`vmnetnat.conf` has empty `[incomingtcp]` and `[incomingudp]` sections and Windows has no
`netsh interface portproxy` rule, so no inbound path reaches the VM other than the tunnel, whatever
the office firewall forwards to the workstation.

## On the VM

| Listener | Bound to |
|---|---|
| Postgres 5432, ArcadeDB 2480 and 7687, Garage 3900 and 3903, Grafana 3000, Aura 9080-9081, ArcadeDB MCP 8096, PIM MCP 8093, WhatsApp 8092 and 8094, embedding 8081, STT 9000, TTS 8880, SearXNG 18080 | `127.0.0.1` only |
| ArcadeDB's other protocols (2434, 5432, 6379, 8182, 9998-9999, 27017, 50051), Prometheus 9090/tcp | not published |
| Ollama 11434 | `172.17.0.1` (docker0) only |
| sshd 22 (password authentication on), Caddy 443 (direct front door, Authula only), Caddy 8444 (MCP Apps sandbox: `/mcp-sandbox` and `/sign-in/*`, otherwise 404), Ubuntu Cockpit 9090 (`cockpit.socket`) | all addresses |

`ufw` is inactive. The four all-address listeners are reachable from the workstation and, through
the bridge gateway, from containers on the tunnel network (F-1, `2026-11-26-f1-tunnel-reach-local.md`).

## What this does not show

- **The live tunnel ingress as Cloudflare holds it.** The cloudflared supervisor logs no ingress
  line, so the ingress was inferred from the code and from the edge's behaviour, not read back.
- **Ports 21, 53, 80, 443 from a clean network.** The office firewall intercepts them; the HTTPS
  answer on 443 (Access redirect, Cloudflare certificate) was still read.
- **The office firewall itself.** Its public address was not scanned; the VMware NAT makes the
  VM unreachable from it either way.
- **IPv6 port probes** and UDP. Only TCP over IPv4 was probed.
- **Time.** One run, 09:30 UTC; a later wizard change or a new DNS record is not covered.
