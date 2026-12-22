package mailfollow

import (
	"context"
	"errors"
	"slices"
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

// Message is one message of a followed conversation. From is who wrote, as a notice names them: the
// display name, else the address. Own is the person's own message.
type Message struct {
	Account, ID, ThreadID, From string
	At                          time.Time
	Own                         bool
}

// Since is account's messages newer than their conversation's line in lines, which is keyed on the
// thread id: drafts, and rows with no readable date or sender, are left out. The account itself is
// searched, every folder but Spam and Trash: Gofer's unified folders leave out an account switched
// off in its view settings, and answer empty. The folders are read only when something arrived, and
// Sent only when a message looks like someone else's: what the person wrote from a send-as alias no
// identity names is their own too.
func Since(ctx context.Context, c gofermail.Caller, account string, lines map[string]time.Time, own map[string]bool) ([]Message, error) {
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
	found = slices.DeleteFunc(found, func(a arrival) bool { return drafts[a.folder] })
	candidate := false
	for i := range found {
		found[i].Own = own[found[i].sender]
		candidate = candidate || !found[i].Own
	}
	if candidate {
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

// arrival is a message with what tells whose it is: its folder and its sender's bare address.
type arrival struct {
	Message
	folder, sender string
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
			Account: account, ID: m.ID, ThreadID: m.ThreadID, From: nameOf(m.From), At: at,
			folder: m.FolderID, sender: bare,
		})
	})
	return found, err
}

// markSent marks as the person's own what the Sent folders hold from the same sender in the same
// conversation. A search of the whole account lists a message once, maybe under its Inbox copy, so
// only a search of those folders tells.
func markSent(ctx context.Context, c gofermail.Caller, sent []gofermail.Folder, after string, found []arrival) error {
	// Gofer reads an empty folder_ids as every folder.
	if len(sent) == 0 {
		return nil
	}
	ids := make([]string, len(sent))
	for i, f := range sent {
		ids[i] = f.ID
	}
	wrote := map[[2]string]bool{} // thread id, bare address
	if err := search(ctx, c, map[string]any{"folder_ids": ids, "after": after}, func(m gofermail.Message) {
		wrote[[2]string{m.ThreadID, gofermail.BareAddress(m.From.Email)}] = true
	}); err != nil {
		return err
	}
	for i := range found {
		found[i].Own = found[i].Own || wrote[[2]string{found[i].ThreadID, found[i].sender}]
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
	if name := gofermail.OneLine(a.Name); name != "" {
		return bounded(name)
	}
	return bounded(gofermail.OneLine(gofermail.BareAddress(a.Email)))
}

// ReadAnchor is the follow-up the message messageID of account starts: its conversation, headers and
// date. LineAt, Deadline, Origin and State are the caller's. No error carries the mail's text.
func ReadAnchor(ctx context.Context, c gofermail.Caller, own map[string]bool, account, messageID string) (Follow, error) {
	var m gofermail.Message
	args := map[string]any{"message_id": messageID, "max_chars": 1}
	if err := gofermail.Call(ctx, c, "read_message", args, &m); err != nil {
		return Follow{}, err
	}
	if m.Draft {
		return Follow{}, errors.New("that message is a draft: nobody can answer a mail that was not sent")
	}
	if m.AccountID != account {
		return Follow{}, errors.New("that message belongs to another account")
	}
	if m.ThreadID == "" {
		return Follow{}, errors.New("that message has no conversation id")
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
		Counterpart: counterpart, Subject: bounded(gofermail.OneLine(m.Subject)),
	}, nil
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
