package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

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
	JobAlreadyStopped JobOutcome = "already_stopped" // it had been stopped before
	JobStopped        JobOutcome = "stopped"
	JobCorrected      JobOutcome = "corrected"
	JobNotAtWork      JobOutcome = "cannot_be_corrected" // no worker of it is at work now
	JobWaiting        JobOutcome = "waiting_for_an_answer"
)

// OpenJob is an unfinished job, for the person to say which one they mean.
type OpenJob struct {
	Job     string    `json:"job"`
	Title   string    `json:"title"`
	SentOut time.Time `json:"sent_out"`
}

// JobControlResult is what StopJob or CorrectJob did.
type JobControlResult struct {
	Outcome JobOutcome `json:"outcome"`
	Title   string     `json:"title,omitempty"`
	// PartsDone are the parts of a stopped job that had finished: an answer still brings them.
	PartsDone int `json:"parts_done,omitempty"`
	// PartsNotReached are the unfinished parts a correction did not reach.
	PartsNotReached int       `json:"parts_not_reached,omitempty"`
	Jobs            []OpenJob `json:"jobs,omitempty"`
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
	JobAlreadyStopped: "The job had already been stopped, and nothing changed. For work with a change in it, send out a new one with swarm_spawn.",
	JobStopped:        "The job is stopped. Tell the user so in one short sentence. Do not do its work yourself or send it out again unless they ask.",
	JobCorrected:      "The change reaches the job at its next step. Tell the user so in one short sentence.",
	JobNotAtWork:      "The job cannot take a change now, and nothing changed: it has not started, or is between two attempts. Stop it, then send out a new one with swarm_spawn that has the change in it.",
	JobWaiting:        "The job waits for the user's answer to its own question, and nothing changed. Tell them to answer it there, or offer to stop the job and send out a new one with the change.",
}

const (
	jobPartsDoneNote   = " What it had finished arrives by itself in a later answer: do not give it now."
	jobPartsMissedNote = " Some parts of it could not be reached and go on without the change: say so."
	jobValuesNote      = " Never show a job value to the user."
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
			return ToolResult{}, fmt.Errorf("swarm_control: the job could not be stopped and may still be running; tell the user so: %w", err)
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
			return ToolResult{}, fmt.Errorf("swarm_control: the change could not be sent and the job goes on without it; tell the user so: %w", err)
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

func jobNote(result JobControlResult) string {
	note := jobNotes[result.Outcome]
	if result.PartsDone > 0 {
		note += jobPartsDoneNote
	}
	if result.PartsNotReached > 0 {
		note += jobPartsMissedNote
	}
	if len(result.Jobs) > 0 {
		note += jobValuesNote
	}
	return note
}
