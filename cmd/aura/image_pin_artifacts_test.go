package main

import (
	"regexp"
	"strings"
	"testing"
)

// An edge appliance takes compose.yaml and its overlays from its aura image on every update
// tick, so a version pinned there reaches the whole fleet -- but only when nothing on the host
// outranks the pin, and only when it is a version at all. Measured 2026-09-14 on the mini PC:
// the installer had written POSTGRES_IMAGE and AURA_EMBED_IMAGE into .env, where they
// outranked compose's defaults, and the llama.cpp/whisper/kokoro defaults were moving tags no
// update ever re-pulled -- the embedding sidecar ran llama.cpp b10884 while b10951 was out.
func TestThirdPartyImagesArePinnedWhereTheUpdaterDeliversThem(t *testing.T) {
	root := repoRootForTest(t)
	files := map[string]string{}
	for _, rel := range composeFilesWithLlamaPin {
		files[rel] = readProjectFile(t, root, rel)
	}

	// One llama.cpp everywhere: a release tag with its index digest, one version across CUDA,
	// Vulkan, CPU and CI, each file on its own variant, and one reference per variant, so a
	// digest moved in one file and not in another fails here.
	versions, variants := map[string][]string{}, map[string]string{}
	home, others := imageHomes(t, root)
	homes := append([]string{home}, others...)
	for rel, contents := range files {
		for _, match := range composeImageLine.FindAllStringSubmatch(contents, -1) {
			ref := composeDefault(match[1])
			if !isThirdPartyImage(ref, homes) {
				continue
			}
			if !isPinnedImage(ref) {
				t.Errorf("%s: %s rides a moving tag, which no update re-pulls and no fleet can verify", rel, match[1])
			}
			if pin := llamaPin.FindStringSubmatch(ref); pin != nil {
				versions[pin[2]] = append(versions[pin[2]], rel)
				checkLlamaVariant(t, rel, ref, pin[1], variants)
			} else if strings.Contains(ref, "llama.cpp:") {
				t.Errorf("%s: %s is not a llama.cpp release tag pinned by its index digest", rel, match[1])
			}
		}
	}
	switch {
	case len(versions) == 0:
		t.Error("no llama.cpp release is pinned in the compose files")
	case len(versions) > 1:
		t.Errorf("the stack runs more than one llama.cpp version, so CUDA, Vulkan, CPU and CI hosts do not test the same server: %v", versions)
	}
	// Each variant is its own image. A digest shared by two tags is one variant's build pasted
	// onto the other's tag, which Docker would run, since it resolves by digest alone.
	owner := map[string]string{}
	for variant, ref := range variants {
		digest := llamaPin.FindStringSubmatch(ref)[3]
		if other, ok := owner[digest]; ok {
			t.Errorf("%s and %s are pinned to the same digest %s", other, variant, digest)
		}
		owner[digest] = variant
	}
	// ci.yml starts the embedding sidecar and a vision server outside any compose file.
	const workflow = ".github/workflows/ci.yml"
	used := regexp.MustCompile(`ghcr\.io/ggml-org/llama\.cpp:[^\s"'}]+`)
	for _, ref := range used.FindAllString(readProjectFile(t, root, workflow), -1) {
		pin := llamaPin.FindStringSubmatch(ref)
		if pin == nil {
			t.Errorf("%s: %s is not a llama.cpp release tag pinned by its index digest", workflow, ref)
			continue
		}
		checkLlamaVariant(t, workflow, ref, pin[1], variants)
	}
}

// llamaPin is a llama.cpp release tag with its index digest: variant, version, digest.
var llamaPin = regexp.MustCompile(`^ghcr\.io/ggml-org/llama\.cpp:(server(?:-cuda|-vulkan)?)-(v\d+\.\d+\.\d+)@(sha256:[0-9a-f]{64})$`)

// llamaVariantOf is the llama.cpp image each file runs: compose.yaml is the CUDA default, each
// overlay swaps in its backend, and CI's runners have no GPU.
var llamaVariantOf = map[string]string{
	"compose.yaml":                  "server-cuda",
	"compose.cpu.yaml":              "server",
	"compose.vulkan.yaml":           "server-vulkan",
	".github/compose.ci-cache.yaml": "server",
	".github/workflows/ci.yml":      "server",
}

// checkLlamaVariant holds a file to its own variant, and the variant to one reference.
func checkLlamaVariant(t *testing.T, rel, ref, variant string, variants map[string]string) {
	t.Helper()
	if want := llamaVariantOf[rel]; variant != want {
		t.Errorf("%s: %s is the %s image, but this file runs %s", rel, ref, variant, want)
	}
	if seen, ok := variants[variant]; ok && seen != ref {
		t.Errorf("%s: %s differs from the %s pinned elsewhere", rel, ref, seen)
	}
	variants[variant] = ref
}

// Dependabot proposes a newer image only for a tag it can compare (dependabot-core 198c21e0d,
// docker/lib/dependabot/docker/tag.rb). A SearXNG date-hash tag whose hash starts with a digit
// opens no PR at all, and an alpine3.NN suffix must match exactly, so a new Alpine stops
// Postgres's PRs: both stalled for a month before (spec 2026-11-30-sidecar-update-tracking,
// Q2). The shape is the contract, not the version, so a correct bump stays green. Postgres is
// held to 18: a major is a data-directory upgrade (pg_upgrade), never a pin change, and CI starts
// on a fresh volume, so nothing else would turn a 19.x PR red if the dependabot.yml ignore missed.
// ArcadeDB runs its native image: tag.rb at 2e9740c20 reads 26.12.1-native as version 26.12.1
// with suffix -native, and compares it only with another -native tag, so a release moves the pin
// and never swaps it for the JVM image (measured 2026-12-11).
func TestComposePinsDependabotCanMove(t *testing.T) {
	compose := readProjectFile(t, repoRootForTest(t), "compose.yaml")
	for repo, shape := range map[string]string{
		"ghcr.io/searxng/searxng": `^ghcr\.io/searxng/searxng:latest@sha256:[0-9a-f]{64}$`,
		"postgres":                `^postgres:18\.\d+-alpine@sha256:[0-9a-f]{64}$`,
		"arcadedata/arcadedb":     `^arcadedata/arcadedb:\d+\.\d+\.\d+-native@sha256:[0-9a-f]{64}$`,
		"willfarrell/autoheal":    `^willfarrell/autoheal:latest@sha256:[0-9a-f]{64}$`,
	} {
		refs := composeImages(compose, repo)
		if len(refs) == 0 {
			t.Errorf("compose.yaml runs no %s image", repo)
		}
		for _, ref := range refs {
			if !regexp.MustCompile(shape).MatchString(ref) {
				t.Errorf("compose.yaml pins %s, which Dependabot cannot move (spec 2026-11-30-sidecar-update-tracking, Q2): want %s", ref, shape)
			}
		}
	}
}

// Garage refuses RPC between mismatched versions (docker/aura/Dockerfile), so the bootstrap
// CLI baked into the aura image is the server's version. Dependabot moves compose.yaml alone
// (the docker entry ignores garage), and this is what turns that PR red until the Dockerfile
// moves with it.
func TestGarageBootstrapCLIMatchesTheServerPin(t *testing.T) {
	root := repoRootForTest(t)
	cli := regexp.MustCompile(`(?m)^FROM dxflrs/garage:(\S+) AS garagebin$`).
		FindStringSubmatch(readProjectFile(t, root, "docker/aura/Dockerfile"))
	server := regexp.MustCompile(`\$\{AURA_GARAGE_IMAGE:-dxflrs/garage:([^}\s]+)\}`).
		FindStringSubmatch(readProjectFile(t, root, "compose.yaml"))
	if cli == nil || server == nil {
		t.Fatalf("want a garage tag in both files: compose.yaml %v, docker/aura/Dockerfile %v", server, cli)
	}
	if server[1] != cli[1] {
		t.Errorf("garage server is %s in compose.yaml but the bootstrap CLI is %s in docker/aura/Dockerfile: move both in this PR", server[1], cli[1])
	}
}

var composeImageLine = regexp.MustCompile(`(?m)^\s+image:\s*(\S+)\s*$`)

// WhatsApp rode the fork's moving `latest` with `pull_policy: always`, so a fork push reached
// appliances before any Aura release had run it, the way the PIM's did on 2026-11-23 (spec
// 2026-11-30-sidecar-update-tracking, Q3). It is one release digest now, which Dependabot moves,
// and CI runs that same image. A Dependabot bump of compose.yaml alone goes red here by design:
// its message names the file to move in the same PR.
func TestTheWhatsAppImageIsPinnedEverywhere(t *testing.T) {
	root := repoRootForTest(t)
	refs := composeImages(readProjectFile(t, root, "compose.yaml"), "ghcr.io/chetto1983/whatsapp-mcp")
	if len(refs) != 1 {
		t.Fatalf("compose.yaml has %d whatsapp-mcp image lines, want 1: %v", len(refs), refs)
	}
	ref := refs[0]
	if !regexp.MustCompile(`^ghcr\.io/chetto1983/whatsapp-mcp:\d+\.\d+\.\d+@sha256:[0-9a-f]{64}$`).MatchString(ref) {
		t.Fatalf("compose.yaml runs WhatsApp as %q, want ghcr.io/chetto1983/whatsapp-mcp:<release>@sha256:<digest>", ref)
	}
	published := regexp.MustCompile(`ghcr\.io/chetto1983/whatsapp-mcp[:@][^\s"'}]+`)
	for _, rel := range []string{".github/workflows/ci.yml", "scripts/mcp_live_integration.sh"} {
		contents := readProjectFile(t, root, rel)
		if !strings.Contains(contents, ref) {
			t.Errorf("%s does not name the pinned WhatsApp image %s", rel, ref)
		}
		for _, used := range published.FindAllString(contents, -1) {
			if used != ref {
				t.Errorf("%s runs WhatsApp as %s: move %s to the compose pin %s in this PR", rel, used, rel, ref)
			}
		}
	}
	if strings.Contains(readProjectFile(t, root, "scripts/install_env.sh"), "AURA_WHATSAPP_MCP_IMAGE") {
		t.Error("scripts/install_env.sh still writes AURA_WHATSAPP_MCP_IMAGE, which would outrank the pin on every edge appliance")
	}
}

// composeImages returns the default reference of every compose image line of repo.
func composeImages(compose, repo string) []string {
	var refs []string
	for _, match := range composeImageLine.FindAllStringSubmatch(compose, -1) {
		ref := composeDefault(match[1])
		if strings.HasPrefix(ref, repo+":") || strings.HasPrefix(ref, repo+"@") {
			refs = append(refs, ref)
		}
	}
	return refs
}

// The update timer deletes RETIRED_ENV_KEYS from every appliance's .env. A compose file that
// still reads one would let the stale value outrank its pin again, and a template line or an
// installer write would put the key straight back on the next install.
func TestRetiredEnvKeysStayRetired(t *testing.T) {
	root := repoRootForTest(t)
	declared := regexp.MustCompile(`(?m)^RETIRED_ENV_KEYS=\(([^)]*)\)`).
		FindStringSubmatch(readProjectFile(t, root, "deploy/aura-image-update.sh"))
	if declared == nil || len(strings.Fields(declared[1])) == 0 {
		t.Fatal("deploy/aura-image-update.sh declares no RETIRED_ENV_KEYS")
	}
	envExample := readProjectFile(t, root, ".env.example")
	installers := map[string]string{
		"scripts/install.sh":     readProjectFile(t, root, "scripts/install.sh"),
		"scripts/install_env.sh": readProjectFile(t, root, "scripts/install_env.sh"),
	}
	for key := range strings.FieldsSeq(declared[1]) {
		for _, rel := range []string{"compose.yaml", "compose.vulkan.yaml", "compose.cpu.yaml"} {
			if strings.Contains(readProjectFile(t, root, rel), "${"+key) {
				t.Errorf("%s reads ${%s}, which outranks the pin on every host that still has it", rel, key)
			}
		}
		if hasActiveEnvAssignment(envExample, key) {
			t.Errorf(".env.example sets %s, which the update timer removes from every appliance", key)
		}
		written := regexp.MustCompile(`(?m)(\b(set_env_value|ensure_env_default)\s+` + key + `\b|^` + key + `=)`)
		for rel, installer := range installers {
			if written.MatchString(installer) {
				t.Errorf("%s writes %s, which the update timer removes from every appliance", rel, key)
			}
		}
	}
}

// composeDefault resolves ${VAR:-default} to the default a host without VAR runs.
func composeDefault(ref string) string {
	if strings.HasPrefix(ref, "${") && strings.HasSuffix(ref, "}") {
		if _, fallback, ok := strings.Cut(ref[2:len(ref)-1], ":-"); ok {
			return fallback
		}
	}
	return ref
}

// Repo-built images ride the edge channel's moving tags on purpose, published and pulled by
// the same pipeline, under any image home the updater knows; locally built ones are named aura*.
func isThirdPartyImage(ref string, homes []string) bool {
	if strings.HasPrefix(ref, "aura") {
		return false
	}
	for _, h := range homes {
		if strings.HasPrefix(ref, h+"/") {
			return false
		}
	}
	return true
}

// A digest is a pin; so is a tag carrying a version number. latest, server-cuda and their kind
// carry none.
func isPinnedImage(ref string) bool {
	if strings.Contains(ref, "@sha256:") {
		return true
	}
	name := ref[strings.LastIndex(ref, "/")+1:]
	_, tag, ok := strings.Cut(name, ":")
	return ok && strings.ContainsAny(tag, "0123456789")
}

// The fork's main reached appliances on 2026-11-23 before the Aura release that matched it,
// because the PIM rode a moving tag. It is one immutable sha now, and every script and CI job
// that runs a PIM runs that same sha -- an image tested is the image shipped.
func TestThePIMImageIsPinnedEverywhere(t *testing.T) {
	root := repoRootForTest(t)
	compose := readProjectFile(t, root, "compose.yaml")
	pinned := regexp.MustCompile(`(?m)^\s+image:\s*(\S+aura-pim-mcp\S*)\s*$`).FindStringSubmatch(compose)
	if pinned == nil {
		t.Fatal("compose.yaml has no aura-pim-mcp image line")
	}
	ref := composeDefault(pinned[1])
	if !regexp.MustCompile(`^ghcr\.io/chetto1983/aura-pim-mcp:[0-9a-f]{40}$`).MatchString(ref) {
		t.Fatalf("compose.yaml runs the PIM as %q, want ghcr.io/chetto1983/aura-pim-mcp:<40-hex sha>", ref)
	}
	// Every reference counts, not just one per file: ci.yml starts the PIM in several jobs, and
	// a job left on another sha would otherwise pass as long as one job named the pin.
	published := regexp.MustCompile(`ghcr\.io/chetto1983/aura-pim-mcp[:@][^\s"'}]+`)
	for _, rel := range []string{
		".github/workflows/ci.yml", "scripts/mcp_live_integration.sh", "scripts/pim_mail_e2e.sh",
		"scripts/pim_tls_mail_up.sh", ".claude/skills/aura-model-in-the-loop/pim_up.sh",
	} {
		contents := readProjectFile(t, root, rel)
		if !strings.Contains(contents, ref) {
			t.Errorf("%s does not name the pinned PIM image %s", rel, ref)
		}
		for _, used := range published.FindAllString(contents, -1) {
			if used != ref {
				t.Errorf("%s runs the PIM as %s, not the pinned %s", rel, used, ref)
			}
		}
		for _, moving := range []string{"aura-pim-mcp:latest", "aura-pim-mcp:sidecar"} {
			if strings.Contains(contents, moving) {
				t.Errorf("%s runs the PIM on the moving tag %s", rel, moving)
			}
		}
	}
}
