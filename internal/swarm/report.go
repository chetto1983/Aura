// Package swarm is the ephemeral per-call coordinator for CAP-03: it fans a set
// of goals out as LlmAgent workers, runs them in budget-bounded leak-safe waves,
// isolates per-child failures (a failed child becomes a report entry, siblings
// keep running — D-02), and collects an ordered []ChildReport. The engine is
// decoupled from the swarm_spawn tool (09-05 wires them) so it stays independently
// testable with agenttest.FakeClient.
package swarm

import (
	"encoding/json"
	"log/slog"
	"os"
	"slices"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/db"
)

// Status values a ChildReport can carry (D-15). They are model-readable: the
// parent LLM reads these off the collected report to decide aggregation / proxying.
// StatusRunning, StatusStalled and StatusDeadLetter (51-11, SWARM-12) name the
// three additional terminal-or-in-flight states: a background worker still in flight, a worker reaped by its
// own inactivity timer (D-03 -- a stall is final, not a special case of
// StatusFailed), and a job whose retry budget is exhausted.
const (
	StatusOK             = "ok"
	StatusFailed         = "failed"
	StatusNeedsUserInput = "needs_user_input"
	StatusRunning        = "running"
	StatusQueued         = "queued"
	StatusStalled        = "stalled"
	StatusDeadLetter     = "dead_letter"
	StatusCanceled       = "canceled"
)

// ChildReport is one worker's slot in the swarm result, ordered by goal index
// (D-15). ChildID is the deterministic flat worker id ("w1".."wN", D-16) — it
// contains no path separator so it is safe as both the worker SessionID suffix
// and the transcript filename (Pitfall 4). The needs_user_input fields
// (Question/Options/ToolCallID) carry the worker's ask_user pause payload (D-04)
// so the parent can proxy it via D-05. Goal and Attempts (51-11) are additive
// and omitempty, so a synchronous swarm that never sets them is byte-unchanged.
type ChildReport struct {
	GoalIndex  int      `json:"goal_index"`
	ChildID    string   `json:"child_id"`
	Status     string   `json:"status"`
	Summary    string   `json:"summary,omitempty"`
	Error      string   `json:"error,omitempty"`
	Question   string   `json:"question,omitempty"`
	Options    []string `json:"options,omitempty"`
	ToolCallID string   `json:"tool_call_id,omitempty"`
	Goal       string   `json:"goal,omitempty"`
	Attempts   int      `json:"attempts,omitempty"`
	// Title is the job's, the same in the report of each of its workers.
	Title string `json:"title,omitempty"`
	// Files are what the worker delivered, the oldest first.
	Files []ReportFile `json:"files,omitempty"`
	// Unread are the changes the person asked for that a finished worker never read.
	Unread []string `json:"unread_changes,omitempty"`
	// Changes are what the person asked for after a part that did not work was sent out.
	Changes []string `json:"changes,omitempty"`
	// QuestionClosed is a worker that ended because the person closed its question without an answer.
	QuestionClosed bool `json:"question_closed,omitempty"`

	askedForChange bool     // a call that may change state was asked: the delegation is not retried
	read           []string // the corrections the worker read, by id
	willRepeat     bool     // a new run would fail the same way: the delegation is not retried
}

// ReportFile is a file a worker delivered: stored already, and shown to the person only when Aura
// sends it.
type ReportFile struct {
	AssetID  string `json:"asset_id"`
	FileName string `json:"filename"`
}

// deliveredFile is the file an event delivered; false when it delivered none that was stored.
func deliveredFile(ev *agent.Event) (ReportFile, bool) {
	id, _ := ev.Actions.ArtifactDelta["asset_id"].(string)
	name, _ := ev.Actions.ArtifactDelta["filename"].(string)
	return ReportFile{AssetID: id, FileName: name}, id != "" && name != ""
}

// storable is a report Postgres takes: jsonb refuses the NUL that a worker relays from a binary file.
func storable(report ChildReport) ChildReport {
	report.Summary, report.Error = db.PostgresTextSafe(report.Summary), db.PostgresTextSafe(report.Error)
	report.Files = slices.Clone(report.Files)
	for i := range report.Files {
		report.Files[i].FileName = db.PostgresTextSafe(report.Files[i].FileName)
	}
	return report
}

// dumpTranscript appends ev (via Event.MarshalJSON, one JSON object per line) to
// <runDir>/<convID>/swarm/<childID>.jsonl. This is a SEPARATE direct write, NOT
// the tool-spillover sidecar (D-18, Pitfall 4): childID is the flat worker id (no
// slash), so the path is controlled and never model-traversable — hardened via the
// SAME transcriptDir/transcriptPath helpers (transcript_api.go) the SWARM-10 read
// surface validates against, so the write and read sides agree on one path rule. It
// is best-effort — a write error (including a rejected path) is logged and
// swallowed (return nil) so a dump failure never fails the swarm.
func dumpTranscript(runDir, convID, childID string, ev agent.Event) error {
	dir, err := transcriptDir(runDir, convID)
	if err != nil {
		slog.Warn("swarm transcript path rejected", "child", childID, "err", err)
		return nil
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		slog.Warn("swarm transcript mkdir failed", "child", childID, "err", err)
		return nil
	}
	line, err := ev.MarshalJSON()
	if err != nil {
		slog.Warn("swarm transcript marshal failed", "child", childID, "err", err)
		return nil
	}
	path, err := transcriptPath(runDir, convID, childID)
	if err != nil {
		slog.Warn("swarm transcript path rejected", "child", childID, "err", err)
		return nil
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // G304: path is built from validatePathSegment-hardened convID/childID, never model-traversable.
	if err != nil {
		slog.Warn("swarm transcript open failed", "child", childID, "err", err)
		return nil
	}
	defer func() { _ = f.Close() }()
	if _, err := f.Write(append(line, '\n')); err != nil {
		slog.Warn("swarm transcript write failed", "child", childID, "err", err)
		return nil
	}
	return nil
}

// marshalReports serializes the ordered reports to compact JSON for the swarm
// ToolResult body (the ONLY spillover path is the caller's tools.NewResult — D-15).
func marshalReports(reports []ChildReport) (string, error) {
	b, err := json.Marshal(reports)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
