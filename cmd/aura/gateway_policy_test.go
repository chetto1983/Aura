package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/approvalgrants"
	"github.com/chetto1983/aura/internal/approvalpolicies"
)

type cliPolicyStore struct {
	rows  []approvalpolicies.Row
	setBy string
}

func (f *cliPolicyStore) Set(_ context.Context, _, tool, action string, p approvalpolicies.Policy, setBy string) error {
	f.setBy = setBy
	f.rows = append(f.rows, approvalpolicies.Row{Tool: tool, Action: action, Policy: p, SetAt: time.Date(2026, 10, 9, 18, 0, 0, 0, time.UTC), SetBy: setBy})
	return nil
}

func (f *cliPolicyStore) List(context.Context, string) ([]approvalpolicies.Row, error) {
	return f.rows, nil
}

func (f *cliPolicyStore) Clear(_ context.Context, _, tool, action string) (bool, error) {
	for i, r := range f.rows {
		if r.Tool == tool && r.Action == action {
			f.rows = append(f.rows[:i], f.rows[i+1:]...)
			return true, nil
		}
	}
	return false, nil
}

func resolveAlice(name string) (string, error) {
	if name == "alice" {
		return "11111111-1111-1111-1111-111111111111", nil
	}
	return "", errors.New("identity not found: " + name)
}

// cliGrantStore holds standing grants and records each revoke; failRevoke makes every revoke fail.
type cliGrantStore struct {
	grants     []approvalgrants.Grant
	revoked    []string
	failRevoke error
}

func (f *cliGrantStore) List(context.Context, string) ([]approvalgrants.Grant, error) {
	return f.grants, nil
}

func (f *cliGrantStore) Revoke(_ context.Context, _, tool, action string) (bool, error) {
	if f.failRevoke != nil {
		return false, f.failRevoke
	}
	for i, g := range f.grants {
		if g.Tool == tool && g.Action == action {
			f.grants = append(f.grants[:i], f.grants[i+1:]...)
			f.revoked = append(f.revoked, approvalgrants.Subject(tool, action))
			return true, nil
		}
	}
	return false, nil
}

func runPolicy(t *testing.T, store *cliPolicyStore, args ...string) (string, error) {
	t.Helper()
	return runPolicyWithGrants(t, store, &cliGrantStore{}, args...)
}

func runPolicyWithGrants(t *testing.T, store *cliPolicyStore, grants *cliGrantStore, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := gatewayPolicyCommand(context.Background(), resolveAlice, store, grants, args, &out)
	return out.String(), err
}

// A policy set from the CLI, ask or deny, revokes the standing grants it suspends, as the cockpit's
// route does: the subject's own, and for one on the whole tool each of that tool's grants (a shell
// "always" carries its command as the action). A revoke that fails is reported after the policy is
// written.
func TestGatewayPolicyRevokesTheGrantsItSuspends(t *testing.T) {
	grants := &cliGrantStore{grants: []approvalgrants.Grant{
		{Tool: "shell_exec", Action: "mkfs.ext4 /dev/sdb in /workspace #ab12"},
		{Tool: "mail__send_message"},
		{Tool: "task", Action: "cancel"},
	}}
	store := &cliPolicyStore{}
	out, err := runPolicyWithGrants(t, store, grants, "set", "alice", "shell_exec", "ask")
	if err != nil || !strings.Contains(out, `"shell_exec" is now ask`) || !strings.Contains(out, "revoked the standing approvals") {
		t.Fatalf("set ask = %q, %v", out, err)
	}
	if strings.Join(grants.revoked, ",") != "shell_exec mkfs.ext4 /dev/sdb in /workspace #ab12" {
		t.Fatalf("revoked = %v, want the shell grant only", grants.revoked)
	}

	out, err = runPolicyWithGrants(t, store, grants, "set", "alice", "mail__send_message", "deny")
	if err != nil || !strings.Contains(out, "revoked the standing approvals") || len(grants.grants) != 1 || grants.grants[0].Tool != "task" {
		t.Fatalf("set deny = %q, %v, grants %v; want the mail grant gone alone", out, err, grants.grants)
	}

	out, err = runPolicyWithGrants(t, store, grants, "set", "alice", "task", "pause", "ask")
	if err != nil || strings.Contains(out, "revoked") || len(grants.grants) != 1 {
		t.Fatalf("an ask with no grant to suspend must say nothing about one: %q, %v", out, err)
	}

	grants.failRevoke = errors.New("db down")
	before := len(store.rows)
	if _, err := runPolicyWithGrants(t, store, grants, "set", "alice", "task", "cancel", "ask"); err == nil || !strings.Contains(err.Error(), "db down") {
		t.Fatalf("a failed revoke = %v, want it reported", err)
	}
	if len(store.rows) != before+1 {
		t.Fatalf("the policy is written before the revoke: rows %d, want %d", len(store.rows), before+1)
	}
}

func TestGatewayPolicySetListClear(t *testing.T) {
	store := &cliPolicyStore{}
	if out, err := runPolicy(t, store, "set", "alice", "task", "cancel", "deny"); err != nil || !strings.Contains(out, `"task cancel" is now deny`) {
		t.Fatalf("set multiplexed = %q, %v", out, err)
	}
	if out, err := runPolicy(t, store, "set", "alice", "shell_exec", "ask"); err != nil || !strings.Contains(out, `"shell_exec" is now ask`) {
		t.Fatalf("set plain = %q, %v", out, err)
	}
	if store.setBy != policyCLIActor {
		t.Errorf("set_by = %q, want %q", store.setBy, policyCLIActor)
	}
	out, err := runPolicy(t, store, "list", "alice")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	want := [][]string{
		{"TOOL", "ACTION", "POLICY", "SET", "AT", "BY"},
		{"task", "cancel", "deny", "2026-10-09", "18:00", "cli"},
		{"shell_exec", "-", "ask", "2026-10-09", "18:00", "cli"},
	}
	if len(lines) != len(want) {
		t.Fatalf("list = %q", out)
	}
	for i, line := range lines {
		if got := strings.Fields(line); strings.Join(got, " ") != strings.Join(want[i], " ") {
			t.Errorf("list line %d = %q, want %q", i, got, want[i])
		}
	}
	if out, _ := runPolicy(t, store, "clear", "alice", "shell_exec"); !strings.Contains(out, "ok: cleared") {
		t.Fatalf("clear = %q", out)
	}
	if out, _ := runPolicy(t, store, "clear", "alice", "shell_exec"); !strings.Contains(out, "nothing cleared") {
		t.Fatalf("second clear must not print success: %q", out)
	}
	store.rows = nil
	if out, _ := runPolicy(t, store, "list", "alice"); !strings.Contains(out, "no tool policies") {
		t.Fatalf("empty list = %q", out)
	}
}

func TestGatewayPolicyRefusesBadInput(t *testing.T) {
	store := &cliPolicyStore{}
	for _, args := range [][]string{
		{},
		{"set"},
		{"set", "alice", "shell_exec"},
		{"set", "alice", "a", "b", "c", "ask"},
		{"clear", "alice"},
		{"list", "alice", "extra"},
		{"revoke", "alice", "x"},
	} {
		if _, err := runPolicy(t, store, args...); !errors.Is(err, errGatewayPolicyUsage) {
			t.Errorf("%v = %v, want usage", args, err)
		}
	}
	if _, err := runPolicy(t, store, "set", "alice", "shell_exec", "maybe"); !errors.Is(err, approvalpolicies.ErrInvalidPolicy) {
		t.Errorf("unknown word = %v, want ErrInvalidPolicy", err)
	}
	if _, err := runPolicy(t, store, "list", "bob"); err == nil || !strings.Contains(err.Error(), "bob") {
		t.Errorf("unknown identity = %v", err)
	}
	if len(store.rows) != 0 {
		t.Fatalf("a refused command wrote %+v", store.rows)
	}
}
