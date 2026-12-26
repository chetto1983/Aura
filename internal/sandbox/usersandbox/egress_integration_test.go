//go:build docker_integration

// egress_integration_test.go proves SBX-04 egress enforcement against a LIVE dockerd: the
// always-on filter-table floor lets a box reach the public internet but DROPs the tenancy
// boundary (RFC1918 + the 169.254.169.254 metadata IP + the shared-services bridge), the
// sidecar carries CAP_NET_ADMIN while the box never does, and the sidecar is torn down with
// the box (no orphan). The DROP assertions are meaningful ONLY on a native-Linux
// non-masquerading bridge — Docker Desktop/WSL vpnkit NATs around any nftables rule
// (37-RESEARCH Pitfall 3) — so testenv.EnforcingBridge makes them informational-only
// locally and MANDATORY (t.Fatal on a non-Linux daemon) under $CI (no-skip-as-green).
//
// These backend-level tests prove the floor DROPs against a hand-built DockerBackend; the
// COMPOSITION-ROOT end-to-end proof (the floor is launched via cmd/aura's buildSandboxRouter ->
// Route, the production path) is cmd/aura's TestBuildSandboxRouter_LaunchesEgressFloor (SBX-04,
// plan 37-10) — the two together prove both that the floor enforces and that the shipped binary
// reaches it.

package usersandbox

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/testenv"
	"github.com/moby/moby/client"
)

// egressTestImage is the aura-egress sidecar image the enforcement tier launches. It defaults
// to the local build tag and is overridable so a live run can point at a digest-pinned ref.
// The native-Linux CI builds `aura-egress:build` (docker/aura-egress/Dockerfile) and sets
// AURA_EGRESS_TEST_IMAGE before running this tier.
func egressTestImage() string {
	if v := strings.TrimSpace(os.Getenv("AURA_EGRESS_TEST_IMAGE")); v != "" {
		return v
	}
	return "aura-egress:latest"
}

// publicProbeAttempts bounds the retries of a public reachability probe: example.com is a
// third-party host, so one failed fetch is not evidence that the floor over-blocked. A DROP
// fails every attempt.
const publicProbeAttempts = 3

// boxWget reports whether the box can fetch url over HTTP within tmo seconds, and what wget
// printed. A DROPped destination hangs until the timeout and prints nothing; busybox wget
// prints its errors even with -q ("bad address", "Connection refused", the HTTP status), so a
// fast failure says why. Wrapped in busybox `timeout` so a dropped target can never wedge the test.
func boxWget(t *testing.T, cli *client.Client, containerID, url string, tmo int) (bool, string) {
	t.Helper()
	cmd := []string{"/bin/sh", "-c", fmt.Sprintf("timeout %d wget -T %d -q -O /dev/null %s 2>&1", tmo+2, tmo, url)}
	out, code := rawExec(t, cli, containerID, cmd)
	return code == 0, strings.TrimSpace(out)
}

// requireBoxReachesPublic fails the test, with every attempt's wget output, when the box cannot
// fetch a public url in publicProbeAttempts tries.
func requireBoxReachesPublic(t *testing.T, cli *client.Client, containerID, url, failure string) {
	t.Helper()
	var attempts []string
	for i := 1; i <= publicProbeAttempts; i++ {
		ok, out := boxWget(t, cli, containerID, url, 6)
		if ok {
			return
		}
		if out == "" {
			out = "no output (timed out)"
		}
		attempts = append(attempts, fmt.Sprintf("attempt %d: %s", i, out))
		if i < publicProbeAttempts {
			time.Sleep(2 * time.Second)
		}
	}
	t.Fatalf("%s; %s", failure, strings.Join(attempts, "; "))
}

// inspectCapAdd returns the CapAdd list of a container by id-or-name.
func inspectCapAdd(t *testing.T, cli *client.Client, ref string) []string {
	t.Helper()
	ins, err := cli.ContainerInspect(context.Background(), ref, client.ContainerInspectOptions{})
	if err != nil {
		t.Fatalf("inspect %q: %v", ref, err)
	}
	if ins.Container.HostConfig == nil {
		t.Fatalf("inspect %q: nil HostConfig", ref)
	}
	return ins.Container.HostConfig.CapAdd
}

// TestEgress_FloorDropsInternal is the SBX-04 enforcement proof: with the always-on sidecar,
// the box reaches the public internet (D-04) but is DROPPED from RFC1918 / the metadata IP /
// the shared-services bridge (D-05). It also asserts the cap placement (NET_ADMIN on the
// sidecar, never the box) and that Suspend retains the sidecar (stopped) while Stop removes it
// with no orphan. DROP assertions run native-Linux/CI only (Pitfall 3).
func TestEgress_FloorDropsInternal(t *testing.T) {
	testenv.Dockerd(t)
	testenv.EnforcingBridge(t)
	cli := newTestDockerClient(t)
	backend := NewDockerBackend(cli, testBoxImage(), testLimits(), WithEgress(egressTestImage()))
	ctx := context.Background()

	id := uniqueIdentity(t, "egress-floor")
	spec := SandboxSpec{IdentityID: id}
	h, err := backend.Resolve(ctx, spec)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	t.Cleanup(func() { _ = backend.Stop(context.Background(), h) })

	// Cap placement (D-07): NET_ADMIN on the sidecar, NEVER on the box.
	if caps := inspectCapAdd(t, cli, h.ContainerID); len(caps) != 0 {
		t.Fatalf("box must carry no added capabilities, got CapAdd=%v", caps)
	}
	sidecar := egressName(id)
	if caps := inspectCapAdd(t, cli, sidecar); !hasCap(caps, capNetAdmin) {
		t.Fatalf("sidecar must carry %s, got CapAdd=%v", capNetAdmin, caps)
	}
	sins, err := cli.ContainerInspect(ctx, sidecar, client.ContainerInspectOptions{})
	if err != nil {
		t.Fatalf("inspect sidecar: %v", err)
	}
	if sins.Container.HostConfig == nil || string(sins.Container.HostConfig.NetworkMode) != "container:"+h.ContainerID {
		t.Fatalf("sidecar must share the box netns via container:%s, got %v", h.ContainerID, sins.Container.HostConfig)
	}
	if sins.Container.State == nil || !sins.Container.State.Running {
		t.Fatalf("sidecar must be running, state=%+v", sins.Container.State)
	}

	// Full public internet (D-04): a public HTTP host is reachable.
	requireBoxReachesPublic(t, cli, h.ContainerID, "http://example.com",
		"box must reach the public internet (example.com) — floor over-blocked public egress")

	// Tenancy boundary (D-05): every internal target is DROPPED (unreachable).
	for _, target := range []string{
		"http://10.0.0.1",        // RFC1918 10/8
		"http://169.254.169.254", // cloud-metadata IP
		"http://172.18.0.1",      // shared-services bridge
	} {
		if ok, _ := boxWget(t, cli, h.ContainerID, target, 4); ok {
			t.Fatalf("box reached internal target %q — the tenancy floor did not DROP it (SBX-04 breach)", target)
		}
	}

	// Suspend retains the sidecar (stopped, not removed) so Resume can restart it.
	if err := backend.Suspend(ctx, h); err != nil {
		t.Fatalf("suspend: %v", err)
	}
	ss, err := cli.ContainerInspect(ctx, sidecar, client.ContainerInspectOptions{})
	if err != nil {
		t.Fatalf("inspect sidecar after suspend: %v", err)
	}
	if ss.Container.State == nil || ss.Container.State.Running {
		t.Fatalf("sidecar must be stopped (retained) after suspend, state=%+v", ss.Container.State)
	}

	// Stop removes the sidecar with the box — no orphan.
	if err := backend.Stop(ctx, h); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if containerExists(t, cli, sidecar) {
		t.Fatalf("egress sidecar %q must be gone after Stop (no orphan)", sidecar)
	}
}

// hasCap reports whether caps contains want, tolerant of Docker's capability normalization:
// the daemon returns caps in the canonical "CAP_NET_ADMIN" form on inspect even when the
// container was created with the short "NET_ADMIN" name (moby v0.4.1 / Docker 29+). Comparing
// the CAP_-stripped forms keeps the D-07 security assertion (NET_ADMIN on the sidecar) exact
// while robust to the daemon's string form.
func hasCap(caps []string, want string) bool {
	want = strings.TrimPrefix(want, "CAP_")
	for _, c := range caps {
		if strings.TrimPrefix(c, "CAP_") == want {
			return true
		}
	}
	return false
}

// A box removed outside Aura leaves its sidecar pointing at a netns that is gone: the next
// Resolve replaces the sidecar instead of failing on it for good.
func TestEgress_ASidecarLeftByAGoneBoxIsReplaced(t *testing.T) {
	testenv.Dockerd(t)
	cli := newTestDockerClient(t)
	backend := NewDockerBackend(cli, testBoxImage(), testLimits(), WithEgress(egressTestImage()))
	ctx := context.Background()
	spec := SandboxSpec{IdentityID: uniqueIdentity(t, "egress-orphan")}
	first, err := backend.Resolve(ctx, spec)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if _, err := cli.ContainerRemove(ctx, first.ContainerID, client.ContainerRemoveOptions{Force: true}); err != nil {
		t.Fatalf("remove the box by hand: %v", err)
	}
	second, err := backend.Resolve(ctx, spec)
	if err != nil {
		t.Fatalf("resolve after the box was removed: %v", err)
	}
	t.Cleanup(func() { _ = backend.Stop(context.Background(), second) })
	sins, err := cli.ContainerInspect(ctx, egressName(spec.IdentityID), client.ContainerInspectOptions{})
	if err != nil {
		t.Fatalf("inspect sidecar: %v", err)
	}
	if got := string(sins.Container.HostConfig.NetworkMode); got != "container:"+second.ContainerID {
		t.Fatalf("sidecar shares %s, want the new box's netns container:%s", got, second.ContainerID)
	}
}
