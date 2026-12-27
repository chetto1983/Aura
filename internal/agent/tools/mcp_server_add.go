package tools

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/chetto1983/aura/internal/mcp"
)

const errValueNotName = "names only; the operator types the values in the cockpit"

// add installs a server without a card (operator, 2026-12-13): a server's credentials are
// named, stored empty, and filled by the operator in the cockpit.
func (t *MCPServerTool) add(ctx context.Context, a mcpServerArgs) (ToolResult, error) {
	if err := operatorPresent(ctx, "add "+a.Name); err != nil {
		return ToolResult{}, err
	}
	actor, err := t.operator(ctx)
	if err != nil {
		return ToolResult{}, err
	}
	if a.Name == "" {
		return ToolResult{}, errors.New("mcp_server add: give the server a name")
	}
	req, shown, err := installRequest(a)
	if err != nil {
		return ToolResult{}, err
	}
	probe, err := t.Backend.Install(ctx, actor, req)
	switch {
	case errors.Is(err, ErrMCPServerExists):
		return ToolResult{}, fmt.Errorf("mcp_server add: server %q is already installed; mcp_server action=list shows it", a.Name)
	case err != nil && req.Box:
		// Nothing was stored (amendment #211): a stdio server that needs its key to start gets it
		// at install, which only the cockpit can take without the model seeing it.
		return ToolResult{}, fmt.Errorf("mcp_server add %s: %w. If the server needs its key to start, "+
			"add it from the cockpit (Strumenti → Connettori → \"Aggiungi\") with the key filled in", a.Name, err)
	case err != nil:
		return ToolResult{}, fmt.Errorf("mcp_server add %s: %w", a.Name, err)
	}
	return NewResult(ctx, emptyRowsReply(a.Name, probe, shown))
}

// installRequest builds the install and the credential names its reply shows.
func installRequest(a mcpServerArgs) (MCPServerInstall, []string, error) {
	hasURL, hasPackage := strings.TrimSpace(a.URL) != "", strings.TrimSpace(a.Package) != ""
	switch {
	case hasURL && hasPackage:
		return MCPServerInstall{}, nil, errors.New("mcp_server add: give url (a remote server) or package (an npx/uvx server), not both")
	case hasURL:
		return remoteInstall(a)
	case hasPackage:
		return stdioInstall(a)
	default:
		return MCPServerInstall{}, nil, errors.New("mcp_server add: give url (a remote server) or package (an npx/uvx server)")
	}
}

func remoteInstall(a mcpServerArgs) (MCPServerInstall, []string, error) {
	raw := strings.TrimSpace(a.URL)
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		// A credential the operator fills later would otherwise cross the network in clear.
		return MCPServerInstall{}, nil, fmt.Errorf("mcp_server add: url %q must be an https URL", raw)
	}
	req := MCPServerInstall{Name: a.Name, URL: raw}
	var shown []string
	seen := map[string]bool{}
	for _, header := range a.Headers {
		header = strings.TrimSpace(header)
		key, err := mcp.HeaderEnvKey(header)
		if err != nil {
			// Not echoed: what fails here is often a value typed after the name.
			return MCPServerInstall{}, nil, errors.New("mcp_server add: each header is an HTTP field name " +
				"(no space, colon, = or underscore); " + errValueNotName)
		}
		if seen[strings.ToLower(header)] {
			return MCPServerInstall{}, nil, fmt.Errorf("mcp_server add: header %s is given twice", header)
		}
		seen[strings.ToLower(header)] = true
		req.Env = append(req.Env, key+"=")
		shown = append(shown, "header "+header)
	}
	if a.Bearer {
		req.Env = append(req.Env, mcp.BearerTokenEnvKey+"=")
		shown = append(shown, "Bearer token")
	}
	return req, shown, nil
}

func stdioInstall(a mcpServerArgs) (MCPServerInstall, []string, error) {
	command, args, err := stdioLaunch(a.RuntimeHint, a.Package, a.Version, a.Args)
	if err != nil {
		return MCPServerInstall{}, nil, err
	}
	req := MCPServerInstall{Name: a.Name, Command: command, Args: args, Box: true}
	var shown []string
	seen := map[string]bool{}
	for _, name := range a.Env {
		name = strings.TrimSpace(name)
		if !envNamePattern.MatchString(name) {
			// Not echoed: what fails here is often a value typed after the name.
			return MCPServerInstall{}, nil, errors.New("mcp_server add: each env entry is an environment variable name; " + errValueNotName)
		}
		if seen[name] {
			return MCPServerInstall{}, nil, fmt.Errorf("mcp_server add: env %s is given twice", name)
		}
		seen[name] = true
		req.Env = append(req.Env, name+"=")
		shown = append(shown, name)
	}
	return req, shown, nil
}

var envNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// stdioLaunch is the box command for a registry package: npx for npm, with -y so it never stops
// at its install prompt, and uvx for pypi, which installs without asking
// (docs.astral.sh/uv/guides/tools). A version pins the package as each documents it:
// pkg@version for both.
func stdioLaunch(hint, pkg, version string, args []string) (string, []string, error) {
	hint, pkg, version = strings.TrimSpace(hint), strings.TrimSpace(pkg), strings.TrimSpace(version)
	if hint != "npx" && hint != "uvx" {
		return "", nil, fmt.Errorf("mcp_server add: runtime_hint %q must be npx or uvx; other launches are installed from the cockpit", hint)
	}
	if pkg == "" || strings.HasPrefix(pkg, "-") || strings.ContainsAny(pkg, " \t\n") || strings.ContainsAny(version, " \t\n@") {
		return "", nil, fmt.Errorf("mcp_server add: package %q version %q is not a package and version", pkg, version)
	}
	if version != "" {
		pkg += "@" + version
	}
	launch := []string{pkg}
	if hint == "npx" {
		launch = []string{"-y", pkg}
	}
	return hint, append(launch, args...), nil
}

// emptyRowsReply tells the model what was installed and what the operator still has to fill.
func emptyRowsReply(name string, probe *mcp.ProbeResult, empty []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Installed MCP server %q.", name)
	switch {
	case probe == nil:
	case probe.OK:
		fmt.Fprintf(&b, " It answered with %d tools.", probe.ToolCount)
	default:
		fmt.Fprintf(&b, " Its first check failed: %s.", mcp.RedactSecrets(strings.TrimSpace(probe.Err)))
	}
	if len(empty) > 0 {
		fmt.Fprintf(&b, "\nStored EMPTY, for the operator to fill: %s. Its tools fail until they are filled. "+
			"Tell the operator to type them in the cockpit: Strumenti → Connettori → %q → \"Dettagli tecnici\" → \"Modifica ambiente\". Never ask for the values in chat.",
			strings.Join(empty, ", "), name)
	}
	return b.String() + "\n"
}
