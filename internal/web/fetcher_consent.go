package web

import (
	"context"
	"errors"
	"net/url"

	"github.com/chetto1983/aura/internal/consent"
)

// fetchSubject is the consent subject a scheduled run's Fetch is checked on: Fetch serves
// web_fetch alone (the CLI's `aura web fetch` runs in no scheduled run).
const fetchSubject = "web_fetch"

// consentHop refuses a hop of a scheduled run's fetch whose domain the run's consent does not
// bind, before the hop is resolved or dialed. Outside a run every hop passes. The first hop is
// checked too: the gateway read the URL from the arguments as a map and the tool decodes them
// into a struct, which matches a key case-insensitively, so the two could read different URLs.
func consentHop(ctx context.Context, u *url.URL) error {
	c, inRun := consent.FromContext(ctx)
	if !inRun || consent.DomainAllowed(c, fetchSubject, "", u.Hostname()) {
		return nil
	}
	return consent.RefuseHost(fetchSubject, u.Hostname())
}

func isConsentRefusal(err error) bool {
	_, ok := errors.AsType[*consent.DomainRefusal](err)
	return ok
}
