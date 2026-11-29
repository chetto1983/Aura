# ADR 0041 — Tool consequence policy

- **Status:** Accepted
- **Date:** 2026-07-31
- **Requirement:** OPS-06 / F-025
- **Relates to:** `prd.md` Amendments #96, #97, #105.3, #106

## Context

Treating every write as destructive makes an agent unusable; trusting connector annotations makes
policy bypassable. Aura needs one consequence model across built-ins, MCP, scheduled work, CLI, and
web surfaces.

## Decision

Aura classifies the effective operation from the source tool and normalized arguments. MCP
annotations are advisory only. Destructive, irreversible, broad-scope, credential/security-boundary,
or externally costly actions require explicit confirmation/resume or are denied when no responder
exists. Ordinary tenant-scoped or sandbox-contained reversible writes do not prompt solely because
they mutate.

Every permitted mutation still requires authenticated ownership, a durable policy
decision/reservation, an idempotency key bound to the normalized operation, bounded egress, and a
terminal ledger outcome. Strict profiles route host-power tools into the per-identity sandbox.
Unknown consequence or missing ownership fails closed.

## Consequences

- Creating a scoped document or authorized calendar fixture may proceed without universal prompts.
- Deletion, credential rotation, device unlink, broad publication, and equivalent impact are
  confirmed or withheld.
- Scheduled/headless work cannot manufacture a human confirmation.
- Gateway, policy, idempotency, and sandbox regression tests are release evidence.

## Amendment 2026-11-29: runs without a person

Measured on the lab VM: a scheduled job was denied a tool its owner had approved "always" two
minutes earlier (`prd.md` §5, same date). Under `single_user_hardened`:

- An `always` grant is a confirmation the person already gave, so it holds with or without a
  responder. A session grant and an accept of a parked call still need one.
- A tool that is destructive only because it is neither idempotent nor closed-world, while its
  server declares `destructiveHint: false`, runs where nobody can be asked. With a person in the
  chat it still asks.

"Scheduled/headless work cannot manufacture a human confirmation" stands. Design:
`docs/superpowers/specs/2026-11-29-approvals-without-a-person-design.md`.
