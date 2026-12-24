package agui

import (
	"context"
	"errors"

	"github.com/chetto1983/aura/internal/mcp"
	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
	"github.com/chetto1983/aura/internal/sandbox/usersandbox"
	"github.com/chetto1983/aura/internal/whatsappbridge"
)

// connector_state.go says how one connector stands for the signed-in person, as one value and by
// one rule for all of them. Asking starts no box.

// The states, which the cockpit words.
const (
	stateReady     = "ready"
	stateConnected = "connected"
	stateSignIn    = "sign_in"
	stateAsleep    = "asleep"
	stateStarting  = "starting"
	stateOff       = "off"
	stateError     = "error"
)

// whatsappSource is the one connector whose account is a paired phone and not a consent.
const whatsappSource = "recipe:whatsapp"

type connectorFacts struct {
	off          bool
	needsAccount bool
	linked       bool
	// failed: the account or the box could not be read.
	failed   bool
	inBox    bool
	box      usersandbox.BoxState
	answered bool
	// late: the probe's deadline passed with no answer.
	late bool
}

// connectorState names what the facts say; the first case that matches wins.
func connectorState(f connectorFacts) string {
	switch {
	case f.off:
		return stateOff
	case f.needsAccount:
		return stateSignIn
	case f.failed:
		return stateError
	case f.inBox && f.box == usersandbox.BoxStopped:
		return stateAsleep
	case f.inBox && f.box == usersandbox.BoxStarting:
		return stateStarting
	case f.answered && f.linked:
		return stateConnected
	case f.answered:
		return stateReady
	case f.inBox && f.late:
		return stateStarting
	default:
		return stateError
	}
}

// connectorProbe is the probe's answer: what was found, and the state.
type connectorProbe struct {
	mcp.ProbeResult
	State string `json:"state"`
}

// lookAtConnector gathers the facts in the order they decide, and dials only when nothing before
// the dial has settled the state.
func (s *Server) lookAtConnector(ctx context.Context, name string, server mcp.ManagedServer) (mcp.ProbeResult, connectorFacts) {
	res := mcp.ProbeResult{Name: name}
	facts := connectorFacts{off: server.Enabled != nil && !*server.Enabled}
	if facts.off {
		return res, facts
	}
	var err error
	facts.needsAccount, facts.linked, err = s.connectorAccount(ctx, name, server)
	if err != nil {
		res.Err, facts.failed = err.Error(), true
		return res, facts
	}
	if facts.needsAccount {
		return res, facts
	}
	facts.box, facts.inBox, err = s.governance.MCP.BoxState(ctx, server)
	if err != nil {
		res.Err, facts.failed = err.Error(), true
		return res, facts
	}
	if facts.inBox && facts.box != usersandbox.BoxRunning {
		return res, facts
	}
	res = s.governance.MCP.Probe(ctx, name, server)
	facts.answered = res.OK
	facts.late = !res.OK && errors.Is(ctx.Err(), context.DeadlineExceeded)
	if !res.OK && !facts.late && facts.inBox {
		// The box may have gone to sleep under the probe, and a sleeping box is not a fault.
		if now, _, err := s.governance.MCP.BoxState(ctx, server); err == nil {
			facts.box = now
		}
	}
	return res, facts
}

// connectorAccount says whether the connector waits for the person's account, or holds it.
func (s *Server) connectorAccount(ctx context.Context, name string, server mcp.ManagedServer) (needs, linked bool, err error) {
	if server.Source == whatsappSource {
		_, err := s.whatsappBridge.LinkedNumber(ctx, scopedIdentityID(ctx))
		switch {
		case err == nil:
			return false, true, nil
		case errors.Is(err, whatsappbridge.ErrNotLinked):
			return true, false, nil
		case errors.Is(err, whatsappbridge.ErrNotConfigured):
			return false, false, nil
		default:
			return false, false, err
		}
	}
	// A server with a key of its own waits for nobody, although a consent could still be given.
	if s.mcpAuth == nil || mcp.HasOwnCredential(server.Env) {
		return false, false, nil
	}
	state, err := s.mcpAuth.AuthorizationState(ctx, name)
	if err != nil || !state.Supported {
		return false, false, err
	}
	return !state.Authorized, state.Authorized, nil
}

// connectorWords is what a row shows of a connector besides its registered name.
type connectorWords struct {
	Title mcpmanager.LocalText `json:"title"`
	About mcpmanager.LocalText `json:"about"`
	Icon  string               `json:"icon"`
}

// wordsOf takes a bundled connector's words from its recipe, and any other server's name from
// what it declared.
func (s *Server) wordsOf(name string, server mcp.ManagedServer) connectorWords {
	if entry, ok := mcpmanager.LookupCatalogSource(server.Source); ok {
		return connectorWords{Title: entry.Title, About: entry.About, Icon: entry.Icon}
	}
	title := s.governance.MCP.DeclaredTitle(name)
	return connectorWords{Title: mcpmanager.LocalText{IT: title, EN: title}}
}
