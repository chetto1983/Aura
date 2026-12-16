# Source: PRD §Slice 0.5 file targets; sqlc CLI docs; golang-migrate v4 CLI docs.
# Windows operators: run from PowerShell, OR prefix `docker compose run` calls with
# MSYS_NO_PATHCONV=1 in Git Bash (Pitfall #7 — feedback_docker_compose_run_msys_path_mangling).
# Phase 1 targets do not use `docker compose run`; this is mostly informational.
#
# sqlc CLI: install with `go install github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1`
# (v1.27.0 panics on Windows hosts via wazero out-of-bounds; v1.31.1 verified clean).

.PHONY: help tools sqlc memory-up-core lint py-lint vet deadcode vuln coverage coverage-docker quality quality-full test test-race tagged-tier-compile file-size embedding-model-contract llm-model-contract decide-model-contract vision-model-contract capability-declaration web-lint web-test web-mutation web-quality evidence-contracts agent-memory-eval-contract agent-memory-eval agent-memory-eval-running-aura critical-mutation observability-check observability-evidence release-readiness db-up db-migrate db-status db-reset memory-up sandbox-images installer-artifact payload-manifest arcadedb-integration ingest-image ingest-test extractor-matrix ingest-reconcile sandbox-image-contract restore-drill load-chaos musr-e2e

# Resolve go-installed tool binaries even when $GOPATH/bin is not on PATH
# (common in a fresh WSL login shell). Falls back to a bare name on PATH.
GOBIN := $(shell go env GOPATH)/bin
# Expanded on first use and then kept, not at parse time: `go list ./...` walks the whole tree,
# web/node_modules included, and from WSL on /mnt/d that took 194 s warm and over 10 min cold
# (2026-10-09) before every target, including ones that never build Go (payload-manifest).
GO_PACKAGES = $(eval GO_PACKAGES := $$(shell bash scripts/go_packages.sh))$(GO_PACKAGES)

help:
	@echo "make embedding-model-contract — verify validated atomic EmbeddingGemma cache materialization"
	@echo "make llm-model-contract     — verify pinned gemma-4-12B model+MTP-drafter fetch"
	@echo "make decide-model-contract  — verify pinned d1-3B decision model + LICENSE fetch"
	@echo "make vision-model-contract  — verify pinned Qwen2.5-VL-3B model + mmproj fetch"
	@echo "make tools         — go install the quality toolchain (lint/vuln/dupl/mutation/etc.)"
	@echo "make quality       — pre-push gate: deadcode vet build file-size lint test-race vuln (no containers)"
	@echo "make quality-full  — quality + coverage gate (requires the container stack up)"
	@echo "make sqlc          — regenerate internal/db/sqlc/ from queries/"
	@echo "make lint          — golangci-lint run ./... (incl. dupl)"
	@echo "make deadcode      — deadcode -test ./..., then deadcode without -test + tools/deadexport against the allowlist"
	@echo "make vet           — go vet ./..."
	@echo "make vuln          — govulncheck ./... (supply-chain CVE scan)"
	@echo "make coverage      — owned-surface coverage floor >=85% (scripts/coverage_gate.sh; needs the stack up)"
	@echo "make coverage-docker — like coverage, but every database it touches is a DISPOSABLE container"
	@echo "make test          — go test ./... (unit tier, no build tags)"
	@echo "make test-race     — go test -race ./... (unit tier with race detector)"
	@echo "make tagged-tier-compile — compile every discovered Aura integration/live/eval tier"
	@echo "make file-size     — enforce 600-LOC cap via scripts/check-file-size.sh"
	@echo "make capability-declaration — RBAC-02: capability names declared only in internal/identity/capabilities.go"
	@echo "make web-lint      — frontend static gate: oxlint --max-warnings=0 + tsc + prettier --check"
	@echo "make web-test      — vitest run --coverage (>=85% thresholds enforced in vitest.config.ts)"
	@echo "make web-mutation  — Stryker mutation run (break=70: fails below 70% killed)"
	@echo "make web-quality   — full frontend gate: web-lint + web-test + web-mutation"
	@echo "make py-lint       — ruff over the Python Aura runs (ruff.toml pins the version and the rules)"
	@echo "make evidence-contracts — self-test every candidate-bound release report parser"
	@echo "make agent-memory-eval-contract — deterministic evaluator; never claims a live MRS"
	@echo "make agent-memory-eval — blocking MRS over the already-running live memory stack"
	@echo "make sandbox-images — build the per-identity box + egress images the daemon needs"
	@echo "make installer-artifact — pack install.sh + its 37 payload files into one makeself .run"
	@echo "make payload-manifest — freeze scripts/payload_manifest.txt; run after touching a payload file"
	@echo "make critical-mutation — >=70% per critical Go boundary + frontend, no averaging"
	@echo "make observability-check — verify live Tempo/Prometheus readiness and Aura scrape"
	@echo "make observability-evidence — fixtures + runtime smoke + live Aura endpoints"
	@echo "make release-readiness — validate the eleven fresh reports for the current Git SHA"
	@echo "make db-up         — docker compose up -d postgres (waits healthy)"
	@echo "make db-migrate    — aura db migrate (role aura_migrate)"
	@echo "make db-status     — aura db status"
	@echo "make db-reset      — DESTRUCTIVE: drop+recreate schema aura (dev only, requires AURA_RESET_YES=1)"
	@echo "make memory-up     — docker compose up -d arcadedb arcadedb-mcp aura-llama-embed (waits healthy)"
	@echo "make musr-e2e      — ISO-02a: one command for the two-identity acceptance gate — disposable Postgres + Garage + ArcadeDB + embed sidecar, seed, tagged run, teardown"
	@echo "make arcadedb-integration — run the arcadedb_integration tier live, as CI does"
	@echo "make sandbox-image-contract — the box image honours pip (PEP 668) and agent-browser, offline"
	@echo "make extractor-matrix — every fixture format opens and the canary survives verbatim"
	@echo "make ingest-reconcile — add/modify/delete reconciliation + two-identity isolation"
	@echo "make restore-drill — three-plane DR drill with measured RPO/RTO"
	@echo "make load-chaos    — blocking Vegeta + Toxiproxy production gate"

# Bootstrap the quality toolchain into $GOPATH/bin. Every tool CI installs is pinned to the
# version in .github/workflows (ci.yml, skills.yml) for local/CI parity; the tools CI does
# not run track latest. lefthook is pinned too: from v2 its module path ends in /v2, so
# `lefthook@latest` stayed on 1.13.6 for a year. v2 needs encoding/json/v2, so it builds
# WITHOUT GOEXPERIMENT=nojsonv2, which the 1.x line required.
tools:
	go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
	go install honnef.co/go/tools/cmd/staticcheck@latest
	go install golang.org/x/vuln/cmd/govulncheck@v1.11.0
	go install github.com/mibk/dupl@latest
	go install gotest.tools/gotestsum@latest
	go install golang.org/x/tools/cmd/deadcode@v0.54.0
	go install golang.org/x/tools/cmd/goimports@latest
	go install github.com/avito-tech/go-mutesting/cmd/go-mutesting@v0.0.0-20261002081621-9ce5f731e321
	go install github.com/evilmartians/lefthook/v2@v2.3.3
	python3 -m pip install --user --quiet ruff==0.17.7 || python -m pip install --user --quiet ruff==0.17.7
	@echo "now run: lefthook install   (wires the git pre-commit/pre-push hooks)"

sqlc:
	sqlc generate

vet:
	go vet $(GO_PACKAGES)

lint:
	$(GOBIN)/golangci-lint run $(GO_PACKAGES)
	$(GOBIN)/golangci-lint run --build-tags "$$(bash scripts/go_build_tags.sh)" $(GO_PACKAGES)

py-lint:
	bash scripts/ruff.sh check .

deadcode:
	bash scripts/deadcode_gate.sh "$(GOBIN)/deadcode" -test $(GO_PACKAGES)
	go vet -C tools/deadexport .
	go test -C tools/deadexport -race -count=1 .
	go build -C tools/deadexport -o "$(GOBIN)/deadexport" .
	DEADCODE_BIN="$(GOBIN)/deadcode" DEADEXPORT_BIN="$(GOBIN)/deadexport" bash scripts/deadcode_production_gate_test.sh
	bash scripts/deadcode_production_gate.sh "$(GOBIN)/deadcode" "$(GOBIN)/deadexport"

vuln:
	$(GOBIN)/govulncheck $(GO_PACKAGES)

# Owned-surface coverage floor (CLAUDE.md >=85%). Integration tiers need the
# container stack + composed DSNs; bring them up with `make db-migrate memory-up`
# first (or run inside the CI knowledge job that already has the stack).
coverage:
	bash scripts/coverage_gate.sh

# Same owned-surface floor as `coverage`, but every database the destructive tiers
# touch is a DISPOSABLE container, never the live deployment. Needs the embed sidecar
# up (`make memory-up`) + creds in .env.
coverage-docker:
	bash scripts/coverage_docker.sh

# ISO-02a: one command, from a clean checkout, that brings up everything the
# two-identity acceptance gate needs — a disposable Postgres (never named `aura`,
# scripts/lib/disposable_stack.sh's exit-4 guard refuses that), Garage with its Admin
# API v2 on loopback, ArcadeDB and the embed sidecar — seeds Authula, runs both tagged
# tiers (cmd/aura's five-tag cross-deny E2E + cmd/arcadedb-mcp's MCP-boundary memory
# test), and tears down what IT started.
#
# Deliberately does NOT bring up arcadedb-mcp and never calls `make memory-up`: both
# start the WHOLE aura daemon via `depends_on: aura` (compose.yaml:695-699), racing this
# tier's own Postgres writes — the measured CI #1809 incident documented above
# memory-up-core. The MCP-boundary test this target runs builds its own in-process MCP
# server over the same tenant resolver precisely so it never needs the sidecar.
musr-e2e:
	bash scripts/musr_e2e.sh

# The BEHAVIOUR gate: does she still answer the question? Every other gate in this
# file measures the code — build, vet, lint, race, coverage, mutation — and none of
# them can see a turn that answers wrong, loops, or reaches for the open internet to
# find something in the operator's own spreadsheet. All three happened on
# 2026-08-03 and were found by hand, one at a time.
#
# NOT in CI, and deliberately: every case is a real turn against a real model and
# costs money. Run it before shipping anything that touches the prompt, the tool
# manifest, the registry or memory retrieval. Needs the stack up and the identity
# that owns the document library:
#
#   AURA_EVAL_IDENTITY=<uuid> make agent-eval
agent-eval:
	@test -n "$(AURA_EVAL_IDENTITY)" || { echo "AURA_EVAL_IDENTITY=<uuid> is required (see the Makefile comment)"; exit 1; }
	go test -tags agent_eval -count=1 -v -timeout 30m ./internal/agenteval/

# Pre-push gate that needs NO containers — fast feedback before a push.
quality: deadcode vet file-size capability-declaration embedding-model-contract llm-model-contract decide-model-contract vision-model-contract lint test-race vuln
	go build $(GO_PACKAGES)
	@echo "ok: quality gate passed (deadcode vet build file-size capability-declaration embedding-model-contract llm-model-contract decide-model-contract vision-model-contract lint test-race vuln)"

# Full gate including the container-backed coverage floor.
quality-full: quality coverage
	@echo "ok: quality-full passed (quality + coverage >=85%)"

test:
	go test -count=1 $(GO_PACKAGES)

test-race:
	go test -race -count=1 $(GO_PACKAGES)

tagged-tier-compile:
	bash scripts/tagged_tier_compile_test.sh
	bash scripts/tagged_tier_compile.sh

file-size:
	bash scripts/check-file-size.sh

# RBAC-02: every capability_grants name is declared exactly once, in
# internal/identity/capabilities.go, and nowhere else.
capability-declaration:
	bash scripts/check_capability_declaration.sh

embedding-model-contract:
	bash scripts/fetch_embedding_model_test.sh

# The same contract for the answering model. It had a test from the day it was written
# and no target and no CI job to run it, so for two weeks the pins it guards were only
# ever checked by whoever remembered the script existed.
llm-model-contract:
	bash scripts/fetch_llm_model_test.sh

# The optional local decision model (d1-3B) and its LICENSE: the same pin-and-refuse contract.
decide-model-contract:
	bash scripts/fetch_decide_model_test.sh

# The vision model web-e2e serves as native-media-live's local primary: the same pin-and-refuse contract.
vision-model-contract:
	bash scripts/fetch_vision_model_test.sh

# ↓↓ Frontend (web/) industrial gates — mirror the CI web-* jobs. Assume
# web/node_modules is present (run `npm ci` in web/ first). ↓↓
web-lint:
	cd web && npm run lint && npm run typecheck && npm run format:check

web-test:
	cd web && npm run test

web-mutation:
	cd web && npm run mutation

# Full frontend gate: static checks + unit/coverage + mutation. Mirrors the CI
# web-lint + web-test + web-mutation jobs (the heavy tiers stay out of the git
# pre-push hook, which runs only the fast web-lint trio via lefthook).
web-quality: web-lint web-test web-mutation
	@echo "ok: web-quality passed (lint typecheck format test coverage mutation)"

# Every scripts/*_test.py by discovery, so a new one cannot be left out of a list (two
# were, until 2026-11-25).
evidence-contracts:
	PYTHONPATH=scripts python3 -m unittest discover -s scripts -t scripts -p '*_test.py'
	bash scripts/go_test_ledger_test.sh
	bash scripts/coverage_profile_gate_test.sh
	bash scripts/coverage_gate_test.sh
	bash scripts/docker_coverage_gate_test.sh
	bash scripts/restore_drill_name_test.sh
	bash scripts/mirror_whisper_server_test.sh
	bash scripts/tempo_blocks_repair_test.sh
	bash scripts/web_filter_backstop_test.sh

agent-memory-eval-contract:
	PYTHONPATH=scripts python3 -m unittest scripts/agent_memory_eval_test.py
	PYTHONPATH=scripts python3 scripts/agent_memory_eval.py --tier deterministic

agent-memory-eval:
	PYTHONPATH=scripts python3 -m unittest scripts/agent_memory_eval_test.py
	PYTHONPATH=scripts python3 scripts/agent_memory_eval.py --tier all

# The running-Aura conversation scores the model's own answers over an authenticated
# /agent/run, so it needs a provider key, Tempo and an enrolled operator that GitHub CI
# does not have. Run this on the stack that does; `agent-memory-eval` above leaves the
# tier NOT_EVALUATED rather than assuming it passed.
agent-memory-eval-running-aura: export AURA_E2E_RUNNING_AURA = 1
agent-memory-eval-running-aura: agent-memory-eval

critical-mutation:
	PYTHONPATH=scripts python3 -m unittest scripts/critical_mutation_gate_test.py scripts/critical_mutation_gate_modes_test.py scripts/go_mutation_cache_test.py scripts/mutation_workflow_test.py
	PYTHONPATH=scripts python3 scripts/critical_mutation_gate.py

observability-check:
	bash scripts/observability_sidecar_check.sh

observability-evidence:
	PYTHONPATH=scripts python3 -m unittest scripts/observability_evidence_test.py
	PYTHONPATH=scripts python3 scripts/observability_evidence.py

release-readiness:
	PYTHONPATH=scripts python3 scripts/release_readiness_gate.py \
		--evidence-dir artifacts/production-readiness \
		--candidate "$$(git rev-parse HEAD)" \
		--output artifacts/production-readiness/release-readiness-report.json

db-up:
	docker compose up -d postgres
	@echo "Waiting for postgres healthy..."
	@until docker compose ps --format json postgres | grep -q '"Health":"healthy"'; do sleep 1; done
	@echo "ok"

db-migrate: db-up
	go run ./cmd/aura db migrate

db-status:
	go run ./cmd/aura db status

db-reset:
	@[ "$$AURA_RESET_YES" = "1" ] || { echo "refusing — set AURA_RESET_YES=1 to confirm destructive reset"; exit 1; }
	go run ./cmd/aura db reset --yes

define wait_compose_healthy
	@echo "Waiting for $(1) healthy..."
	@deadline=$$(($$(date +%s) + $${AURA_COMPOSE_HEALTH_TIMEOUT_SEC:-900})); \
	while true; do \
		container=$$(docker compose ps -q "$(1)" 2>/dev/null || true); \
		if [ -n "$$container" ]; then \
			status=$$(docker inspect -f '{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}' "$$container" 2>/dev/null || echo starting); \
		else \
			status=starting; \
		fi; \
		echo "$(1) health: $$status"; \
		[ "$$status" = "healthy" ] && break; \
		if [ $$(date +%s) -ge $$deadline ]; then \
			echo "$(1) did not become healthy" >&2; \
			docker compose ps "$(1)" || true; \
			docker compose logs --tail=120 "$(1)" || true; \
			exit 1; \
		fi; \
		sleep 5; \
	done
endef

# ↓↓ live stack: graph substrate (ArcadeDB + its MCP) + embed sidecar ↓↓
#
# ArcadeDB needs no migration job for the MEMORY schema — Entity/FACT are idempotent DDL applied at
# connect — so this target only brings the services up healthy. A tagged tier that
# wants the whole live stack asks for `db-migrate memory-up`.
memory-up: memory-up-core
	docker compose up -d arcadedb-mcp
	$(call wait_compose_healthy,arcadedb-mcp)
	@echo "ok"

# The graph substrate WITHOUT the MCP sidecar, and therefore without the daemon.
#
# arcadedb-mcp declares `depends_on: aura` (it verifies MCP tokens against that daemon's
# JWKS), so `compose up -d arcadedb-mcp` starts the WHOLE aura daemon — scheduler included
# — against the same Postgres a tagged tier is writing to. That is a second writer nobody
# asked for:
# the notification sweep has no backoff (`status='failed' AND attempts < $$1`), so the
# daemon and a test can race for the same row. Measured 2026-09-06 on CI #1809, where the
# coverage job — whose own name promises only "Postgres + ArcadeDB + embed sidecar" —
# started the daemon at 16:56:59 and the gate at 16:57:05, and internal/cron's bounded-retry
# test saw one delivery fewer than it performed sweeps. The same job was green on the
# previous commit, which is what a race looks like.
#
# A tier that genuinely needs the memory MCP (arcadedb_integration) still asks for
# `memory-up`. One that does not asks for this and gets no daemon.
memory-up-core:
	docker compose up -d arcadedb aura-llama-embed
	$(call wait_compose_healthy,arcadedb)
	$(call wait_compose_healthy,aura-llama-embed)
	@echo "ok"

# The per-identity box and its egress sidecar. They are NOT compose services --
# the daemon builds one box per identity through usersandbox -- so nothing in
# `docker compose up` ever produces them, and until 2026-08-31 the ONLY build of
# aura-sandbox in the repo lived in scripts/production_load_chaos.py. The gap is
# not cosmetic: ensureImage cannot find the image, Resolve fails, Route denies,
# and every box-capable tool (shell_exec, read_file, write_file, patch,
# search_files, send_file, document_open) denies with it while the sandbox
# readiness probe holds the daemon unhealthy.
#
# An appliance never runs this -- it pulls the published edge tags that
# scripts/install.sh pins. This target is for a developer working from the repo,
# where the default image names are the bare local ones.
sandbox-images:
	docker build -f docker/aura-sandbox/Dockerfile -t $${AURA_SANDBOX_IMAGE:-aura-sandbox:latest} .
	docker build -f docker/aura-egress/Dockerfile -t $${AURA_SANDBOX_EGRESS_IMAGE:-aura-egress:latest} .
	@echo "ok"

# The box image's runtime contract: pip despite PEP 668, and agent-browser behind Aura's
# per-identity key. Every assertion is offline.
sandbox-image-contract: sandbox-images
	bash scripts/sandbox_image_contract_test.sh

# Packs install.sh and the 37 files it installs into one self-extracting archive, so an
# appliance install fetches nothing from a moving git ref. Needs makeself (WSL/Linux only;
# apt-get install -y makeself).
installer-artifact:
	bash scripts/build_installer.sh dist/install-appliance.run

# Refreshes the hash inventory that scripts/payload_manifest_gate.sh checks. Run this after
# touching any of the 37 payload files and commit the result -- the gate fails closed
# otherwise. Refuses if a payload file is dirty in git (freezing uncommitted bytes into the
# manifest would make CI red for a reason nobody could explain later).
payload-manifest:
	bash scripts/payload_manifest_gate.sh --write

# Compatibility name for operators' muscle memory. The MRS evaluator is the
# single current memory gate and fails closed on missing, skipped, coverage or
# latency evidence.
arcadedb-integration: db-migrate memory-up
	$(MAKE) agent-memory-eval

# The ingestion sidecar's own suite. It runs INSIDE aura-ingest:local because half of it
# is about that image's contents -- iscc-tika, LibreOffice, poppler -- and a host venv
# would test a toolchain nobody deploys. Three mounts and the env are not optional and each
# one has burned an hour: without /fx, 25 of the extraction tests fail on missing
# fixtures; without /eval, the workbook tests (test_header_pairs.py, test_row_passages.py)
# fail at setup; without ARCADEDB_PASSWORD, test_arcade_integration.py reads os.environ at
# import and fails COLLECTION for the whole suite, which is a red that looks like a broken
# product. pytest is installed at run time rather than baked in: a test dependency has no
# business in the image that ships to production.
ingest-image:
	docker build -f docker/aura-ingest/Dockerfile -t aura-ingest:local .

# memory-up-core, not memory-up: the suite reaches ArcadeDB as root and makes disposable
# databases, so it needs no MCP, and arcadedb-mcp would start the aura daemon, whose image
# compiles the five Craft apps from source. On 2026-10-21 that cut the CI job off at its
# 25-minute cap in the third Rust build, before a single test ran.
#
# With AURA_TEST_LEDGER_DIR set, pytest writes there the node ids it collects and its JUnit report
# (docs/superpowers/specs/2026-11-25-test-ledger-design.md §4.2); the container runs as root.
# docker run -v reads a relative source as a named volume, so the host path is made absolute.
#
# db-migrate: test_change_rows_integration.py reads aura.object_changes as aura_app, the role
# the ingest reads it with, so the compose Postgres is migrated first, as the
# ingest-reconcile-e2e job does. The test makes two identities of its own and deletes them.
INGEST_TEST_LEDGER = $(if $(AURA_TEST_LEDGER_DIR),-v "$(abspath $(AURA_TEST_LEDGER_DIR)):/ledger" -e LEDGER=/ledger)
ingest-test: db-migrate memory-up-core ingest-image
	@# @-silenced: make echoes the recipe line and ARCADEDB_PASSWORD and POSTGRES_PASSWORD sit on it.
	@# The image ships without pip (docker/aura-ingest/Dockerfile); ensurepip puts the bundled
	@# one back in this throwaway container, for pytest only.
	@$(if $(AURA_TEST_LEDGER_DIR),mkdir -p "$(AURA_TEST_LEDGER_DIR)")
	@docker run --rm --network aura_default --entrypoint sh $(INGEST_TEST_LEDGER) \
	  -v "$(CURDIR)/services/ingest:/app/ingest:ro" \
	  -v "$(CURDIR)/scripts/fixtures/document_pipeline_e2e:/fx:ro" \
	  -v "$(CURDIR)/scripts/fixtures/document_retrieval_eval:/eval:ro" \
	  -e ARCADEDB_PASSWORD="$(ARCADEDB_PASSWORD)" \
	  -e AURA_DB_URL="postgres://aura_app:$(POSTGRES_PASSWORD)@postgres:5432/$(or $(POSTGRES_DB),aura)?sslmode=disable" \
	  -e CI="$(CI)" \
	  -e ARCADE_HTTP=http://arcadedb:2480 \
	  -e ARCADE_BOLT=bolt://arcadedb:7687 \
	  -e AURA_EMBED_BASE_URL=http://aura-llama-embed:8081 \
	  -e AURA_EMBED_TOKENIZER_URL=http://aura-llama-embed:8081 \
	  -e AURA_EMBED_SPACE=es1-ingest-test \
	  -e AURA_INGEST_IDENTITY_ID=00000000-0000-0000-0000-000000000001 \
	  -e AURA_INGEST_S3_BUCKET=aura-ingest-test \
	  -e AURA_INGEST_S3_ACCESS_KEY_ID=test \
	  -e AURA_INGEST_S3_SECRET_ACCESS_KEY=test \
	  aura-ingest:local -c 'python -m ensurepip >/dev/null && python -m pip install --quiet pytest && cd /app && \
	    if [ -n "$${LEDGER:-}" ]; then python -m pytest ingest/tests --collect-only -q >"$$LEDGER/pytest-ingest.collected" && set -- "--junitxml=$$LEDGER/pytest-ingest.xml"; fi && \
	    python -m pytest ingest/tests -q "$$@"'

# The extractor's format matrix: every fixture format opens, and the canary sentence
# survives verbatim and un-reflowed. Needs the image and the fixtures, nothing else --
# no stack, no network, no credentials.
extractor-matrix: ingest-image
	bash scripts/extractor_matrix_test.sh

# The reconciliation half of the document release gate: add, rerun-unchanged, modify,
# delete, the live second cycle and two-identity isolation. Stops before the phases that
# need a real LLM key, which is what makes it runnable in CI. The operator's full gate is
# the same script with no scope set.
ingest-reconcile:
	AURA_INGEST_E2E_SCOPE=reconcile bash scripts/ingest_reconcile_e2e.sh

restore-drill: db-migrate memory-up
	bash scripts/garage_bootstrap.sh
	bash scripts/restore_drill.sh

load-chaos: db-migrate memory-up
	bash scripts/garage_bootstrap.sh
	python3 scripts/production_load_chaos.py --race
