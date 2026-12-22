package handlers

import (
	"time"

	"github.com/chetto1983/aura/internal/agent"
)

// mailSweepMaxDuration ends a mail sweep before the next one starts, five minutes on.
const mailSweepMaxDuration = 4 * time.Minute

// endSweep hands a mail sweep's notice to the dispatcher and ends its run. The notice is pushed as
// plain text and recorded framed: it holds a sender's name and subject, and the record is what the
// agent reads on later turns. A quiet sweep tells nothing, which also keeps its counts off the push.
// A failure stays on the run's ledger: an outage would otherwise push one failure every five minutes.
func endSweep(job Job, notice, summary string, err error) (string, error) {
	if job.Tell != nil {
		record := ""
		if notice != "" {
			record = agent.FrameUntrustedPromptContent(agent.WatchRecordSource, notice)
		}
		job.Tell(notice, record)
	}
	if err != nil {
		return summary, quietSweepError{err}
	}
	return summary, nil
}

// quietSweepError is a failed sweep that stays off the push and the record.
type quietSweepError struct{ err error }

func (e quietSweepError) Error() string { return e.err.Error() }

func (e quietSweepError) Unwrap() error { return e.err }

// SuppressSchedulerNotification keeps the failure out of the notification and the record.
func (quietSweepError) SuppressSchedulerNotification() bool { return true }
