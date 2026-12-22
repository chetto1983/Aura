package mailfollow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/chetto1983/aura/internal/identityctx"
)

// fakeGofer is two accounts' mail: all and sent hold each account's rows by folder, fail an error by
// "tool", "tool/account" or "tool/account/folder", hang an account whose reads end only with their
// context.
type fakeGofer struct {
	mu         sync.Mutex
	accounts   []map[string]any
	identities []string
	all, sent  map[string][]map[string]any
	fail       map[string]error
	hang       string
	calls      []string
}

func newGofer() *fakeGofer {
	return &fakeGofer{
		accounts:   []map[string]any{goferAccount("a1", "me@example.com", "gmail"), goferAccount("a2", "me@example.org", "imap")},
		identities: []string{"me@example.com", "me@example.org"},
		all:        map[string][]map[string]any{}, sent: map[string][]map[string]any{}, fail: map[string]error{},
	}
}

func goferAccount(id, email, provider string) map[string]any {
	return map[string]any{"id": id, "email": email, "provider": provider, "mail_sync": true}
}

func mailRow(id, thread, name, email string, at time.Time) map[string]any {
	return map[string]any{"id": id, "thread_id": thread, "date": at.Format(time.RFC3339), "from": address(name, email)}
}

func (f *fakeGofer) Call(ctx context.Context, tool string, args map[string]any) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if identityctx.IdentityID(ctx) != tickOwner {
		return "", errors.New("a read outside the identity")
	}
	account, _ := args["account_id"].(string)
	folder, _ := args["folder_id"].(string)
	f.calls = append(f.calls, strings.TrimSpace(tool+" "+account+" "+folder))
	for _, key := range []string{tool, tool + "/" + account, tool + "/" + account + "/" + folder} {
		if err := f.fail[key]; err != nil {
			return "", err
		}
	}
	var out any
	switch tool {
	case "list_accounts":
		out = map[string]any{"accounts": f.accounts}
	case "list_identities":
		var list []map[string]any
		for _, email := range f.identities {
			list = append(list, map[string]any{"email": email})
		}
		out = map[string]any{"identities": list}
	case "list_messages":
		if f.hang == account {
			<-ctx.Done()
			return "", ctx.Err()
		}
		rows := f.all[account]
		if folder == "sent" {
			rows = f.sent[account]
		}
		out = map[string]any{"messages": rows}
	default:
		return "", fmt.Errorf("unexpected tool %s", tool)
	}
	b, err := json.Marshal(out)
	return string(b), err
}

func (f *fakeGofer) count(call string) int {
	n := 0
	for _, c := range f.calls {
		if c == call {
			n++
		}
	}
	return n
}

// memoryFollows keeps rows as the store does, one swap at a time. fail names a method that fails.
type memoryFollows struct {
	mu         sync.Mutex
	rows       []Follow
	fail       map[string]error
	lists      int
	writes     int
	beforeSwap func()
}

func (s *memoryFollows) failed(method, identityID string) error {
	if identityID != tickOwner {
		return errors.New("another identity's follow-ups")
	}
	return s.fail[method]
}

// each changes the rows match picks, and counts them.
func (s *memoryFollows) each(match func(Follow) bool, change func(*Follow)) int {
	n := 0
	for i := range s.rows {
		if match(s.rows[i]) {
			change(&s.rows[i])
			n++
		}
	}
	s.writes += n
	return n
}

func openOn(account string) func(Follow) bool {
	return func(f Follow) bool { return f.Account == account && f.State == StateOpen }
}

func (s *memoryFollows) List(_ context.Context, identityID string, since time.Time) ([]Follow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lists++
	var out []Follow
	for _, f := range s.rows {
		if f.State == StateOpen || f.ChangedAt.After(since) {
			out = append(out, f)
		}
	}
	return out, s.failed("list", identityID)
}

func (s *memoryFollows) Transition(_ context.Context, identityID string, id int64, from, to State, _, lineAt time.Time) (bool, error) {
	if s.beforeSwap != nil {
		s.beforeSwap()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.failed(fmt.Sprintf("transition/%d", id), identityID); err != nil {
		return false, err
	}
	return s.each(func(f Follow) bool { return f.ID == id && f.State == from }, func(f *Follow) {
		f.State, f.ChangedAt = to, tickNow
		if lineAt.After(f.LineAt) {
			f.LineAt = lineAt
		}
	}) == 1, nil
}

func (s *memoryFollows) MoveLine(_ context.Context, identityID string, id int64, behind, line time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.failed("move", identityID); err != nil {
		return err
	}
	s.each(func(f Follow) bool { return f.ID == id && f.State == StateOpen && f.LineAt.Before(behind) },
		func(f *Follow) { f.LineAt = line })
	return nil
}

func (s *memoryFollows) MarkFailing(_ context.Context, identityID, account string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.failed("mark", identityID); err != nil {
		return err
	}
	s.each(openOn(account), func(f *Follow) {
		if f.FailingSince.IsZero() {
			f.FailingSince = now
		}
	})
	return nil
}

func (s *memoryFollows) ClearFailing(_ context.Context, identityID, account string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.failed("clear", identityID); err != nil {
		return err
	}
	s.each(func(f Follow) bool { return f.Account == account }, func(f *Follow) { f.FailingSince = time.Time{} })
	return nil
}

func (s *memoryFollows) ClaimOutageNotice(_ context.Context, identityID, account string, now, dueBefore time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.failed("claim", identityID); err != nil {
		return false, err
	}
	n := s.each(func(f Follow) bool { return openOn(account)(f) && !f.FailureNotice.After(dueBefore) },
		func(f *Follow) { f.FailureNotice = now })
	return n > 0, nil
}

func (s *memoryFollows) Prune(_ context.Context, identityID string, closedBefore time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.failed("prune", identityID); err != nil {
		return err
	}
	s.rows = slices.DeleteFunc(s.rows, func(f Follow) bool {
		return f.State != StateOpen && !f.ChangedAt.After(closedBefore)
	})
	return nil
}
