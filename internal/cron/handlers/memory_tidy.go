package handlers

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/pimwatch"
	"github.com/chetto1983/aura/internal/steer"
)

// KindMemoryTidy is a person's weekly memory tidy, which only the cockpit's switch creates
// (docs/superpowers/specs/2026-12-12-memory-tidy-system-job-design.md). Its literal MUST equal
// cron.KindMemoryTidy.
const KindMemoryTidy TaskKind = "memory_tidy"

// silentAnswer is the tidy's whole answer when it has nothing to say. Hermes reads the same marker
// loosely and swallowed real reports with it, so here only the bare marker counts.
const silentAnswer = "[SILENT]"

// The summaries of a run that told nobody anything. They are on the ledger, where IsQuietTidy
// finds them again.
const (
	tidyUnchanged = "memory unchanged since the last run"
	tidyClean     = "memory checked, nothing to tidy"
)

// IsQuietTidy reports whether a completed tidy's summary is not a report the person read.
func IsQuietTidy(summary string) bool {
	return summary == tidyUnchanged || summary == tidyClean
}

// MemoryChanges asks a person's memory whether a fact was learned or closed after since, or, for a
// zero since, whether it holds any.
type MemoryChanges interface {
	FactsChangedSince(ctx context.Context, identityID string, since time.Time) (bool, error)
}

// TidyRun is what the task's earlier runs left: when the last one completed, zero if none did, and
// the newest report the person read, "" if there is none.
type TidyRun struct {
	CompletedAt time.Time
	Report      string
}

// TidyHistory reads a tidy task's earlier runs.
type TidyHistory interface {
	LastTidy(ctx context.Context, taskID string) (TidyRun, error)
}

// MemoryTidyHandler runs the tidy as an agent_job with a fixed goal, as the task's owner. It starts
// the model only when the memory changed since the last run, and it speaks only when it changed
// something or has a question.
type MemoryTidyHandler struct {
	Job     AgentJobHandler
	Changes MemoryChanges
	History TidyHistory
	Locale  pimwatch.Locale
}

// Meta is an agent_job's, the catch-up of a run the machine was off for included.
func (h MemoryTidyHandler) Meta() HandlerMeta {
	meta := h.Job.Meta()
	meta.Kind = KindMemoryTidy
	return meta
}

// Run tells the report to the record alone: it holds the person's facts, and a notice on stdout
// goes to the process log. A failure is told only when the memory may have changed before it.
func (h MemoryTidyHandler) Run(ctx context.Context, job Job) (string, error) {
	last, err := h.History.LastTidy(ctx, job.TaskID)
	if err != nil {
		return "", quietTidyError{fmt.Errorf("read the last tidy: %w", err)}
	}
	changed, err := h.Changes.FactsChangedSince(ctx, identityctx.IdentityID(ctx), last.CompletedAt)
	if err != nil {
		return "", quietTidyError{fmt.Errorf("check the memory for changes: %w", err)}
	}
	if !changed {
		job.Tell("", "")
		return tidyUnchanged, nil
	}

	lang := reportLanguage(ctx, h.Locale)
	outcome, err := h.Job.runGoal(ctx, job, memoryTidyGoal(lang, last.Report), nil)
	report := strings.TrimSpace(outcome.answer)
	if err == nil && report == "" {
		err = errors.New("the tidy ended without a report")
	}
	if report == silentAnswer {
		report = ""
	}
	if err != nil && !outcome.wroteMemory {
		return outcome.summary, quietTidyError{err}
	}
	job.Tell("", report)
	switch {
	case err != nil:
		return outcome.summary, toldTidyError{err, tidyIncomplete[lang]}
	case report == "" && outcome.wroteMemory:
		return outcome.summary, toldTidyError{errors.New("the tidy changed the memory and reported nothing"), tidyUnreported[lang]}
	case report == "":
		return tidyClean, nil
	}
	return report, nil
}

// memoryTidyGoal names the report's language because the goal itself is in English, and the first
// live report answered in it (lab VM, 2026-12-12). It keeps out the switch for the same reason: the
// skill says where it is to whoever asks in chat, and the report repeated it to the person who had
// turned it on.
func memoryTidyGoal(lang pimwatch.Lang, previous string) string {
	language := "English"
	if lang == pimwatch.LangIT {
		language = "Italian"
	}
	goal := "Tidy my memory: load the memory-tidy-aura skill first and follow it. This is the weekly run, " +
		"already switched on: say nothing about its schedule or its switch. Write the report in " + language + ".\n" +
		"If you changed nothing and have no new question, answer exactly " + silentAnswer + " and nothing else."
	if previous == "" {
		return goal
	}
	return goal + "\n\nYour previous report follows. Do not repeat a question it already asks.\n" +
		agent.FrameUntrustedPromptContent(steer.SourceScheduler, previous)
}

// tidyIncomplete and tidyUnreported are what the person reads of a run that failed after it may
// have changed the memory. The cause stays on the ledger.
var (
	tidyIncomplete = map[pimwatch.Lang]string{
		pimwatch.LangIT: "Il riordino non è arrivato in fondo, ma ha già cambiato la memoria.",
		pimwatch.LangEN: "The tidy did not complete, but it had already changed the memory.",
	}
	tidyUnreported = map[pimwatch.Lang]string{
		pimwatch.LangIT: "Il riordino ha cambiato la memoria senza dire che cosa.",
		pimwatch.LangEN: "The tidy changed the memory without saying what it changed.",
	}
)

// quietTidyError is a run that failed and changed nothing: it shows on the switch's row alone.
type quietTidyError struct{ error }

func (e quietTidyError) Unwrap() error { return e.error }

// SuppressSchedulerNotification keeps the failure out of the notification and the record.
func (quietTidyError) SuppressSchedulerNotification() bool { return true }

// toldTidyError is a run that failed after it may have changed the memory.
type toldTidyError struct {
	error
	words string
}

func (e toldTidyError) Unwrap() error { return e.error }

// FailureReport is the failure in the person's language, for the conversation record.
func (e toldTidyError) FailureReport() string { return e.words }

// memoryWrites are the calls of a run that may have changed the person's memory, by call id. A
// call counts from its start: one cut off by the run's deadline never ends, and one that ended in
// an error may have written before it did. Only a call that was refused or held never ran.
type memoryWrites map[string]struct{}

func (w memoryWrites) observe(registry *tools.Registry, inv *agent.ToolInvocation) {
	if inv == nil || registry == nil {
		return
	}
	tool, ok := registry.Get(inv.ToolName)
	if !ok || tool.Spec().MCPServer != "memory" || !tool.Spec().Mutating {
		return
	}
	if inv.Refused || inv.Held {
		delete(w, inv.ToolCallID)
		return
	}
	w[inv.ToolCallID] = struct{}{}
}
