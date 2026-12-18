package mailalert

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/chetto1983/aura/internal/db/sqlc"
)

// An answer's data is answerKind, the ledger ref of the alerted row and answerYes or answerNo,
// joined by answerSep: "ma|42|y". Telegram caps a button's data at 64 bytes, which an account and
// a Gofer message id do not fit; the largest ref takes 24.
const (
	answerKind = "ma"
	answerSep  = "|"
	answerYes  = "y"
	answerNo   = "n"
)

// ErrUnknownAlert is a ref that names no alert of the person's: another person's, a mail that was
// not alerted, or a row the ledger no longer keeps.
var ErrUnknownAlert = errors.New("no alert of this person carries this ref")

// Button is an answer an alert offers: its label, and the data its press carries back.
type Button struct{ Text, Data string }

// AnswerData is the data of the button that answers the alert written under ref.
func AnswerData(ref int64, useful bool) string {
	mark := answerNo
	if useful {
		mark = answerYes
	}
	return strings.Join([]string{answerKind, strconv.FormatInt(ref, 10), mark}, answerSep)
}

// ParseAnswer reads what AnswerData wrote, and nothing else: the data comes back from a client, so a
// ref that is not a positive number written as AnswerData writes it is no answer.
func ParseAnswer(data string) (ref int64, useful bool, ok bool) {
	parts := strings.Split(data, answerSep)
	if len(parts) != 3 || parts[0] != answerKind || (parts[2] != answerYes && parts[2] != answerNo) {
		return 0, false, false
	}
	ref, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || ref <= 0 || strconv.FormatInt(ref, 10) != parts[1] {
		return 0, false, false
	}
	return ref, parts[2] == answerYes, true
}

// Answer keeps the person's answer on the alert written under ref; the last press wins. A ref that
// names no alert of theirs is ErrUnknownAlert, and nothing is written.
func (s *Store) Answer(ctx context.Context, identityID string, ref int64, useful bool) error {
	feedback := FeedbackNotUseful
	if useful {
		feedback = FeedbackUseful
	}
	var n int64
	err := s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		var err error
		n, err = q.AnswerMailAlert(ctx, sqlc.AnswerMailAlertParams{
			IdentityID: id, Ref: pgtype.Int8{Int64: ref, Valid: true}, Feedback: pgtype.Text{String: feedback, Valid: true},
		})
		return err
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrUnknownAlert
	}
	return nil
}
