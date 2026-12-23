package toolapprovals

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestMalformedInputIsUnavailableBeforeAnyQuery pins the refusals that need no database: a
// malformed key or a move the state table lacks never reaches the pool or the transaction.
func TestMalformedInputIsUnavailableBeforeAnyQuery(t *testing.T) {
	ctx := context.Background()
	store := NewStore(nil)
	owner, conv, token := uuid.NewString(), uuid.NewString(), uuid.NewString()
	input := Input{IdentityID: owner, ConversationID: conv, PauseToken: token}
	withConversation := func(c string) Input { in := input; in.ConversationID = c; return in }
	withToken := func(p string) Input { in := input; in.PauseToken = p; return in }
	for name, call := range map[string]func() error{
		"insert, malformed owner": func() error {
			return store.InsertTx(ctx, nil, Input{IdentityID: "x", ConversationID: conv, PauseToken: token})
		},
		"insert, malformed conversation": func() error { return store.InsertTx(ctx, nil, withConversation("x")) },
		"insert, malformed pause":        func() error { return store.InsertTx(ctx, nil, withToken("x")) },
		"decide, malformed pause": func() error {
			_, err := store.DecideTx(ctx, nil, Decision{PauseToken: "x", To: StatusAccepted})
			return err
		},
		"decide, malformed operator": func() error {
			_, err := store.DecideTx(ctx, nil, Decision{PauseToken: token, To: StatusAccepted, OperatorID: "x"})
			return err
		},
		"open, malformed owner":       func() error { _, err := store.Open(ctx, "x", conv); return err },
		"calls, malformed conv":       func() error { _, err := store.Calls(ctx, owner, "x"); return err },
		"decided, malformed owner":    func() error { _, err := store.Decided(ctx, "x", conv, 4); return err },
		"finish, malformed owner":     func() error { return store.Finish(ctx, "x", token, CallUnknown) },
		"stale, malformed owner":      func() error { _, err := store.StaleAccepted(ctx, "x", time.Now()); return err },
		"titles, malformed owner":     func() error { _, err := store.Titles(ctx, "x", []string{token}); return err },
		"titles, malformed pause":     func() error { _, err := store.Titles(ctx, owner, []string{token, "x"}); return err },
		"transition, malformed owner": func() error { return store.Transition(ctx, "x", token, StatusAccepted, StatusRunning) },
		// Refused before the identity transaction opens: the store has no pool here.
		"transition, pending -> accepted": func() error { return store.Transition(ctx, owner, token, StatusPending, StatusAccepted) },
		"transition, pending -> running":  func() error { return store.TransitionTx(ctx, nil, token, StatusPending, StatusRunning) },
		// Only DecideTx answers a pending record, with its pause (A4).
		"transition, pending -> declined":  func() error { return store.Transition(ctx, owner, token, StatusPending, StatusDeclined) },
		"transition, pending -> expired":   func() error { return store.TransitionTx(ctx, nil, token, StatusPending, StatusExpired) },
		"transition, pending -> not_run":   func() error { return store.TransitionTx(ctx, nil, token, StatusPending, StatusNotRun) },
		"transition, pending -> cancelled": func() error { return store.TransitionTx(ctx, nil, token, StatusPending, StatusCancelled) },
		"transition, done -> running":      func() error { return store.TransitionTx(ctx, nil, token, StatusDone, StatusRunning) },
		"transition, malformed record":     func() error { return store.TransitionTx(ctx, nil, "x", StatusAccepted, StatusRunning) },
		// Only a call that ran to done can have failed.
		"finish, running -> not_run, failed": func() error { return store.FinishTx(ctx, nil, token, StatusRunning, StatusNotRun, CallFailed) },
		"finish, running -> done, unknown":   func() error { return store.FinishTx(ctx, nil, token, StatusRunning, StatusDone, CallUnknown) },
		"finish, running -> unknown, failed": func() error { return store.FinishTx(ctx, nil, token, StatusRunning, StatusUnknown, CallFailed) },
		"finish, accepted -> not_run, failed": func() error {
			return store.FinishTx(ctx, nil, token, StatusAccepted, StatusNotRun, CallFailed)
		},
		"result committed, malformed owner": func() error {
			_, err := store.ResultCommitted(ctx, "x", Record{Input: input})
			return err
		},
	} {
		if err := call(); !errors.Is(err, ErrUnavailable) {
			t.Errorf("%s: err = %v, want ErrUnavailable", name, err)
		}
	}
}

// A decision to a state no decision reaches is the caller's bug, refused before any query and
// never confused with a record that is not there.
func TestDecideToAStateNoDecisionReachesIsInvalid(t *testing.T) {
	store := NewStore(nil)
	for _, to := range []Status{StatusRunning, StatusDone, StatusUnknown, StatusPending, Status("")} {
		_, err := store.DecideTx(context.Background(), nil, Decision{PauseToken: uuid.NewString(), To: to})
		if !errors.Is(err, ErrInvalidDecision) || errors.Is(err, ErrUnavailable) {
			t.Errorf("DecideTx to %q: err = %v, want ErrInvalidDecision and not ErrUnavailable", to, err)
		}
	}
}
