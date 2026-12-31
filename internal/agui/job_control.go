package agui

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/documents"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/redact"
	"github.com/chetto1983/aura/internal/steer"
)

// jobControls is the stored half of a job's controls; swarm.JobControls implements it. Everything in
// it is of one person's jobs in one chat.
type jobControls interface {
	ChatDelegationWorkers(ctx context.Context, identityID, conversationID, job string) ([]documents.DelegationWorker, error)
	StopJob(ctx context.Context, identityID, conversationID, job string) (workers []documents.DelegationWorker, stopped int, err error)
	StopChat(ctx context.Context, identityID, conversationID string) (childIDs []string, err error)
}

// workerSteerStore puts a correction in the inbox of one running worker.
type workerSteerStore interface {
	PushWorker(ctx context.Context, conversationID, childID, runID, text string) error
}

var errNoJobControls = errors.New("agui: background jobs are not available")

// SetJobControls makes StopJob and CorrectJob, and the route of the first, work.
func (s *Server) SetJobControls(jobs jobControls) { s.jobs = jobs }

// StopJob stops a background job of the person's chat, or without a job its only unfinished one. The
// stop is stored before any worker is interrupted: an error means that nothing was stopped.
func (s *Server) StopJob(ctx context.Context, owner, conversationID, job string) (tools.JobControlResult, error) {
	job, _, result, err := s.findJob(ctx, owner, conversationID, job)
	if err != nil || result.Outcome != "" {
		return result, err
	}
	workers, stopped, err := s.jobs.StopJob(ctx, owner, conversationID, job)
	if err != nil {
		return tools.JobControlResult{}, err
	}
	for _, worker := range workers {
		if worker.Status == jobStopped {
			s.interruptWorker(owner, conversationID, worker.ChildID)
			result.Outcome = tools.JobAlreadyStopped
		}
	}
	switch {
	case stopped > 0:
		result.Outcome = tools.JobStopped
		for _, worker := range workers {
			if worker.Worked {
				result.PartsDone++
			}
		}
	case result.Outcome == "":
		result.Outcome = tools.JobEnded
	}
	return result, nil
}

// CorrectJob sends a change to every running worker of a job of the person's chat, or without a job
// of its only unfinished one. A worker reads it at its next step.
func (s *Server) CorrectJob(ctx context.Context, owner, conversationID, job, text string) (tools.JobControlResult, error) {
	_, workers, result, err := s.findJob(ctx, owner, conversationID, job)
	if err != nil || result.Outcome != "" {
		return result, err
	}
	ctx, text = identityctx.WithIdentityID(ctx, owner), db.PostgresTextSafe(text)
	var reached, waiting, missed int
	var failure error
	for _, worker := range workers {
		switch {
		case worker.Status == jobStopped:
			result.Outcome = tools.JobAlreadyStopped
		case !unfinished(worker):
		case worker.Status == jobWaits:
			waiting++
		case worker.Status == jobQueued:
			missed++
		default:
			switch err := s.correctWorker(ctx, owner, conversationID, worker.ChildID, text); {
			case err == nil:
				reached++
			case errors.Is(err, steer.ErrTooLarge), errors.Is(err, steer.ErrEmpty):
				return tools.JobControlResult{}, err
			case errors.Is(err, steer.ErrClosed): // it ended a moment ago
			case errors.Is(err, errWorkerNotReachable):
				missed++
			default:
				missed++
				failure = errors.Join(failure, err)
			}
		}
	}
	switch {
	case reached > 0:
		if failure != nil {
			slog.Warn("agui: a correction did not reach every part of a job", "conv", redact.Line(conversationID), "err", redact.Line(failure.Error()))
		}
		result.Outcome, result.PartsNotReached = tools.JobCorrected, waiting+missed
	case failure != nil:
		return tools.JobControlResult{}, failure
	case missed > 0:
		result.Outcome = tools.JobNotAtWork
	case waiting > 0:
		result.Outcome = tools.JobWaiting
	case result.Outcome == "":
		result.Outcome = tools.JobEnded
	}
	return result, nil
}

// The states of a worker's row the controls tell apart.
const (
	jobQueued  = "queued"
	jobRunning = "running"
	jobWaits   = "awaiting_input"
	jobStopped = "canceled"
)

func unfinished(worker documents.DelegationWorker) bool {
	return !worker.Reported && slices.Contains([]string{jobQueued, jobRunning, jobWaits}, worker.Status)
}

// findJob is the job a request is about, with its workers. An outcome in the result means there is
// none to act on, and says why.
func (s *Server) findJob(ctx context.Context, owner, conversationID, job string) (string, []documents.DelegationWorker, tools.JobControlResult, error) {
	var result tools.JobControlResult
	if s.jobs == nil {
		return "", nil, result, errNoJobControls
	}
	if uuid.Validate(owner) != nil || uuid.Validate(conversationID) != nil {
		result.Outcome = tools.JobNotFound
		return "", nil, result, nil
	}
	named := job != ""
	workers, err := s.jobs.ChatDelegationWorkers(ctx, owner, conversationID, db.PostgresTextSafe(job))
	if err != nil {
		return "", nil, result, err
	}
	if !named {
		open := openJobs(workers)
		switch len(open) {
		case 0:
			result.Outcome = tools.JobNoneOpen
			return "", nil, result, nil
		case 1:
			job = open[0].Job
			workers = slices.DeleteFunc(workers, func(w documents.DelegationWorker) bool { return w.FanoutKey != job })
		default:
			result.Outcome, result.Jobs = tools.JobAmbiguous, open
			return "", nil, result, nil
		}
	}
	if len(workers) == 0 {
		result.Outcome = tools.JobNotFound
		return "", nil, result, nil
	}
	result.Title = workers[0].Title
	return job, workers, result, nil
}

// openJobs are the jobs with a worker that has not ended, the first sent out first.
func openJobs(workers []documents.DelegationWorker) []tools.OpenJob {
	var open []tools.OpenJob
	for _, worker := range workers {
		if unfinished(worker) && !slices.ContainsFunc(open, func(job tools.OpenJob) bool { return job.Job == worker.FanoutKey }) {
			open = append(open, tools.OpenJob{Job: worker.FanoutKey, Title: worker.Title, SentOut: worker.CreatedAt})
		}
	}
	return open
}

var errWorkerNotReachable = errors.New("agui: the worker takes no corrections now")

func (s *Server) correctWorker(ctx context.Context, owner, conversationID, childID, text string) error {
	session, live := s.runs.LiveForWorker(owner, conversationID, childID)
	store, ok := s.steer.(workerSteerStore)
	if !live || !ok || !session.steerEnabled {
		return errWorkerNotReachable
	}
	return session.withWorkerControl(func() error {
		return store.PushWorker(ctx, conversationID, childID, session.RunID, text)
	})
}

// interruptWorker ends the run of a worker whose stop is stored. One that runs elsewhere, or is only
// starting, finds its row gone by itself.
func (s *Server) interruptWorker(owner, conversationID, childID string) {
	if session, live := s.runs.LiveForWorker(owner, conversationID, childID); live && session.operatorStop != nil {
		session.operatorStop()
	}
}

// stopChatJobs stops the jobs of a chat just deleted. A failure is only logged: the chat is gone, and
// what its jobs bring is dropped when they end.
func (s *Server) stopChatJobs(ctx context.Context, owner, conversationID string) {
	if s.jobs == nil {
		return
	}
	children, err := s.jobs.StopChat(context.WithoutCancel(ctx), owner, conversationID)
	if err != nil {
		slog.Warn("agui: the jobs of a deleted chat were not stopped", "conv", redact.Line(conversationID), "err", redact.Line(err.Error()))
		return
	}
	for _, child := range children {
		s.interruptWorker(owner, conversationID, child)
	}
}

func (s *Server) handleStopJob(w http.ResponseWriter, r *http.Request) {
	result, err := s.StopJob(r.Context(), scopedIdentityID(r.Context()), r.PathValue("conv"), r.PathValue("job"))
	switch {
	case err != nil:
		slog.Error("agui: a background job was not stopped", "err", redact.Line(err.Error()))
		http.Error(w, "the job could not be stopped", http.StatusServiceUnavailable)
	case result.Outcome == tools.JobNotFound:
		http.Error(w, "job not found", http.StatusNotFound)
	default:
		writeJSONStatus(w, http.StatusOK, result)
	}
}
