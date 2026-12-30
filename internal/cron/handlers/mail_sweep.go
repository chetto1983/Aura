package handlers

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/mailfollow"
)

// mailSweepMaxDuration ends a mail sweep before the next one starts, five minutes on.
const mailSweepMaxDuration = 4 * time.Minute

// endSweep hands a mail sweep's notice to the dispatcher and ends its run. The notice is pushed as
// plain text and recorded framed, with what was told as data: it holds a sender's name and subject,
// and the record is what the cockpit draws and the agent reads on later turns. A quiet sweep tells
// nothing, which also keeps its counts off the push.
// A failure stays on the run's ledger: an outage would otherwise push one failure every five minutes.
func endSweep(job Job, out mailfollow.Outcome, err error) (string, error) {
	if job.Tell != nil {
		record := ""
		if out.Record != "" {
			var data bytes.Buffer
			enc := json.NewEncoder(&data)
			// As "\u003e", a ">" would end in a letter, which the frame's folding joins to an accent
			// after it: the data would no longer read. The frame escapes the character itself.
			enc.SetEscapeHTML(false)
			if jsonErr := enc.Encode(out.Told); jsonErr != nil {
				return out.Summary, quietSweepError{jsonErr}
			}
			record = agent.FrameFollowRecord(out.Record, strings.TrimSpace(data.String()))
		}
		job.Tell(out.Notice, record)
	}
	if err != nil {
		return out.Summary, quietSweepError{err}
	}
	return out.Summary, nil
}

// quietSweepError is a failed sweep that stays off the push and the record.
type quietSweepError struct{ err error }

func (e quietSweepError) Error() string { return e.err.Error() }

func (e quietSweepError) Unwrap() error { return e.err }

// SuppressSchedulerNotification keeps the failure out of the notification and the record.
func (quietSweepError) SuppressSchedulerNotification() bool { return true }
