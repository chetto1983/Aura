package consent

import "context"

type ctxKey struct{}

// WithContext puts a scheduled run's consent on ctx. Every agent_job run carries one, and an
// empty one allows nothing. No model field can set this context value.
func WithContext(ctx context.Context, c Consent) context.Context {
	return context.WithValue(ctx, ctxKey{}, c)
}

// FromContext returns the consent of the scheduled run ctx belongs to; ok is false outside a run.
func FromContext(ctx context.Context) (Consent, bool) {
	c, ok := ctx.Value(ctxKey{}).(Consent)
	return c, ok
}

// DomainAllowed reports whether the consent's (tool, action) subject binds the registrable domain
// of host, a URL's hostname: the check of each hop a run's fetch takes. A subject bound to
// AnySite allows every host that has a registrable domain. A host with none, and a subject the
// consent does not list, are not allowed.
func DomainAllowed(c Consent, tool, action, host string) bool {
	s, listed := c.Find(tool, action)
	domain, err := hostDomain(host)
	return listed && err == nil && bindsDomain(s, domain)
}

// DomainRefusal is a run's fetch refused at a hop whose domain its consent does not bind. The hop
// is never dialed, and a redirect to it is not followed.
type DomainRefusal struct{ Tool, Domain string }

// RefuseHost names the refused hop by its registrable domain, or by its hostname when it has none.
func RefuseHost(tool, host string) *DomainRefusal {
	domain, err := hostDomain(host)
	if err != nil {
		domain = host
	}
	return &DomainRefusal{Tool: tool, Domain: domain}
}

func (e *DomainRefusal) Error() string {
	return "`" + e.Domain + "` is not among this scheduled task's approved domains: `" + e.Tool +
		"` did not reach it, not even through a redirect. Report it; do not retry."
}
