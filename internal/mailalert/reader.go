// Package mailalert reads the identity's mail through Gofer's MCP tools on the `mail` mount.
// Every shape below is the fork's own (internal/handler/mcp_tools_read.go, branch aura): a
// message row carries its tags, its thread id and its List-Id, and no tool lists by tag, so
// Tagged filters the rows' own tag lists.
package mailalert

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Caller makes one call on the identity's `mail` session and returns the tool's text (JSON).
type Caller interface {
	Call(ctx context.Context, tool string, args map[string]any) (string, error)
}

// Mail is one message as the alert pipeline needs it. From is the lower-cased bare address.
// ThreadID is the row's thread_id (one conversation per account, across folders); Bulk is a
// non-empty list_id, the List-Id of mailing-list mail. Kind is the account's provider, set on inbox
// mail: an alert names an account by it, never by its address.
type Mail struct {
	Account, Kind, ID, ThreadID, From string
	Received                          time.Time
	Bulk                              bool
	Tags                              []string
}

// key is the mail's id across accounts.
func (m Mail) key() string { return m.Account + "/" + m.ID }

// AccountError is one account that could not be read. Kind is its provider, never its address.
type AccountError struct {
	Kind string
	// Account is Gofer's id of the account, kept to tell which one failed. Gofer cannot say whether
	// its failure needs the person (a sync_error is any failure to sync), so none is told at once.
	Account string
}

const (
	pageLimit = 100
	// maxPages bounds one read: 5000 rows. A longer one is an error, never a silent cut.
	maxPages = 50
	// dayFilterSlack widens Gofer's date-only filters, which count days in the user's timezone.
	dayFilterSlack = 24 * time.Hour
	// leadRunes is how much of a body the decision model reads.
	leadRunes = 600
	// taggedWindow is how many days of mail one read of the tagged mail takes.
	taggedWindow = 14 * 24 * time.Hour
	// cutMark is what Gofer's mcpTruncate appends to a body it cut; it is not the mail's text.
	cutMark = "\n[…]"
)

// accountReadTimeout bounds one account's read of the tick's two days, a page or two: an account
// that hangs is cut there, so a few hung accounts still leave the run its judging. A var so a test
// can shorten it.
var accountReadTimeout = 30 * time.Second

type wireAddress struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

type wireMessage struct {
	ID        string        `json:"id"`
	AccountID string        `json:"account_id"`
	Date      string        `json:"date"`
	From      wireAddress   `json:"from"`
	To        []wireAddress `json:"to"`
	Tags      []string      `json:"tags"`
	ThreadID  string        `json:"thread_id"`
	ListID    string        `json:"list_id"`
}

type wirePage struct {
	Messages   []wireMessage `json:"messages"`
	NextOffset int           `json:"next_offset"`
}

type wireAccount struct {
	ID        string `json:"id"`
	Provider  string `json:"provider"`
	MailSync  bool   `json:"mail_sync"`
	SyncError string `json:"sync_error"`
}

type wireFolder struct {
	ID        string `json:"id"`
	AccountID string `json:"account_id"`
	Role      string `json:"role"`
}

// call makes one read. A read that fails while the run lives is made once more: one dropped
// connection or one 502 would otherwise cost the tick that account, or the whole inbox. Every tool
// called through it only reads.
func call(ctx context.Context, c Caller, tool string, args map[string]any, out any) error {
	text, err := c.Call(ctx, tool, args)
	if err != nil && ctx.Err() == nil && !errors.Is(err, ErrNotConfigured) {
		text, err = c.Call(ctx, tool, args)
	}
	if err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("%s: %w", tool, ctx.Err())
		}
		if errors.Is(err, ErrNotConfigured) {
			return fmt.Errorf("%s: %w", tool, ErrNotConfigured)
		}
		return fmt.Errorf("%s: call failed", tool)
	}
	if err := json.Unmarshal([]byte(text), out); err != nil {
		return fmt.Errorf("%s: unreadable answer", tool)
	}
	return nil
}

func mailAccounts(ctx context.Context, c Caller) ([]wireAccount, error) {
	var answer struct {
		Accounts []wireAccount `json:"accounts"`
	}
	if err := call(ctx, c, "list_accounts", map[string]any{}, &answer); err != nil {
		return nil, err
	}
	var out []wireAccount
	for _, a := range answer.Accounts {
		if a.MailSync {
			out = append(out, a)
		}
	}
	return out, nil
}

func foldersWithRole(ctx context.Context, c Caller, role string) ([]wireFolder, error) {
	var answer struct {
		Folders []wireFolder `json:"folders"`
	}
	if err := call(ctx, c, "list_folders", map[string]any{}, &answer); err != nil {
		return nil, err
	}
	var out []wireFolder
	for _, f := range answer.Folders {
		if f.Role == role {
			out = append(out, f)
		}
	}
	return out, nil
}

// bareAddress is the lower-cased address of "Ada <ADA@x.it>" or "ADA@x.it".
func bareAddress(s string) string {
	s = strings.TrimSpace(s)
	if parsed, err := mail.ParseAddress(s); err == nil {
		return strings.ToLower(parsed.Address)
	}
	// ReadText writes a sender as "<name> <address>", and a name such as "Rossi, Ada" carries an
	// unquoted comma that RFC 5322 refuses: its angle brackets still hold the address.
	if open, end := strings.LastIndex(s, "<"), strings.LastIndex(s, ">"); open >= 0 && end > open {
		return strings.ToLower(strings.TrimSpace(s[open+1 : end]))
	}
	return strings.ToLower(s)
}

func toMail(m wireMessage) (Mail, error) {
	// A zero date would make every Sent row count as written before the mail, or after it.
	received, err := time.Parse(time.RFC3339, m.Date)
	if err != nil || received.IsZero() {
		return Mail{}, errors.New("a message with an unreadable date")
	}
	return Mail{
		Account: m.AccountID, ID: m.ID, From: bareAddress(m.From.Email),
		Received: received, Tags: m.Tags,
		ThreadID: m.ThreadID, Bulk: m.ListID != "",
	}, nil
}

// readPages calls tool page after page, newest first, and hands each row to visit until it says stop.
func readPages(ctx context.Context, c Caller, tool string, args map[string]any, visit func(wireMessage) (more bool, err error)) error {
	args["limit"] = pageLimit
	offset := 0
	for range maxPages {
		args["offset"] = offset
		var page wirePage
		if err := call(ctx, c, tool, args, &page); err != nil {
			return err
		}
		for _, m := range page.Messages {
			more, err := visit(m)
			if err != nil || !more {
				return err
			}
		}
		if page.NextOffset <= offset {
			return nil
		}
		offset = page.NextOffset
	}
	return fmt.Errorf("%s: more than %d pages", tool, maxPages)
}

// inboxOf reads one account's inbox, newest first, until visit stops it, and returns how many rows
// it skipped for a date it could not read: one such row does not fail the account's mail (m6).
func inboxOf(ctx context.Context, c Caller, account, after, before string, visit func(Mail) bool) (undated int, err error) {
	args := map[string]any{"folder_id": "inbox", "account_id": account, "by_message": true}
	if after != "" {
		args["after"] = after
	}
	if before != "" {
		args["before"] = before
	}
	err = readPages(ctx, c, "list_messages", args, func(m wireMessage) (bool, error) {
		got, err := toMail(m)
		if err != nil {
			undated++
			return true, nil
		}
		return visit(got), nil
	})
	return undated, err
}

// accountsRead is the mail of every account that could be read, newest first, the ids of those
// accounts, empty inboxes included, one AccountError per account that could not, and the inbox rows
// skipped for a date that could not be read.
type accountsRead struct {
	mails   []Mail
	read    []string
	failed  []AccountError
	undated int
}

// eachAccount runs read on every mail account, each bounded by timeout when it is not zero. An
// account that cannot be read in time, or that Gofer says failed its last sync, is one AccountError:
// its mail is stale, not absent.
func eachAccount(ctx context.Context, c Caller, timeout time.Duration, read func(context.Context, wireAccount) ([]Mail, error)) (accountsRead, error) {
	accounts, err := mailAccounts(ctx, c)
	if err != nil {
		return accountsRead{}, err
	}
	var got accountsRead
	for _, a := range accounts {
		if a.SyncError != "" {
			got.failed = append(got.failed, AccountError{Kind: a.Provider, Account: a.ID})
			continue
		}
		mails, err := readAccount(ctx, timeout, a, read)
		if err != nil {
			got.failed = append(got.failed, AccountError{Kind: a.Provider, Account: a.ID})
			continue
		}
		for i := range mails {
			mails[i].Kind = a.Provider
		}
		got.mails = append(got.mails, mails...)
		got.read = append(got.read, a.ID)
	}
	newestFirst(got.mails)
	return got, nil
}

func readAccount(ctx context.Context, timeout time.Duration, a wireAccount, read func(context.Context, wireAccount) ([]Mail, error)) ([]Mail, error) {
	if timeout == 0 {
		return read(ctx, a)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return read(ctx, a)
}

func newestFirst(mails []Mail) {
	sort.SliceStable(mails, func(i, j int) bool {
		if !mails[i].Received.Equal(mails[j].Received) {
			return mails[i].Received.After(mails[j].Received)
		}
		return mails[i].ID > mails[j].ID
	})
}

// Inbox is every account's inbox mail received at or after since, newest first.
func Inbox(ctx context.Context, c Caller, since time.Time) ([]Mail, []AccountError, error) {
	return InboxBetween(ctx, c, since, time.Time{})
}

// inboxSince is Inbox with the accounts it read, each in at most accountReadTimeout: an account
// that hangs fails alone and starts its own hour (Ruling 11), and the others are still read and
// judged in the run.
func inboxSince(ctx context.Context, c Caller, since time.Time) (accountsRead, error) {
	return inboxBetween(ctx, c, since, time.Time{}, accountReadTimeout)
}

// InboxBetween is Inbox up to until, the zero time meaning no upper bound. The bound goes to
// Gofer too, so an older window does not page through everything newer.
func InboxBetween(ctx context.Context, c Caller, since, until time.Time) ([]Mail, []AccountError, error) {
	got, err := inboxBetween(ctx, c, since, until, 0)
	return got.mails, got.failed, err
}

func inboxBetween(ctx context.Context, c Caller, since, until time.Time, timeout time.Duration) (accountsRead, error) {
	after := since.Add(-dayFilterSlack).UTC().Format(time.DateOnly)
	before := ""
	if !until.IsZero() {
		before = until.Add(dayFilterSlack).UTC().Format(time.DateOnly)
	}
	undated := 0
	read, err := eachAccount(ctx, c, timeout, func(ctx context.Context, a wireAccount) ([]Mail, error) {
		var got []Mail
		skipped, err := inboxOf(ctx, c, a.ID, after, before, func(m Mail) bool {
			if !m.Received.Before(since) && (until.IsZero() || !m.Received.After(until)) {
				got = append(got, m)
			}
			return true
		})
		undated += skipped
		return got, err
	})
	read.undated = undated
	return read, err
}

// newest is the n newest inbox mails across the accounts, newest first.
func newest(ctx context.Context, c Caller, n int) ([]Mail, []AccountError, error) {
	read, err := eachAccount(ctx, c, 0, func(ctx context.Context, a wireAccount) ([]Mail, error) {
		var got []Mail
		_, err := inboxOf(ctx, c, a.ID, "", "", func(m Mail) bool {
			got = append(got, m)
			return len(got) < n
		})
		return got, err
	})
	mails := read.mails
	if len(mails) > n {
		mails = mails[:n]
	}
	return mails, read.failed, err
}

// Tagged is the mail of every folder but Spam and Trash that carries tag, received in [from, to].
// Gofer has no tag filter; the rows list their tags, so this reads the dates and filters.
//
// It reads taggedWindow days at a time, each window with its own page bound, so sixty days of a busy
// mailbox never end in "more than 50 pages". A window takes the mail from its start up to, not
// including, its end; the last one includes it, so a mail on an edge is read once.
func Tagged(ctx context.Context, c Caller, tag string, from, to time.Time) ([]Mail, error) {
	var out []Mail
	for start := from; !start.After(to); start = start.Add(taggedWindow) {
		end, last := start.Add(taggedWindow), false
		if !end.Before(to) {
			end, last = to, true
		}
		args := map[string]any{
			"folder_id": "all", "by_message": true,
			"after":  start.Add(-dayFilterSlack).UTC().Format(time.DateOnly),
			"before": end.Add(dayFilterSlack).UTC().Format(time.DateOnly),
		}
		err := readPages(ctx, c, "list_messages", args, func(m wireMessage) (bool, error) {
			if !hasTag(m.Tags, tag) {
				return true, nil
			}
			got, err := toMail(m)
			if err != nil {
				return false, err
			}
			if !got.Received.Before(start) && (got.Received.Before(end) || last && !got.Received.After(end)) {
				out = append(out, got)
			}
			return true, nil
		})
		if err != nil {
			return nil, err
		}
		if last {
			break
		}
	}
	newestFirst(out)
	return out, nil
}

func hasTag(tags []string, tag string) bool {
	for _, t := range tags {
		if strings.EqualFold(t, tag) {
			return true
		}
	}
	return false
}

// FirstWroteTo is the date of the oldest mail in any Sent folder addressed to address, and the
// zero time when there is none. A caller that asks "had the operator written before t" compares
// it with t: a later reply is not something known at t.
func FirstWroteTo(ctx context.Context, c Caller, address string) (time.Time, error) {
	bare := bareAddress(address)
	if bare == "" {
		return time.Time{}, errors.New("no address to look for")
	}
	sent, err := foldersWithRole(ctx, c, "sent")
	if err != nil {
		return time.Time{}, err
	}
	if len(sent) == 0 {
		return time.Time{}, errors.New("no account has a Sent folder")
	}
	ids := make([]string, 0, len(sent))
	for _, f := range sent {
		ids = append(ids, f.ID)
	}
	var first time.Time
	args := map[string]any{"to": bare, "folder_ids": ids}
	err = readPages(ctx, c, "search_messages", args, func(m wireMessage) (bool, error) {
		for _, to := range m.To {
			if bareAddress(to.Email) != bare {
				continue
			}
			got, err := toMail(m)
			if err != nil {
				return false, err
			}
			if first.IsZero() || got.Received.Before(first) {
				first = got.Received
			}
			break
		}
		return true, nil
	})
	return first, err
}

// ReadText is one mail's sender, subject and lead from read_message, whose answer is the fork's
// mcpMessage: the row's from and subject, and the body as text, cut by max_chars. Each field is
// put on one line, so a mail's own line breaks cannot draw the question's layout.
func ReadText(ctx context.Context, c Caller, m Mail) (Text, error) {
	var answer struct {
		From      wireAddress `json:"from"`
		Subject   string      `json:"subject"`
		Body      string      `json:"body"`
		Truncated bool        `json:"truncated"`
	}
	if err := call(ctx, c, "read_message", map[string]any{"message_id": m.ID, "max_chars": leadRunes}, &answer); err != nil {
		return Text{}, err
	}
	body := answer.Body
	if answer.Truncated {
		body = strings.TrimSuffix(body, cutMark)
	}
	lead := []rune(oneLine(body))
	from := oneLine(answer.From.Email)
	if name := oneLine(answer.From.Name); name != "" {
		from = name + " <" + from + ">"
	}
	return Text{From: from, Subject: oneLine(answer.Subject), Lead: string(lead[:min(len(lead), leadRunes)])}, nil
}

// oneLine also drops every control character that is not a line break or a tab: Postgres text
// refuses U+0000, and the tick writes its rows together, so one such byte in a subject would fail
// every tick while the mail is in the window (I2).
func oneLine(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && !unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}
