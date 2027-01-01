package mcp

import (
	"errors"
	"fmt"
	"strings"
)

// errors.go holds the transport-error vocabulary shared by every MCP client path.
// It lives apart from client.go because client.go is deleted in plan 45.1-03 while
// these three symbols outlive it: mount_retry.go and internal/agent/mcptools decide
// whether a mount failure is worth retrying by asking IsTransportError.

// ErrTransport marks a broken MCP transport pipe/session. Callers use
// IsTransportError rather than matching opaque OS error strings.
var ErrTransport = errors.New("mcp transport error")

// ErrNotSent marks a tool call that failed before it was first sent: the server never had it, so it
// did nothing. A dial refused inside the SDK's own call is not marked. When a server asks a form
// half way, the call is sent again with the answer, and a refusal there reads exactly like one at
// the start (go-sdk v1.9.1 mcp/mrtr.go, measured 2026-12-24), except a 413, which the transport counts
// from the call's first request (refusal.go).
var ErrNotSent = errors.New("mcp call not sent")

type notSentError struct{ err error }

func (e notSentError) Error() string        { return e.err.Error() }
func (e notSentError) Unwrap() error        { return e.err }
func (e notSentError) Is(target error) bool { return target == ErrNotSent }

// NotSent marks err with ErrNotSent. It keeps its own message.
func NotSent(err error) error { return notSentError{err: err} }

// sdkNoRegistrationMethod is the SDK's message when a server needs OAuth, has no
// pre-registered client configured, and its authorization server advertises no
// registration endpoint to mint one (go-sdk v1.7.0 auth/authorization_code.go:568).
//
// Matched as a string because the SDK builds it with fmt.Errorf and exports no sentinel to
// compare against. That is fragile in one safe direction only: if the wording changes the
// match stops firing and the mount goes back to being retried, which is what it did before
// — nobody is locked out by a missed match.
const sdkNoRegistrationMethod = "no configured client registration methods are supported"

// IsTransportError reports whether err wraps ErrTransport AND is worth another attempt.
//
// OAuth failures are the exception, and they arrive looking exactly like transport
// failures because that is where they surface: the handler rejects `initialize`. Neither
// of the two is fixed by trying again.
//
// A server waiting for a person to authorize it needs a human at a browser. A server whose
// authorization server offers no way to register a client needs an operator to paste a
// client id — Slack publishes no registration_endpoint, so nothing can be issued
// automatically.
//
// Measured 2026-08-24, twice: each of these sat in the mount loop for 40 attempts, holding
// the whole daemon's startup and leaving the container unhealthy, while the log repeated
// the one line that already said what a person had to go and do.
//
// A box that cannot be created (ErrBoxUnavailable) is the third. Measured 2026-10-21: a box
// image its registry did not have held each Craft server for its whole mount budget, and
// aura's HTTP listener with them.
func IsTransportError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrOAuthAuthorizationRequired) || isNoRegistrationMethod(err) || errors.Is(err, ErrBoxUnavailable) {
		return false
	}
	return errors.Is(err, ErrTransport)
}

// isNoRegistrationMethod reports the SDK's "no way to be a client here" answer. It is what
// sends a mount on to Aura's client metadata document (oauth_cimd.go), and it stays a
// permanent answer when the authorization server accepts no metadata document either.
func isNoRegistrationMethod(err error) bool {
	return err != nil && strings.Contains(err.Error(), sdkNoRegistrationMethod)
}

// TransportErrorf is the single place an SDK dial/call failure acquires Aura's
// transport classification. The SDK's own errors do not wrap ErrTransport, so
// without this every SDK failure would read as permanent to MountWithRetry and a
// server that was merely slow to boot would never be retried.
func TransportErrorf(name string, err error) error {
	return fmt.Errorf("%w: mcp %q: %w", ErrTransport, name, err)
}
