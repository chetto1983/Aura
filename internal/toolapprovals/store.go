// Package toolapprovals is the durable record of a tool call parked for the operator's approval
// (migration 0160): the exact arguments an accept runs, and the one-way state of that call.
package toolapprovals

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/utf8cut"
)

// Status is where a parked call stands. Only the moves in transitions exist.
type Status string

// The statuses of aura.tool_approvals.status.
const (
	StatusPending   Status = "pending"
	StatusAccepted  Status = "accepted"
	StatusRunning   Status = "running"
	StatusDone      Status = "done"
	StatusUnknown   Status = "unknown"
	StatusDeclined  Status = "declined"
	StatusExpired   Status = "expired"
	StatusCancelled Status = "cancelled"
	StatusNotRun    Status = "not_run"
)

// Source is what parked the call: the tool's own review, or the gateway's policy.
type Source string

// The sources of aura.tool_approvals.source.
const (
	SourceTool    Source = "tool"
	SourceGateway Source = "gateway"
)

// decisions are the answers DecideTx gives a pending record. Only DecideTx accepts, inside the
// resume transaction; a by-id Transition never does.
var decisions = []Status{StatusAccepted, StatusDeclined, StatusExpired, StatusNotRun, StatusCancelled}

// transitions is the by-id state table; not_run from running is a refusal of an approved call.
// No move leaves pending by id: a pending record is answered with its pause, in one resume
// transaction (DecideTx), so a by-id move would leave the pause open with no record behind it.
var transitions = map[Status][]Status{
	StatusAccepted: {StatusRunning, StatusNotRun, StatusCancelled},
	StatusRunning:  {StatusDone, StatusUnknown, StatusNotRun},
}

// CallKey names one call of one assistant turn. A pause token names exactly one, but no history
// message carries a pause token, so consumers join on the turn's seq and the call id.
type CallKey struct {
	AssistantSeq int
	ToolCallID   string
}

// Input is what the park round writes. ExecuteArgs are the arguments the accept runs and may hold
// message content: never log them. Title and Recipients are the card's words for its history: the
// tool's declared title and whom it sends to, writeOnly ones masked. MessageFields are the arguments
// the operator may correct before the accept, in order: nil when the call is not a message, empty
// when it is one with nothing to edit.
type Input struct {
	IdentityID, ConversationID, PauseToken, ToolCallID string
	// AssistantSeq is the seq CommitPause gives the parked assistant turn.
	AssistantSeq, CallIndex                                      int
	ToolName                                                     string
	Source                                                       Source
	ExecuteArgs                                                  json.RawMessage
	Fingerprint, Binding, RanNote, Brief, GrantTool, GrantAction string
	Title, Recipients                                            string
	MessageFields                                                []string
}

// LineRunes is the CHECK bound of Title and Recipients (migration 0186), in characters: one line of
// the Activity panel. A Heading's Subject keeps to it.
const LineRunes = 120

// Record is a stored parked call. Scope and OperatorID are empty until a decision sets them.
type Record struct {
	ID string
	Input
	Status            Status
	Scope, OperatorID string
	DecidedAt         time.Time
	// OperatorEdits is what the operator changed before accepting (EditTx), in MessageFields' order.
	// ExecuteArgs already holds it.
	OperatorEdits []approvaltext.FieldValue
}

// Decision answers a pending record. To is accepted, declined, expired, not_run or cancelled.
type Decision struct {
	PauseToken        string
	To                Status
	Scope, OperatorID string
}

// ErrUnavailable means the record is absent, foreign, malformed or not in the state a move
// needs. Callers must not reveal which.
var ErrUnavailable = errors.New("tool approval unavailable")

// ErrInvalidDecision means DecideTx was asked for a state no decision reaches: a caller's bug,
// never an answer about the record, so it is not ErrUnavailable.
var ErrInvalidDecision = errors.New("tool approval decision to a state no decision reaches")

// Store is the owner-scoped record store. The *Tx methods run in the caller's identity
// transaction; the others open one through db.WithIdentityTx.
type Store struct{ pool *pgxpool.Pool }

// NewStore binds the store to the aura_app runtime pool.
func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// InsertTx writes one pending record.
func (s *Store) InsertTx(ctx context.Context, q *sqlc.Queries, in Input) error {
	owner, conv, err := ownerConversation(in.IdentityID, in.ConversationID)
	if err != nil {
		return err
	}
	token, err := parseKey(in.PauseToken)
	if err != nil {
		return err
	}
	if err := q.InsertToolApproval(ctx, sqlc.InsertToolApprovalParams{
		IdentityID: owner, ConversationID: conv, PauseToken: token,
		AssistantSeq: int32(in.AssistantSeq), CallIndex: int32(in.CallIndex),
		ToolCallID: in.ToolCallID, ToolName: in.ToolName, Source: string(in.Source),
		ExecuteArgs: in.ExecuteArgs, ExecuteFingerprint: in.Fingerprint,
		ReviewBinding: in.Binding, RanNote: in.RanNote, Brief: in.Brief,
		GrantTool: in.GrantTool, GrantAction: in.GrantAction, Title: in.Title, Recipients: in.Recipients,
		MessageFields: in.MessageFields,
	}); err != nil {
		return fmt.Errorf("insert tool approval %s: %w", in.ToolCallID, err)
	}
	return nil
}

// DecideTx is the one-shot answer to a pending record; a second answer gets ErrUnavailable.
func (s *Store) DecideTx(ctx context.Context, q *sqlc.Queries, d Decision) (Record, error) {
	if !slices.Contains(decisions, d.To) {
		return Record{}, fmt.Errorf("%w: %q", ErrInvalidDecision, d.To)
	}
	token, err := parseKey(d.PauseToken)
	if err != nil {
		return Record{}, err
	}
	operator := pgtype.UUID{}
	if d.OperatorID != "" {
		if operator, err = parseKey(d.OperatorID); err != nil {
			return Record{}, err
		}
	}
	row, err := q.DecideToolApproval(ctx, sqlc.DecideToolApprovalParams{
		ToStatus: string(d.To), ApprovalScope: db.OptionalText(d.Scope), OperatorID: operator, PauseToken: token,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Record{}, ErrUnavailable
	}
	if err != nil {
		return Record{}, fmt.Errorf("decide tool approval %s: %w", d.PauseToken, err)
	}
	return recordFromRow(row), nil
}

// Open returns the conversation's pending, accepted and running records, in turn and call order.
func (s *Store) Open(ctx context.Context, ownerID, conversationID string) ([]Record, error) {
	return s.list(ctx, ownerID, conversationID, func(q *sqlc.Queries, owner, conv pgtype.UUID) ([]sqlc.AuraToolApprovals, error) {
		return q.ListOpenToolApprovals(ctx, sqlc.ListOpenToolApprovalsParams{IdentityID: owner, ConversationID: conv})
	})
}

// Decided returns every record of one parked turn, in call order.
func (s *Store) Decided(ctx context.Context, ownerID, conversationID string, assistantSeq int) ([]Record, error) {
	return s.list(ctx, ownerID, conversationID, func(q *sqlc.Queries, owner, conv pgtype.UUID) ([]sqlc.AuraToolApprovals, error) {
		return q.ListToolApprovalsOfTurn(ctx, sqlc.ListToolApprovalsOfTurnParams{
			IdentityID: owner, ConversationID: conv, AssistantSeq: int32(assistantSeq),
		})
	})
}

// Call is one parked call of a conversation, where it stands and what the operator edited in it.
type Call struct {
	CallKey
	Status Status
	Edits  []approvaltext.FieldValue
}

// Open reports a call whose result is still to come: pending, accepted or running.
func (c Call) Open() bool {
	return c.Status == StatusPending || c.Status == StatusAccepted || c.Status == StatusRunning
}

// Calls keys every record of the conversation by (assistant_seq, call id), with its state, in
// the turns' order.
func (s *Store) Calls(ctx context.Context, ownerID, conversationID string) ([]Call, error) {
	owner, conv, err := ownerConversation(ownerID, conversationID)
	if err != nil {
		return nil, err
	}
	var calls []Call
	err = db.WithIdentityTx(ctx, s.pool, ownerID, func(q *sqlc.Queries) error {
		rows, err := q.ListToolApprovalCalls(ctx, sqlc.ListToolApprovalCallsParams{IdentityID: owner, ConversationID: conv})
		for _, row := range rows {
			calls = append(calls, Call{
				AssistantSeq: int(row.AssistantSeq), ToolCallID: row.ToolCallID, Status: Status(row.Status),
				Edits: operatorEdits(row.MessageFields, row.OperatorEdits),
			})
		}
		return err
	})
	return calls, err
}

// StaleAccepted returns the owner's accepted records decided before the cutoff, oldest first.
// They are candidates: the caller keeps only turns with no card left to decide.
func (s *Store) StaleAccepted(ctx context.Context, ownerID string, decidedBefore time.Time) ([]Record, error) {
	owner, err := parseKey(ownerID)
	if err != nil {
		return nil, err
	}
	return s.collect(ctx, ownerID, func(q *sqlc.Queries) ([]sqlc.AuraToolApprovals, error) {
		return q.ListStaleAcceptedToolApprovals(ctx, sqlc.ListStaleAcceptedToolApprovalsParams{
			IdentityID: owner, DecidedAt: pgtype.Timestamptz{Time: decidedBefore, Valid: true},
		})
	})
}

// Running returns the owner's running records, oldest start first.
func (s *Store) Running(ctx context.Context, ownerID string) ([]Record, error) {
	owner, err := parseKey(ownerID)
	if err != nil {
		return nil, err
	}
	return s.collect(ctx, ownerID, func(q *sqlc.Queries) ([]sqlc.AuraToolApprovals, error) {
		return q.ListRunningToolApprovals(ctx, owner)
	})
}

// Decided is a decided card as the Activity panel shows it: no raw arguments, no fingerprint.
// Scope is set only on a card that was accepted. Details is the target and the arguments the card
// showed, masked as it masked them, "" when its pause is gone or it was not a gateway card;
// OmittedChars and OmittedArgs count what the card's limit cut from them, and Files is what it showed of
// the files the call sent. Edits is what the operator
// changed before accepting. Failed is a done call whose tool returned an error.
type Decided struct {
	ID, ConversationID, ToolName, Brief, Scope, Title, Recipients, Details string
	OmittedChars, OmittedArgs                                              int
	Status                                                                 Status
	DecidedAt                                                              time.Time
	Failed                                                                 bool
	Edits                                                                  []approvaltext.FieldValue
	Files                                                                  []approvaltext.CardFile
}

// DecidedBetween returns the owner's cards decided in [from, to), oldest decision first.
func (s *Store) DecidedBetween(ctx context.Context, ownerID string, from, to time.Time) ([]Decided, error) {
	owner, err := parseKey(ownerID)
	if err != nil {
		return nil, err
	}
	var decided []Decided
	err = db.WithIdentityTx(ctx, s.pool, ownerID, func(q *sqlc.Queries) error {
		rows, err := q.ListDecidedToolApprovals(ctx, sqlc.ListDecidedToolApprovalsParams{
			IdentityID: owner,
			FromTime:   pgtype.Timestamptz{Time: from, Valid: true},
			ToTime:     pgtype.Timestamptz{Time: to, Valid: true},
		})
		if err != nil {
			return fmt.Errorf("list decided tool approvals: %w", err)
		}
		for _, row := range rows {
			card := approvaltext.CardDetails(row.ResumeContext)
			decided = append(decided, Decided{
				ID: row.ID.String(), ConversationID: row.ConversationID.String(), ToolName: row.ToolName,
				Brief: row.Brief, Scope: row.ApprovalScope.String, Title: row.Title, Recipients: row.Recipients,
				Details: card.Text, OmittedChars: card.OmittedChars, OmittedArgs: card.OmittedArgs,
				Status: Status(row.Status), DecidedAt: row.DecidedAt.Time, Failed: row.Failed,
				Edits: operatorEdits(row.MessageFields, row.OperatorEdits), Files: approvaltext.FilesFromContext(row.ResumeContext),
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return decided, nil
}

// Heading is how a card's history row names it: the tool's declared title and whom it sends to. For
// a message, MessageFields are the record's (Input) and Subject is the start of the first one, on
// one line: what tells two closed cards to the same person apart.
type Heading struct {
	Title, Recipients string
	MessageFields     []string
	Subject           string
}

// Titles returns the heading of each of the owner's records parked by one of the pauses, keyed by
// pause token. A pause no call parked, such as an ask_user question, has no entry.
func (s *Store) Titles(ctx context.Context, ownerID string, pauseTokens []string) (map[string]Heading, error) {
	owner, err := parseKey(ownerID)
	if err != nil {
		return nil, err
	}
	keys := make([]pgtype.UUID, 0, len(pauseTokens))
	for _, token := range pauseTokens {
		key, err := parseKey(token)
		if err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	headings := make(map[string]Heading, len(keys))
	if len(keys) == 0 {
		return headings, nil
	}
	err = db.WithIdentityTx(ctx, s.pool, ownerID, func(q *sqlc.Queries) error {
		rows, err := q.ListToolApprovalTitles(ctx, sqlc.ListToolApprovalTitlesParams{IdentityID: owner, PauseTokens: keys})
		if err != nil {
			return fmt.Errorf("list tool approval titles: %w", err)
		}
		for _, row := range rows {
			headings[row.PauseToken.String()] = Heading{
				Title: row.Title, Recipients: row.Recipients,
				MessageFields: row.MessageFields, Subject: utf8cut.EllipsizeRunes(utf8cut.OneLine(row.Subject), LineRunes),
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return headings, nil
}

// CallResult is how a call that ran ended.
type CallResult int

// The results a finished call records. CallUnknown is a call that may have acted without its answer.
const (
	CallSucceeded CallResult = iota
	CallFailed
	CallUnknown
)

// Status is the state a call that ran with this result ends in.
func (r CallResult) Status() Status {
	if r == CallUnknown {
		return StatusUnknown
	}
	return StatusDone
}

// TransitionTx moves one record from one state to the next, if the state table has that move
// and the record is still in from.
func (s *Store) TransitionTx(ctx context.Context, q *sqlc.Queries, id string, from, to Status) error {
	return s.FinishTx(ctx, q, id, from, to, CallSucceeded)
}

// FinishTx is TransitionTx for the end of a call, recording in the same move whether its tool
// returned an error. Only a call that ran to done can have failed.
func (s *Store) FinishTx(ctx context.Context, q *sqlc.Queries, id string, from, to Status, result CallResult) error {
	failed := result == CallFailed
	if !allowed(from, to) || (result != CallSucceeded && to != result.Status()) {
		return ErrUnavailable
	}
	key, err := parseKey(id)
	if err != nil {
		return err
	}
	n, err := q.TransitionToolApproval(ctx, sqlc.TransitionToolApprovalParams{
		ID: key, FromStatus: string(from), ToStatus: string(to), Failed: failed,
	})
	if err != nil {
		return fmt.Errorf("transition tool approval %s %s -> %s: %w", id, from, to, err)
	}
	if n == 0 {
		return ErrUnavailable
	}
	return nil
}

// Transition is TransitionTx in an identity transaction of its own.
func (s *Store) Transition(ctx context.Context, ownerID, id string, from, to Status) error {
	if !allowed(from, to) {
		return ErrUnavailable
	}
	if _, err := parseKey(ownerID); err != nil {
		return err
	}
	return db.WithIdentityTx(ctx, s.pool, ownerID, func(q *sqlc.Queries) error {
		return s.TransitionTx(ctx, q, id, from, to)
	})
}

// Finish ends a running record with its call's result, in an identity transaction of its own.
func (s *Store) Finish(ctx context.Context, ownerID, id string, result CallResult) error {
	if _, err := parseKey(ownerID); err != nil {
		return err
	}
	return db.WithIdentityTx(ctx, s.pool, ownerID, func(q *sqlc.Queries) error {
		return s.FinishTx(ctx, q, id, StatusRunning, result.Status(), result)
	})
}

func allowed(from, to Status) bool { return slices.Contains(transitions[from], to) }

// SetScope stores the scope that took effect for an accepted record, which its reservation then
// reports in place of the one the operator chose.
func (s *Store) SetScope(ctx context.Context, ownerID, id, scope string) error {
	key, err := parseKey(id)
	if err != nil {
		return err
	}
	if _, err := parseKey(ownerID); err != nil {
		return err
	}
	return db.WithIdentityTx(ctx, s.pool, ownerID, func(q *sqlc.Queries) error {
		n, err := q.SetToolApprovalScope(ctx, sqlc.SetToolApprovalScopeParams{ApprovalScope: scope, ID: key})
		if err != nil {
			return fmt.Errorf("set tool approval scope %s: %w", id, err)
		}
		if n == 0 {
			return ErrUnavailable
		}
		return nil
	})
}

// ResultCommitted is whether the record's call already has its tool turn after the parked turn.
// An earlier turn with the same call id answered another round's call.
func (s *Store) ResultCommitted(ctx context.Context, ownerID string, r Record) (bool, error) {
	_, conv, err := ownerConversation(ownerID, r.ConversationID)
	if err != nil {
		return false, err
	}
	var committed bool
	err = db.WithIdentityTx(ctx, s.pool, ownerID, func(q *sqlc.Queries) error {
		found, err := q.HasToolResultAfterSeq(ctx, sqlc.HasToolResultAfterSeqParams{
			ConversationID: conv, ToolCallID: r.ToolCallID, AfterSeq: int32(r.AssistantSeq),
		})
		committed = found
		return err
	})
	return committed, err
}

func (s *Store) list(ctx context.Context, ownerID, conversationID string,
	read func(*sqlc.Queries, pgtype.UUID, pgtype.UUID) ([]sqlc.AuraToolApprovals, error)) ([]Record, error) {
	owner, conv, err := ownerConversation(ownerID, conversationID)
	if err != nil {
		return nil, err
	}
	return s.collect(ctx, ownerID, func(q *sqlc.Queries) ([]sqlc.AuraToolApprovals, error) { return read(q, owner, conv) })
}

func (s *Store) collect(ctx context.Context, ownerID string, read func(*sqlc.Queries) ([]sqlc.AuraToolApprovals, error)) ([]Record, error) {
	var records []Record
	err := db.WithIdentityTx(ctx, s.pool, ownerID, func(q *sqlc.Queries) error {
		rows, err := read(q)
		for _, row := range rows {
			records = append(records, recordFromRow(row))
		}
		return err
	})
	return records, err
}

func ownerConversation(ownerID, conversationID string) (pgtype.UUID, pgtype.UUID, error) {
	owner, err := parseKey(ownerID)
	if err != nil {
		return pgtype.UUID{}, pgtype.UUID{}, err
	}
	conv, err := parseKey(conversationID)
	return owner, conv, err
}

func parseKey(value string) (pgtype.UUID, error) {
	parsed, err := uuid.Parse(value)
	if err != nil {
		return pgtype.UUID{}, ErrUnavailable
	}
	return pgtype.UUID{Bytes: parsed, Valid: true}, nil
}

func recordFromRow(row sqlc.AuraToolApprovals) Record {
	return Record{
		ID:         row.ID.String(),
		IdentityID: row.IdentityID.String(), ConversationID: row.ConversationID.String(),
		PauseToken: row.PauseToken.String(), ToolCallID: row.ToolCallID,
		AssistantSeq: int(row.AssistantSeq), CallIndex: int(row.CallIndex),
		ToolName: row.ToolName, Source: Source(row.Source), ExecuteArgs: json.RawMessage(row.ExecuteArgs),
		Fingerprint: row.ExecuteFingerprint, Binding: row.ReviewBinding, RanNote: row.RanNote,
		Brief: row.Brief, GrantTool: row.GrantTool, GrantAction: row.GrantAction,
		Title: row.Title, Recipients: row.Recipients, MessageFields: row.MessageFields,
		Status: Status(row.Status), Scope: row.ApprovalScope.String,
		OperatorID: row.OperatorID.String(), DecidedAt: row.DecidedAt.Time,
		OperatorEdits: operatorEdits(row.MessageFields, row.OperatorEdits),
	}
}
