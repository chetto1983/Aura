package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestProductionContainerArtifactsMatchFatImageContract(t *testing.T) {
	root := repoRootForTest(t)
	if _, err := os.Stat(filepath.Join(root, "Dockerfile")); !os.IsNotExist(err) {
		t.Fatalf("repo-root Dockerfile should stay absent after the packaging box-model split, stat err=%v", err)
	}
	dockerfile := readProjectFile(t, root, "docker/aura/Dockerfile")
	compose := readProjectFile(t, root, "compose.yaml")
	installer := readProjectFile(t, root, "scripts/install.sh") + "\n" + readProjectFile(t, root, "scripts/install_env.sh")
	caddyfile := readProjectFile(t, root, "caddy/Caddyfile")
	dockerignore := readProjectFile(t, root, ".dockerignore")
	garageBootstrap := readProjectFile(t, root, "scripts/garage_bootstrap.sh")

	for _, want := range []string{
		"FROM golang:",
		"FROM debian:bookworm-slim",
		// The garage version is TestGarageBootstrapCLIMatchesTheServerPin's: a literal here
		// turned every correct Dependabot bump red.
		"FROM dxflrs/garage:",
		" AS garagebin",
		"postgresql-client-18",
		// uv/uvx stay in the image — the agent reaches them from shell_exec — but nothing
		// warms a package for a recipe here any more (asserted below).
		"COPY --from=uv /uv /uvx /usr/local/bin/",
		"ENV AURA_IN_CONTAINER=1",
		"COPY --from=garagebin /garage /usr/local/bin/garage",
		"aura-garage-bootstrap.sh",
		"COPY docker/aura/aura-tempo-blocks-repair.sh /usr/local/bin/aura-tempo-blocks-repair.sh",
		"ENTRYPOINT [\"aura\"]",
		"CMD [\"serve\"]",
	} {
		if !strings.Contains(dockerfile, want) {
			t.Fatalf("docker/aura/Dockerfile missing %q:\n%s", want, dockerfile)
		}
	}
	// uv is a named FROM stage because Dependabot parses FROM lines only, never a COPY --from
	// image. The daemon and the box run one uv, or shell work differs between them.
	uvStage := regexp.MustCompile(`(?m)^FROM (ghcr\.io/astral-sh/uv:\S+@sha256:[0-9a-f]{64}) AS uv$`)
	uvDaemon := uvStage.FindStringSubmatch(dockerfile)
	box := readProjectFile(t, root, "docker/aura-sandbox/Dockerfile")
	uvBox := uvStage.FindStringSubmatch(box)
	if uvDaemon == nil || uvBox == nil || uvDaemon[1] != uvBox[1] || !strings.Contains(box, "COPY --from=uv /uv /uvx /usr/local/bin/") {
		t.Fatalf("want one digest-pinned `FROM ghcr.io/astral-sh/uv:<tag>@sha256:<digest> AS uv` stage, copied with COPY --from=uv, in both docker/aura and docker/aura-sandbox: got %v and %v", uvDaemon, uvBox)
	}
	for _, want := range []string{
		"aura:",
		"dockerfile: docker/aura/Dockerfile",
		"AURA_LLM_STREAM_IDLE_TIMEOUT_SEC: ${AURA_LLM_STREAM_IDLE_TIMEOUT_SEC:-}",
		"AURA_LLM_TOTAL_TIMEOUT_SEC: ${AURA_LLM_TOTAL_TIMEOUT_SEC:-}",
		"AURA_CONTEXT_PREVIEW_CAP_BYTES: ${AURA_CONTEXT_PREVIEW_CAP_BYTES:-30000}",
		"AURA_SHOW_REASONING: ${AURA_SHOW_REASONING:-true}",
		"AURA_COMPLETION_GATE: ${AURA_COMPLETION_GATE:-true}",
		"SEARXNG_URL: http://searxng:8080/search",
		"AURA_WEB_FETCH_MAX_BODY_BYTES: ${AURA_WEB_FETCH_MAX_BODY_BYTES:-5000000}",
		"AURA_WEB_FETCH_TIMEOUT_SEC: ${AURA_WEB_FETCH_TIMEOUT_SEC:-10}",
		"AURA_SCHEDULER_TZ: ${AURA_SCHEDULER_TZ:-Europe/Rome}",
		"AURA_SKILL_BODY_CAP_BYTES: ${AURA_SKILL_BODY_CAP_BYTES:-32768}",
		"AURA_OBJECTSTORE_BACKEND: ${AURA_OBJECTSTORE_BACKEND:-garage}",
		"AURA_OBJECTSTORE_ENDPOINT: ${AURA_OBJECTSTORE_ENDPOINT:-http://garage:3900}",
		"AURA_OBJECTSTORE_PUBLIC_ENDPOINT: ${AURA_OBJECTSTORE_PUBLIC_ENDPOINT:-http://127.0.0.1:3900}",
		"AURA_OBJECTSTORE_REGION: ${AURA_OBJECTSTORE_REGION:-garage}",
		"AURA_OBJECTSTORE_BUCKET: ${AURA_OBJECTSTORE_BUCKET:-aura-assets}",
		"AURA_OBJECTSTORE_ACCESS_KEY: ${AURA_OBJECTSTORE_ACCESS_KEY:?AURA_OBJECTSTORE_ACCESS_KEY required in .env}",
		"AURA_OBJECTSTORE_SECRET_KEY: ${AURA_OBJECTSTORE_SECRET_KEY:?AURA_OBJECTSTORE_SECRET_KEY required in .env}",
		"AURA_OBJECTSTORE_PATH_STYLE: ${AURA_OBJECTSTORE_PATH_STYLE:-true}",
		"garage-bootstrap:",
		"service_completed_successfully",
		"entrypoint: [\"sh\", \"-lc\", \"aura-garage-bootstrap.sh && aura objectstore bootstrap\"]",
		"AURA_GARAGE_KEY_NAME: ${AURA_GARAGE_KEY_NAME:-aura-assets-local}",
		"AURA_GARAGE_ZONE: ${AURA_GARAGE_ZONE:-dc1}",
		"AURA_GARAGE_CAPACITY: ${AURA_GARAGE_CAPACITY:-1G}",
		"GARAGE_RPC_SECRET: ${GARAGE_RPC_SECRET:?GARAGE_RPC_SECRET required in .env}",
		"AURA_TELEGRAM_STATUS_THROTTLE_MS: ${AURA_TELEGRAM_STATUS_THROTTLE_MS:-1500}",
		"AURA_TELEGRAM_CONTENT_THROTTLE_MS: ${AURA_TELEGRAM_CONTENT_THROTTLE_MS:-500}",
		"AURA_TELEGRAM_CHAT_RATE_LIMIT_MS: ${AURA_TELEGRAM_CHAT_RATE_LIMIT_MS:-1000}",
		"MULTIMODAL_BASE_URL: http://aura-ocr-vl:8082/v1",
		"STT_BASE_URL: http://aura-stt:9000/v1",
		"TTS_BASE_URL: http://aura-tts:8880/v1",
		"AURA_AGUI_BIND: 0.0.0.0:9080",
		"AURA_SETUP_BIND: 0.0.0.0:9081",
		"AURA_SETUP_TOKEN: ${AURA_ACCESS_TOKEN:?AURA_ACCESS_TOKEN required in .env}",
		"AURA_AUTHULA_DATABASE_URL: ${AURA_AUTHULA_DATABASE_URL:-}",
		"AURA_AUTHULA_SECRET: ${AURA_AUTHULA_SECRET:?AURA_AUTHULA_SECRET required in .env}",
		"AURA_AUTHULA_RATE_LIMIT_MAX: ${AURA_AUTHULA_RATE_LIMIT_MAX:-30}",
		"AURA_AUTHULA_OPERATOR_IDENTITY: ${AURA_AUTHULA_OPERATOR_IDENTITY:-}",
		"image: ghcr.io/ggml-org/llama.cpp:server-cuda-v",
		"AURA_EMBED_NGL:-99",
		"LLAMA_ARG_HOST: 0.0.0.0",
		"aura-migrate:",
		"service_completed_successfully",
		"entrypoint: [\"sh\", \"-lc\", \"aura db migrate\"]",
		"command: []",
		"POSTGRES_PASSWORD: ${POSTGRES_PASSWORD:?POSTGRES_PASSWORD required in .env}",
		"aura-home:/var/lib/aura",
		"127.0.0.1:${AURA_SETUP_PORT:-9081}:9081",
		"whatsapp:",
		// A release pin, like the PIM's (TestTheWhatsAppImageIsPinnedEverywhere checks its shape).
		"${AURA_WHATSAPP_MCP_DEV_IMAGE:-ghcr.io/chetto1983/whatsapp-mcp:",
		"pull_policy: ${AURA_WHATSAPP_MCP_PULL_POLICY:-missing}",
		"MCP_OAUTH_TRUSTED_ISSUERS: ${AURA_WHATSAPP_MCP_TRUSTED_ISSUERS:-}",
		"127.0.0.1:${AURA_WHATSAPP_MCP_PORT:-8092}:8080",
		"127.0.0.1:${AURA_WHATSAPP_BRIDGE_PORT:-8094}:8081",
		"aura-whatsapp-session:/app/whatsapp-bridge/store",
		"WHATSAPP_BRIDGE_TOKEN: ${AURA_ACCESS_TOKEN:?AURA_ACCESS_TOKEN required in .env}",
		"MCP_OAUTH_RESOURCE: ${AURA_WHATSAPP_MCP_OAUTH_RESOURCE:-http://127.0.0.1:8092/mcp,http://127.0.0.1:8092/mcp/,http://whatsapp:8080/mcp/,http://whatsapp:8080/mcp}",
		"caddy:",
		"0.0.0.0:${AURA_HTTPS_PORT:-443}:443",
		"caddy-data:/data",
		"AURA_BACKUP_DIR: /backups",
		"${AURA_BACKUP_DIR:-./backups}:/backups",
		"mem_limit:",
		"cpus:",
		"healthcheck:",
		"curl -fsS --max-time 3 http://127.0.0.1:9080/healthz >/dev/null",
		"garage:",
		"image: ${AURA_GARAGE_IMAGE:-dxflrs/garage:",
		"GARAGE_RPC_SECRET: ${GARAGE_RPC_SECRET:?GARAGE_RPC_SECRET required in .env}",
		"CALENDAR_MCP_OAuth__Resource: ${AURA_PIM_MCP_OAUTH_RESOURCE:-http://127.0.0.1:8093,http://127.0.0.1:8093/,http://aura-pim-mcp:8080/,http://aura-pim-mcp:8080}",
		"${AURA_PIM_MCP_DEV_IMAGE:-ghcr.io/chetto1983/aura-pim-mcp:",
		"pull_policy: ${AURA_PIM_MCP_PULL_POLICY:-missing}",
		"CALENDAR_MCP_OAuth__TrustedIssuers: ${AURA_PIM_MCP_TRUSTED_ISSUERS:-}",
		"SEARXNG_SECRET: ${SEARXNG_SECRET:?SEARXNG_SECRET required in .env}",
		"/etc/searxng/settings.template.yml",
		"/etc/searxng/limiter.toml",
		"__AURA_SEARXNG_SECRET__",
		"127.0.0.1:${AURA_GARAGE_PORT:-3900}:3900",
		// Parameterised, exactly like AURA_ARCADEDB_MCP_IMAGE below: the DEFAULT is still
		// docker/garage/garage.toml, so the shipped posture is unchanged, but a host with no
		// IPv6 stack can select docker/garage/garage.ipv4.toml instead of editing the
		// production config in place. The contract is therefore the env-override pattern with
		// the production file as its fallback — asserting the bare literal would forbid the
		// escape hatch rather than protect anything.
		"${AURA_GARAGE_CONFIG:-./docker/garage/garage.toml}:/etc/garage.toml:ro",
		"garage-data:",
		// The STT image declares VOLUME /var/lib/whisper. Left unnamed, aura.service's
		// `compose down` orphaned it on every stop and the next start downloaded the 1.6 GB
		// model into a fresh one (measured on the lab VM, 2026-09-30).
		"aura-stt-models:/var/lib/whisper",
		// Tempo starts only after the blocks a power loss left unreadable are gone.
		"entrypoint: [\"aura-tempo-blocks-repair.sh\"]",
		"      tempo-blocks-repair:\n        condition: service_completed_successfully",
		"driver: nvidia",
		"capabilities: [gpu]",
		"start_period: 300s",
		// The graph plane: ArcadeDB plus the arcadedb-mcp sidecar in front of it. That
		// sidecar is a HARD boot dependency — it is mounted into the agent loop at
		// startup and the in-process mount has no boot-retry — so both the healthcheck
		// and the `aura` gate on it are part of the image contract, not incidental
		// wiring.
		// The ArcadeDB pin's shape is TestComposePinsDependabotCanMove's.
		"arcadedb:",
		"aura-arcadedb:/home/arcadedb/databases",
		"arcadedb-mcp:",
		// Built from THIS tree, not pulled from a registry. The sidecar is Aura's own
		// code (cmd/arcadedb-mcp), so a published digest pin meant every change to it
		// shipped only after a registry round trip, and a local build silently ran
		// against a stale published image. The contract is therefore the build stanza
		// plus an overridable tag, and pull_policy: never so a bare `up` cannot
		// resurrect a registry image over the one just built.
		"dockerfile: docker/arcadedb-mcp/Dockerfile",
		"image: ${AURA_ARCADEDB_MCP_IMAGE:-aura-arcadedb-mcp:latest}",
		"pull_policy: ${AURA_ARCADEDB_MCP_PULL_POLICY:-never}",
		// Canonical loopback FIRST (clients read it as the address), container name
		// second so the in-container first-party grant still validates.
		"MCP_OAUTH_RESOURCE: ${AURA_ARCADEDB_MCP_OAUTH_RESOURCE:-http://127.0.0.1:8096/mcp,http://127.0.0.1:8096/mcp/,http://aura-arcadedb-mcp:8096/mcp/,http://aura-arcadedb-mcp:8096/mcp}",
		"127.0.0.1:${AURA_ARCADEDB_MCP_PORT:-8096}:8096",
		`test: ["CMD", "wget", "--spider", "-q", "-T", "3", "http://127.0.0.1:8096/health"]`,
	} {
		if !strings.Contains(compose, want) {
			t.Fatalf("compose.yaml missing %q", want)
		}
	}
	// The OpenRouter credentials, the route and the Telegram token are cockpit settings: an
	// admin sets them in the first-run setup and they live in aura.settings (management-key
	// design). A line here would let .env carry a second copy that diverges in silence from
	// the one in force, so no service is handed them.
	for _, name := range []string{
		"OPENROUTER_API_KEY", "AURA_OPENROUTER_MANAGEMENT_KEY", "AURA_LLM_PROVIDER",
		"AURA_LLM_MODEL", "AURA_LLM_BASE_URL", "TELEGRAM_BOT_TOKEN",
	} {
		if regexp.MustCompile(`(?m)^\s+` + name + `:`).MatchString(compose) {
			t.Errorf("compose.yaml still hands %s to a service", name)
		}
	}
	for _, knob := range []string{"AURA_MODEL_CONTEXT_WINDOW", "AURA_MODEL_MAX_OUTPUT_TOKENS"} {
		if !strings.Contains(compose, knob+": ${"+knob+":-}") {
			t.Fatalf("compose.yaml must leave %s unset so model discovery remains reachable", knob)
		}
		if regexp.MustCompile(`\$\{` + knob + `:-[^}]+\}`).MatchString(compose) {
			t.Fatalf("compose.yaml manufactured an explicit %s override", knob)
		}
	}
	// The embedding sidecar loads a LOCAL gguf with -m instead of fetching one with
	// --hf-repo: it has no egress, so a first boot that had to reach HuggingFace
	// restart-looped on "Could not establish connection" and took the whole memory path
	// down with it. Which model embeds is the release's decision, carried by the payload,
	// so compose names the path itself and the installer fetches the model to exactly that
	// path; an .env override froze each appliance on the model it was installed with.
	embedModel := firstModelPath.FindStringSubmatch(compose)
	if embedModel == nil {
		t.Fatalf("compose.yaml's aura-llama-embed does not load a literal local gguf with -m")
	}
	if !strings.Contains(installer, `EMBED_MODEL_PATH="`+embedModel[1]+`"`) {
		t.Fatalf("scripts/install_env.sh fetches the embedding model somewhere other than compose's -m %s", embedModel[1])
	}
	if strings.Count(compose, "0.0.0.0:${AURA_HTTPS_PORT:-443}:443") != 1 {
		t.Fatalf("compose.yaml should publish only caddy on non-loopback 443")
	}
	for _, retired := range []string{
		"aura-runs:",
		"aura-skills:",
		"aura-exported-skills:",
		"AURA_LLM_REASONING_LEARNING",
	} {
		if strings.Contains(compose, retired) {
			t.Fatalf("compose.yaml still contains retired hardening knob %q", retired)
		}
	}
	for _, want := range []string{
		// AC11: a `:443` catch-all + on-demand internal cert so LAN clients reach the
		// cockpit by IP/hostname (a `localhost:443` site only served the localhost SNI
		// and failed the handshake for any other name).
		":443 {",
		"tls internal",
		"on_demand",
		// Auth moved INTO the aura binary (RequireAuth/Authula, a7beba60): Caddy fronts the
		// full multi-user cockpit on 9080 with NO proxy-level token gate — the catch-all
		// reverse-proxies everything else straight to 9080 so an end user reaches /login.
		"reverse_proxy aura:9080",
		// Presigned object-store requests → garage, for every aura-<identity> bucket
		// (caddy_objectstore_route_test.go pins which paths the matcher takes).
		"handle @objectstore {",
		"reverse_proxy garage:3900",
		// First-run operator setup wizard (the 9081 server self-gates with AURA_SETUP_TOKEN).
		"handle /setup",
		"reverse_proxy aura:9081",
	} {
		if !strings.Contains(caddyfile, want) {
			t.Fatalf("caddy/Caddyfile missing %q:\n%s", want, caddyfile)
		}
	}
	// The proxy-level token gate was retired when auth moved into the binary (a7beba60).
	// None of the old token-matcher primitives may reappear — that would re-expose the
	// pre-Authula posture where the cockpit SPA and login page were never reachable. The mail
	// client's forward_auth asks Aura who is signed in and guards only Gofer, so it is set aside.
	for _, retired := range []string{"forward_auth", "@authed", "X-Aura-Token", "respond 401", "AURA_ACCESS_TOKEN"} {
		if strings.Contains(withoutMailClientBlock(caddyfile), retired) {
			t.Fatalf("caddy/Caddyfile should not contain retired proxy-token primitive %q:\n%s", retired, caddyfile)
		}
	}
	// The Google PIM callback reaches Aura, which forwards it to the sidecar from every origin
	// the cockpit is served on; a Caddy shortcut straight to the sidecar would bypass that.
	if strings.Contains(caddyfile, "aura-pim-mcp") {
		t.Fatalf("caddy/Caddyfile routes to the PIM sidecar directly; the Google callback belongs to Aura:\n%s", caddyfile)
	}
	if strings.Contains(compose, "AURA_PIM_EXTERNAL_BASE_URL") {
		t.Fatalf("compose.yaml still sets AURA_PIM_EXTERNAL_BASE_URL; Aura sends the cockpit origin as returnBase")
	}
	// gVisor was retired on 2026-10-11 (prd.md §12): the aura container runs on the daemon's
	// default runc, so its service names no runtime at all.
	for _, retired := range []string{"cap_drop", "read_only", "runtime:"} {
		if strings.Contains(composeServiceBlock(t, compose, "aura"), retired) {
			t.Fatalf("aura service should not contain %q", retired)
		}
	}

	// Nothing in the image may warm a uv cache for a recipe to consume at runtime. compose
	// mounts a named volume over /root/.cache/uv for the installers that run in the aura
	// container, and a named volume is seeded ONCE at creation and never refreshed — so a
	// warm-up here is invisible to every image built after that volume existed. The calculator recipe was
	// built on exactly that assumption and is retired; this keeps the shape out.
	// Only the image side is checkable as text here; the recipe side is asserted against the
	// real catalog data in manager.TestNoRecipeDependsOnABuildTimeUVCache, which a comment
	// mentioning UV_OFFLINE cannot trip.
	if strings.Contains(dockerfile, "RUN uvx ") {
		t.Fatalf("docker/aura/Dockerfile warms a uvx package: the /root/.cache/uv volume shadows it at runtime")
	}

	for _, want := range []string{
		"**\n",
		"!cmd/aura/**",
		"!cmd/arcadedb-mcp/**",
		"!internal/**",
		"!web/**",
		"!docker/aura/**",
		"!docker/arcadedb-mcp/**",
	} {
		if !strings.Contains(dockerignore, want) {
			t.Fatalf(".dockerignore missing %q:\n%s", want, dockerignore)
		}
	}
	for _, want := range []string{
		"garage bucket allow --read --write --owner",
		"required_env_value AURA_OBJECTSTORE_ACCESS_KEY",
		"required_env_value AURA_OBJECTSTORE_SECRET_KEY",
		"AURA_OBJECTSTORE_ENDPOINT=http://garage:3900",
		"aura objectstore bootstrap",
	} {
		if !strings.Contains(garageBootstrap, want) {
			t.Fatalf("scripts/garage_bootstrap.sh missing %q:\n%s", want, garageBootstrap)
		}
	}
	for _, retired := range []string{
		"GK000000000000000000000000",
		"0000000000000000000000000000000000000000000000000000000000000000",
		"aura-searxng-internal-only-change-via-SEARXNG_SECRET",
	} {
		if strings.Contains(compose+garageBootstrap, retired) {
			t.Fatalf("container artifacts still contain retired dummy secret %q", retired)
		}
	}
}

// REGRESSION GUARD — the banned names below must stay spelled out. Nothing spawns
// mcp-neo4j-cypher any more and no recipe in manager.BuiltInCatalog names the package,
// so the Python MCP runtime must stay OUT of both images and out of CI. Asserting the
// absence is what keeps a dependency nothing can reach from drifting back in.
func TestRetiredMCPPythonRuntimeStaysOutAndCoverageIsReproducible(t *testing.T) {
	root := repoRootForTest(t)
	for _, rel := range []string{
		"docker/aura/Dockerfile",
		"docker/aura-sandbox/Dockerfile",
		".github/workflows/ci.yml",
	} {
		contents := readProjectFile(t, root, rel)
		for _, banned := range []string{"pip install", "pipx install", "pipx inject"} {
			for line := range strings.SplitSeq(contents, "\n") {
				if strings.Contains(line, banned) && strings.Contains(line, "mcp-neo4j-cypher") {
					t.Errorf("%s reinstalls the retired MCP Python runtime: %s", rel, strings.TrimSpace(line))
				}
			}
		}
	}
	if _, err := os.Stat(filepath.Join(root, "docker", "mcp-neo4j-cypher")); !os.IsNotExist(err) {
		t.Errorf("docker/mcp-neo4j-cypher should stay absent after the graph-store retirement, stat err=%v", err)
	}

	coverageGate := readProjectFile(t, root, "scripts/coverage_gate.sh")
	goTest := regexp.MustCompile(`(?s)scripts/go_test_ledger\.sh \S+ .*?-count=1 .*?-covermode=atomic`)
	if !goTest.MatchString(coverageGate) {
		t.Error("scripts/coverage_gate.sh must force -count=1 before accepting integration coverage")
	}
}

func TestArcadeDBMCPImageStaysGoOnly(t *testing.T) {
	root := repoRootForTest(t)
	dockerfile := readProjectFile(t, root, "docker/arcadedb-mcp/Dockerfile")
	if !regexp.MustCompile(`(?m)^FROM alpine:\d+\.\d+`).MatchString(dockerfile) {
		t.Fatalf("ArcadeDB MCP runtime must stay on the minimal Alpine image:\n%s", dockerfile)
	}
	for _, banned := range []string{"FROM python:", "pip install", "spacy", "spacy_worker"} {
		if strings.Contains(strings.ToLower(dockerfile), strings.ToLower(banned)) {
			t.Fatalf("ArcadeDB MCP runtime reinstates retired dependency %q:\n%s", banned, dockerfile)
		}
	}
	for _, rel := range []string{
		"docker/arcadedb-mcp/spacy_worker.py",
		"internal/arcadedb/entities.go",
		"internal/arcadedb/entities_spacy.go",
	} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); !os.IsNotExist(err) {
			t.Fatalf("retired ArcadeDB extraction module %s must stay absent, stat err=%v", rel, err)
		}
	}
}

func TestAuraServiceCanResolveContainerInternalSearxng(t *testing.T) {
	root := repoRootForTest(t)
	compose := readProjectFile(t, root, "compose.yaml")
	aura := composeServiceBlock(t, compose, "aura")
	if !strings.Contains(aura, "SEARXNG_URL: http://searxng:8080/search") {
		t.Fatalf("aura service must keep the container-internal SearXNG URL:\n%s", aura)
	}
	if !regexp.MustCompile(`(?m)^    networks:\n      - default\n      - aura-web$`).MatchString(aura) {
		t.Fatalf("aura service must join default and aura-web networks so SEARXNG_URL resolves:\n%s", aura)
	}
}

func TestGarageBootstrapCanReachIdempotencyRegistry(t *testing.T) {
	root := repoRootForTest(t)
	compose := readProjectFile(t, root, "compose.yaml")
	bootstrap := composeServiceBlock(t, compose, "garage-bootstrap")
	for _, want := range []string{
		"aura-migrate:\n        condition: service_completed_successfully",
		"AURA_DB_URL: postgres://${AURA_DB_APP_ROLE:-aura_app}:${POSTGRES_PASSWORD:?POSTGRES_PASSWORD required in .env}@postgres:5432/${POSTGRES_DB:-aura}?sslmode=disable",
	} {
		if !strings.Contains(bootstrap, want) {
			t.Fatalf("garage-bootstrap service missing idempotency registry dependency %q:\n%s", want, bootstrap)
		}
	}
}

func TestMCPServicesOwnTheirNetworkLifecycleAndLoopbackPublishes(t *testing.T) {
	root := repoRootForTest(t)
	compose := readProjectFile(t, root, "compose.yaml")
	for _, name := range []string{"arcadedb-mcp", "aura-pim-mcp", "whatsapp", "aura-gofer", "aura-crm"} {
		service := composeServiceBlock(t, compose, name)
		if strings.Contains(service, "network_mode:") {
			t.Fatalf("%s must not share Aura's replaceable network namespace:\n%s", name, service)
		}
		// Every MCP sidecar verifies its bearer tokens against the daemon's JWKS, so each
		// one needs the daemon to exist at all. Dropping this from arcadedb-mcp in 92c51c818
		// made it answer 500 to `initialize` in any stack that did not start aura by other
		// means -- cmd/arcadedb-mcp/auth.go keySet() recorded that exact failure on
		// 2026-09-06, and CI reproduced it on 22e398950.
		for _, want := range []string{"aura:\n        condition: service_started", "healthcheck:"} {
			if !strings.Contains(service, want) {
				t.Fatalf("%s missing %q:\n%s", name, want, service)
			}
		}
	}
	memory := composeServiceBlock(t, compose, "arcadedb-mcp")
	for _, want := range []string{
		"aura-migrate:\n        condition: service_completed_successfully",
		"postgres:\n        condition: service_healthy",
		"AURA_AUTHULA_SECRET: ${AURA_AUTHULA_SECRET:?AURA_AUTHULA_SECRET required in .env}",
	} {
		if !strings.Contains(memory, want) {
			t.Fatalf("arcadedb-mcp missing Postgres settings bootstrap %q:\n%s", want, memory)
		}
	}
	for _, want := range []string{
		"127.0.0.1:${AURA_ARCADEDB_MCP_PORT:-8096}:8096",
		"127.0.0.1:${AURA_PIM_MCP_PORT:-8093}:8080",
		"127.0.0.1:${AURA_WHATSAPP_MCP_PORT:-8092}:8080",
		"127.0.0.1:${AURA_WHATSAPP_BRIDGE_PORT:-8094}:8081",
		"MCP_OAUTH_JWKS_URL: http://aura:9080/oauth/jwks",
		"127.0.0.1:${AURA_GOFER_PORT:-8097}:8090", "GOFER_MCP_JWKS_URL: http://aura:9080/oauth/jwks",
		"GOFER_MCP_AUDIENCES: http://127.0.0.1:8097/mcp,http://127.0.0.1:8097/mcp/,http://aura-gofer:8090/mcp,http://aura-gofer:8090/mcp/",
		"127.0.0.1:${AURA_CRM_PORT:-8098}:8080", "AURA_CRM_JWKS_URL: http://aura:9080/oauth/jwks",
		"AURA_CRM_AUDIENCES: http://aura-crm:8080/mcp,http://127.0.0.1:8098/mcp",
	} {
		if !strings.Contains(compose, want) {
			t.Fatalf("compose.yaml missing stable MCP network contract %q", want)
		}
	}
}

func TestIngestSupervisorUsesExistingIdentityGarageBindings(t *testing.T) {
	root := repoRootForTest(t)
	compose := readProjectFile(t, root, "compose.yaml")
	service := composeServiceBlock(t, compose, "aura-ingest")
	for _, forbidden := range []string{
		"profiles:",
		"AURA_INGEST_IDENTITY_ID:",
		"AURA_INGEST_S3_BUCKET:",
		"AURA_INGEST_S3_ACCESS_KEY_ID:",
		"AURA_INGEST_S3_SECRET_ACCESS_KEY:",
	} {
		if strings.Contains(service, forbidden) {
			t.Fatalf("aura-ingest still carries duplicated per-identity input %q:\n%s", forbidden, service)
		}
	}
	for _, want := range []string{
		"AURA_DB_URL:",
		"AURA_AUTHULA_SECRET:",
		"AURA_OBJECTSTORE_ENDPOINT:",
		"AURA_OBJECTSTORE_BUCKET:",
		"AURA_INGEST_LIVE: ${AURA_INGEST_LIVE:-true}",
		"AURA_INGEST_STATE_ROOT: /state",
		"healthcheck:",
	} {
		if !strings.Contains(service, want) {
			t.Fatalf("aura-ingest missing supervisor contract %q:\n%s", want, service)
		}
	}
	dockerfile := readProjectFile(t, root, filepath.Join("docker", "aura-ingest", "Dockerfile"))
	if !strings.Contains(dockerfile, `ENTRYPOINT ["aura-ingest-supervisor"]`) {
		t.Fatalf("ingest image does not start the identity supervisor:\n%s", dockerfile)
	}
	// CocoIndex reports each startup to cocoindex.gateway.scarf.sh unless this is set, and
	// the supervisor's children inherit the image environment (ingestsupervisor's launcher test).
	if !strings.Contains(dockerfile, "ENV COCOINDEX_DISABLE_USAGE_TRACKING=1") {
		t.Fatalf("ingest image lets CocoIndex report its usage:\n%s", dockerfile)
	}
}

// REGRESSION GUARD — the banned names below must stay spelled out. The retired graph
// plane's compose services, volumes and vendored build context are gone; asserting they
// stay gone is what stops a merge from resurrecting a plane no Go code can reach.
func TestRetiredGraphPlaneStaysOutOfTheComposeDeclarations(t *testing.T) {
	root := repoRootForTest(t)
	for _, rel := range []string{
		"compose.yaml",
		".github/compose.ci-cache.yaml",
	} {
		contents := readProjectFile(t, root, rel)
		for _, banned := range []string{
			"\n  neo4j:\n",
			"\n  aura-agent-memory-mcp:\n",
			"aura-neo4j:",
			"NEO4J_PASSWORD",
			"AURA_AGENT_MEMORY_MCP_AUTH_SECRET",
		} {
			if strings.Contains(strings.ReplaceAll(contents, "\r\n", "\n"), banned) {
				t.Errorf("%s still declares the retired graph plane: %q", rel, banned)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(root, "docker", "agent-memory")); !os.IsNotExist(err) {
		t.Errorf("docker/agent-memory should stay absent after the sidecar retirement, stat err=%v", err)
	}
}

// REGRESSION GUARD, and this one has a live incident behind it. The Docling converter was
// replaced by the ingest sidecar's iscc-tika + LibreOffice + poppler chain, but its service
// stayed in compose with `condition: service_healthy` on aura. It could never become
// healthy — it wants models from HuggingFace and its network is internal: true — so
// `docker compose up -d aura` blocked forever and the cockpit stayed down. A dead service
// nothing depends on is clutter; a dead service the daemon GATES ON is an outage.
func TestRetiredConverterStaysOutOfTheComposeDeclarations(t *testing.T) {
	root := repoRootForTest(t)
	for _, rel := range []string{"compose.yaml"} {
		contents := strings.ReplaceAll(readProjectFile(t, root, rel), "\r\n", "\n")
		for _, banned := range []string{
			"\n  aura-docling:\n",
			"container_name: aura-docling",
			"AURA_DOCLING_API_KEY",
			"AURA_DOCLING_BASE_URL",
			"DOCLING_SERVE_",
			"aura-docling-models",
		} {
			if strings.Contains(contents, banned) {
				t.Errorf("%s still declares the retired converter: %q", rel, banned)
			}
		}
	}
	// The knob catalogue is the other half: a var no code reads is a var an operator will
	// keep setting, and .env.example is where they copy it from.
	if strings.Contains(readProjectFile(t, root, ".env.example"), "AURA_DOCLING") {
		t.Error(".env.example still advertises a Docling knob nothing reads")
	}
}

func hasActiveEnvAssignment(contents, key string) bool {
	prefix := key + "="
	for line := range strings.SplitSeq(contents, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}

func hasActiveEnvLine(contents, want string) bool {
	for line := range strings.SplitSeq(contents, "\n") {
		line = strings.TrimSpace(line)
		if line == want {
			return true
		}
	}
	return false
}

func repoRootForTest(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

func readProjectFile(t *testing.T, root, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(b)
}

func composeServiceBlock(t *testing.T, compose, name string) string {
	t.Helper()
	compose = strings.ReplaceAll(compose, "\r\n", "\n")
	startRe := regexp.MustCompile(`(?m)^  ` + regexp.QuoteMeta(name) + `:\n`)
	loc := startRe.FindStringIndex(compose)
	if loc == nil {
		t.Fatalf("compose service %q not found", name)
	}
	rest := compose[loc[1]:]
	endRe := regexp.MustCompile(`(?m)^  [A-Za-z0-9_-]+:\n`)
	end := endRe.FindStringIndex(rest)
	if end == nil {
		return compose[loc[0]:]
	}
	return compose[loc[0] : loc[1]+end[0]]
}
