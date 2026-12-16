package mcptools

import (
	"errors"
	"fmt"
	"maps"

	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
)

// browserDefaultSession is the session agent-browser drives when a call names none.
const browserDefaultSession = "default"

// withBrowserSession names the session of an agent-browser call, `default` when the call names
// none, and refuses a name that is not one. The session is what keeps a login: the box's entry
// point gives `agent-browser mcp` a restore key, so each session saves and reloads its own cookies
// and storage on the workspace volume (prd.md §12, 2026-12-16). extraArgs are refused because they
// carry launch flags that would relaunch the browser, and agent-browser itself refuses the ones that
// change file, network or policy access.
func withBrowserSession(args map[string]any) (map[string]any, error) {
	if _, supplied := args["extraArgs"]; supplied {
		return nil, errors.New("browser extraArgs are not accepted; use typed tool arguments")
	}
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
	return out, nil
}
