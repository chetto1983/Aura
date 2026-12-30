package crm_test

import (
	"errors"
	osexec "os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/testenv"
)

// The CRM that this one replaced is named only where its name is data: in the documents, in the
// notes of the releases that had it, in the answers recorded from it, in the updater step that removes
// it and in the migrations that name its tables.
func TestNobodyNamesRelaticle(t *testing.T) {
	git := osexec.CommandContext(t.Context(), testenv.Executable(t, "git"), "grep", "-n", "-i", "-I", "relaticle", "--", ".",
		":!docs", ":!.planning", ":!prd.md",
		":!internal/crm/testdata/recorded",
		":!internal/crm/crmdb/migrations",
		":!CHANGELOG.md",
		":!deploy/aura-crm-cutover.sh", ":!scripts/lib/crm_cutover_machine.sh",
		":!scripts/aura_update_crm_cutover_test.sh", ":!scripts/aura_update_crm_restart_test.sh",
		":!internal/crm/old_name_test.go")
	git.Dir = "../.."
	found, err := git.CombinedOutput()
	// git grep ends with 1 when it finds nothing; anything else did not search.
	var ended *osexec.ExitError
	if errors.As(err, &ended) && ended.ExitCode() == 1 {
		return
	}
	if err != nil {
		t.Fatalf("git grep: %v\n%s", err, found)
	}
	// The installer calls the removal step by its name.
	hits := slices.DeleteFunc(strings.Split(strings.TrimSpace(string(found)), "\n"), func(hit string) bool {
		return strings.HasPrefix(hit, "scripts/install.sh:") && strings.HasSuffix(hit, ":stop_relaticle_helpers")
	})
	if len(hits) > 0 {
		t.Errorf("the old CRM's name is still here:\n%s", strings.Join(hits, "\n"))
	}
}
