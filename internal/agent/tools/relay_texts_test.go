package tools

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// relayPhrases are the texts that once told the model to carry an approval to the operator
// through ask_user. The host parks the call and asks on its own card now, so no tool may say
// them. A choice directive (a delivery channel, Telegram recipients) still relays through
// ask_user(kind=choice): it is a question, not an approval.
var relayPhrases = []string{
	`Call ask_user with kind="approval"`,
	"Call ask_user with kind=approval",
	"_approval_required",
	"again with exactly the arguments",
}

func TestNoToolTellsTheModelToRelayAnApproval(t *testing.T) {
	for _, spec := range loadManifestFixture(t) {
		text := spec.Description + string(spec.Parameters)
		for _, phrase := range relayPhrases {
			if strings.Contains(text, phrase) {
				t.Errorf("manifest entry %s says %q", spec.Name, phrase)
			}
		}
	}
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, phrase := range relayPhrases {
			if strings.Contains(string(src), phrase) {
				t.Errorf("%s says %q", path, phrase)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk internal/: %v", err)
	}
}
