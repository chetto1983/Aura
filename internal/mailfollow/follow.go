// Package mailfollow keeps the mail conversations a person asked Aura to follow
// (docs/superpowers/specs/2026-12-21-mail-follow-ups-design.md).
package mailfollow

import (
	"errors"
	"time"
)

// State is where a follow-up stands. An open one is watched for an answer and its deadline, an
// expired or undelivered one for a late answer.
type State string

// The five states. An undelivered mail got a delivery report back, not an answer.
const (
	StateOpen     State = "open"
	StateAnswered State = "answered"
	StateExpired  State = "expired"
	StateDropped  State = "dropped"

	StateUndelivered State = "undelivered"
)

// DefaultWorkdays is how far off a deadline is set when the person states none, and how far
// "Ricordamelo tra 3 giorni" moves one.
const DefaultWorkdays = 3

// Watched says whether the sweep still reads the conversation of a row in this state. An
// undelivered one is: the same senders report a delay the server is still retrying.
func (s State) Watched() bool {
	return s == StateOpen || s == StateExpired || s == StateUndelivered
}

// MaxOpen is the most conversations one identity follows at a time.
const MaxOpen = 50

// Lookback is how far back a followed conversation is read: where the line of a mail just followed
// starts at the earliest, and where the sweep brings a line that fell behind.
const Lookback = 14 * 24 * time.Hour

// ClosedKept is how long a follow-up that is no longer open is kept.
const ClosedKept = 30 * 24 * time.Hour

var (
	// ErrTooMany refuses the follow-up past MaxOpen.
	ErrTooMany = errors.New("too many open follow-ups")
	// ErrUnknown is a number the identity has no follow-up under.
	ErrUnknown = errors.New("no follow-up with that number")
	// ErrThreadFollowed is a conversation another watched follow-up already covers.
	ErrThreadFollowed = errors.New("that conversation is already followed")
)

// Follow is one followed conversation, keyed on Gofer's account and thread id.
type Follow struct {
	ID int64
	// AnchorID is the message the person pointed at, the reply target. Counterpart is who an answer
	// is awaited from: a display name, else the address. Counterpart and Subject are the sender's
	// text on one line.
	Account, ThreadID, AnchorID, Counterpart, Subject string
	// A message counts as new when it is newer than LineAt. ChangedAt is when the conversation was
	// last followed or State last changed.
	AnchorAt, LineAt, Deadline, ChangedAt time.Time
	// FailingSince is when the account first failed to read, zero while it reads; FailureNotice is
	// when that was last told. ListsFailed is an outage in which not even the accounts could be
	// listed, so it does not say how long an account has been missing.
	FailingSince, FailureNotice time.Time
	ListsFailed                 bool
	// Origin is the conversation the person asked in, "" when there was none.
	Origin string
	State  State
}
