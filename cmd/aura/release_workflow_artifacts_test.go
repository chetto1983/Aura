package main

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

// The workflows that publish Aura: what a version tag, a push and a rehearsal build, in which
// order, and what they then move. The scripts they call have tests of their own in scripts/.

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

type workflowFile struct {
	Env         map[string]string      `yaml:"env"`
	Concurrency map[string]string      `yaml:"concurrency"`
	Jobs        map[string]workflowJob `yaml:"jobs"`
}

func readWorkflow(t *testing.T, name string) workflowFile {
	t.Helper()
	var workflow workflowFile
	contents := readProjectFile(t, repoRootForTest(t), ".github/workflows/"+name)
	if err := yaml.Unmarshal([]byte(contents), &workflow); err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	return workflow
}

// stepRunning is the job's step whose script holds command, which must be there.
func (j workflowJob) stepRunning(t *testing.T, command string) workflowStep {
	t.Helper()
	at := slices.IndexFunc(j.Steps, func(s workflowStep) bool { return strings.Contains(s.Run, command) })
	if at < 0 {
		t.Fatalf("no step runs %q", command)
	}
	return j.Steps[at]
}

// runStep runs a step's script as GitHub does (`bash -e`), in a directory holding the given
// scripts, and returns what it wrote to $GITHUB_ENV.
func runStep(t *testing.T, step workflowStep, scripts map[string]string, env ...string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range scripts {
		if err := os.WriteFile(filepath.Join(dir, "scripts", name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	exported := filepath.Join(dir, "env")
	cmd := exec.Command("bash", "-e", "-c", step.Run)
	cmd.Dir = dir
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "GITHUB_ENV=" + exported}, env...)
	runErr := cmd.Run()
	written, err := os.ReadFile(exported)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(written), runErr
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
	workflow := readWorkflow(t, "publish-images.yml")
	// The version is there even when empty: Caddy's base image carries its own, v2.11.9, which
	// would pass for Aura's.
	wantLabels := "org.opencontainers.image.source=${{ github.server_url }}/${{ github.repository }}\n" +
		"org.opencontainers.image.revision=${{ github.sha }}\n" +
		"org.opencontainers.image.version=${{ inputs.version }}\n"
	if workflow.Env["LABELS"] != wantLabels {
		t.Errorf("the images share the labels %q, want %q", workflow.Env["LABELS"], wantLabels)
	}
	built := map[string]string{}
	for _, step := range workflow.Jobs["build"].Steps {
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
}

// checkMove holds a caller to the one move every channel shares, after the job that ends its builds
// (scripts/move_images_test.sh holds the script to the order and to all eight existing first).
func checkMove(t *testing.T, workflow workflowFile, after, tag, channel string) {
	t.Helper()
	caller := workflow.Jobs["move"]
	if caller.Uses != "./.github/workflows/move-images.yml" || caller.Needs != after {
		t.Errorf("the move must be move-images.yml, after %s: %+v", after, caller)
	}
	if want := map[string]string{"tag": tag, "channel": channel}; !maps.Equal(caller.With, want) {
		t.Errorf("the move gets %v, want %v", caller.With, want)
	}
	move := readWorkflow(t, "move-images.yml").Jobs["move"]
	move.stepRunning(t, `bash scripts/move_images.sh "$TAG" "$CHANNEL" "$GITHUB_SHA"`)
	if want := map[string]string{"group": "move-images-${{ inputs.channel }}", "cancel-in-progress": "false"}; !maps.Equal(move.Concurrency, want) {
		t.Errorf("two moves of one channel could interleave: %v, want %v", move.Concurrency, want)
	}
}

// The GitHub release is public the moment GoReleaser makes it, so the seven images it does not
// build exist before it, and every gate comes before them.
func TestReleaseRunsTheGatesThenTheSevenThenGoReleaserThenTheMove(t *testing.T) {
	workflow := readWorkflow(t, "release.yml")
	gates := workflow.Jobs["gates"]
	for _, gate := range []string{
		"scripts/release_check_run_gate.py",
		`scripts/release_news.py "$GITHUB_REF_NAME"`,
		`scripts/release_notes.py "$GITHUB_REF_NAME"`,
	} {
		gates.stepRunning(t, gate)
	}
	images := workflow.Jobs["images"]
	if images.Needs != "gates" || images.Uses != "./.github/workflows/publish-images.yml" {
		t.Errorf("the seven images must follow the gates: %+v", images)
	}
	tag := "${{ github.ref_name }}"
	if want := map[string]string{"tag": tag, "version": tag, "channel": "release"}; !maps.Equal(images.With, want) {
		t.Errorf("release.yml publishes with %v, want %v", images.With, want)
	}
	if needs := workflow.Jobs["goreleaser"].Needs; needs != "images" {
		t.Errorf("GoReleaser runs after %q, want the seven images", needs)
	}
	checkMove(t, workflow, "goreleaser", tag, "release")

	publish := map[string]string{"contents": "read", "packages": "write"}
	for job, want := range map[string]map[string]string{
		"gates":      {"contents": "read", "checks": "read"},
		"images":     publish,
		"goreleaser": {"contents": "write", "packages": "write"},
		"move":       publish,
	} {
		if got := workflow.Jobs[job].Permissions; !maps.Equal(got, want) {
			t.Errorf("%s may %v, want %v", job, got, want)
		}
	}
}

func TestReleaseStopsWhenAStampFails(t *testing.T) {
	release := readWorkflow(t, "release.yml").Jobs["goreleaser"]
	stamps := release.stepRunning(t, "scripts/schema_version.sh")
	week, schema, broken := "echo 2027-W01", "echo 208", "exit 1"
	written, err := runStep(t, stamps, map[string]string{"apt_week.sh": week, "schema_version.sh": schema})
	if err != nil || written != "APT_WEEK=2027-W01\nAURA_SCHEMA=208\n" {
		t.Errorf("the stamps are %q (%v)", written, err)
	}
	for _, scripts := range []map[string]string{
		{"apt_week.sh": broken, "schema_version.sh": schema},
		{"apt_week.sh": week, "schema_version.sh": broken},
	} {
		if written, err := runStep(t, stamps, scripts); err == nil || written != "" {
			t.Errorf("a failing script (%v) left the release running with %q", scripts, written)
		}
	}

	latest := release.stepRunning(t, "scripts/release_is_latest.sh")
	for status, want := range map[string]string{"0": "MAKE_LATEST=true\n", "3": "MAKE_LATEST=false\n", "1": "", "128": ""} {
		written, err := runStep(t, latest, map[string]string{"release_is_latest.sh": "exit " + status}, "GITHUB_REF_NAME=v1.3.1")
		if written != want || (err == nil) != (want != "") {
			t.Errorf("exit %s of release_is_latest.sh gives %q (%v), want %q", status, written, err, want)
		}
	}
}

// Every host follows `edge`, so only master may move it. A rehearsal moves nothing a host reads
// and may come from any branch.
func TestEdgeComesFromMasterAndARehearsalFromAnyBranch(t *testing.T) {
	workflow := readWorkflow(t, "publish-aura-edge.yml")
	guard := workflow.Jobs["guard"].stepRunning(t, "refs/heads/master")
	for _, c := range []struct {
		ref, rehearse string
		allowed       bool
	}{
		{"refs/heads/master", "", true},
		{"refs/heads/releases", "", false},
		{"refs/heads/master-2", "", false},
		{"refs/tags/master", "", false},
		{"refs/heads/releases", "v1.3.0", true},
		{"refs/heads/master", "v1.3.0", true},
	} {
		_, err := runStep(t, guard, nil, "GITHUB_REF="+c.ref, "REHEARSE="+c.rehearse)
		if (err == nil) != c.allowed {
			t.Errorf("from %s with rehearse=%q: %v, want allowed=%v", c.ref, c.rehearse, err, c.allowed)
		}
	}

	tag := "${{ inputs.rehearse && 'rehearsal' || 'master' }}-${{ github.sha }}"
	channel := "${{ inputs.rehearse && 'rehearsal' || 'edge' }}"
	images := workflow.Jobs["images"]
	if images.Needs != "guard" || images.Uses != "./.github/workflows/publish-images.yml" {
		t.Errorf("the images must follow the guard: %+v", images)
	}
	if want := map[string]string{"tag": tag, "channel": channel, "version": "${{ inputs.rehearse }}"}; !maps.Equal(images.With, want) {
		t.Errorf("publish-aura-edge.yml publishes with %v, want %v", images.With, want)
	}
	checkMove(t, workflow, "images", tag, channel)
	// In the group of edge, a rehearsal would replace an edge build that waits.
	if got, want := workflow.Concurrency["group"], "publish-aura-edge-${{ inputs.rehearse && 'rehearsal-' || '' }}${{ github.ref }}"; got != want {
		t.Errorf("the concurrency group is %q, want %q", got, want)
	}
}

// A tag name and a dispatch input are text somebody typed: pasted into a script, they would run.
func TestPublishingWorkflowsPasteNoExpressionIntoShell(t *testing.T) {
	for _, name := range []string{"release.yml", "publish-images.yml", "move-images.yml", "publish-aura-edge.yml"} {
		for job, spec := range readWorkflow(t, name).Jobs {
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
	for _, step := range readWorkflow(t, "publish-images.yml").Jobs["build"].Steps {
		if step.With["file"] == auraImages["aura"] &&
			!strings.Contains(step.With["labels"], "dev.aura.schema=${{ steps.stamp.outputs.schema }}") {
			t.Errorf("publish-images.yml builds aura without its schema: %q", step.With["labels"])
		}
	}
}
