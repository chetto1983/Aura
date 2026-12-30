package mailfollow

import (
	"context"
	"errors"
	"time"
)

// verdict is what one good read means for a row. The zero value is nothing.
type verdict struct {
	to State
	// deadline is the new one of a row the person wrote in again. told has no case for a change nobody
	// is told. seen moves the line of a row that stays as it is.
	deadline, seen time.Time
	told           Told
}

// judge decides a row on what arrived past its line. A person's message wins over a delivery report,
// and both over the person's own message and over the deadline.
func judge(f Follow, messages []Message, now time.Time, loc *time.Location) verdict {
	if reply, ok := newest(messages, f, func(m Message) bool { return !m.Own && !m.Report }); ok {
		answered := tell(f, CaseAnswered)
		answered.Who, answered.Open = Name(reply.From), pageOf(reply)
		return verdict{to: StateAnswered, told: answered}
	}
	report, reported := newest(messages, f, func(m Message) bool { return !m.Own && m.Report })
	if reported && f.State != StateUndelivered {
		// "Non risulta": the same senders also report a delay the server is still retrying.
		undelivered := tell(f, CaseUndelivered)
		// The report may be about what the person wrote since, maybe to others too.
		if _, again := newest(messages, f, func(m Message) bool { return m.Own && m.At.After(f.AnchorAt) }); again {
			undelivered.Who = ""
		}
		undelivered.Open = pageOf(report)
		return verdict{to: StateUndelivered, told: undelivered}
	}
	// Written again after the deadline, or after the report about what was sent before. The new
	// deadline is later than the message, so one message does this once.
	own, sent := newest(messages, f, func(m Message) bool { return m.Own && m.Sent })
	since := f.Deadline
	if f.State == StateUndelivered {
		since = report.At
	}
	if sent && own.At.After(since) {
		return verdict{to: StateOpen, deadline: AddWorkdays(own.At, DefaultWorkdays, loc)}
	}
	if reported {
		return verdict{seen: report.At}
	}
	// A notice comes due in working hours, however long ago the deadline passed.
	if f.State != StateOpen || now.Before(f.Deadline) || !NoticeAt(now, loc).Equal(now) {
		return verdict{}
	}
	expired := tell(f, CaseExpired)
	expired.Sent = f.AnchorAt.In(loc)
	return verdict{to: StateExpired, told: expired}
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

// settle changes the rows the read decides, and moves the line of the others that fell behind. The
// rows whose deadline passed are left to expire, as many as the notice still has room for. whose reads
// the mail a verdict is told about, before its row moves: a run that ends there has lost nothing.
func (w *Watch) settle(ctx context.Context, identityID string, now time.Time, rows []Follow, messages []Message, t *told,
	whose func(f Follow, about *Told),
) ([]overdue, error) {
	var failed []error
	var late []overdue
	loc := w.zone(ctx, identityID)
	for _, f := range rows {
		v := judge(f, messages, now, loc)
		switch {
		case v.to == StateExpired:
			late = append(late, overdue{Follow: f, verdict: v})
		case !v.seen.IsZero():
			failed = append(failed, w.Store.MoveLine(ctx, identityID, f.ID, v.seen, v.seen))
		case v.to == "":
			if f.LineAt.Before(now.Add(-lineBehind)) {
				failed = append(failed, w.Store.MoveLine(ctx, identityID, f.ID, now.Add(-lineBehind), now.Add(-Lookback)))
			}
		case v.told.Case != "" && t.full():
		default:
			if v.told.Case != "" {
				whose(f, &v.told)
			}
			moved, err := w.apply(ctx, identityID, f, v, messages)
			failed = append(failed, err)
			if moved {
				t.count(v)
			}
		}
	}
	return late[:min(len(late), noticeItems-len(t.items))], errors.Join(failed...)
}

// apply swaps the row to the verdict's state, its line moved past what others wrote. The person's own
// message does not move it: a reply that crossed theirs is dated before it and can arrive after.
func (w *Watch) apply(ctx context.Context, identityID string, f Follow, v verdict, messages []Message) (bool, error) {
	// The state stays open: the swap is on the deadline that was judged.
	if v.to == f.State {
		return w.Store.Postpone(ctx, identityID, f.ID, f.Deadline, v.deadline)
	}
	last, _ := newest(messages, f, func(m Message) bool { return !m.Own })
	return w.Store.Transition(ctx, identityID, f.ID, f.State, v.to, v.deadline, last.At)
}

func (t *told) count(v verdict) {
	switch v.to {
	case StateAnswered:
		t.answered++
	case StateUndelivered:
		t.undelivered++
	case StateExpired:
		t.expired++
	}
	if v.told.Case != "" {
		t.items = append(t.items, v.told)
	}
}

func (w *Watch) zone(ctx context.Context, identityID string) *time.Location {
	if w.Zone == nil {
		return time.UTC
	}
	return w.Zone(ctx, identityID)
}
