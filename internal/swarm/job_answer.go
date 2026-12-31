package swarm

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/locale"
	"github.com/chetto1983/aura/internal/steer"
	"github.com/chetto1983/aura/internal/utf8cut"
)

// JobAnswer is what the answer to an ended job is made of. Record is the turn the model reads the
// result from, Line what the wake asks of it, and Said the turn that stands in for the answer when
// the model gives none. A job the person ended before any of it was done has only its Record.
type JobAnswer struct {
	Record string
	Line   string
	Said   string
}

const (
	jobEndedLine = "The background job above has ended. Answer the person now with its result."

	jobFailedLine = "The background job above did not work. Tell the person in plain words what did not work and why, " +
		"give them anything it did obtain, and ask whether to try again. Do not do the work yourself now. " +
		"If they say yes, send it out again with swarm_spawn."

	jobPartlyFailedLine = "The background job above has ended, but %d of its %d parts did not work. Give the person what arrived, " +
		"say in plain words which part did not work and why, and ask whether to try again, that part only. " +
		"Do not do that part yourself now. If they say yes, send it out again with swarm_spawn."

	jobStoppedLine = "The person stopped the background job above before all of it was done. Give the person what arrived. " +
		"They know that they stopped it: do not announce it, say at most in a few words that the rest was not done, and do not offer to do it."
	jobStoppedFailedLine = " Of what was not stopped, %d part did not work: say in plain words which and why."

	jobClosedLine = " %d part of it was not done because the person closed its question without an answer: " +
		"they know, say so at most in a few words, and do not offer to do it."

	jobLateLine = " A change the person asked for did not reach a part before it was finished, and the record says which. " +
		"Say so in one short sentence, and offer to do that part again with the change."

	jobFilesLine = " Deliver each file it lists that they should have with send_file and its asset_id."
	jobNamesLine = " Call a file by its name: never show a path or an id."
)

// saidWords are the fixed words of the message that stands in for an answer.
var saidWords = map[locale.Lang]struct {
	files, done, failed, partFailed, retryPart, partsFailed, retryParts, stopped, closed, late string
}{
	locale.LangIT: {
		files:       "In Documenti: %s.",
		done:        "Il lavoro «%s» è finito.",
		failed:      "Il lavoro «%s» non è riuscito. Vuoi che riprovi?",
		partFailed:  "Una parte non è riuscita: %s.",
		retryPart:   " Vuoi che la riprovi?",
		partsFailed: "Alcune parti non sono riuscite: %s.",
		retryParts:  " Vuoi che le riprovi?",
		stopped:     "Il resto del lavoro è stato fermato.",
		closed:      "Una parte non è stata fatta: la sua domanda è stata chiusa senza risposta.",
		late:        "Questo è arrivato a lavoro già fatto: %s. Vuoi che lo rifaccia così?",
	},
	locale.LangEN: {
		files:       "In Documents: %s.",
		done:        "The job “%s” is finished.",
		failed:      "The job “%s” did not work. Do you want me to try again?",
		partFailed:  "One part did not work: %s.",
		retryPart:   " Do you want me to try it again?",
		partsFailed: "Some parts did not work: %s.",
		retryParts:  " Do you want me to try them again?",
		stopped:     "The rest of the job was stopped.",
		closed:      "One part was not done: its question was closed without an answer.",
		late:        "This came in after the work was done: %s. Do you want me to do it again that way?",
	},
}

// saidGoalRunes is how much of a part's goal, or of a change, the message that stands in for an answer names.
const saidGoalRunes = 80

// AnswerJob makes a job's answer out of its workers' reports as they were queued, with what the person
// reads of it in their language. A report that cannot be read counts as a part that did not work: the
// person hears of it rather than of nothing.
func AnswerJob(bodies []string, lang locale.Lang) (JobAnswer, error) {
	if len(bodies) == 0 {
		return JobAnswer{}, errors.New("swarm: a job without reports has no answer")
	}
	var parts []ChildReport
	for _, body := range bodies {
		var reports []ChildReport
		if err := json.Unmarshal([]byte(body), &reports); err != nil || len(reports) == 0 {
			reports = []ChildReport{{Status: StatusFailed, Error: "its report could not be read"}}
		}
		parts = append(parts, reports...)
	}
	slices.SortStableFunc(parts, func(a, b ChildReport) int { return a.GoalIndex - b.GoalIndex })
	title := jobTitleOf(parts)
	answer := JobAnswer{Record: agent.JobRecord(title, jobReport(parts))}
	stopped, closed := endedByThePerson(parts)
	if len(partsThat(parts, StatusOK)) == 0 && (stopped > 0 || closed == len(parts)) {
		return answer, nil
	}
	answer.Line, answer.Said = jobLine(parts), jobSaid(title, parts, lang)
	return answer, nil
}

// jobTitleOf is the job's title; a report queued by an older version carries only its goal.
func jobTitleOf(parts []ChildReport) string {
	for _, part := range parts {
		if part.Title != "" {
			return part.Title
		}
	}
	return jobTitle("", parts[0].Goal)
}

func partsThat(parts []ChildReport, status string) []ChildReport {
	return slices.DeleteFunc(slices.Clone(parts), func(part ChildReport) bool { return part.Status != status })
}

// endedByThePerson counts the parts the person stopped, and those whose question they closed without
// an answer: only the first are a stopped job.
func endedByThePerson(parts []ChildReport) (stopped, closed int) {
	for _, part := range partsThat(parts, StatusCanceled) {
		if part.QuestionClosed {
			closed++
		} else {
			stopped++
		}
	}
	return stopped, closed
}

// lateChanges are the changes some finished part does not have, each once.
func lateChanges(parts []ChildReport) []string {
	var changes []string
	for _, part := range parts {
		for _, change := range part.Unread {
			if !slices.Contains(changes, change) {
				changes = append(changes, change)
			}
		}
	}
	return changes
}

func (r ChildReport) didNotWork() bool { return r.Status != StatusOK && r.Status != StatusCanceled }

func failedParts(parts []ChildReport) []ChildReport {
	return slices.DeleteFunc(slices.Clone(parts), func(part ChildReport) bool { return !part.didNotWork() })
}

func jobFiles(parts []ChildReport) []ReportFile {
	var files []ReportFile
	for _, part := range parts {
		files = append(files, part.Files...)
	}
	return files
}

// jobReport is the workers' reports as one text. No worker is named: a part is its goal.
func jobReport(parts []ChildReport) string {
	texts := make([]string, 0, len(parts))
	for i, part := range parts {
		var b strings.Builder
		if len(parts) > 1 {
			fmt.Fprintf(&b, "Part %d of %d\n", i+1, len(parts))
		}
		if part.Goal != "" {
			fmt.Fprintf(&b, "Asked: %s\n", part.Goal)
		}
		for _, change := range part.Changes {
			fmt.Fprintf(&b, "Asked for after it was sent out: %s\n", change)
		}
		switch {
		case part.Status == StatusOK:
			b.WriteString("Outcome: done\n")
		case part.QuestionClosed:
			b.WriteString("Outcome: not done, because the person closed its question without an answer\n")
		case part.Status == StatusCanceled:
			b.WriteString("Outcome: stopped by the person before it was done\n")
		default:
			b.WriteString("Outcome: did not work\n")
		}
		for _, change := range part.Unread {
			fmt.Fprintf(&b, "This part was finished before this change reached it: %s\n", change)
		}
		if part.Error != "" {
			fmt.Fprintf(&b, "Why: %s\n", part.Error)
		}
		if part.Summary != "" {
			fmt.Fprintf(&b, "\n%s\n", part.Summary)
		} else if part.Status == StatusOK {
			b.WriteString("\nThe worker wrote nothing.\n")
		}
		if len(part.Files) > 0 {
			b.WriteString("\nFiles, the oldest first:\n")
			for _, file := range part.Files {
				b.WriteString(agent.JobFile(file.FileName, file.AssetID) + "\n")
			}
		}
		texts = append(texts, strings.TrimSpace(b.String()))
	}
	return strings.Join(texts, "\n\n")
}

func jobLine(parts []ChildReport) string {
	line := jobEndedLine
	stopped, closed := endedByThePerson(parts)
	switch failed := len(failedParts(parts)); {
	case stopped > 0:
		line = jobStoppedLine
		if failed > 0 {
			line += fmt.Sprintf(jobStoppedFailedLine, failed)
		}
	case failed == len(parts):
		line = jobFailedLine
	case failed > 0:
		line = fmt.Sprintf(jobPartlyFailedLine, failed, len(parts))
	}
	if stopped == 0 && closed > 0 {
		line += fmt.Sprintf(jobClosedLine, closed)
	}
	if stopped == 0 && len(lateChanges(parts)) > 0 {
		line += jobLateLine
	}
	if len(jobFiles(parts)) > 0 {
		line += jobFilesLine
	}
	return line + jobNamesLine
}

// jobSaid is the message a person reads when the model gave no answer: the workers' own words, in
// their envelope for the turns after it, then what did not work and the question. An error's text
// stays in the record, because it is not in a person's words.
func jobSaid(title string, parts []ChildReport, lang locale.Lang) string {
	fixed := saidWords[lang]
	quoted := func(texts []string) string {
		open, shut := "“", "”"
		if lang == locale.LangIT {
			open, shut = "«", "»"
		}
		cut := make([]string, len(texts))
		for i, text := range texts {
			cut[i] = open + utf8cut.EllipsizeRunes(strings.Join(strings.Fields(text), " "), saidGoalRunes) + shut
		}
		return strings.Join(cut, ", ")
	}
	var words, said []string
	for _, part := range parts {
		if text := strings.TrimSpace(part.Summary); text != "" {
			words = append(words, text)
		}
	}
	if len(words) > 0 {
		said = append(said, agent.FrameUntrustedPromptContent(steer.SourceWorker, strings.Join(words, "\n\n")))
	}
	if files := jobFiles(parts); len(files) > 0 {
		names := make([]string, len(files))
		for i, file := range files {
			names[i] = file.FileName
		}
		said = append(said, fmt.Sprintf(fixed.files, strings.Join(names, ", ")))
	}
	failed := failedParts(parts)
	stopped, closed := endedByThePerson(parts)
	if stopped > 0 {
		fixed.retryPart, fixed.retryParts = "", ""
	}
	goals := make([]string, len(failed))
	for i, part := range failed {
		goals[i] = part.Goal
	}
	switch {
	case len(failed) == len(parts):
		said = append(said, fmt.Sprintf(fixed.failed, title))
	case len(failed) == 1:
		said = append(said, fmt.Sprintf(fixed.partFailed, quoted(goals))+fixed.retryPart)
	case len(failed) > 1:
		said = append(said, fmt.Sprintf(fixed.partsFailed, quoted(goals))+fixed.retryParts)
	case len(said) == 0 && stopped+closed+len(lateChanges(parts)) == 0:
		said = append(said, fmt.Sprintf(fixed.done, title))
	}
	switch late := lateChanges(parts); {
	case stopped > 0:
		said = append(said, fixed.stopped)
	default:
		if closed > 0 {
			said = append(said, fixed.closed)
		}
		if len(late) > 0 {
			said = append(said, fmt.Sprintf(fixed.late, quoted(late)))
		}
	}
	return strings.Join(said, "\n\n")
}
