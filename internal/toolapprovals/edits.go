package toolapprovals

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/storedjson"
)

// maxEditedArgsBytes bounds a call's arguments once a person edited them.
const maxEditedArgsBytes = 256 << 10

// ErrInvalidEdit is what every EditError wraps: the operator's edit was refused, and no decision
// was taken.
var ErrInvalidEdit = errors.New("the edit was refused")

// EditReason says why an edit was refused, as a code a surface translates.
type EditReason string

// The reasons of an EditError.
const (
	// EditNotEditable: the record does not let the operator change that argument, or the call is
	// no message, or the answer is not an accept.
	EditNotEditable EditReason = "not_editable"
	// EditEmpty: the new text would show as nothing.
	EditEmpty EditReason = "empty"
	// EditNotText: the value is no text Aura can store.
	EditNotText EditReason = "not_text"
	// EditRepeated: the edits name the field twice.
	EditRepeated EditReason = "repeated"
	// EditTooLong: the arguments would pass maxEditedArgsBytes.
	EditTooLong EditReason = "too_long"
)

// EditError names the field of a refused edit, "" when the edits as a whole are not readable. It
// never holds the value.
type EditError struct {
	Field  string
	Reason EditReason
}

func (e *EditError) Error() string {
	if e.Field == "" {
		return fmt.Sprintf("%v (%s)", ErrInvalidEdit, e.Reason)
	}
	return fmt.Sprintf("%v: field %q (%s)", ErrInvalidEdit, e.Field, e.Reason)
}

func (e *EditError) Unwrap() error { return ErrInvalidEdit }

// ParseEdits reads the edits of an accept, an object of texts by field name, as they came over the
// wire; nil when there are none. It is stricter than encoding/json, which keeps the last of two
// equal names, reads null as "" and replaces bytes that are not UTF-8: each would send a text
// nobody saw.
func ParseEdits(raw json.RawMessage) (map[string]string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var values map[string]json.RawMessage
	if json.Unmarshal(raw, &values) != nil {
		return nil, &EditError{Reason: EditNotText}
	}
	edits := make(map[string]string, len(values))
	for _, name := range slices.Sorted(maps.Keys(values)) {
		var text string
		if values[name][0] != '"' || storedjson.Check(values[name], 0) != nil || json.Unmarshal(values[name], &text) != nil {
			return nil, &EditError{Field: name, Reason: EditNotText}
		}
		edits[name] = text
	}
	if err := storedjson.Check(raw, 1); err != nil {
		if repeated, ok := errors.AsType[*storedjson.RepeatedKeyError](err); ok {
			return nil, &EditError{Field: repeated.Later, Reason: EditRepeated}
		}
		return nil, &EditError{Reason: EditNotText}
	}
	return edits, nil
}

// ApplyEdits is rec's arguments with the operator's texts in place, and the ones that changed, nil
// when every text is the one the call already has. The record alone says what may change
// (Input.MessageFields). One field refused refuses them all; an argument nobody edited keeps its
// value as it is stored.
func ApplyEdits(rec Record, edits map[string]string) (json.RawMessage, map[string]string, error) {
	var args map[string]json.RawMessage
	if err := json.Unmarshal(rec.ExecuteArgs, &args); err != nil {
		return nil, nil, fmt.Errorf("read the parked arguments: %w", err)
	}
	texts, err := rec.Texts()
	if err != nil {
		return nil, nil, err
	}
	changed, longest := map[string]string{}, ""
	for _, name := range slices.Sorted(maps.Keys(edits)) {
		text := edits[name]
		original, editable := texts[name]
		switch {
		case !editable:
			return nil, nil, &EditError{Field: name, Reason: EditNotEditable}
		case !utf8.ValidString(text) || strings.ContainsRune(text, 0):
			return nil, nil, &EditError{Field: name, Reason: EditNotText}
		case strings.TrimSpace(approvaltext.VisibleText(text)) == "":
			return nil, nil, &EditError{Field: name, Reason: EditEmpty}
		case text == original:
			continue
		}
		encoded, err := encodeJSON(text)
		if err != nil {
			return nil, nil, err
		}
		args[name], changed[name] = encoded, text
		if len(text) > len(changed[longest]) {
			longest = name
		}
	}
	if len(changed) == 0 {
		return rec.ExecuteArgs, nil, nil
	}
	edited, err := encodeJSON(args)
	if err != nil {
		return nil, nil, err
	}
	if len(edited) > maxEditedArgsBytes {
		return nil, nil, &EditError{Field: longest, Reason: EditTooLong}
	}
	return edited, changed, nil
}

// Texts is the whole text of each argument the operator may change (Input.MessageFields), by name.
func (r Record) Texts() (map[string]string, error) {
	var args map[string]json.RawMessage
	if err := json.Unmarshal(r.ExecuteArgs, &args); err != nil {
		return nil, fmt.Errorf("read the parked arguments: %w", err)
	}
	texts := make(map[string]string, len(r.MessageFields))
	for _, name := range r.MessageFields {
		var text string
		if err := json.Unmarshal(args[name], &text); err != nil {
			return nil, fmt.Errorf("read the parked argument %q: %w", name, err)
		}
		texts[name] = text
	}
	return texts, nil
}

// encodeJSON is json.Marshal without its escaping of <, > and &, which would count an HTML text
// at up to six times its size against maxEditedArgsBytes.
func encodeJSON(v any) (json.RawMessage, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, fmt.Errorf("encode the edited arguments: %w", err)
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

// Edit is what the operator's edits make of a record: ApplyEdits' result, with the fingerprint of
// the new arguments and the brief of the rewritten card.
type Edit struct {
	Args               json.RawMessage
	Changed            map[string]string
	Fingerprint, Brief string
}

// EditTx writes the edit on a record DecideTx has just accepted in the same transaction, and
// returns the record as it is now stored.
func (s *Store) EditTx(ctx context.Context, q *sqlc.Queries, id string, e Edit) (Record, error) {
	key, err := parseKey(id)
	if err != nil {
		return Record{}, err
	}
	changed, err := encodeJSON(e.Changed)
	if err != nil {
		return Record{}, err
	}
	row, err := q.EditToolApproval(ctx, sqlc.EditToolApprovalParams{
		ID: key, ExecuteArgs: e.Args, ExecuteFingerprint: e.Fingerprint, OperatorEdits: changed, Brief: e.Brief,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Record{}, ErrUnavailable
	}
	if err != nil {
		return Record{}, fmt.Errorf("edit tool approval %s: %w", id, err)
	}
	return recordFromRow(row), nil
}

// PendingMessage is the whole text of each field the operator may change in the message that waits
// behind the pause, in the record's order; empty for a message with nothing to edit. A record that
// is not pending, not the owner's or not a message is ErrUnavailable.
func (s *Store) PendingMessage(ctx context.Context, ownerID, pauseToken string) ([]approvaltext.FieldValue, error) {
	owner, err := parseKey(ownerID)
	if err != nil {
		return nil, err
	}
	token, err := parseKey(pauseToken)
	if err != nil {
		return nil, err
	}
	var row sqlc.GetPendingMessageRow
	err = db.WithIdentityTx(ctx, s.pool, ownerID, func(q *sqlc.Queries) error {
		row, err = q.GetPendingMessage(ctx, sqlc.GetPendingMessageParams{IdentityID: owner, PauseToken: token})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrUnavailable
	}
	if err != nil {
		return nil, fmt.Errorf("read the message of pause %s: %w", pauseToken, err)
	}
	texts, err := Record{ExecuteArgs: row.ExecuteArgs, MessageFields: row.MessageFields}.Texts()
	if err != nil {
		return nil, fmt.Errorf("read the message of pause %s: %w", pauseToken, err)
	}
	return inOrder(row.MessageFields, texts), nil
}

// operatorEdits reads the operator_edits column, which only EditTx writes, in the record's field
// order, which jsonb does not keep.
func operatorEdits(fields []string, raw []byte) []approvaltext.FieldValue {
	var changed map[string]string
	if json.Unmarshal(raw, &changed) != nil || len(changed) == 0 {
		return nil
	}
	return inOrder(fields, changed)
}

func inOrder(fields []string, texts map[string]string) []approvaltext.FieldValue {
	values := make([]approvaltext.FieldValue, 0, len(texts))
	for _, name := range fields {
		if text, ok := texts[name]; ok {
			values = append(values, approvaltext.FieldValue{Name: name, Value: text})
		}
	}
	return values
}
