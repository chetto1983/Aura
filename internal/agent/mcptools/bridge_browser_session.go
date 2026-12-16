package mcptools

import (
	"fmt"
	"maps"

	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
)

// browserDefaultSession is the session agent-browser drives when a call names none.
const browserDefaultSession = "default"

// withBrowserSession names the session of an agent-browser call, `default` when the call names
// none, refuses a name that is not one, and asks for the session's saved state. `restore: true`
// keys the state by the session's own name, so each session saves to and loads from its own
// encrypted file on the workspace volume. One key shared by every session would load whichever
// session saved last (prd.md §12, 2026-12-16). Every call carries it, so no call launches the
// session's browser with other settings. The model sets neither: validateBrowserArguments refuses
// `restore` and `extraArgs`.
func withBrowserSession(args map[string]any) (map[string]any, error) {
	session := browserDefaultSession
	if raw := args["session"]; raw != nil {
		name, ok := raw.(string)
		if !ok || !mcpmanager.ValidBrowserSession(name) {
			return nil, fmt.Errorf("browser session %q: use 1-48 letters, digits, '-' or '_'", fmt.Sprint(raw))
		}
		session = name
	}
	out := maps.Clone(args)
	if out == nil {
		out = map[string]any{}
	}
	out["session"] = session
	out["restore"] = true
	return out, nil
}
