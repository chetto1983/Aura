package mailfollow

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/gofermail"
	"github.com/chetto1983/aura/internal/utf8cut"
)

// maxTextRunes bounds a stored counterpart and subject: both are the sender's text, and a notice
// quotes them.
const maxTextRunes = 200

// OwnAddresses is every From address of every account the person connected, lower-cased bare.
func OwnAddresses(ctx context.Context, c gofermail.Caller) (map[string]bool, error) {
	accounts, err := gofermail.Accounts(ctx, c)
	if err != nil {
		return nil, err
	}
	own, err := ownAddresses(ctx, c, accounts)
	if err == nil && len(own) == 0 {
		err = errNoOwnAddress
	}
	return own, err
}

// Without one, every message would read as someone else's.
var errNoOwnAddress = errors.New("no address of the person's own")

// ownAddresses is the addresses of the identities and of accounts.
func ownAddresses(ctx context.Context, c gofermail.Caller, accounts []gofermail.Account) (map[string]bool, error) {
	var identities struct {
		Identities []struct {
			Email string `json:"email"`
		} `json:"identities"`
	}
	if err := gofermail.Call(ctx, c, "list_identities", map[string]any{}, &identities); err != nil {
		return nil, err
	}
	own := map[string]bool{}
	add := func(email string) {
		if bare := gofermail.BareAddress(email); bare != "" {
			own[bare] = true
		}
	}
	for _, i := range identities.Identities {
		add(i.Email)
	}
	for _, a := range accounts {
		add(a.Email)
	}
	return own, nil
}

// Message is one message of a followed conversation, in the folder it was found in. From is who wrote,
// as a notice names them: the display name, else the address. Own is the person's own message, Sent one
// the Sent folders hold, and Report a delivery report from a mail system.
type Message struct {
	Account, ID, ThreadID, Folder, From string
	At                                  time.Time
	Own, Sent, Report                   bool
}

// Since is account's messages newer than their conversation's line in lines, which is keyed on the
// thread id: drafts, and rows with no readable date or sender, are left out. The account itself is
// searched, every folder but Spam and Trash: Gofer's unified folders leave out an account switched
// off in its view settings, and answer empty. The folders are read only when something arrived, and
// Sent only when a message looks like someone else's, for what the person wrote from a send-as alias
// no identity names is their own too, or when a thread of wantSent got a message.
func Since(ctx context.Context, c gofermail.Caller, account string, lines map[string]time.Time, own, wantSent map[string]bool,
) ([]Message, error) {
	var oldest time.Time
	for _, line := range lines {
		if oldest.IsZero() || line.Before(oldest) {
			oldest = line
		}
	}
	after := oldest.Add(-gofermail.DayFilterSlack).UTC().Format(time.DateOnly)
	found, err := arrivedIn(ctx, c, account, after, lines)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	folders, err := gofermail.Folders(ctx, c, account)
	if err != nil {
		return nil, err
	}
	drafts := map[string]bool{}
	for _, f := range gofermail.WithRole(folders, "drafts") {
		drafts[f.ID] = true
	}
	found = slices.DeleteFunc(found, func(a arrival) bool { return drafts[a.Folder] })
	needsSent := false
	for i := range found {
		found[i].Own = own[found[i].sender]
		needsSent = needsSent || !found[i].Own || wantSent[found[i].ThreadID]
	}
	if needsSent {
		if err := markSent(ctx, c, gofermail.WithRole(folders, "sent"), after, found); err != nil {
			return nil, err
		}
	}
	var out []Message
	for _, a := range found {
		out = append(out, a.Message)
	}
	return out, nil
}

// arrival is a message with what tells whose it is: its sender's bare address.
type arrival struct {
	Message
	sender string
}

// arrivedIn is account's rows of the followed conversations newer than their lines.
func arrivedIn(ctx context.Context, c gofermail.Caller, account, after string, lines map[string]time.Time) ([]arrival, error) {
	var found []arrival
	err := search(ctx, c, map[string]any{"account_id": account, "after": after}, func(m gofermail.Message) {
		line, followed := lines[m.ThreadID]
		at, err := time.Parse(time.RFC3339, m.Date)
		bare := gofermail.BareAddress(m.From.Email)
		if !followed || err != nil || !at.After(line) || bare == "" {
			return
		}
		found = append(found, arrival{
			Account: account, ID: m.ID, ThreadID: m.ThreadID, Folder: m.FolderID, From: nameOf(m.From), At: at,
			sender: bare,
		})
		found[len(found)-1].Report = isReport(bare)
	})
	return found, err
}

// isReport says whether a bare lower-case address is a mail system's, which answers that a mail was
// not delivered. Only the address decides: a display name is anybody's to write.
func isReport(address string) bool {
	local, _, _ := strings.Cut(address, "@")
	return local == "mailer-daemon" || local == "postmaster" || strings.HasPrefix(local, "microsoftexchange")
}

// markSent marks as the person's own what the Sent folders hold from the same sender in the same
// conversation, and as Sent the very messages they hold: an older one there vouches for no draft. A
// search of the whole account lists a message once, maybe under its Inbox copy, so only a search of
// those folders tells.
func markSent(ctx context.Context, c gofermail.Caller, sent []gofermail.Folder, after string, found []arrival) error {
	// Gofer reads an empty folder_ids as every folder.
	if len(sent) == 0 {
		return nil
	}
	ids := make([]string, len(sent))
	for i, f := range sent {
		ids[i] = f.ID
	}
	type message struct {
		thread, sender string
		at             int64 // zero for any message of the sender's
	}
	held := map[message]bool{}
	if err := search(ctx, c, map[string]any{"folder_ids": ids, "after": after}, func(m gofermail.Message) {
		sender := gofermail.BareAddress(m.From.Email)
		held[message{thread: m.ThreadID, sender: sender}] = true
		if at, err := time.Parse(time.RFC3339, m.Date); err == nil {
			held[message{m.ThreadID, sender, at.Unix()}] = true
		}
	}); err != nil {
		return err
	}
	for i := range found {
		f := &found[i]
		f.Own = f.Own || held[message{thread: f.ThreadID, sender: f.sender}]
		f.Sent = held[message{f.ThreadID, f.sender, f.At.Unix()}]
	}
	return nil
}

// search visits every row search_messages answers to args.
func search(ctx context.Context, c gofermail.Caller, args map[string]any, visit func(gofermail.Message)) error {
	return gofermail.ReadPages(ctx, c, "search_messages", args, func(m gofermail.Message) (bool, error) {
		visit(m)
		return true, nil
	})
}

// nameOf is how a party is named: the display name, else the address, on one bounded line.
func nameOf(a gofermail.Address) string {
	if name := utf8cut.OneLine(a.Name); name != "" {
		return bounded(name)
	}
	return bounded(utf8cut.OneLine(gofermail.BareAddress(a.Email)))
}

// ReadAnchor is the follow-up the message messageID of account starts: its conversation, headers and
// date. LineAt, Deadline, Origin and State are the caller's. No error carries the mail's text.
func ReadAnchor(ctx context.Context, c gofermail.Caller, own map[string]bool, account, messageID string) (Follow, error) {
	m, err := anchorMessage(ctx, c, account, messageID)
	if err != nil {
		return Follow{}, err
	}
	if m.Draft {
		return Follow{}, errors.New("that message is a draft: nobody can answer a mail that was not sent")
	}
	at, err := time.Parse(time.RFC3339, m.Date)
	if err != nil || at.IsZero() {
		return Follow{}, errors.New("that message's date cannot be read")
	}
	counterpart := counterpartOf(m, own)
	if counterpart == "" {
		return Follow{}, errors.New("that message names nobody an answer could come from")
	}
	return Follow{
		Account: account, ThreadID: m.ThreadID, AnchorID: messageID, AnchorAt: at,
		Counterpart: counterpart, Subject: bounded(utf8cut.OneLine(m.Subject)),
	}, nil
}

// anchorMessage is the message messageID of account, with its conversation's id.
func anchorMessage(ctx context.Context, c gofermail.Caller, account, messageID string) (gofermail.Message, error) {
	var m gofermail.Message
	args := map[string]any{"message_id": messageID, "max_chars": 1}
	if err := gofermail.Call(ctx, c, "read_message", args, &m); err != nil {
		return gofermail.Message{}, err
	}
	if m.AccountID != account {
		return gofermail.Message{}, errors.New("that message belongs to another account")
	}
	if m.ThreadID == "" {
		return gofermail.Message{}, errors.New("that message has no conversation id")
	}
	return m, nil
}

func bounded(s string) string { return utf8cut.EllipsizeRunes(s, maxTextRunes) }

// counterpartOf names the sender of a received mail. Of a mail the person sent it is the first To
// that is not their own, else the first To: a mail between their own accounts still awaits that one.
// A sent mail with no To awaits its first Cc.
func counterpartOf(m gofermail.Message, own map[string]bool) string {
	other := m.From
	if own[gofermail.BareAddress(m.From.Email)] {
		to := m.To
		if len(to) == 0 {
			to = m.CC
		}
		if len(to) == 0 {
			return ""
		}
		other = to[0]
		for _, a := range to {
			if !own[gofermail.BareAddress(a.Email)] {
				other = a
				break
			}
		}
	}
	return nameOf(other)
}
