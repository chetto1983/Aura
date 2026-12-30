package mailfollow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
)

// fakeGofer is two accounts' mail as the fork answers it: a message is one row per folder it is filed
// in, and no listed row says it is a draft. An account in off is switched off in Gofer's view
// settings, which empties the unified folders for it. fail is an error by "tool" or "tool/target",
// where target is the account or the folders searched; hang is an account whose search ends only
// with its context, endless one whose search never runs out of pages. An anchor "account/thread" is a
// message of that thread, sent by the account to Ada alone unless anchors says otherwise; threads puts
// one in another thread, or, with "", takes the message away.
type fakeGofer struct {
	mu            sync.Mutex
	accounts      []map[string]any
	identities    []string
	mail          map[string][]map[string]any
	off, noFolder map[string]bool // noFolder is keyed by folder id, "a1/sent"
	fail          map[string]error
	hang, endless string
	threads       map[string]string
	anchors       map[string]map[string]any
	calls         []string
}

// fakeRoles are the folders each account has, in the order the fork picks the row of a message filed
// in several (folderPlaceOrderSQL).
var fakeRoles = []string{"inbox", "sent", "archive", "drafts", "junk", "trash"}

func newGofer() *fakeGofer {
	return &fakeGofer{
		accounts:   []map[string]any{goferAccount("a1", "me@example.com", "gmail"), goferAccount("a2", "me@example.org", "imap")},
		identities: []string{"me@example.com", "me@example.org"},
		mail:       map[string][]map[string]any{}, off: map[string]bool{}, noFolder: map[string]bool{},
		fail: map[string]error{}, threads: map[string]string{}, anchors: map[string]map[string]any{},
	}
}

func goferAccount(id, email, provider string) map[string]any {
	return map[string]any{"id": id, "email": email, "provider": provider, "mail_sync": true}
}

func mailRow(id, thread, name, email string, at time.Time) map[string]any {
	return map[string]any{"id": id, "thread_id": thread, "date": at.Format(time.RFC3339), "from": address(name, email)}
}

// put files rows in the account's folder of that role.
func (f *fakeGofer) put(account, role string, rows ...map[string]any) {
	for _, row := range rows {
		filed := maps.Clone(row)
		filed["folder_id"] = account + "/" + role
		f.mail[account] = append(f.mail[account], filed)
	}
}

// rows is what one listing or search of the account answers: from the day after on, filed in one of
// folders, or, with none, every folder but Spam and Trash, one row per message.
func (f *fakeGofer) rows(account, after string, folders []string) []map[string]any {
	everywhere := len(folders) == 0
	if everywhere {
		for _, role := range fakeRoles[:4] {
			folders = append(folders, account+"/"+role)
		}
	}
	out, seen := []map[string]any{}, map[any]bool{}
	for _, folder := range folders {
		for _, row := range f.mail[account] {
			date, _ := row["date"].(string)
			if row["folder_id"] != folder || everywhere && seen[row["id"]] || len(date) >= 10 && date[:10] < after {
				continue
			}
			seen[row["id"]] = true
			out = append(out, row)
		}
	}
	return out
}

func (f *fakeGofer) Call(ctx context.Context, tool string, args map[string]any) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if identityctx.IdentityID(ctx) != tickOwner {
		return "", errors.New("a read outside the identity")
	}
	account, _ := args["account_id"].(string)
	folder, _ := args["folder_id"].(string)
	after, _ := args["after"].(string)
	folders, scoped := args["folder_ids"].([]string)
	target := account
	if scoped {
		target = strings.Join(folders, ",")
		account, _, _ = strings.Cut(target, "/")
	}
	if id, ok := args["message_id"].(string); ok {
		target = id
	}
	f.calls = append(f.calls, strings.Join(strings.Fields(tool+" "+target+" "+folder), " "))
	for _, key := range []string{tool, tool + "/" + target} {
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
	case "list_folders":
		var list []map[string]any
		for _, role := range fakeRoles {
			if id := account + "/" + role; !f.noFolder[id] {
				list = append(list, map[string]any{"id": id, "account_id": account, "role": role})
			}
		}
		out = map[string]any{"folders": list}
	case "read_message":
		if f.hang == target {
			<-ctx.Done()
			return "", ctx.Err()
		}
		of, thread, _ := strings.Cut(target, "/")
		if moved, ok := f.threads[target]; ok {
			thread = moved
		}
		if thread == "" {
			// What the mount hands over when the fork's tool answers an error.
			return "", mcp.DecodeToolCallError("mail", tool, "no message with that ID")
		}
		message := map[string]any{
			"id": target, "account_id": of, "thread_id": thread,
			"from": address("", map[string]string{"a1": "me@example.com", "a2": "me@example.org"}[of]),
			"to":   []any{address("Ada Rossi", "ada@example.net")},
		}
		maps.Copy(message, f.anchors[target])
		out = message
	case "search_messages":
		if f.hang == account {
			<-ctx.Done()
			return "", ctx.Err()
		}
		page := map[string]any{"messages": f.rows(account, after, folders)}
		if f.endless == account {
			offset, _ := args["offset"].(int)
			page["next_offset"] = offset + 1
		}
		out = page
	case "list_messages":
		var listed []string
		if folder != "all" {
			listed = []string{account + "/" + folder}
		}
		rows := f.rows(account, after, listed)
		if f.off[account] {
			rows = nil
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

func (s *memoryFollows) Transition(_ context.Context, identityID string, id int64, from, to State, deadline, lineAt time.Time) (bool, error) {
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
		if !deadline.IsZero() {
			f.Deadline = deadline
		}
		if lineAt.After(f.LineAt) {
			f.LineAt = lineAt
		}
	}) == 1, nil
}

func (s *memoryFollows) Close(_ context.Context, identityID string, id int64, to State, deadline time.Time) (bool, error) {
	if s.beforeSwap != nil {
		s.beforeSwap()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.failed(fmt.Sprintf("transition/%d", id), identityID); err != nil {
		return false, err
	}
	judged := func(f Follow) bool { return f.ID == id && f.State == StateOpen && f.Deadline.Equal(deadline) }
	return s.each(judged, func(f *Follow) { f.State, f.ChangedAt = to, tickNow }) == 1, nil
}

func (s *memoryFollows) MoveThread(_ context.Context, identityID string, id int64, from, to string) (bool, error) {
	if s.beforeSwap != nil {
		s.beforeSwap()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.failed("thread", identityID); err != nil {
		return false, err
	}
	match := func(f Follow) bool { return f.ID == id && f.State == StateOpen && f.ThreadID == from }
	i := slices.IndexFunc(s.rows, match)
	if i < 0 {
		return false, nil
	}
	if j := slices.IndexFunc(s.rows, func(f Follow) bool { return f.Account == s.rows[i].Account && f.ThreadID == to }); j >= 0 {
		if s.rows[j].State.Watched() {
			return false, ErrThreadFollowed
		}
		s.rows = slices.Delete(s.rows, j, j+1)
	}
	return s.each(match, func(f *Follow) { f.ThreadID = to }) == 1, nil
}

func (s *memoryFollows) MoveLine(_ context.Context, identityID string, id int64, behind, line time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.failed("move", identityID); err != nil {
		return err
	}
	swept := func(f Follow) bool {
		return f.State == StateOpen || f.State == StateExpired || f.State == StateUndelivered
	}
	s.each(func(f Follow) bool { return f.ID == id && swept(f) && f.LineAt.Before(behind) },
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
	s.each(func(f Follow) bool { return f.Account == account }, func(f *Follow) {
		f.FailingSince, f.ListsFailed = time.Time{}, false
	})
	return nil
}

func (s *memoryFollows) FailLists(_ context.Context, identityID string, now, failingBefore, dueBefore time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.failed("lists", identityID); err != nil {
		return false, err
	}
	open := func(f Follow) bool { return f.State == StateOpen }
	s.each(open, func(f *Follow) {
		f.ListsFailed = true
		if f.FailingSince.IsZero() {
			f.FailingSince = now
		}
	})
	due := map[string]bool{}
	for _, f := range s.rows {
		if open(f) && !f.FailingSince.After(failingBefore) {
			due[f.Account] = true
		}
	}
	for _, f := range s.rows {
		if f.FailureNotice.After(dueBefore) {
			delete(due, f.Account)
		}
	}
	return len(due) > 0 && s.each(open, func(f *Follow) { f.FailureNotice = now }) > 0, nil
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

func (s *memoryFollows) Postpone(_ context.Context, identityID string, id int64, judged, next time.Time) (bool, error) {
	if s.beforeSwap != nil {
		s.beforeSwap()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.failed(fmt.Sprintf("transition/%d", id), identityID); err != nil {
		return false, err
	}
	match := func(f Follow) bool { return f.ID == id && f.State == StateOpen && f.Deadline.Equal(judged) }
	return s.each(match, func(f *Follow) { f.Deadline = next }) == 1, nil
}
