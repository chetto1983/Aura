package agent

import (
	"fmt"
	"regexp"

	"github.com/chetto1983/aura/internal/steer"
)

// JobRecord is an ended background job as the conversation keeps it: its author line, then the
// workers' report in the untrusted envelope. The envelope's nonce is minted once and stored, so
// every reload replays the same bytes.
func JobRecord(title, report string) string {
	return fmt.Sprintf("[Background job %q]\n\n", title) + FrameUntrustedPromptContent(steer.SourceWorker, report)
}

// JobFile is a file of a job's report, as the model reads it: what send_file takes, and its name.
func JobFile(name, assetID string) string { return "- " + name + " (asset_id: " + assetID + ")" }

var (
	// jobAuthorLine matches JobRecord's first line, where alone it is Aura's: a report that opens
	// with a line like it is still in its frame.
	jobAuthorLine = regexp.MustCompile(`\A\[Background job "(?:[^"\\\n]|\\.)*"\]\n\n`)
	jobFileID     = regexp.MustCompile(`(?m)^(- .*) \(asset_id: [0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}\)$`)
)

// withoutJobIDs is a job's report for a person: its files by name alone.
func withoutJobIDs(report string) string { return jobFileID.ReplaceAllString(report, "$1") }
