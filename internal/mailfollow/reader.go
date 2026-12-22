package mailfollow

import (
	"context"
	"errors"
	"time"

	"github.com/chetto1983/aura/internal/gofermail"
	"github.com/chetto1983/aura/internal/utf8cut"
)

// maxTextRunes bounds a stored counterpart and subject: both are the sender's text, and a notice
// quotes them.
const maxTextRunes = 200

// OwnAddresses is every From address of every account the person connected, lower-cased bare.
func OwnAddresses(ctx context.Context, c gofermail.Caller) (map[string]bool, error) {
	var identities struct {
		Identities []struct {
			Email string `json:"email"`
		} `json:"identities"`
	}
	if err := gofermail.Call(ctx, c, "list_identities", map[string]any{}, &identities); err != nil {
		return nil, err
	}
	accounts, err := gofermail.Accounts(ctx, c)
	if err != nil {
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
	if len(own) == 0 {
		return nil, errors.New("no address of the person's own")
	}
	return own, nil
}

// ReadAnchor is the follow-up the message messageID of account starts: its conversation, headers and
// date. LineAt, Deadline, Origin and State are the caller's. No error carries the mail's text.
func ReadAnchor(ctx context.Context, c gofermail.Caller, own map[string]bool, account, messageID string) (Follow, error) {
	var m gofermail.Message
	args := map[string]any{"message_id": messageID, "max_chars": 1}
	if err := gofermail.Call(ctx, c, "read_message", args, &m); err != nil {
		return Follow{}, err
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
		Counterpart: bounded(counterpart), Subject: bounded(gofermail.OneLine(m.Subject)),
	}, nil
}

func bounded(s string) string { return utf8cut.EllipsizeRunes(s, maxTextRunes) }

// counterpartOf is the sender of a received mail. Of a mail the person sent it is the first To that
// is not their own, else the first To: a mail between their own accounts still awaits that one.
func counterpartOf(m gofermail.Message, own map[string]bool) string {
	other := m.From
	if own[gofermail.BareAddress(m.From.Email)] {
		if len(m.To) == 0 {
			return ""
		}
		other = m.To[0]
		for _, to := range m.To {
			if !own[gofermail.BareAddress(to.Email)] {
				other = to
				break
			}
		}
	}
	if name := gofermail.OneLine(other.Name); name != "" {
		return name
	}
	return gofermail.OneLine(gofermail.BareAddress(other.Email))
}
