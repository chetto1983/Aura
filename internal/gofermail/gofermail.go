// Package gofermail reads the identity's mail through Gofer's MCP tools on the `mail` mount. Every
// shape here is the fork's own (internal/handler/mcp_tools_read.go, branch aura).
package gofermail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/chetto1983/aura/internal/mcp"
)

// Caller makes one call on the identity's `mail` session and returns the tool's text (JSON).
type Caller interface {
	Call(ctx context.Context, tool string, args map[string]any) (string, error)
}

// ErrNotConfigured is a mount the person does not have: the caller answers it without a call.
var ErrNotConfigured = errors.New("the mount is not configured")

// ErrTooManyPages is a read cut at its page bound.
var ErrTooManyPages = errors.New("too many pages")

// ErrNoMessage is a message id the server has no message under.
var ErrNoMessage = errors.New("no such message")

// noMessageAnswer is the whole error of the fork's read_message for such an id. The other errors of
// that tool can quote a mail server, so a text that only contains these words proves nothing.
const noMessageAnswer = "no message with that ID"

const (
	pageLimit = 100
	// maxPages bounds one read: 5000 rows. A longer one is an error, never a silent cut.
	maxPages = 50
)

const (
	// AccountReadTimeout bounds one account's read in a sweep, a page or two: an account that hangs
	// is cut there, so a few hung accounts still leave the run the rest of its time.
	AccountReadTimeout = 30 * time.Second
	// DayFilterSlack widens Gofer's date-only filters, which count days in the user's timezone.
	DayFilterSlack = 24 * time.Hour
	// NoSubject is what a notice quotes for a mail that has none.
	NoSubject = "(senza oggetto)"
)

// providerNames is how a notice names an account: by its kind, never its address.
var providerNames = map[string]string{"gmail": "Gmail", "outlook": "Microsoft", "imap": "IMAP"}

// ProviderName is the Italian notices' word for an account of that kind.
func ProviderName(kind string) string {
	if name, ok := providerNames[kind]; ok {
		return name
	}
	if kind == "" {
		return "Posta"
	}
	return kind
}

// Address is one sender or recipient.
type Address struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

// Message is one message row.
type Message struct {
	ID        string    `json:"id"`
	AccountID string    `json:"account_id"`
	Date      string    `json:"date"`
	From      Address   `json:"from"`
	Subject   string    `json:"subject"`
	To        []Address `json:"to"`
	Tags      []string  `json:"tags"`
	ThreadID  string    `json:"thread_id"`
	ListID    string    `json:"list_id"`
	// Draft is on read_message's answer alone: no listed or searched row says it (the fork's
	// scanEmailRows does not fill it), so a row's draft is told by its folder.
	Draft    bool   `json:"draft"`
	FolderID string `json:"folder_id"`
	// CC is on read_message's answer alone.
	CC []Address `json:"cc"`
}

type messagePage struct {
	Messages   []Message `json:"messages"`
	NextOffset int       `json:"next_offset"`
}

// Account is one mail account.
type Account struct {
	ID        string `json:"id"`
	Email     string `json:"email"`
	Provider  string `json:"provider"`
	MailSync  bool   `json:"mail_sync"`
	SyncError string `json:"sync_error"`
}

// Call makes one read. A read that fails while the run lives is made once more: one dropped
// connection or one 502 would otherwise cost a run that account, or the whole inbox. Every tool
// called through it only reads. An answer that there is no such message is ErrNoMessage, at once.
func Call(ctx context.Context, c Caller, tool string, args map[string]any, out any) error {
	text, err := c.Call(ctx, tool, args)
	if err != nil && ctx.Err() == nil && !errors.Is(err, ErrNotConfigured) && !noMessage(err) {
		text, err = c.Call(ctx, tool, args)
	}
	if err != nil {
		if noMessage(err) {
			return fmt.Errorf("%s: %w", tool, ErrNoMessage)
		}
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

func noMessage(err error) bool {
	answer, ok := errors.AsType[*mcp.ToolCallError](err)
	return ok && answer.Message == noMessageAnswer
}

// Accounts is every account the person connected.
func Accounts(ctx context.Context, c Caller) ([]Account, error) {
	var answer struct {
		Accounts []Account `json:"accounts"`
	}
	if err := Call(ctx, c, "list_accounts", map[string]any{}, &answer); err != nil {
		return nil, err
	}
	return answer.Accounts, nil
}

// MailAccounts is the accounts that sync mail.
func MailAccounts(ctx context.Context, c Caller) ([]Account, error) {
	accounts, err := Accounts(ctx, c)
	if err != nil {
		return nil, err
	}
	var out []Account
	for _, a := range accounts {
		if a.MailSync {
			out = append(out, a)
		}
	}
	return out, nil
}

// Folder is one folder: its Role is "inbox", "sent", "drafts" and so on, empty for one of the person's.
type Folder struct {
	ID        string `json:"id"`
	AccountID string `json:"account_id"`
	Role      string `json:"role"`
}

// Folders is the folders of account, or of every account when it is "".
func Folders(ctx context.Context, c Caller, account string) ([]Folder, error) {
	args := map[string]any{}
	if account != "" {
		args["account_id"] = account
	}
	var answer struct {
		Folders []Folder `json:"folders"`
	}
	if err := Call(ctx, c, "list_folders", args, &answer); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(answer.Folders, func(f Folder) bool { return account != "" && f.AccountID != account }), nil
}

// FoldersWithRole is one read of Folders, of one role.
func FoldersWithRole(ctx context.Context, c Caller, account, role string) ([]Folder, error) {
	folders, err := Folders(ctx, c, account)
	return WithRole(folders, role), err
}

// WithRole is the folders of that role.
func WithRole(folders []Folder, role string) []Folder {
	var out []Folder
	for _, f := range folders {
		if f.Role == role {
			out = append(out, f)
		}
	}
	return out
}

// ReadPages calls tool page after page, newest first, and hands each row to visit until it says stop.
func ReadPages(ctx context.Context, c Caller, tool string, args map[string]any, visit func(Message) (more bool, err error)) error {
	args["limit"] = pageLimit
	offset := 0
	for range maxPages {
		args["offset"] = offset
		var page messagePage
		if err := Call(ctx, c, tool, args, &page); err != nil {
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
	return fmt.Errorf("%s: %w, more than %d", tool, ErrTooManyPages, maxPages)
}

// BareAddress is the lower-cased address of "Ada <ADA@x.it>" or "ADA@x.it".
func BareAddress(s string) string {
	s = strings.TrimSpace(s)
	if parsed, err := mail.ParseAddress(s); err == nil {
		return strings.ToLower(parsed.Address)
	}
	// A sender can be written "<name> <address>", and a name such as "Rossi, Ada" carries an
	// unquoted comma that RFC 5322 refuses: its angle brackets still hold the address.
	if open, end := strings.LastIndex(s, "<"), strings.LastIndex(s, ">"); open >= 0 && end > open {
		return strings.ToLower(strings.TrimSpace(s[open+1 : end]))
	}
	return strings.ToLower(s)
}

// OneLine puts mail text on one line. It also drops every control character that is not a line
// break or a tab: Postgres text refuses U+0000, so one such byte in a subject would fail the write.
func OneLine(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && !unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}
