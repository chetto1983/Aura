package approvalgrants

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// A malformed identity id or an empty tool is refused before any query: the store needs no
// pool to say so.
func TestStoreRefusesBadInputBeforeAnyQuery(t *testing.T) {
	store, ctx := New(nil), context.Background()
	if err := store.Grant(ctx, "not-a-uuid", "skill_manage", "delete", "", ""); err == nil {
		t.Error("Grant accepted a malformed identity id")
	}
	if err := store.Grant(ctx, "11111111-1111-1111-1111-111111111111", "", "delete", "", ""); err == nil || !strings.Contains(err.Error(), "tool is required") {
		t.Errorf("Grant with no tool = %v, want refused", err)
	}
	if _, err := store.Has(ctx, "not-a-uuid", "skill_manage", "delete"); err == nil {
		t.Error("Has accepted a malformed identity id")
	}
	if _, err := store.List(ctx, "not-a-uuid"); err == nil {
		t.Error("List accepted a malformed identity id")
	}
	if _, err := store.Revoke(ctx, "not-a-uuid", "skill_manage", "delete"); err == nil {
		t.Error("Revoke accepted a malformed identity id")
	}
}

// fakeSuspendable lists grants and fails the call named in failOn.
type fakeSuspendable struct {
	grants  []Grant
	failOn  string
	revoked []string
}

func (f *fakeSuspendable) List(context.Context, string) ([]Grant, error) {
	if f.failOn == "list" {
		return nil, errors.New("list down")
	}
	return f.grants, nil
}

func (f *fakeSuspendable) Revoke(_ context.Context, _, tool, action string) (bool, error) {
	if f.failOn == Subject(tool, action) {
		return false, errors.New("revoke down")
	}
	f.revoked = append(f.revoked, Subject(tool, action))
	return false, nil
}

// RevokeSuspended stops at the first error and reports it, whichever call fails.
func TestRevokeSuspendedReportsEveryFailure(t *testing.T) {
	grants := []Grant{{Tool: "shell_exec", Action: "mkfs.ext4 /dev/sdb in /workspace #ab12"}}
	for _, failOn := range []string{"shell_exec", "list", "shell_exec mkfs.ext4 /dev/sdb in /workspace #ab12"} {
		f := &fakeSuspendable{grants: grants, failOn: failOn}
		if _, err := RevokeSuspended(context.Background(), f, "id", "shell_exec", ""); err == nil {
			t.Errorf("a failing %q was not reported (revoked %v)", failOn, f.revoked)
		}
	}
}
