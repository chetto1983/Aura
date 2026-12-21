//go:build db_integration

package toolapprovals

import (
	"reflect"
	"testing"

	"github.com/google/uuid"
)

// The titles read names the caller's own parked calls only: a pause another identity parked, or one
// no call parked (an ask_user question), has no entry. The masked recipient round-trips as written.
func TestTitlesNameOnlyTheCallersRecords(t *testing.T) {
	f := newFixture(t)
	mine := f.insert(f.input(4, 0, "call-mine"))
	other := &fixture{t: t, ctx: f.ctx, pool: f.pool, store: f.store, owner: f.seedOwner(), conv: uuid.NewString()}
	other.exec(other.owner, `INSERT INTO aura.conversations (id, identity_id) VALUES ($1, $2)`, other.conv, other.owner)
	theirs := other.insert(other.input(4, 0, "call-theirs"))
	question := uuid.NewString()
	asked := []string{mine.PauseToken, theirs.PauseToken, question}

	for _, tc := range []struct {
		owner string
		want  Record
	}{{f.owner, mine}, {other.owner, theirs}} {
		got, err := f.store.Titles(f.ctx, tc.owner, asked)
		want := map[string]Heading{tc.want.PauseToken: {Title: tc.want.Title, Recipients: tc.want.Recipients}}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("titles for %s = %+v, %v; want %+v", tc.owner, got, err, want)
		}
	}
	if mine.Recipients != "me@example.com, ••••" {
		t.Fatalf("the fixture's recipients are %q; the masked value no longer round-trips", mine.Recipients)
	}
	if got, err := f.store.Titles(f.ctx, f.owner, nil); err != nil || len(got) != 0 {
		t.Fatalf("titles of no pause = %+v, %v; want none", got, err)
	}
}
