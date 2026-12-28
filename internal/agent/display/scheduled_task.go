package display

import (
	"cmp"
	"encoding/json"
	"regexp"
	"strings"
)

// ScheduledTask is the card of a task a call made: a reminder, a job or a message, never the
// installation's own work. Name is what the person asked for, empty for a
// task with no words of its own; At is the instant of a one-shot, which tells a task that ran and
// was deleted from one the person deleted.
type ScheduledTask struct {
	TaskID string `json:"taskId"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	At     string `json:"at,omitempty"`
}

const maxTaskNameRunes = 200

// editedMessage opens the answer of a message the operator corrected on its card
// (messagedrafts.Draft.OperatorEdits): the words the call asked for are not the ones it will send.
const editedMessage = "The operator edited your message before approving it."

const taskIDPattern = `([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})`

// The two answers that say a task exists: the task tool's (tools.scheduledResult, behind the note
// an accepted card adds) and the review's of a scheduled message (runner.resolveScheduledMessage,
// behind the note on what the operator edited). The first is read from the start and the second to
// the end, so words quoted inside a result name no task.
var (
	madeTask = regexp.MustCompile(`\A(?:\[Aura ran it [^\n]*\]\n)?scheduled task ` + taskIDPattern +
		` \(kind=(reminder|agent_job), `)
	approvedMessage = regexp.MustCompile(`scheduled message approved: it will be sent at \S+, and its outcome reported on the task's notify route \(task ` +
		taskIDPattern + `\)\z`)
)

func normalizeScheduledTask(in PreviewInput) (Payload, bool) {
	var args struct {
		Action       string `json:"action"`
		ScheduleKind string `json:"schedule_kind"`
		At           string `json:"at"`
		Kind         string `json:"kind"`
		Payload      struct {
			Title string `json:"title"`
			Text  string `json:"text"`
			Goal  string `json:"goal"`
		} `json:"payload"`
	}
	if json.Unmarshal([]byte(in.Arguments), &args) != nil || args.Action != "schedule" {
		return Payload{}, false
	}
	card := ScheduledTask{}
	if found := madeTask.FindStringSubmatch(in.ResultPreview); found != nil {
		card.TaskID, card.Kind = found[1], found[2]
	} else if found := approvedMessage.FindStringSubmatch(in.ResultPreview); found != nil && args.Kind == "message" {
		card.TaskID, card.Kind = found[1], args.Kind
	} else {
		return Payload{}, false
	}
	words := cmp.Or(strings.TrimSpace(args.Payload.Title), strings.TrimSpace(args.Payload.Text), args.Payload.Goal)
	if card.Kind == "message" && strings.HasPrefix(in.ResultPreview, editedMessage) {
		words = args.Payload.Title
	}
	name := []rune(strings.Join(strings.Fields(words), " "))
	card.Name = string(name[:min(len(name), maxTaskNameRunes)])
	if args.ScheduleKind == "at" {
		card.At = args.At
	}
	return Payload{Type: KindScheduledTask, ToolCallID: in.ToolCallID, ScheduledTask: &card}, true
}
