package handlers

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/locale"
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

// TidyRun is what the task's earlier runs left: when the last completed one started, zero if none
// did, whether one was killed since, and the newest report the person read, "" if there is none. The
// start, not the end: a fact learned while that run worked may have come after it read that part.
type TidyRun struct {
	StartedAt   time.Time
	Interrupted bool
	Report      string
}

// TidyHistory reads a tidy task's earlier runs.
type TidyHistory interface {
	LastTidy(ctx context.Context, taskID string) (TidyRun, error)
}

// MemoryTidyHandler runs the tidy as an agent_job with a fixed goal, as the task's owner. It starts
// the model only when the memory changed since the last run, and it speaks only when it changed
// something, has a question, or follows a run that was killed.
type MemoryTidyHandler struct {
	Job     AgentJobHandler
	Changes MemoryChanges
	History TidyHistory
	Locale  locale.Locale
}

// Meta is an agent_job's, the catch-up of a run the machine was off for included.
func (h MemoryTidyHandler) Meta() HandlerMeta {
	meta := h.Job.Meta()
	meta.Kind = KindMemoryTidy
	return meta
}

// Run tells the report to the record alone: it holds the person's facts, and a notice on stdout
// goes to the process log. A failure is told only when the memory may have changed before it, or
// after a report the model finished on a memory it read. A summary the agent forced out of the
// model is never its report.
func (h MemoryTidyHandler) Run(ctx context.Context, job Job) (string, error) {
	last, err := h.History.LastTidy(ctx, job.TaskID)
	if err != nil {
		return "", notStarted(fmt.Errorf("read the last tidy: %w", err))
	}
	changed, err := h.Changes.FactsChangedSince(ctx, identityctx.IdentityID(ctx), last.StartedAt)
	if err != nil {
		return "", notStarted(fmt.Errorf("check the memory for changes: %w", err))
	}
	lang := locale.Report(ctx, h.Locale)
	interrupted := ""
	if last.Interrupted {
		interrupted = tidyInterrupted[lang]
	}
	if !changed {
		job.Tell("", interrupted)
		return tidyUnchanged, nil
	}
	if !serverMounted(h.Job.Deps.Registry, "memory") {
		return "", notStarted(errors.New("the memory server is not mounted"))
	}

	outcome, err := h.Job.runGoal(ctx, job, memoryTidyGoal(lang, last.Report), nil)
	report := ""
	if outcome.finished {
		report = strings.TrimSpace(outcome.answer)
	}
	switch {
	case err != nil:
	case !outcome.readMemory:
		err = errors.New("the tidy never read the memory")
	case outcome.outOfBudget:
		err = errors.New("the tidy ran out of its step or time budget")
	case report == "":
		err = errors.New("the tidy ended without a report")
	}
	if report == silentAnswer {
		report = ""
	}
	if err != nil && !outcome.wroteMemory && (report == "" || !outcome.readMemory) {
		return outcome.summary, quietTidyError{err}
	}
	job.Tell("", strings.TrimSpace(interrupted+"\n\n"+report))
	switch {
	case err != nil && outcome.wroteMemory:
		return outcome.summary, toldTidyError{err, tidyIncomplete[lang]}
	case err != nil:
		return outcome.summary, toldTidyError{err, tidyPartial[lang]}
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
func memoryTidyGoal(lang locale.Lang, previous string) string {
	language := "English"
	if lang == locale.LangIT {
		language = "Italian"
	}
	goal := "Tidy my memory: load the memory-tidy-aura skill first and follow it. This is the weekly run, " +
		"already switched on: say nothing about its schedule or its switch. Write the report in " + language + ". " +
		"Do not use ask_user: put every question in the report.\n" +
		"If you changed nothing and have no new question, answer exactly " + silentAnswer + " and nothing else."
	if previous == "" {
		return goal
	}
	return goal + "\n\nYour previous report follows. Do not repeat a question it already asks.\n" +
		agent.FrameUntrustedPromptContent(steer.SourceScheduler, previous)
}

// tidyIncomplete and tidyUnreported are what the person reads of a run that failed after it may
// have changed the memory, tidyPartial of one that failed after its report and changed nothing. The
// cause stays on the ledger. tidyInterrupted is what the next run says
// of one that was killed and could say nothing.
var (
	tidyInterrupted = map[locale.Lang]string{
		locale.LangIT: "Il riordino precedente si è interrotto e potrebbe aver già cambiato la memoria.",
		locale.LangEN: "The previous tidy was interrupted and may have already changed the memory.",
	}
	tidyIncomplete = map[locale.Lang]string{
		locale.LangIT: "Il riordino non è arrivato in fondo e potrebbe aver già cambiato la memoria.",
		locale.LangEN: "The tidy did not complete and may have already changed the memory.",
	}
	tidyPartial = map[locale.Lang]string{
		locale.LangIT: "Una parte del riordino non è riuscita; la memoria non è cambiata.",
		locale.LangEN: "Part of the tidy failed; the memory did not change.",
	}
	tidyUnreported = map[locale.Lang]string{
		locale.LangIT: "Il riordino ha cambiato la memoria senza dire che cosa.",
		locale.LangEN: "The tidy changed the memory without saying what it changed.",
	}
)

// quietTidyError is a run that failed, changed nothing and has no report: it shows on the switch's
// row alone.
type quietTidyError struct{ error }

func (e quietTidyError) Unwrap() error { return e.error }

// SuppressSchedulerNotification keeps the failure out of the notification and the record.
func (quietTidyError) SuppressSchedulerNotification() bool { return true }

// notStarted is a run that could not begin. It cost nothing, so the dispatcher fires it again soon:
// a catch-up at boot can come before the databases and the memory server answer.
func notStarted(err error) error { return quietTidyError{retryableBeforeEffectsError{err}} }

// toldTidyError is a run that failed after it may have changed the memory.
type toldTidyError struct {
	error
	words string
}

func (e toldTidyError) Unwrap() error { return e.error }

// FailureReport is the failure in the person's language, for the conversation record.
func (e toldTidyError) FailureReport() string { return e.words }

// serverMounted reports whether an MCP server's tools are registered. One that was down at boot joins
// the registry later.
func serverMounted(registry *tools.Registry, server string) bool {
	return registry != nil && slices.ContainsFunc(registry.All(), func(tool tools.Tool) bool { return tool.Spec().MCPServer == server })
}

func isMemoryTool(tool tools.Tool) bool { return tool.Spec().MCPServer == "memory" }

// memoryCalls is what a run did to the person's memory. answered is whether any call succeeded.
// writes are the calls that may have changed it, by call id. A write counts from its start: one cut
// off by the run's deadline never ends, and one that ended in an error may have written before it
// did. Only a call that was refused or held never ran.
type memoryCalls struct {
	answered bool
	writes   map[string]struct{}
}

func (c *memoryCalls) observe(registry *tools.Registry, inv *agent.ToolInvocation) {
	if inv == nil || registry == nil {
		return
	}
	tool, ok := registry.Get(inv.ToolName)
	if !ok || !isMemoryTool(tool) {
		return
	}
	if inv.Refused || inv.Held {
		delete(c.writes, inv.ToolCallID)
		return
	}
	if inv.Event == agent.ToolInvocationEnd && inv.Error == "" {
		c.answered = true
	}
	if tool.Spec().Mutating {
		c.writes[inv.ToolCallID] = struct{}{}
	}
}
