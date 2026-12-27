# The CRM in Go, part 1: the runs on the lab VM

- **Plan:** `docs/superpowers/plans/2026-12-27-crm-go-1-reads.md`. **Spec:** `docs/superpowers/specs/2026-12-27-crm-go-design.md`.
- **How:** Aura `lab-547c2f7a1` left as it was; only the sidecar named in each part is swapped, with
  `scripts/lab_vm_deploy.sh`, and the published one put back afterwards. The cockpit in the operator's Chrome, a real model.

## Task 1: the memory on the shared foundation (2026-12-27, `4a4c163a4`)

| What was done | What happened |
|---|---|
| `lab_vm_deploy.sh memory` | healthy after 58 s in all; `aura` and `aura-ingest` not restarted, the lab's two compose files of the other session byte for byte the same |
| "Ricorda questo fatto…" with the new sidecar | remembered |
| a token with a false signature, Aura running | 401 with the metadata address |
| the same token with Aura stopped | 503 with `Retry-After: 5` and no challenge; one line in the log |
| the same token with Aura back | 401 again |
| the fact asked in a new chat after Aura's restart | recalled, then forgotten on request, and a second look found nothing |
| `memory-back` | the published image, healthy; Aura not restarted |

Memory in use: 11 MiB just started, 16 MiB after these calls, against 13.5 MiB of the published image.

**It does not prove** that a call which meets the 503 is repeated: Aura's client does not resend it, that call fails and the
next one works. Nor a token from a second issuer, which only the tests cover.
