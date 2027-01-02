package main

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

// Release-surface contracts: what an operator downloads and runs (installer, systemd unit,
// goreleaser, backup docs, .env template) — as opposed to what is baked INTO the image,
// which container_artifacts_test.go owns. Split out when the combined file crossed the
// 600-LOC cap; the two halves fail for different reasons and are read by different people.

func TestDistributionSurfaceArtifactsMatchReleaseContract(t *testing.T) {
	root := repoRootForTest(t)
	installer := readProjectFile(t, root, "scripts/install.sh") + "\n" + readProjectFile(t, root, "scripts/install_env.sh")
	releaser := readProjectFile(t, root, ".goreleaser.yaml")
	unit := readProjectFile(t, root, "deploy/aura.service")

	for _, want := range []string{
		"set -euo pipefail",
		"AURA_INSTALL_SKIP_HW",
		"Aura requires at least 4 CPU cores",
		// 14, not 15 or 16: MemTotal excludes firmware/kernel reservations, so a 16 GB box
		// never reports 16 GiB, and the reference appliance (GEEKOM Mini Air12) reports
		// 15610852 KiB = 14.8877 GiB -- under 15 too. Both earlier floors refused the very
		// box the footprint was measured on. Reasoning lives in scripts/install.sh; this
		// line exists so lowering the floor again stays a deliberate two-file edit.
		"Aura requires at least 14 GiB usable RAM",
		"Aura requires at least 20 GiB free disk",
		"50 GiB free disk is recommended",
		"https://get.docker.com",
		"brew install --cask docker",
		"openssl rand -hex 32",
		"ensure_internal_env_secrets",
		"ensure_objectstore_env_secrets",
		"ensure_objectstore_public_endpoint",
		"AURA_OBJECTSTORE_PUBLIC_ENDPOINT \"https://$(host_for_summary)\"",
		"AURA_AUTHULA_SECRET=${authula_secret}",
		"AURA_OBJECTSTORE_ACCESS_KEY=${objectstore_access_key}",
		"AURA_OBJECTSTORE_SECRET_KEY=${objectstore_secret_key}",
		"GARAGE_RPC_SECRET=${garage_rpc_secret}",
		"chmod 600 .env",
		"download_file scripts/garage_bootstrap.sh scripts/garage_bootstrap.sh",
		"AURA_ACCESS_TOKEN",
		"docker compose up -d",
		"Cockpit (create the first user, then follow its first-run setup):",
	} {
		if !strings.Contains(installer, want) {
			t.Fatalf("installer scripts missing %q", want)
		}
	}
	for _, want := range []string{
		"dockers_v2:",
		"dockerfile: docker/aura/Dockerfile",
		"ghcr.io/chetto1983/aura",
		"{{ .Tag }}",
		"linux/amd64",
		"linux/arm64",
		"extra_files:",
		`VCS_REF: "{{ .FullCommit }}"`,
		`APT_WEEK: "{{ .Env.APT_WEEK }}"`,
		`RELEASE_TAG: "{{ .Tag }}"`,
		`org.opencontainers.image.version: "{{ .Tag }}"`,
		`dev.aura.schema: "{{ .Env.AURA_SCHEMA }}"`,
		"go.mod",
		"go.sum",
		"cmd",
		"internal",
	} {
		if !strings.Contains(releaser, want) {
			t.Fatalf(".goreleaser.yaml missing %q:\n%s", want, releaser)
		}
	}
	if strings.Contains(releaser, "latest") {
		t.Fatalf(".goreleaser.yaml should not emit a latest image tag:\n%s", releaser)
	}
	for _, want := range []string{
		"After=network-online.target docker.service",
		"WorkingDirectory=/opt/aura",
		"ExecStart=/usr/bin/docker compose up -d",
		"ExecStop=/usr/bin/docker compose down",
		"WantedBy=multi-user.target",
	} {
		if !strings.Contains(unit, want) {
			t.Fatalf("deploy/aura.service missing %q:\n%s", want, unit)
		}
	}
}

// REGRESSION GUARD, measured on the lab VM on 2026-10-14. aura.service's `compose up -d` honoured
// each service's pull_policy, and .env sets five of them to always. Asked of a registry that
// refused (ghcr's 403 on a box not yet moved), the pull aborted the whole up: the unit failed and
// no container started. A reboot does the same, and so would a boot with no network. The updater
// is what pulls; the unit starts what is on disk. An explicit --pull replaces every service's
// pull_policy (docker/compose cmd/compose/create.go, createOptions.Apply).
func TestAuraUnitStartsFromTheImagesOnDisk(t *testing.T) {
	unit := readProjectFile(t, repoRootForTest(t), "deploy/aura.service")
	if !regexp.MustCompile(`(?m)^ExecStart=/usr/bin/docker compose up -d --pull missing$`).MatchString(unit) {
		t.Fatalf("deploy/aura.service must start the stack with --pull missing:\n%s", unit)
	}
}

// REGRESSION GUARD, measured on the lab VM on 2026-12-03. A cgroup/dbus error starting aura-stt
// aborted the unit's `compose up -d`: the unit failed, and aura's memory sidecar with the other
// containers not yet started stayed Created until a hand ran `docker start` 46 minutes later.
func TestAuraUnitRetriesAFailedStart(t *testing.T) {
	unit := readProjectFile(t, repoRootForTest(t), "deploy/aura.service")
	for _, want := range []string{`(?m)^Restart=on-failure$`, `(?m)^RestartSec=30$`} {
		if !regexp.MustCompile(want).MatchString(unit) {
			t.Errorf("deploy/aura.service must retry a failed start (%s):\n%s", want, unit)
		}
	}
}

// REGRESSION GUARD, measured on the lab VM on 2026-10-14. Stopping Docker stops aura.service
// (Requires=), and its `compose down` removes every container. Nothing started the unit again when
// Docker came back, so the stack stayed down until the next boot. Wanted by docker.service, the
// unit runs its ordered `up` whenever Docker starts, a restart included.
func TestAuraUnitComesBackWithDocker(t *testing.T) {
	unit := readProjectFile(t, repoRootForTest(t), "deploy/aura.service")
	if !regexp.MustCompile(`(?m)^WantedBy=multi-user.target docker.service$`).MatchString(unit) {
		t.Fatalf("deploy/aura.service must be wanted by docker.service as well as at boot:\n%s", unit)
	}
}

// payloadPaths lists the files scripts/payload_manifest.txt ships to every host.
func payloadPaths(t *testing.T, root string) []string {
	t.Helper()
	const manifest = "scripts/payload_manifest.txt"
	var paths []string
	for line := range strings.SplitSeq(strings.TrimSpace(readProjectFile(t, root, manifest)), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			t.Fatalf("%s line %q is not `<sha256> <path>`", manifest, line)
		}
		paths = append(paths, fields[1])
	}
	return paths
}

// The release image is built from a temporary context holding only `extra_files`
// (goreleaser.com/customization/package/dockers_v2: "the context does not contain the source
// files"), while publish-images.yml builds the same Dockerfile from the whole checkout.
// A path missing from the list therefore passes every master push and fails only the tagged
// release: v1.1.0's first cut (2026-10-08, run 37765883644) died after 11 minutes on
// "cannot open /src/scripts/payload_manifest.txt".
func TestReleaseImageContextHoldsEverythingTheDockerfileReads(t *testing.T) {
	root := repoRootForTest(t)
	var releaser struct {
		Dockers []struct {
			Dockerfile string   `yaml:"dockerfile"`
			ExtraFiles []string `yaml:"extra_files"`
		} `yaml:"dockers_v2"`
	}
	if err := yaml.Unmarshal([]byte(readProjectFile(t, root, ".goreleaser.yaml")), &releaser); err != nil {
		t.Fatalf("parse .goreleaser.yaml: %v", err)
	}
	if len(releaser.Dockers) != 1 {
		t.Fatalf(".goreleaser.yaml dockers_v2 entries = %d, want 1", len(releaser.Dockers))
	}
	image := releaser.Dockers[0]
	for _, entry := range image.ExtraFiles {
		if _, err := os.Stat(filepath.Join(root, entry)); err != nil {
			t.Errorf("extra_files entry %q does not exist: %v", entry, err)
		}
	}
	inContext := func(rel string) bool {
		rel = strings.TrimSuffix(rel, "/")
		for _, entry := range image.ExtraFiles {
			if rel == entry || strings.HasPrefix(rel, entry+"/") {
				return true
			}
		}
		return false
	}

	dockerfile := readProjectFile(t, root, image.Dockerfile)
	needed := []string{}
	for line := range strings.SplitSeq(dockerfile, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 || fields[0] != "COPY" || strings.HasPrefix(fields[1], "--from=") {
			continue
		}
		needed = append(needed, fields[1:len(fields)-1]...)
	}
	// The payload stage bind-mounts the whole context and copies the manifest's file list.
	const manifest = "scripts/payload_manifest.txt"
	if !strings.Contains(dockerfile, "/src/"+manifest) {
		t.Fatalf("%s no longer reads %s; update this contract", image.Dockerfile, manifest)
	}
	needed = append(needed, manifest)
	needed = append(needed, payloadPaths(t, root)...)
	// The same stage copies the release's news.
	const news = "docs/releases"
	if !strings.Contains(dockerfile, "/src/"+news+"/") {
		t.Fatalf("%s no longer reads %s; update this contract", image.Dockerfile, news)
	}
	needed = append(needed, news)
	if !strings.Contains(readProjectFile(t, root, ".dockerignore"), "\n!"+news+"/**\n") {
		t.Errorf(".dockerignore keeps %s out of the build", news)
	}
	for _, rel := range needed {
		if !inContext(rel) {
			t.Errorf("release image context lacks %s: add it (or its directory) to extra_files", rel)
		}
	}
}

type workflowStep struct {
	Name string            `yaml:"name"`
	If   string            `yaml:"if"`
	Run  string            `yaml:"run"`
	Uses string            `yaml:"uses"`
	With map[string]string `yaml:"with"`
}

type workflowJob struct {
	Needs       string            `yaml:"needs"`
	Uses        string            `yaml:"uses"`
	With        map[string]string `yaml:"with"`
	Permissions map[string]string `yaml:"permissions"`
	Concurrency map[string]string `yaml:"concurrency"`
	Steps       []workflowStep    `yaml:"steps"`
}

func (j workflowJob) stepRunning(command string) int {
	return slices.IndexFunc(j.Steps, func(s workflowStep) bool { return strings.Contains(s.Run, command) })
}

func workflowJobs(t *testing.T, root, name string) map[string]workflowJob {
	t.Helper()
	var workflow struct {
		Jobs map[string]workflowJob `yaml:"jobs"`
	}
	if err := yaml.Unmarshal([]byte(readProjectFile(t, root, ".github/workflows/"+name)), &workflow); err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	return workflow.Jobs
}

// Aura's own images and what each is built from. An installation needs all eight under one tag.
var auraImages = map[string]string{
	"aura":              "docker/aura/Dockerfile",
	"aura-arcadedb-mcp": "docker/arcadedb-mcp/Dockerfile",
	"aura-caddy":        "docker/caddy/Dockerfile",
	"aura-cloudflared":  "docker/cloudflared/Dockerfile",
	"aura-crm":          "docker/aura-crm/Dockerfile",
	"aura-egress":       "docker/aura-egress/Dockerfile",
	"aura-ingest":       "docker/aura-ingest/Dockerfile",
	"aura-sandbox":      "docker/aura-sandbox/Dockerfile",
}

func TestPublishedImagesAreTheWholeOfAura(t *testing.T) {
	jobs := workflowJobs(t, repoRootForTest(t), "publish-images.yml")
	built := map[string]string{}
	for _, step := range jobs["build"].Steps {
		if step.With["push"] != "true" {
			continue
		}
		name := strings.TrimSuffix(strings.TrimPrefix(step.With["tags"], "${{ env.REGISTRY }}/"), ":${{ inputs.tag }}")
		built[name] = step.With["file"]
		// GoReleaser builds a release's aura, for two architectures.
		wantIf := ""
		if name == "aura" {
			wantIf = "inputs.channel != 'release'"
		}
		if step.If != wantIf {
			t.Errorf("%s is built if %q, want %q", name, step.If, wantIf)
		}
		// A base image's own version (Caddy's is v2.11.9) would pass for Aura's, so every image sets it.
		if !strings.HasPrefix(step.With["labels"], "${{ env.LABELS }}") {
			t.Errorf("%s does not carry the shared labels: %q", name, step.With["labels"])
		}
		cache := "${{ inputs.channel == 'edge' && format('type=registry,ref={0}/" + name +
			":buildcache,mode=max,ignore-error=true', env.REGISTRY) || '' }}"
		if step.With["cache-to"] != cache {
			t.Errorf("%s must write the shared cache on edge only: %q", name, step.With["cache-to"])
		}
	}
	if !maps.Equal(built, auraImages) {
		t.Errorf("publish-images.yml builds %v, want %v", built, auraImages)
	}

	// The eight move together, after the build, by the one script release, rehearsal and edge share
	// (scripts/move_images_test.sh holds it to the order and to all eight existing first).
	move := jobs["move"]
	if move.Needs != "build" || move.stepRunning("bash scripts/move_images.sh") < 0 {
		t.Errorf("the move must follow the build and run scripts/move_images.sh: %+v", move)
	}
	if move.Concurrency["group"] != "move-images-${{ inputs.channel }}" || move.Concurrency["cancel-in-progress"] != "false" {
		t.Errorf("two moves of one channel could interleave: %v", move.Concurrency)
	}
}

func TestReleaseRunsTheGatesThenBuildsThenMoves(t *testing.T) {
	jobs := workflowJobs(t, repoRootForTest(t), "release.yml")
	release := jobs["goreleaser"]
	build := slices.IndexFunc(release.Steps, func(s workflowStep) bool {
		return strings.HasPrefix(s.Uses, "goreleaser/goreleaser-action@")
	})
	for _, before := range []string{
		"scripts/release_check_run_gate.py",
		`scripts/release_news.py "$GITHUB_REF_NAME"`,
		`scripts/release_notes.py "$GITHUB_REF_NAME"`,
		"AURA_SCHEMA=$(bash scripts/schema_version.sh)",
	} {
		if at := release.stepRunning(before); at < 0 || at > build {
			t.Errorf("release.yml runs %q at step %d, want before GoReleaser at %d", before, at, build)
		}
	}
	images := jobs["images"]
	if images.Needs != "goreleaser" || images.Uses != "./.github/workflows/publish-images.yml" {
		t.Errorf("the other seven images must follow GoReleaser: %+v", images)
	}
	want := map[string]string{
		"tag": "${{ github.ref_name }}", "version": "${{ github.ref_name }}", "channel": "release",
	}
	if !maps.Equal(images.With, want) {
		t.Errorf("release.yml publishes with %v, want %v", images.With, want)
	}
	if want := map[string]string{"contents": "read", "packages": "write"}; !maps.Equal(images.Permissions, want) {
		t.Errorf("the images job may %v, want %v", images.Permissions, want)
	}
}

// A tag name and a dispatch input are text somebody typed: pasted into a script, they would run.
func TestPublishingWorkflowsPasteNoExpressionIntoShell(t *testing.T) {
	root := repoRootForTest(t)
	for _, name := range []string{"release.yml", "publish-images.yml", "publish-aura-edge.yml"} {
		for job, spec := range workflowJobs(t, root, name) {
			for _, step := range spec.Steps {
				if strings.Contains(step.Run, "${{") {
					t.Errorf("%s: %s, step %q pastes an expression into its script", name, job, step.Name)
				}
			}
		}
	}
}

func TestSchemaLabelIsTheLastMigration(t *testing.T) {
	root := repoRootForTest(t)
	entries, err := os.ReadDir(filepath.Join(root, "internal", "db", "migrations"))
	if err != nil {
		t.Fatal(err)
	}
	last := 0
	for _, entry := range entries {
		number, _, _ := strings.Cut(entry.Name(), "_")
		if n, err := strconv.Atoi(number); err == nil {
			last = max(last, n)
		}
	}
	out, err := exec.Command("bash", filepath.Join(root, "scripts", "schema_version.sh")).Output()
	if err != nil {
		t.Fatalf("scripts/schema_version.sh: %v", err)
	}
	// No leading zero: the updater compares it in bash, where 0208 is not a decimal number.
	if got := strings.TrimSpace(string(out)); got != strconv.Itoa(last) {
		t.Errorf("schema_version.sh printed %q, the last migration is %d", got, last)
	}
	for _, step := range workflowJobs(t, root, "publish-images.yml")["build"].Steps {
		if step.With["file"] == auraImages["aura"] &&
			!strings.Contains(step.With["labels"], "dev.aura.schema=${{ steps.stamp.outputs.schema }}") {
			t.Errorf("publish-images.yml builds aura without its schema: %q", step.With["labels"])
		}
	}
}

func TestRetiredMiniPCComposeStaysOutOfDistribution(t *testing.T) {
	root := repoRootForTest(t)
	if _, err := os.Stat(filepath.Join(root, "compose.minipc.yaml")); !os.IsNotExist(err) {
		t.Fatalf("compose.minipc.yaml must stay retired, stat err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "docs", "deployment", "mini-pc-cloud-appliance.md")); !os.IsNotExist(err) {
		t.Fatalf("retired Mini-PC guide must stay absent, stat err=%v", err)
	}

	for _, rel := range []string{
		".env.example",
		".github/workflows/ci.yml",
		".planning/codebase/STRUCTURE.md",
		"compose.yaml",
		"deploy/aura.service",
		"scripts/install.sh",
	} {
		contents := readProjectFile(t, root, rel)
		if strings.Contains(contents, "compose.minipc.yaml") {
			t.Errorf("%s still references the retired Mini-PC compose file", rel)
		}
	}

	workflow := readProjectFile(t, root, ".github/workflows/ci.yml")
	cacheOverlay := readProjectFile(t, root, ".github/compose.ci-cache.yaml")
	if !strings.Contains(workflow, "COMPOSE_FILE: compose.yaml:.github/compose.ci-cache.yaml") {
		t.Fatal("CPU CI jobs do not select the surviving CI cache overlay")
	}
	for _, want := range []string{
		"AURA_EMBED_IMAGE:-ghcr.io/ggml-org/llama.cpp:server-v",
		"deploy: !reset null",
	} {
		if !strings.Contains(cacheOverlay, want) {
			t.Fatalf(".github/compose.ci-cache.yaml missing %q:\n%s", want, cacheOverlay)
		}
	}
}

func TestBackupLifecycleDocsMatchApplianceContract(t *testing.T) {
	root := repoRootForTest(t)
	restoreDrill := readProjectFile(t, root, "scripts/restore_drill.sh")
	readme := readProjectFile(t, root, "README.md")
	install := readProjectFile(t, root, "docs/INSTALL.md")
	backup := readProjectFile(t, root, "docs/BACKUP-RESTORE.md")

	// The drill covers four planes; this contract pins its Postgres, sidecar-volume
	// and object-store legs.
	for _, want := range []string{
		"pg_restore",
		"dr_compose_volume_name aura-home",
		"SIDECAR_SOURCE_VOLUME_CREATED",
		"scripts/objectstore_drill.go",
		`"checksum_ok": True`,
		`"cleanup_ok": True`,
	} {
		if !strings.Contains(restoreDrill, want) {
			t.Fatalf("scripts/restore_drill.sh missing %q:\n%s", want, restoreDrill)
		}
	}
	for _, want := range []string{
		"install.sh",
		"Docker Desktop",
		"PowerShell",
		"AURA_ACCESS_TOKEN",
		"docker compose pull",
		"docker compose up -d",
		"aura-migrate",
		"WhatsApp Terms of Service",
		"Scan the QR code",
		"tls internal",
		"no Docker socket",
	} {
		if !strings.Contains(install, want) {
			t.Fatalf("docs/INSTALL.md missing %q", want)
		}
	}
	if !strings.Contains(backup, "pg_restore") {
		t.Fatal("docs/BACKUP-RESTORE.md missing the pg_restore command")
	}
	for _, want := range []string{"docs/INSTALL.md", "docs/BACKUP-RESTORE.md"} {
		if !strings.Contains(readme, "("+want+")") {
			t.Fatalf("README.md must link %s", want)
		}
	}
	if strings.Index(readme, "## Quick Start") > strings.Index(readme, "## Development") {
		t.Fatalf("README.md should lead with the end-user quick start before development")
	}
}

func TestRetireAuraImagesWorkflowFailsClosed(t *testing.T) {
	root := repoRootForTest(t)
	retirement := readProjectFile(t, root, ".github/workflows/retire-aura-images.yml")

	for _, want := range []string{
		"packages: write",
		"DELETE_ALL_AURA_IMAGES",
		`packages/container/aura/versions`,
		"Delete failed for version",
		"remaining remote Aura versions",
		`jq -e 'length == 0'`,
	} {
		if !strings.Contains(retirement, want) {
			t.Fatalf("retirement workflow missing fail-closed contract %q", want)
		}
	}
}

func TestDotEnvTemplateHygiene(t *testing.T) {
	root := repoRootForTest(t)
	envExample := readProjectFile(t, root, ".env.example")
	gitignore := readProjectFile(t, root, ".gitignore")

	for _, want := range []string{"/.env", "/.env.*", "!/.env.example"} {
		if !strings.Contains(gitignore, want) {
			t.Fatalf(".gitignore missing %q:\n%s", want, gitignore)
		}
	}
	// REWRITTEN with the management-key design: the template used to have to set dozens of
	// knobs whose value compose already supplies. It now holds what compose requires and
	// what a fresh install sets differently (env_example_test.go keeps the rest out).
	//
	// Every variable compose fail-fasts on is in the template: compose interpolates the whole
	// file before selecting a service, so one missing name aborts every compose invocation an
	// operator makes, including ones that touch none of its containers.
	compose := readProjectFile(t, root, "compose.yaml")
	for _, m := range composeRequiredEnv.FindAllStringSubmatch(compose, -1) {
		if !hasActiveEnvAssignment(envExample, m[1]) {
			t.Errorf(".env.example missing active assignment for %q, which compose requires", m[1])
		}
	}
	// The strict profile is compose's own default now, so the template must not repeat it
	// (env_example_test.go); the posture is pinned where it lives.
	if !strings.Contains(compose, "AURA_PROFILE: ${AURA_PROFILE:-single_user_hardened}") {
		t.Error("compose.yaml must default AURA_PROFILE to single_user_hardened")
	}
	// Appliance installs and upgrades enforce the rest of this posture; compose keeps
	// development fallbacks for them, so the template must state the appliance values.
	for _, want := range []string{
		"AURA_MUSR_ISOLATION=true",
		"AURA_SANDBOX_IMAGE=ghcr.io/chetto1983/aura-sandbox:edge",
		"COMPOSE_PROFILES=observability",
	} {
		if !hasActiveEnvLine(envExample, want) {
			t.Errorf(".env.example missing the shipped posture line %q", want)
		}
	}
	// Cockpit settings an admin sets in the first-run setup and Aura keeps in aura.settings:
	// a template line would let .env carry a second copy that diverges in silence.
	for _, name := range []string{
		"OPENROUTER_API_KEY", "AURA_OPENROUTER_MANAGEMENT_KEY", "AURA_LLM_PROVIDER",
		"AURA_LLM_MODEL", "AURA_LLM_BASE_URL", "TELEGRAM_BOT_TOKEN",
	} {
		if hasActiveEnvAssignment(envExample, name) {
			t.Errorf(".env.example still sets %s, a cockpit setting", name)
		}
	}
	if strings.Contains(envExample, "AURA_LLM_REASONING_LEARNING") {
		t.Fatal(".env.example still exposes the forbidden legacy learned-serving switch")
	}

	seen := map[string]bool{}
	for line := range strings.SplitSeq(envExample, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, _, ok := strings.Cut(line, "=")
		if !ok {
			t.Fatalf(".env.example active line is not KEY=value: %q", line)
		}
		if strings.Contains(line, " #") {
			t.Fatalf(".env.example active assignment has an inline comment; keep comments on their own line: %q", line)
		}
		if seen[key] {
			t.Fatalf(".env.example has duplicate active assignment for %q", key)
		}
		seen[key] = true
	}
}
