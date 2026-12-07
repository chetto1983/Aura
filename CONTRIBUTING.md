# Contributing to Aura

Thanks for your interest. Aura is a self-hosted agent runtime built **PRD-first**:
the [`prd.md`](prd.md) is the source of truth and [`CLAUDE.md`](CLAUDE.md) is the
working contract. Read both before a non-trivial change. Measure an architectural
change first, then update the relevant section of the consolidated PRD before
implementing it. Keep the rationale and the limits of the measurement together.

Not sure where something belongs? A usage question or an idea that is not yet a
concrete feature goes to [Discussions](https://github.com/chetto1983/Aura/discussions)
(**Q&A** and **Ideas**); a reproducible bug or a scoped feature goes to
[Issues](https://github.com/chetto1983/Aura/issues/new/choose). An idea that gathers
agreement in Discussions becomes a feature request.

## Prerequisites

- **Go** — the version in [`go.mod`](go.mod) (currently 1.27.x).
- **Docker** — for the Postgres + ArcadeDB + embedding-sidecar stack (`compose.yaml`).
- A POSIX shell. Linux is the supported source-build and quality-gate runtime.
  **WSL** is the recommended dev environment on Windows — it runs the entire gate
  natively (gcc + make + CGO + the container stack via `127.0.0.1`). See `CLAUDE.md`
  §Quality tooling & gates for the cross-env matrix. The native Windows Go binary is
  not a release target because Windows ACLs are not represented by POSIX `FileMode`
  bits; Docker Desktop remains supported for running the shipped Linux Compose appliance.

## One-time setup

```bash
make tools         # installs golangci-lint, govulncheck, dupl, lefthook, ...
lefthook install   # wires the pre-commit / pre-push git hooks
cp .env.example .env && $EDITOR .env   # set POSTGRES_PASSWORD / ARCADEDB_PASSWORD
```

## Source build

```bash
make db-migrate memory-up
go run ./cmd/aura version
go run ./cmd/aura agent dry-run --request-id auto
```

To run a local source build in the Compose stack instead of a published image, build
the image and point `.env` at it. The image builds `web/` in its own stage; the
committed `internal/webui/dist` only feeds a host `go build` and is refreshed from
that stage, never from a host `vite build`:

```bash
docker build -f docker/aura/Dockerfile -t aura:local .
# then in .env:  AURA_IMAGE=aura:local
```

## The quality gate

Every change must pass the same gate CI enforces:

```bash
make quality              # vet + file-size + lint(+dupl) + deadcode + test-race + vuln + go build  (no containers)
make db-migrate memory-up # bring the stack up (Postgres migrated, ArcadeDB + MCP + embed healthy)
make quality-full         # quality + coverage (owned surface >= 85%)
```

The lefthook hooks run a fast subset automatically: **gofmt/vet/lint/file-size/
jscpd on commit**, **build/deadcode/tagged-tier compilation/payload and applicable
web or sqlc gates on push**. `golangci-lint` runs at commit. The quality ledger is
updated when a measurement changes; there is no prose-freshness gate. See
[`lefthook.yml`](lefthook.yml) for the executable hook configuration.
Do not bypass a failing check to publish an unverified change.

| Target | Does |
|--------|------|
| `make tools` | install the quality toolchain |
| `make lint` / `make vet` | lint and `go vet` |
| `make vuln` | `govulncheck` supply-chain scan |
| `make test-race` | `go test -race ./...` |
| `make coverage` | owned-surface coverage floor |
| `make restore-drill` | four-plane restore drill (Postgres, sidecars, Garage, ArcadeDB) |

Discipline that reviewers check (full list in `CLAUDE.md`):

- **No file > 600 LOC.** Refactor on touch.
- **Coverage floor 85%** on the owned surface, across the full tag matrix.
- **No skip-as-green.** Integration tests must actually run; they `t.Fatal` under
  `$CI` when their env is unset.
- **Tests are real:** race detector, goleak, property-based where indicated,
  realistic fixtures. No `t.Skip` to paper over a failure.
- **Mutation spot-check ≥ 70%** on each phase's critical file(s).

## Commits & PRs

- **Conventional Commits**: `type(scope): subject` — the scope is the phase or
  plan, e.g. `feat(37F-04): …`, `test(42): …`, `docs(infra): …`. Imperative
  subject; body explains *why*.
- **No AI attribution.** No `Co-Authored-By:` line naming an AI assistant
  (Claude, Codex, Copilot or any other), no "Generated with …" footer, no
  `Claude-Session:` trailer, in commits or PR descriptions. The author of a
  commit is the person who submits it. A `Co-Authored-By:` naming a person who
  wrote part of the change is still welcome.
- Keep PRs focused. Planning artifacts under `.planning/` are not part of code
  review — use `gsd-pr-branch` to produce a clean PR branch when needed.
- Fill in the PR template checklist. Green CI (build/lint/race/integration/
  CodeQL/vuln/coverage) is required to merge.

## Reporting security issues

**Do not open a public issue.** Follow [`SECURITY.md`](SECURITY.md).
