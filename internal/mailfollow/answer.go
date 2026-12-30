package mailfollow

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Action is an answer to a notice.
type Action byte

// The answers: draft a reminder, stop following, move the deadline, and follow again after someone
// wrote.
const (
	ActionPrepare  Action = 's'
	ActionDrop     Action = 'n'
	ActionLater    Action = 'r'
	ActionContinue Action = 'k'
)

// An answer's data is answerKind, the follow-up's number and the action, joined by answerSep:
// "mf|42|r". Telegram caps a button's data at 64 bytes; the largest number takes 24.
const (
	answerKind = "mf"
	answerSep  = "|"
)

// answerable says in which states each answer may find the row: those of the notice that offers it,
// except that a follow-up can be stopped for as long as it is watched.
var answerable = map[Action]func(State) bool{
	ActionPrepare:  oneOf(StateExpired),
	ActionDrop:     State.Watched,
	ActionLater:    oneOf(StateExpired),
	ActionContinue: oneOf(StateAnswered, StateUndelivered),
}

func oneOf(states ...State) func(State) bool {
	return func(s State) bool { return slices.Contains(states, s) }
}

// AnswerData is the data of the button that answers follow-up id with a.
func AnswerData(id int64, a Action) string {
	return strings.Join([]string{answerKind, strconv.FormatInt(id, 10), string(rune(a))}, answerSep)
}

// ParseAnswer reads what AnswerData wrote, and nothing else: the data comes back from a client.
func ParseAnswer(data string) (id int64, a Action, ok bool) {
	parts := strings.Split(data, answerSep)
	if len(parts) != 3 || parts[0] != answerKind || len(parts[2]) != 1 || answerable[Action(parts[2][0])] == nil {
		return 0, 0, false
	}
	id, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != parts[1] {
		return 0, 0, false
	}
	return id, Action(parts[2][0]), true
}

// rowStore is what reading and swapping a follow-up's state needs.
type rowStore interface {
	List(ctx context.Context, identityID string, closedSince time.Time) ([]Follow, error)
	Transition(ctx context.Context, identityID string, id int64, from, to State, deadline, lineAt time.Time) (bool, error)
}

// Answer applies the person's answer to follow-up id and returns it as it now is, its deadline in
// loc. A number that is not theirs, or a row no longer in the state the answer needs, is ErrUnknown
// and nothing changes. ActionPrepare changes nothing either: the sweep reopens the row when it finds
// the reminder sent.
func (s *Store) Answer(ctx context.Context, identityID string, id int64, a Action, now time.Time, loc *time.Location) (Follow, error) {
	return answer(ctx, s, identityID, id, a, now, loc)
}

func answer(ctx context.Context, rows rowStore, identityID string, id int64, a Action, now time.Time, loc *time.Location,
) (Follow, error) {
	all, err := rows.List(ctx, identityID, time.Time{})
	if err != nil {
		return Follow{}, err
	}
	i := slices.IndexFunc(all, func(f Follow) bool { return f.ID == id })
	allowed := answerable[a]
	if i < 0 || allowed == nil || !allowed(all[i].State) {
		return Follow{}, ErrUnknown
	}
	f := all[i]
	if a == ActionPrepare {
		f.Deadline = f.Deadline.In(loc)
		return f, nil
	}
	to, deadline := StateOpen, time.Time{}
	switch {
	case a == ActionDrop:
		to = StateDropped
	// A passed deadline left as it is would announce that nobody answered about someone who wrote.
	case a == ActionLater || !f.Deadline.After(now):
		deadline = AddWorkdays(now, DefaultWorkdays, loc)
	}
	moved, err := rows.Transition(ctx, identityID, f.ID, f.State, to, deadline, time.Time{})
	if err != nil {
		return Follow{}, err
	}
	if !moved {
		return Follow{}, ErrUnknown
	}
	if !deadline.IsZero() {
		f.Deadline = deadline
	}
	f.State, f.Deadline = to, f.Deadline.In(loc)
	return f, nil
}
