package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/steer"
)

// JobOutcome is what became of a request to stop or correct a background job.
type JobOutcome string

// The outcomes of StopJob and CorrectJob.
const (
	JobNotFound       JobOutcome = "not_found"       // no such job in this chat of this person
	JobNoneOpen       JobOutcome = "none_running"    // no job named, and none is unfinished
	JobAmbiguous      JobOutcome = "which_one"       // no job named, and more than one is unfinished
	JobEnded          JobOutcome = "already_ended"   // it had ended by itself: nothing changed
	JobAlreadyStopped JobOutcome = "already_stopped" // the person had ended it, or a part of it
	JobStopped        JobOutcome = "stopped"
	JobCorrected      JobOutcome = "corrected"
	JobTooManyChanges JobOutcome = "too_many_changes" // it keeps no more of them
)

// OpenJob is an unfinished job, for the person to say which one they mean.
type OpenJob struct {
	Job   string `json:"job"`
	Title string `json:"title"`
	// SentOut is on the person's own clock.
	SentOut string `json:"sent_out"`
}

// JobControlResult is what StopJob or CorrectJob did.
type JobControlResult struct {
	Outcome JobOutcome `json:"outcome"`
	Title   string     `json:"title,omitempty"`
	// PartsDone are the parts of a stopped job that had finished: an answer still brings them.
	PartsDone int `json:"parts_done,omitempty"`
	// PartsWithoutChange are the goals of the parts of a corrected job that had finished before.
	PartsWithoutChange []string `json:"parts_without_change,omitempty"`
	// PartsWaiting are the parts of a corrected job that wait for the person's answer.
	PartsWaiting int       `json:"parts_waiting,omitempty"`
	Jobs         []OpenJob `json:"jobs,omitempty"`
}

// JobController stops and corrects the background jobs of one person's chat. An empty job is the
// only unfinished one. The cockpit's server implements it.
type JobController interface {
	StopJob(ctx context.Context, owner, conversationID, job string) (JobControlResult, error)
	CorrectJob(ctx context.Context, owner, conversationID, job, text string) (JobControlResult, error)
}

// SwarmControl is swarm_control. It is bound at serve boot; unbound, it only describes itself.
type SwarmControl struct{ Jobs JobController }

const swarmControlParamsSchema = `{
  "type": "object",
  "properties": {
    "action": {"type": "string", "enum": ["stop", "correct"]},
    "job": {"type": "string", "description": "The job value swarm_spawn returned."},
    "text": {"type": "string", "description": "Required for correct: what to change, in full."}
  },
  "required": ["action"]
}`

// Spec is loaded in every chat: a person stops a job in their own words, at any moment.
func (t *SwarmControl) Spec() Spec {
	return Spec{
		Name:    "swarm_control",
		Summary: "Stop or correct a background job sent out with swarm_spawn.",
		Description: "Stop or correct a job you sent out with swarm_spawn in this conversation. " +
			"Use it when the user says to stop it, or changes what they asked for while it runs. " +
			"Leave job out when only one is running.",
		Parameters:     json.RawMessage(swarmControlParamsSchema),
		Mutating:       true,
		Multiplexed:    true,
		OperationScope: OperationScopeAgent, OperationNormalizer: OperationNormalizerCanonical,
		ReplayPolicy: ReplayToolResult,
	}
}

type swarmControlArgs struct {
	Action string `json:"action"`
	Job    string `json:"job"`
	Text   string `json:"text"`
}

// jobNotes tell the model what to say of each outcome.
var jobNotes = map[JobOutcome]string{
	JobNotFound:       "No job with that value is in this conversation, and nothing changed. Leave job out to act on the one that is running.",
	JobNoneOpen:       "No job of this conversation is running, and nothing changed. Tell the user so.",
	JobAmbiguous:      "More than one job is running, and nothing changed. When it is clear which one the user means, call again with its job; otherwise ask, naming the jobs by title, and by when they were sent out if two have the same.",
	JobEnded:          "The job had already ended by itself, and nothing changed. Tell the user so. For a change to what it did, send out a new one with swarm_spawn.",
	JobAlreadyStopped: "The job is no longer running: the user had stopped it, or closed its question without an answer. Nothing changed. For work with a change in it, send out a new one with swarm_spawn.",
	JobStopped:        "The job is stopped. Tell the user so in one short sentence. Do not do its work yourself or send it out again unless they ask.",
	JobCorrected:      "The job has the change. A part that has not started begins with it. A part at work usually reads it at its next step; should it end first, the answer that brings it says so. Tell the user in one short sentence that the change was added.",
	JobTooManyChanges: "The job takes no more changes, and this one was not added. Tell the user so, and offer to stop the job and send out a new one with every change in it.",
}

const (
	jobPartsDoneNote    = " What it had finished arrives by itself in a later answer: do not give it now."
	jobPartsWithoutNote = " The parts in parts_without_change were already finished and do not have the change: say which, and offer to do them again with it."
	jobPartsWaitingNote = " The job still waits for the user's answer to its own question: say so."
	jobValuesNote       = " Never show a job value to the user."
)

// Execute stops or corrects a job of the conversation the call was made in.
func (t *SwarmControl) Execute(ctx context.Context, raw json.RawMessage) (ToolResult, error) {
	var args swarmControlArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return ToolResult{}, fmt.Errorf("swarm_control args: %w", err)
	}
	owner, conversationID := identityctx.IdentityID(ctx), SessionIDFromContext(ctx)
	if owner == "" || conversationID == "" {
		return ToolResult{}, errors.New("swarm_control: this is no person's conversation")
	}
	if t.Jobs == nil {
		return ToolResult{}, errors.New("swarm_control: background jobs are not available here")
	}
	job := strings.TrimSpace(args.Job)
	var result JobControlResult
	var err error
	switch args.Action {
	case "stop":
		if result, err = t.Jobs.StopJob(ctx, owner, conversationID, job); err != nil {
			return ToolResult{}, notDone("the job could not be stopped and may still be running; tell the user so", err)
		}
	case "correct":
		if strings.TrimSpace(args.Text) == "" {
			return ToolResult{}, errors.New("swarm_control: correct needs text, what to change")
		}
		result, err = t.Jobs.CorrectJob(ctx, owner, conversationID, job, args.Text)
		if errors.Is(err, steer.ErrTooLarge) {
			return ToolResult{}, errors.New("swarm_control: the text is too long and nothing was changed; say the change in fewer words")
		}
		if err != nil {
			return ToolResult{}, notDone("the change could not be sent and the job goes on without it; tell the user so", err)
		}
	default:
		return ToolResult{}, fmt.Errorf("swarm_control: unknown action %q (want stop or correct)", args.Action)
	}
	body, err := json.Marshal(struct {
		JobControlResult
		Note string `json:"note"`
	}{result, jobNote(result)})
	if err != nil {
		return ToolResult{}, fmt.Errorf("swarm_control: %w", err)
	}
	return NewResult(ctx, string(body))
}

// notDone keeps the cause for the log: the model repeats what it reads.
func notDone(sentence string, cause error) error {
	slog.Error("swarm_control: "+sentence, "err", cause)
	return errors.New("swarm_control: " + sentence)
}

func jobNote(result JobControlResult) string {
	note := jobNotes[result.Outcome]
	if result.PartsDone > 0 {
		note += jobPartsDoneNote
	}
	if len(result.PartsWithoutChange) > 0 {
		note += jobPartsWithoutNote
	}
	if result.PartsWaiting > 0 {
		note += jobPartsWaitingNote
	}
	if len(result.Jobs) > 0 {
		note += jobValuesNote
	}
	return note
}
