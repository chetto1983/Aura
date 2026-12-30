package docfields

import (
	"context"
	"errors"
	"fmt"

	"github.com/chetto1983/aura/internal/arcadedb"
)

// ErrNotMoved wraps a failed Move that wrote nothing. A failure without it may still have moved the
// document: the server goes on with a script whose caller has stopped waiting.
var ErrNotMoved = errors.New("the document fields did not move")

// errUnanswered marks a script that was sent and of which nobody can say how it ended.
var errUnanswered = errors.New("the answer did not come")

// moveOutcome says what a failed carry left behind.
func moveOutcome(err error) error {
	if err == nil || errors.Is(err, errUnanswered) {
		return err
	}
	return fmt.Errorf("%w: %w", ErrNotMoved, err)
}

// scriptOutcome is the end of a carry whose script failed with err. The record it was moving, if any, is
// looked for on the new key: there, the move was done. Still on the old one, it proves nothing, unless
// the server answered that it refused.
func scriptOutcome(ctx context.Context, c *arcadedb.Client, recordID, toKey string, err error) error {
	if recordID != "" {
		there, found, readErr := byKey(context.WithoutCancel(ctx), c, toKey)
		if readErr == nil && found && there.RecordID == recordID {
			return nil
		}
	}
	if _, answered := errors.AsType[*arcadedb.ServerError](err); answered {
		return err
	}
	return fmt.Errorf("%w: %w", errUnanswered, err)
}
