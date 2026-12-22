package mailfollow

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
)

// verdict is what one good read means for a row. The zero value is nothing.
type verdict struct {
	to State
	// deadline is the new one of a reopened row. line is empty for a change nobody is told.
	deadline time.Time
	line     string
	actions  []Action
}

// judge decides a row on what arrived past its line. A person's message wins over a delivery report,
// and both over the person's own reminder and over the deadline.
func judge(f Follow, messages []Message, now time.Time, loc *time.Location) verdict {
	if reply, ok := newest(messages, f, func(m Message) bool { return !m.Own && !m.Report }); ok {
		return verdict{
			to: StateAnswered, actions: []Action{ActionContinue},
			line: fmt.Sprintf("«%s»: ha scritto %s.", subjectOf(f), reply.From),
		}
	}
	if _, ok := newest(messages, f, func(m Message) bool { return !m.Own && m.Report }); ok {
		// "Non risulta": the same senders also report a delay the server is still retrying.
		return verdict{
			to: StateUndelivered, actions: []Action{ActionContinue},
			line: fmt.Sprintf("«%s»: non risulta consegnata.", subjectOf(f)),
		}
	}
	if f.State == StateExpired {
		if own, ok := newest(messages, f, func(m Message) bool { return m.Own && m.Sent }); ok {
			return verdict{to: StateOpen, deadline: AddWorkdays(own.At, DefaultWorkdays, loc)}
		}
		return verdict{}
	}
	// A notice comes due in working hours, however long ago the deadline passed.
	if now.Before(f.Deadline) || !NoticeAt(now, loc).Equal(now) {
		return verdict{}
	}
	return verdict{
		to: StateExpired, actions: []Action{ActionDrop, ActionLater},
		line: fmt.Sprintf("«%s»: nessuna risposta da %s entro %s.", subjectOf(f), f.Counterpart, shortDate(f.Deadline.In(loc))),
	}
}

// newest is the latest message of f's conversation past its line that match picks.
func newest(messages []Message, f Follow, match func(Message) bool) (Message, bool) {
	var found Message
	for _, m := range messages {
		if m.ThreadID == f.ThreadID && m.At.After(f.LineAt) && m.At.After(found.At) && match(m) {
			found = m
		}
	}
	return found, !found.At.IsZero()
}

// settle changes the rows the read decides, and moves the line of the others that fell behind.
func (w *Watch) settle(ctx context.Context, identityID string, now time.Time, rows []Follow, messages []Message, t *told) error {
	var failed []error
	if slices.ContainsFunc(rows, func(f Follow) bool { return !f.FailingSince.IsZero() }) {
		failed = append(failed, w.Store.ClearFailing(ctx, identityID, rows[0].Account))
	}
	loc := w.zone(ctx, identityID)
	for _, f := range rows {
		v := judge(f, messages, now, loc)
		if v.to == "" {
			if f.LineAt.Before(now.Add(-lineBehind)) {
				failed = append(failed, w.Store.MoveLine(ctx, identityID, f.ID, now.Add(-lineBehind), now.Add(-Lookback)))
			}
			continue
		}
		if v.line != "" && t.full() {
			continue
		}
		moved, err := w.apply(ctx, identityID, f, v, messages)
		failed = append(failed, err)
		if moved {
			t.count(f.ID, v)
		}
	}
	return errors.Join(failed...)
}

// apply swaps the row to the verdict's state, its line moved past every message considered.
func (w *Watch) apply(ctx context.Context, identityID string, f Follow, v verdict, messages []Message) (bool, error) {
	last, _ := newest(messages, f, func(Message) bool { return true })
	if v.to == StateExpired {
		return w.Store.Expire(ctx, identityID, f.ID, f.Deadline, last.At)
	}
	return w.Store.Transition(ctx, identityID, f.ID, f.State, v.to, v.deadline, last.At)
}

func (t *told) count(id int64, v verdict) {
	switch v.to {
	case StateAnswered:
		t.answered++
	case StateUndelivered:
		t.undelivered++
	case StateExpired:
		t.expired++
	}
	if v.line != "" {
		t.items = append(t.items, item{id: id, line: v.line, actions: v.actions})
	}
}

func (w *Watch) zone(ctx context.Context, identityID string) *time.Location {
	if w.Zone == nil {
		return time.UTC
	}
	return w.Zone(ctx, identityID)
}
