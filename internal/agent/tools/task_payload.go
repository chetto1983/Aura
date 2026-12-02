package tools

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"

	"github.com/chetto1983/aura/internal/storedjson"
)

// requireTaskPayload refuses a reminder with no text and an agent_job with no goal. A scheduled run
// starts in a fresh session where nobody can be asked, so the missing part must be asked for now:
// the reminder handler would otherwise deliver a generic line, and an empty job fails every run
// until the scheduler pauses it (measured 2026-11-05: payload={} paused after three failures).
func requireTaskPayload(kind string, payload json.RawMessage) error {
	var field, missing string
	switch kind {
	case "reminder":
		field, missing = "text", "a reminder needs payload.text, the words to deliver"
	case "agent_job":
		field, missing = "goal", "an agent_job needs payload.goal, a self-contained description of what to do when it runs"
	case "message":
		field, missing = "text", "a message needs payload.text, the words to send"
	default:
		return nil
	}
	var fields map[string]any
	_ = json.Unmarshal(payload, &fields)
	if value, ok := fields[field].(string); ok && strings.TrimSpace(value) != "" {
		return nil
	}
	return fmt.Errorf("task schedule: %s", missing)
}

// flatText is flatLine capped at maxRunes plus "…".
func flatText(text string, maxRunes int) string {
	flat := flatLine(text)
	if runes := []rune(flat); len(runes) > maxRunes {
		return string(runes[:maxRunes]) + "…"
	}
	return flat
}

// flatLine puts text someone else wrote on one line for a list or an approval card: whitespace
// runs, line breaks included, collapse to one space, and every other non-printable rune (a
// control, a bidi override, a zero-width) is dropped.
func flatLine(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, strings.Join(strings.Fields(text), " "))
}

// unstorablePayloadError is a payload the scheduler_tasks.payload jsonb column would refuse, or
// would hand back to encoding/json read another way (storedjson.Check). It is whole as written:
// nothing is missing, so it names what to change and no argument list.
type unstorablePayloadError struct{ problem, fix string }

func (e unstorablePayloadError) Error() string {
	return "task schedule: the payload holds " + e.problem + ". Call it again and " + e.fix + ". No task was created"
}

func storablePayload(payload json.RawMessage) error {
	if len(payload) == 0 {
		return nil
	}
	if problem, fix := storedjson.Explain(storedjson.Check(payload, storedjson.MaxDepth)); problem != "" {
		return unstorablePayloadError{problem: problem, fix: fix}
	}
	return nil
}
