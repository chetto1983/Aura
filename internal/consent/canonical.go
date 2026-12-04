package consent

import (
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"unicode"
)

// whatsAppUserServer is the JID server of a WhatsApp user, whose user part is a phone number.
// Other servers (g.us groups, lid, broadcast, newsletter) name no number and stay verbatim.
const whatsAppUserServer = "s.whatsapp.net"

// whatsAppServers are the JID servers whatsmeow uses; an address on another domain is an email.
var whatsAppServers = map[string]bool{
	whatsAppUserServer: true, "g.us": true, "lid": true, "broadcast": true, "newsletter": true, "c.us": true,
}

// CanonicalRecipient is the one spelling of a recipient a consent stores and a call is matched
// by: an email trimmed and its ASCII letters lowercased (lowerASCII), a phone number reduced to its
// digits, a WhatsApp user JID whose user part is all digits reduced to it, any other JID trimmed.
// messagedrafts keeps what the model wrote, so the consent owns it. A display name is not read
// past here: only a declared target's recipients are parsed as addresses (canonicalRecipients).
//
// Only spellings the WhatsApp bridge sends to that same number are reduced. whatsmeow's
// types.ParseJID reads a dot in a JID's user part as its agent and a colon as its device, so
// "3933312345.67@s.whatsapp.net" is user 3933312345; the bridge sends a bare recipient as the
// JID user verbatim (whatsapp-bridge resolveRecipientJID), so a dot there is never dropped. Such
// spellings stay verbatim and match no bound number.
func CanonicalRecipient(s string) string {
	s = strings.TrimSpace(s)
	if isEmail(s) {
		return lowerASCII(s)
	}
	user, server, isAddress := strings.Cut(s, "@")
	switch {
	case !isAddress:
		if digits, ok := phoneDigits(s); ok {
			return digits
		}
	case strings.EqualFold(server, whatsAppUserServer) &&
		user != "" && strings.IndexFunc(user, func(r rune) bool { return r < '0' || r > '9' }) < 0:
		return user
	}
	return s
}

// isEmail reports whether a trimmed recipient is an email: it holds an @ and the part after its
// first @ is not a WhatsApp server.
func isEmail(s string) bool {
	_, server, isAddress := strings.Cut(s, "@")
	return isAddress && !whatsAppServers[strings.ToLower(server)]
}

// canonicalRecipients reads one recipient element of a declared target's call. An email element
// is an RFC 5322 address list, as a mail server reads it ("Ann <ann@x.it>, b@y.it"), each address
// canonical; any other is one recipient (CanonicalRecipient). A blank element names nobody. An
// email element that does not parse, or that names no address (an empty group), is an error.
func canonicalRecipients(v string) ([]string, error) {
	s := strings.TrimSpace(v)
	switch {
	case s == "":
		return nil, nil
	case !isEmail(s):
		return []string{CanonicalRecipient(s)}, nil
	}
	list, err := mail.ParseAddressList(s)
	if err != nil {
		return nil, fmt.Errorf("an entry is not an email address list (%w)", err)
	}
	if len(list) == 0 {
		return nil, errors.New("an entry names no address")
	}
	out := make([]string, len(list))
	for i, address := range list {
		out[i] = lowerASCII(address.Address)
	}
	return out, nil
}

// SafeRecipient reports whether a canonical recipient can be shown on a card, a run's report or
// its consent log: it is not empty and holds nothing no address holds, nor anything that would let
// it forge the card's own words (a space, a control, a list or group separator) or end the summary
// line's code span (a backtick).
func SafeRecipient(r string) bool {
	return r != "" && !strings.ContainsFunc(r, func(c rune) bool {
		return unicode.IsSpace(c) || unicode.IsControl(c) || strings.ContainsRune(",;()`", c) || !unicode.IsPrint(c)
	})
}

// lowerASCII folds ASCII letters only. strings.ToLower folds U+212A KELVIN SIGN to k and U+0130 to
// i, which would match another mailbox to a card's address (final review m2, 2026-12-04); on ASCII
// it is identical, so a stored consent keeps matching.
func lowerASCII(s string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + ('a' - 'A')
		}
		return r
	}, s)
}

// phoneDigits reads a phone number written with a leading +, spaces, dashes or parentheses, and
// returns its digits. A dot is not read past (CanonicalRecipient).
func phoneDigits(s string) (string, bool) {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '+' || r == '-' || r == '(' || r == ')' || unicode.IsSpace(r):
		default:
			return "", false
		}
	}
	return b.String(), b.Len() > 0
}
