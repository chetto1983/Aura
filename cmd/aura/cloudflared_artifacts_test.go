package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

// The tunnel's routes live in the Cloudflare account, so what the sidecar can reach is decided
// here and not by them (F-1). The gateway goes first: it is inside the network whose port 8080 the
// next rule accepts, and it is the host.
func TestTunnelFloorLeavesOnlyCaddyAndTheInternet(t *testing.T) {
	var document struct {
		Services map[string]struct {
			CapDrop  []string `yaml:"cap_drop"`
			CapAdd   []string `yaml:"cap_add"`
			Networks any      `yaml:"networks"`
			Ports    []string `yaml:"ports"`
			Volumes  []string `yaml:"volumes"`
			Command  any      `yaml:"command"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(readProjectFile(t, repoRootForTest(t), "compose.yaml")), &document); err != nil {
		t.Fatalf("parse compose.yaml: %v", err)
	}
	floor := document.Services["aura-tunnel-floor"]
	if !slices.Equal(floor.CapDrop, []string{"ALL"}) || !slices.Equal(floor.CapAdd, []string{"NET_ADMIN"}) {
		t.Errorf("floor capabilities: drop %v, add %v; want ALL and NET_ADMIN", floor.CapDrop, floor.CapAdd)
	}
	if networks := fmt.Sprint(floor.Networks); networks != "[aura-tunnel]" || len(floor.Ports)+len(floor.Volumes) != 0 {
		t.Errorf("floor networks %v, ports %v, volumes %v; want aura-tunnel alone", networks, floor.Ports, floor.Volumes)
	}
	_, applied, _ := strings.Cut(fmt.Sprint(floor.Command), "nft -f - <<RULES\n")
	rules, _, _ := strings.Cut(applied, "RULES\n")
	want := `table inet aura_tunnel {
  chain output {
    type filter hook output priority 0; policy accept;
    oifname "lo" accept
    ct state established,related accept
    ip daddr $$gateway counter drop
    ip daddr & $$netmask == $$network tcp dport 8080 accept
    ip daddr { 10.0.0.0/8, 100.64.0.0/10, 169.254.0.0/16, 172.16.0.0/12, 192.168.0.0/16 } counter drop
    ip6 daddr { fc00::/7, fe80::/10 } counter drop
  }
}
`
	if rules != want {
		t.Errorf("floor rules:\n%s\nwant:\n%s", rules, want)
	}
}

func TestCloudflaredPackagingBoundary(t *testing.T) {
	root := repoRootForTest(t)
	compose := readProjectFile(t, root, "compose.yaml")
	service := composeServiceBlock(t, compose, "aura-cloudflared")
	for _, required := range []string{"user: \"65532:65532\"", "read_only: true", "cap_drop: [ALL]", "no-new-privileges:true", "aura-cloudflared-state:/state:ro", "network_mode: \"service:aura-tunnel-floor\"", "restart: true", "healthcheck", "mem_limit:", "pids_limit:", "cpus:"} {
		if !strings.Contains(service, required) {
			t.Errorf("sidecar lacks %s", required)
		}
	}
	for _, forbidden := range []string{"ports:", "environment:", "docker.sock", "networks:", "cap_add", "privileged:", "POSTGRES", "AURA_DB_"} {
		if strings.Contains(service, forbidden) {
			t.Errorf("sidecar contains %s", forbidden)
		}
	}
	if !strings.Contains(composeServiceBlock(t, compose, "aura"), "aura-cloudflared-state:/var/lib/aura/cloudflared") {
		t.Fatal("Aura cannot write projection")
	}
	for _, name := range []string{"aura", "postgres"} {
		if strings.Contains(composeServiceBlock(t, compose, name), "aura-tunnel") {
			t.Fatalf("%s joins tunnel network", name)
		}
	}
	if !strings.Contains(composeServiceBlock(t, compose, "caddy"), "- aura-tunnel") {
		t.Fatal("Caddy cannot receive tunnel traffic")
	}
	dockerfile := readProjectFile(t, root, "docker/cloudflared/Dockerfile")
	// The upstream binary must be a dated release pinned by digest. Which release is
	// Dependabot's to move, so the test asserts the pin's shape, not one version.
	if !regexp.MustCompile(`(?m)^FROM cloudflare/cloudflared:\d{4}\.\d+\.\d+@sha256:[0-9a-f]{64}$`).MatchString(dockerfile) {
		t.Error("image does not pin cloudflare/cloudflared to a release digest")
	}
	for _, required := range []string{"USER 65532:65532", "CGO_ENABLED=0", "GOARCH=$TARGETARCH", "healthcheck"} {
		if !strings.Contains(dockerfile, required) {
			t.Errorf("image lacks %s", required)
		}
	}
	for _, rel := range []string{"caddy/Caddyfile", "caddy/Caddyfile.domain"} {
		text := readProjectFile(t, root, rel)
		if strings.Count(text, "(aura_frontdoor) {") != 1 || !strings.Contains(text, "http://:8080 {\n\trequest_header X-Aura-Remote-Ingress tunnel\n\timport aura_frontdoor\n}") {
			t.Fatalf("%s does not share routing", rel)
		}
		if !strings.Contains(text, "request_header -X-Aura-Remote-Ingress") {
			t.Fatalf("%s permits spoofed direct-ingress acceptance", rel)
		}
		if strings.Count(text, "reverse_proxy garage:3900") != 1 {
			t.Fatalf("%s duplicates object-store route", rel)
		}
	}
}
