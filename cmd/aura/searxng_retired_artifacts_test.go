package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// SearXNG left the stack on 2026-12-22: web_search answers through 4get, and the updater removes
// SearXNG's container and images from appliances (retire_searxng). Nothing may start it again,
// ship its files or ask an install for its secret.
func TestSearXNGIsRetired(t *testing.T) {
	root := repoRootForTest(t)
	for _, rel := range []string{
		"compose.yaml", ".env.example", "scripts/install.sh", "scripts/install_env.sh",
		"scripts/payload_manifest.txt", ".goreleaser.yaml", ".github/workflows/ci.yml",
	} {
		if strings.Contains(strings.ToLower(readProjectFile(t, root, rel)), "searxng") {
			t.Errorf("%s still names SearXNG", rel)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "searxng")); !os.IsNotExist(err) {
		t.Errorf("searxng/ is still in the tree (%v)", err)
	}
}
