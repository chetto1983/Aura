package main

import (
	"regexp"
	"strings"
	"testing"
)

const decideService = "aura-llama-decide"

// firstModelPath finds the first literal `-m <gguf>` in compose.yaml, which must stay the embedding
// sidecar's (container_artifacts_test.go pins that it matches the installer's path).
var firstModelPath = regexp.MustCompile(`(?m)^\s+- -m\n\s+- (/\S+\.gguf)\s*$`)

var composeFilesWithLlamaPin = []string{
	"compose.yaml",
	"compose.cpu.yaml",
	"compose.vulkan.yaml",
	".github/compose.ci-cache.yaml",
}

func TestDecideSidecarIsOptionalAndPinnedToTheStacksLlamaBuild(t *testing.T) {
	root := repoRootForTest(t)
	compose := readProjectFile(t, root, "compose.yaml")
	block := composeServiceBlock(t, compose, decideService)

	if !regexp.MustCompile(`(?m)^    profiles: \[localdecide\]\s*$`).MatchString(block) {
		t.Fatalf("%s must sit behind the localdecide profile alone:\n%s", decideService, block)
	}
	if strings.Contains(composeServiceBlock(t, compose, "aura"), decideService+":") {
		t.Fatalf("aura must not depend on the optional %s", decideService)
	}
	for _, want := range []string{"--alias", "d1-3B-Q4_K_M", "/root/.cache/llama.cpp/d1-3B-Q4_K_M.gguf", `${AURA_EMBED_NGL:-99}`, "127.0.0.1:8085:8085"} {
		if !strings.Contains(block, want) {
			t.Fatalf("%s is missing %q:\n%s", decideService, want, block)
		}
	}

	for _, file := range composeFilesWithLlamaPin {
		pinned := composeServiceBlock(t, readProjectFile(t, root, file), decideService)
		// The release itself, the same in every file, is TestThirdPartyImagesArePinnedWhereTheUpdaterDeliversThem's.
		if !regexp.MustCompile(`(?m)image: ghcr\.io/ggml-org/llama\.cpp:server(-[a-z]+)?-v\d+\.\d+\.\d+@sha256:[0-9a-f]{64}\s*$`).MatchString(pinned) {
			t.Fatalf("%s must pin %s to the stack's llama.cpp release and digest:\n%s", file, decideService, pinned)
		}
	}
}

func TestAuraForwardsTheDecideAddressAndNoKey(t *testing.T) {
	root := repoRootForTest(t)
	aura := composeServiceBlock(t, readProjectFile(t, root, "compose.yaml"), "aura")

	if !strings.Contains(aura, "AURA_DECIDE_BASE_URL: ${AURA_DECIDE_BASE_URL:-}") {
		t.Fatalf("aura must forward AURA_DECIDE_BASE_URL, empty when the installer wrote none:\n%s", aura)
	}
	for line := range strings.SplitSeq(aura, "\n") {
		if strings.Contains(line, "AURA_DECIDE") && strings.Contains(strings.ToUpper(line), "KEY") {
			t.Fatalf("aura must forward no decision-model key, found %q", line)
		}
	}
}

func TestEmbeddingGGUFIsStillTheFirstModelCompose(t *testing.T) {
	root := repoRootForTest(t)
	compose := readProjectFile(t, root, "compose.yaml")
	first := firstModelPath.FindStringSubmatch(compose)
	if first == nil || !strings.HasSuffix(first[1], "embeddinggemma-300M-Q8_0.gguf") {
		t.Fatalf("the first literal -m in compose.yaml must be the embedding model, got %v", first)
	}
}
