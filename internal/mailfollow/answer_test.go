package mailfollow

import (
	"context"
	"errors"
	"math"
	"slices"
	"testing"
	"time"
)

func TestAnswerDataRoundTrips(t *testing.T) {
	if got := AnswerData(42, ActionLater); got != "mf|42|r" {
		t.Fatalf("data %q", got)
	}
	for _, a := range []Action{ActionPrepare, ActionDrop, ActionLater, ActionContinue} {
		for _, id := range []int64{1, math.MaxInt64} {
			got, action, ok := ParseAnswer(AnswerData(id, a))
			if !ok || got != id || action != a {
				t.Errorf("%d %c: %d %c %v", id, a, got, action, ok)
			}
		}
	}
}

func TestParseAnswerRejectsForgedData(t *testing.T) {
	for _, data := range []string{
		"mf|x|r", "mf|1|z", "ma|1|y", "", "mf|1", "mf|1|r|r", "mf|0|r", "mf|-1|r", "mf|+1|r", "mf|01|r",
		"mf|1|", "mf|1|rr", "mf|9223372036854775808|r", "ma|1|r",
	} {
		if id, a, ok := ParseAnswer(data); ok {
			t.Errorf("%q read as %d %c", data, id, a)
		}
	}
}

func TestAnswerChangesOnlyTheStateTheButtonBelongsTo(t *testing.T) {
	loc := rome(t)
	later := AddWorkdays(tickNow, 3, loc)
	ahead, passed := tickNow.Add(time.Hour), tickNow.Add(-time.Hour)
	states := []State{StateOpen, StateAnswered, StateExpired, StateDropped, StateUndelivered}
	var watchedStates []State
	for _, state := range states {
		if state.Watched() {
			watchedStates = append(watchedStates, state)
		}
	}
	for action, c := range map[Action]struct {
		from           []State
		to             State
		deadline, want time.Time
	}{
		ActionDrop:     {watchedStates, StateDropped, passed, passed},
		ActionLater:    {[]State{StateExpired}, StateOpen, passed, later},
		ActionContinue: {[]State{StateAnswered, StateUndelivered}, StateOpen, ahead, ahead},
		Action('z'):    {nil, "", ahead, ahead},
	} {
		for _, state := range states {
			row := watched(1, "a1", "t-1", "s")
			row.State, row.Deadline = state, c.deadline
			store := &memoryFollows{rows: []Follow{row}, fail: map[string]error{}}
			got, err := answer(context.Background(), store, tickOwner, 1, action, tickNow, loc)
			if !slices.Contains(c.from, state) {
				if !errors.Is(err, ErrUnknown) || store.writes != 0 {
					t.Errorf("%c on %s: %v, writes %d", action, state, err, store.writes)
				}
				continue
			}
			if err != nil || got.State != c.to || !got.Deadline.Equal(c.want) || got.Deadline.Location() != loc ||
				store.rows[0].State != c.to || !store.rows[0].Deadline.Equal(c.want) {
				t.Errorf("%c on %s: %v, got %+v, row %+v", action, state, err, got, store.rows[0])
			}
		}
	}
}

// The reminder itself reopens the row, when the sweep finds it sent: the button only reads it.
func TestAnswerPrepareChangesNothing(t *testing.T) {
	loc := rome(t)
	for _, state := range []State{StateOpen, StateAnswered, StateExpired, StateDropped, StateUndelivered} {
		row := watched(1, "a1", "t-1", "s")
		row.State, row.Deadline = state, tickNow.Add(-time.Hour)
		store := &memoryFollows{rows: []Follow{row}, fail: map[string]error{}}
		got, err := answer(context.Background(), store, tickOwner, 1, ActionPrepare, tickNow, loc)
		if store.writes != 0 || store.rows[0] != row {
			t.Errorf("%s: %d writes, row %+v", state, store.writes, store.rows[0])
		}
		if state != StateExpired {
			if !errors.Is(err, ErrUnknown) {
				t.Errorf("%s: %v", state, err)
			}
			continue
		}
		want := row
		want.Deadline = row.Deadline.In(loc)
		if err != nil || got != want {
			t.Errorf("%s: %v, got %+v", state, err, got)
		}
	}
}

// An unchanged passed deadline would announce "nessuna risposta" about someone who has just written.
func TestAnswerContinueGivesAPassedDeadlineThreeMoreDays(t *testing.T) {
	for _, deadline := range []time.Time{tickNow, tickNow.Add(-48 * time.Hour)} {
		row := watched(1, "a1", "t-1", "s")
		row.State, row.Deadline = StateAnswered, deadline
		store := &memoryFollows{rows: []Follow{row}, fail: map[string]error{}}
		got, err := answer(context.Background(), store, tickOwner, 1, ActionContinue, tickNow, time.UTC)
		if err != nil || !got.Deadline.Equal(AddWorkdays(tickNow, 3, time.UTC)) {
			t.Errorf("%s: %v, %+v", deadline, err, got)
		}
	}
}

// The sweep moves the row between the read and the swap, and a failure changes nothing.
func TestAnswerLosesARaceAndReportsAFailure(t *testing.T) {
	row := watched(1, "a1", "t-1", "s")
	row.State = StateExpired
	store := &memoryFollows{rows: []Follow{row}, fail: map[string]error{}}
	store.beforeSwap = func() { store.rows[0].State = StateAnswered }
	if _, err := answer(context.Background(), store, tickOwner, 1, ActionLater, tickNow, time.UTC); !errors.Is(err, ErrUnknown) {
		t.Fatalf("lost race: %v", err)
	}
	down := errors.New("down")
	for _, method := range []string{"list", "transition/1"} {
		store = &memoryFollows{rows: []Follow{row}, fail: map[string]error{method: down}}
		if _, err := answer(context.Background(), store, tickOwner, 1, ActionLater, tickNow, time.UTC); !errors.Is(err, down) {
			t.Errorf("%s: %v", method, err)
		}
	}
	store = &memoryFollows{rows: []Follow{row}, fail: map[string]error{}}
	if _, err := answer(context.Background(), store, tickOwner, 2, ActionDrop, tickNow, time.UTC); !errors.Is(err, ErrUnknown) {
		t.Fatalf("no such row: %v", err)
	}
}
