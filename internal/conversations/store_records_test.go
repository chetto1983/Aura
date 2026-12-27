package conversations

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/db/sqlc"
)

// Only a message whose screen may be behind reads the records, and when it cannot it is not written:
// its place is not known.
func TestParentAfterRecords(t *testing.T) {
	t.Parallel()
	boom := errors.New("no database")
	unreadable := sqlc.New(&fakeDBTX{queryRowVal: &fakeRow{scanErr: boom}})
	conv := uuid.NewString()
	for name, tc := range map[string]struct {
		p    AppendTurnParams
		want *int
		err  error
	}{
		"a turn of a run":                   {AppendTurnParams{Seq: 5}, nil, nil},
		"a fork":                            {AppendTurnParams{Seq: 5, ParentSeq: new(2)}, new(2), nil},
		"a message from the turn before it": {AppendTurnParams{Seq: 5, ParentSeq: new(4), AfterRecords: true}, new(4), nil},
		"a message from further back":       {AppendTurnParams{Seq: 5, ParentSeq: new(3), AfterRecords: true}, nil, boom},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tc.p.ConversationID = conv
			got, err := parentAfterRecords(context.Background(), unreadable, tc.p)
			if !errors.Is(err, tc.err) {
				t.Fatalf("err = %v, want %v", err, tc.err)
			}
			if (got == nil) != (tc.want == nil) || got != nil && *got != *tc.want {
				t.Errorf("parent = %v, want %v", got, tc.want)
			}
		})
	}
}
