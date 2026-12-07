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

	"github.com/chetto1983/aura/internal/mcp"
	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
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
	// CURL_TIMEOUT bounds the restart POST, which waits out the container's stop timeout; at its
	// default 30 it equalled aura's and logged a restart that went through as failed (q1).
	wantEnv := map[string]any{
		"AUTOHEAL_CONTAINER_LABEL":      "autoheal",
		"AUTOHEAL_ONLY_MONITOR_RUNNING": "true",
		"CURL_TIMEOUT":                  "60",
	}
	if !maps.Equal(autoheal.Environment, wantEnv) {
		t.Errorf("autoheal environment = %v, want exactly %v", autoheal.Environment, wantEnv)
	}
	curlTimeout, err := strconv.Atoi(wantEnv["CURL_TIMEOUT"].(string))
	if err != nil {
		t.Fatal(err)
	}
	for name, svc := range document.Services {
		value, ok := svc.Labels["autoheal.stop.timeout"]
		if !ok {
			continue
		}
		stop, _ := value.(string)
		if seconds, err := strconv.Atoi(stop); err != nil || seconds >= curlTimeout {
			t.Errorf("%s autoheal.stop.timeout = %v; it must be a string of whole seconds below CURL_TIMEOUT's %d", name, value, curlTimeout)
		}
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

// slowestListenerUp is the slowest boot measured to aura's listener with every MCP mount quick:
// past 155 s on CI (60 s on the lab VM, 2026-11-01).
const slowestListenerUp = 155 * time.Second

// autoheal restarts a labelled container that stays unhealthy, so each start must fit the window
// Docker gives it, start_period + retries x interval. These are the windows Task 3's inventory
// checked every start against (spec 2026-12-04-self-healing-on-compose §1); a shorter one would
// restart a start the inventory called safe. aura's must also hold its worst boot: under serve
// each server mounted before the listener costs requestMountTimeout, or its box's first start
// when that is longer (final review f1).
func TestAutohealedServicesFitTheirStartWindow(t *testing.T) {
	var document struct {
		Services map[string]struct {
			Labels      map[string]any `yaml:"labels"`
			Healthcheck struct {
				Interval    string `yaml:"interval"`
				Retries     int    `yaml:"retries"`
				StartPeriod string `yaml:"start_period"`
			} `yaml:"healthcheck"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(readProjectFile(t, repoRootForTest(t), "compose.yaml")), &document); err != nil {
		t.Fatalf("parse compose.yaml: %v", err)
	}
	inventoried := map[string]time.Duration{
		"aura": 390 * time.Second, "arcadedb-mcp": 140 * time.Second, "aura-llama-embed": 600 * time.Second,
		"aura-llama-decide": 600 * time.Second, "searxng": 120 * time.Second, "aura-pim-mcp": 140 * time.Second,
		"whatsapp": 150 * time.Second,
	}
	windows := map[string]time.Duration{}
	for name, svc := range document.Services {
		if _, labelled := svc.Labels["autoheal"]; !labelled {
			continue
		}
		check := svc.Healthcheck
		startPeriod, startErr := time.ParseDuration(check.StartPeriod)
		interval, intervalErr := time.ParseDuration(check.Interval)
		if startErr != nil || intervalErr != nil || check.Retries < 1 {
			t.Errorf("%s healthcheck start_period %q, interval %q, retries %d: want all three set", name, check.StartPeriod, check.Interval, check.Retries)
			continue
		}
		windows[name] = startPeriod + time.Duration(check.Retries)*interval
		want, ok := inventoried[name]
		if !ok {
			t.Errorf("%s is labelled autoheal with no inventoried start window", name)
			continue
		}
		if windows[name] < want {
			t.Errorf("%s health window = %v, below the %v its starts were checked against", name, windows[name], want)
		}
	}

	t.Setenv("AURA_IN_CONTAINER", "1")
	_, policies, err := mcpmanager.RuntimeSet(mcp.ManagedConfig{})
	if err != nil {
		t.Fatal(err)
	}
	serveBudget, _ := bootMountBudget(true)
	worst := slowestListenerUp
	var beforeListener []string
	for name, server := range policies {
		if deferredOAuthMount(server) {
			continue
		}
		beforeListener = append(beforeListener, name)
		worst += max(serveBudget, mcp.BoxInitTimeout(server))
	}
	slices.Sort(beforeListener)
	t.Logf("appliance servers mounted before the listener: %v; worst boot %v against aura's window %v", beforeListener, worst, windows["aura"])
	if worst > windows["aura"] {
		t.Errorf("aura's worst boot %v (servers %v) exceeds its health window %v: autoheal would restart a boot that cannot finish", worst, beforeListener, windows["aura"])
	}
}
