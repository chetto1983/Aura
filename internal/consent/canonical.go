package consent

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"unicode"

	"golang.org/x/net/publicsuffix"
)

// whatsAppUserServer is the JID server of a WhatsApp user, whose user part is a phone number.
// Other servers (g.us groups, lid, broadcast, newsletter) name no number and stay verbatim.
const whatsAppUserServer = "s.whatsapp.net"

// whatsAppServers are the JID servers whatsmeow uses; an address on another domain is an email.
var whatsAppServers = map[string]bool{
	whatsAppUserServer: true, "g.us": true, "lid": true, "broadcast": true, "newsletter": true, "c.us": true,
}

// CanonicalRecipient is the one spelling of a recipient a consent stores and a call is matched
// by: an email trimmed and lowercased, a phone number reduced to its digits, a WhatsApp user JID
// whose user part is all digits reduced to it, any other JID trimmed. messagedrafts keeps what
// the model wrote, so the consent owns it.
//
// Only spellings the WhatsApp bridge sends to that same number are reduced. whatsmeow's
// types.ParseJID reads a dot in a JID's user part as its agent and a colon as its device, so
// "3933312345.67@s.whatsapp.net" is user 3933312345; the bridge sends a bare recipient as the
// JID user verbatim (whatsapp-bridge resolveRecipientJID), so a dot there is never dropped. Such
// spellings stay verbatim and match no bound number.
func CanonicalRecipient(s string) string {
	s = strings.TrimSpace(s)
	user, server, isAddress := strings.Cut(s, "@")
	switch {
	case !isAddress:
		if digits, ok := phoneDigits(s); ok {
			return digits
		}
		return s
	case strings.EqualFold(server, whatsAppUserServer):
		if user != "" && strings.IndexFunc(user, func(r rune) bool { return r < '0' || r > '9' }) < 0 {
			return user
		}
		return s
	case whatsAppServers[strings.ToLower(server)]:
		return s
	default:
		return strings.ToLower(s)
	}
}

// SafeRecipient reports whether a canonical recipient can be shown on a card, a run's report or
// its consent log: it is not empty and holds nothing no address holds, nor anything that would let
// it forge the card's own words (a space, a control, a list or group separator).
func SafeRecipient(r string) bool {
	return r != "" && !strings.ContainsFunc(r, func(c rune) bool {
		return unicode.IsSpace(c) || unicode.IsControl(c) || strings.ContainsRune(",;()", c) || !unicode.IsPrint(c)
	})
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

var errNotAWebURL = errors.New("not an http or https URL with a host")

// RegistrableDomain is the registrable domain (eTLD+1, golang.org/x/net/publicsuffix) of an http
// or https URL's host, lowercased: blog.go.dev and www.go.dev are both go.dev. An IP address is
// its own domain. A host that is itself a public suffix, or has none, is refused.
func RegistrableDomain(rawURL string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "", fmt.Errorf("domain of %q: %w", rawURL, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("domain of %q: %w", rawURL, errNotAWebURL)
	}
	domain, err := hostDomain(u.Hostname())
	if err != nil {
		return "", fmt.Errorf("domain of %q: %w", rawURL, err)
	}
	return domain, nil
}

// hostDomain is the registrable domain of a URL's hostname (url.URL.Hostname: no port, no IPv6
// brackets), the one reduction RegistrableDomain and a redirect hop's check share.
func hostDomain(hostname string) (string, error) {
	host := strings.TrimSuffix(strings.ToLower(hostname), ".")
	if host == "" {
		return "", errNotAWebURL
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.String(), nil
	}
	// net/url accepts parentheses, commas and semicolons in a host; no domain holds them, and the
	// approval card's words must be the only ones that do.
	if strings.ContainsFunc(host, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '.' }) {
		return "", errNotAWebURL
	}
	return publicsuffix.EffectiveTLDPlusOne(host)
}

// CanonicalDomain reads a domain a model declared, written as a bare host or as a URL.
func CanonicalDomain(s string) (string, error) {
	s = strings.TrimSpace(s)
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	return RegistrableDomain(s)
}
