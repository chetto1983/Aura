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

// errToolsNotLoaded is the reason of a server that answers and that Aura has no tools of.
const errToolsNotLoaded = "the server answers, but Aura has not loaded its tools; turn it off and on again to load them, or read why in Aura's log"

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
	// absent: it answered, and none of its tools are in Aura. mounting: they may still come.
	absent   bool
	mounting bool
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
	case f.answered && f.absent && f.mounting:
		return stateStarting
	case f.answered && f.absent:
		return stateError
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
// the dial has settled the state. off is a connector Aura does not use.
func (s *Server) lookAtConnector(ctx context.Context, name string, server mcp.ManagedServer, off bool) (mcp.ProbeResult, connectorFacts) {
	res := mcp.ProbeResult{Name: name}
	facts := connectorFacts{off: off}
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
	if res.AuthRequired {
		// Only the server knows that it wants an account, and wanting one is no fault to report.
		facts.needsAccount = true
		return mcp.ProbeResult{Name: name}, facts
	}
	facts.answered = res.OK
	// A server with no tools never has any in Aura. Mounting is read first: a mount that lands
	// between the two readings is then a tool that is there, and not a fault.
	if res.OK && res.ToolCount > 0 {
		facts.mounting = s.governance.MCP.Mounting(name)
		facts.absent = !s.governance.MCP.Mounted(name)
	}
	if facts.absent && !facts.mounting {
		res.Err = errToolsNotLoaded
	}
	facts.late = !res.OK && errors.Is(ctx.Err(), context.DeadlineExceeded)
	if !res.OK && !facts.late && facts.inBox {
		// The box may have gone to sleep under the probe, and a sleeping box is not a fault.
		if now, _, err := s.governance.MCP.BoxState(ctx, server); err == nil {
			facts.box = now
		}
	}
	return res, facts
}

// connectorAccount says what is known of the person's account before any dial: needs, when it
// was linked and no longer works; linked, when it does. With neither, the server is asked.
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
	if s.mcpAuth == nil {
		return false, false, nil
	}
	// Supported says only that a consent could be attempted.
	state, err := s.mcpAuth.AuthorizationState(ctx, name)
	if err != nil || !state.Supported {
		return false, false, err
	}
	return state.Expired, state.Authorized, nil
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
