package agui

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"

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
	CorrectJob(ctx context.Context, identityID, conversationID, job, text string) (workers []documents.DelegationWorker, err error)
	StopChat(ctx context.Context, identityID, conversationID string) (childIDs []string, err error)
}

// workerSteerStore puts a correction in the inbox of one running worker.
type workerSteerStore interface {
	PushWorker(ctx context.Context, conversationID, childID, runID, text string) error
}

var errNoJobControls = errors.New("agui: background jobs are not available")

// SetJobControls makes StopJob and CorrectJob, and the route of the first, work. zone is a person's
// own time zone.
func (s *Server) SetJobControls(jobs jobControls, zone func(ctx context.Context, identityID string) *time.Location) {
	s.jobs, s.jobZone = jobs, zone
}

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

// CorrectJob keeps a change with every part of a job of the person's chat that has not ended, or
// without a job of its only unfinished one, and sends it to the workers that run. An error means that
// nothing was kept.
func (s *Server) CorrectJob(ctx context.Context, owner, conversationID, job, text string) (tools.JobControlResult, error) {
	job, _, result, err := s.findJob(ctx, owner, conversationID, job)
	if err != nil || result.Outcome != "" {
		return result, err
	}
	ctx, text = identityctx.WithIdentityID(ctx, owner), db.PostgresTextSafe(text)
	workers, err := s.jobs.CorrectJob(ctx, owner, conversationID, job, text)
	if errors.Is(err, steer.ErrTooManyCorrections) {
		result.Outcome = tools.JobTooManyChanges
		return result, nil
	}
	if err != nil {
		return tools.JobControlResult{}, err
	}
	var done []string
	outcome := tools.JobEnded
	for _, worker := range workers {
		switch {
		case unfinished(worker):
			result.Outcome = tools.JobCorrected
			if worker.Status == jobWaits {
				result.PartsWaiting++
			}
			if worker.Status == jobRunning {
				s.sendCorrection(ctx, owner, conversationID, worker.ChildID, text)
			}
		case worker.Status == jobStopped:
			outcome = tools.JobAlreadyStopped
		case worker.Worked:
			done = append(done, worker.Goal)
		}
	}
	if result.Outcome == "" {
		result.Outcome = outcome
		return result, nil
	}
	result.PartsWithoutChange = done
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
		open := s.openJobs(ctx, owner, workers)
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
func (s *Server) openJobs(ctx context.Context, owner string, workers []documents.DelegationWorker) []tools.OpenJob {
	var open []tools.OpenJob
	for _, worker := range workers {
		if unfinished(worker) && !slices.ContainsFunc(open, func(job tools.OpenJob) bool { return job.Job == worker.FanoutKey }) {
			open = append(open, tools.OpenJob{Job: worker.FanoutKey, Title: worker.Title, SentOut: worker.CreatedAt.In(s.jobZone(ctx, owner)).Format("2006-01-02 15:04")})
		}
	}
	return open
}

// sendCorrection gives a running worker its copy of a change its job keeps, for its next step. The
// worker may be only starting, and its queue may be full or closed: it then begins with the change,
// or its report says that it ended without it.
func (s *Server) sendCorrection(ctx context.Context, owner, conversationID, childID, text string) {
	session, live := s.runs.LiveForWorker(owner, conversationID, childID)
	store, ok := s.steer.(workerSteerStore)
	if !live || !ok || !session.steerEnabled {
		return
	}
	if err := session.withWorkerControl(func() error {
		return store.PushWorker(ctx, conversationID, childID, session.RunID, text)
	}); err != nil {
		slog.Warn("agui: a running worker did not get its copy of a correction", "conv", redact.Line(conversationID), "err", redact.Line(err.Error()))
	}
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
