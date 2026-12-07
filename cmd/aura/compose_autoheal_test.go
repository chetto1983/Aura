package main

import (
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/goccy/go-yaml"
)

// Docker never restarts a container that is running but unhealthy; autoheal does, for the
// containers labelled autoheal=true. A label is earned by a probe that is liveness-shaped, that
// can fail, and whose every start fits the health window (spec
// 2026-12-04-self-healing-on-compose, §1; the inventory behind this list is Task 3's report).
// A store, a readiness probe, a first-boot download or a probe that never fails stays
// unlabelled, because a restart there harms or does nothing.
func TestAutohealWatchesOnlyTheLabelledServices(t *testing.T) {
	type service struct {
		Image       string         `yaml:"image"`
		Restart     string         `yaml:"restart"`
		NetworkMode string         `yaml:"network_mode"`
		Profiles    []string       `yaml:"profiles"`
		Environment map[string]any `yaml:"environment"`
		Labels      map[string]any `yaml:"labels"`
		Volumes     []string       `yaml:"volumes"`
		StopGrace   string         `yaml:"stop_grace_period"`
	}
	var document struct {
		Services map[string]service `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(readProjectFile(t, repoRootForTest(t), "compose.yaml")), &document); err != nil {
		t.Fatalf("parse compose.yaml: %v", err)
	}

	autoheal, ok := document.Services["autoheal"]
	if !ok {
		t.Fatal("compose.yaml has no autoheal service")
	}
	if !regexp.MustCompile(`^willfarrell/autoheal:\S+@sha256:[0-9a-f]{64}$`).MatchString(autoheal.Image) {
		t.Errorf("autoheal holds the Docker socket, so its image is pinned by digest: got %q", autoheal.Image)
	}
	if autoheal.Restart != "unless-stopped" {
		t.Errorf("autoheal restart = %q, want unless-stopped", autoheal.Restart)
	}
	if autoheal.NetworkMode != "none" {
		t.Errorf("autoheal network_mode = %q, want none: it talks to the daemon through the socket only", autoheal.NetworkMode)
	}
	if len(autoheal.Profiles) != 0 {
		t.Errorf("autoheal is in profiles %v; it must run on every appliance", autoheal.Profiles)
	}
	wantEnv := map[string]any{
		"AUTOHEAL_CONTAINER_LABEL":      "autoheal",
		"AUTOHEAL_ONLY_MONITOR_RUNNING": "true",
	}
	if !maps.Equal(autoheal.Environment, wantEnv) {
		t.Errorf("autoheal environment = %v, want exactly %v", autoheal.Environment, wantEnv)
	}
	socket := slices.IndexFunc(document.Services["aura"].Volumes, func(v string) bool {
		return strings.HasPrefix(v, "/var/run/docker.sock:")
	})
	if socket < 0 {
		t.Fatal("aura mounts no Docker socket to compare autoheal's with")
	}
	if want := document.Services["aura"].Volumes[socket]; !slices.Contains(autoheal.Volumes, want) {
		t.Errorf("autoheal must mount the Docker socket as aura does (%q): got %v", want, autoheal.Volumes)
	}

	var labelled []string
	for name, svc := range document.Services {
		value, ok := svc.Labels["autoheal"]
		if !ok {
			continue
		}
		if value != "true" {
			t.Errorf("%s carries autoheal=%v (%T); write the string \"true\", the value autoheal's filter matches", name, value, value)
		}
		labelled = append(labelled, name)
	}
	slices.Sort(labelled)
	want := []string{
		"arcadedb-mcp", "aura", "aura-llama-decide", "aura-llama-embed", "aura-pim-mcp",
		"searxng", "whatsapp",
	}
	if !slices.Equal(labelled, want) {
		t.Errorf("services labelled autoheal=true = %v, want %v", labelled, want)
	}

	// autoheal restarts with t=10 unless the container says otherwise, which would cut aura's drain.
	aura := document.Services["aura"]
	grace, err := time.ParseDuration(aura.StopGrace)
	if err != nil {
		t.Fatalf("aura stop_grace_period %q: %v", aura.StopGrace, err)
	}
	if got := aura.Labels["autoheal.stop.timeout"]; got != strconv.Itoa(int(grace.Seconds())) {
		t.Errorf("aura autoheal.stop.timeout = %v, want %q to match its stop_grace_period", got, strconv.Itoa(int(grace.Seconds())))
	}

	// aura-llm is out by ruling: a request queued for its one slot holds an HTTP thread, so
	// ordinary load can starve /health past its window.
	for _, name := range []string{
		"aura-cloudflared", "grafana", "postgres", "arcadedb", "aura-stt", "aura-tts",
		"aura-ocr-vl", "caddy", "aura-ingest", "tempo", "garage", "aura-llm",
	} {
		svc, ok := document.Services[name]
		if !ok {
			t.Errorf("compose.yaml has no %s service to hold unlabelled", name)
			continue
		}
		if value, ok := svc.Labels["autoheal"]; ok {
			t.Errorf("%s carries autoheal=%v; the spec keeps it unlabelled", name, value)
		}
	}
}
