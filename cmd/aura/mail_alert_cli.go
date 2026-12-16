// `aura mail-alert probe --identity=<uuid> [--window=200]` prints what Gofer's mail tools give on
// one identity's mail (docs/superpowers/specs/2026-12-16-important-mail-alerts-design.md, "Calls
// made"): counts, dates and yes/no answers. `aura mail-alert measure --identity=<uuid> --tag=<tag>
// --from=<date> --to=<date>` scores the baseline on the mail the operator tagged. Neither prints a
// sender, subject, address or message id: §5.5 keeps the mail where it is, and no developer reads
// it to measure.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mailalert"
	"github.com/chetto1983/aura/internal/mcp"
	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
)

const (
	mailAlertUsage = "usage: aura mail-alert probe --identity=<uuid> [--window=200]\n" +
		"       aura mail-alert measure --identity=<uuid> --tag=<tag> --from=<YYYY-MM-DD> --to=<YYYY-MM-DD>"
	// mailAlertWindow is the count of newest inbox mails the measurement reads.
	mailAlertWindow = 200
	// mailAlertProbeTimeout bounds one verb: many reads, one sync, or a CRM lookup per mail.
	mailAlertProbeTimeout = 5 * time.Minute
	mailAlertDateLayout   = "2006-01-02"
)

// mailCallerOpener opens the identity's session on one mount; the returned func closes it.
type mailCallerOpener func(ctx context.Context) (mailalert.Caller, func(), error)

// mailAlertOpeners opens the `mail` session, and the `crm` one that `measure` also needs.
type mailAlertOpeners struct{ mail, crm mailCallerOpener }

func runMailAlert(args []string) {
	open := mailAlertOpeners{
		mail: openMountCaller(mcpmanager.MailServerName),
		crm:  openMountCaller(mcpmanager.CRMServerName),
	}
	os.Exit(mailAlertMain(context.Background(), args, os.Stdout, os.Stderr, open))
}

// mailAlertMain is the testable core: a usage error exits 64 before any session is opened.
func mailAlertMain(ctx context.Context, args []string, out, errOut io.Writer, open mailAlertOpeners) int {
	if len(args) == 0 || (args[0] != "probe" && args[0] != "measure") {
		_, _ = fmt.Fprintln(errOut, mailAlertUsage)
		return exitUsage
	}
	verb := args[0]
	flags, ok := parseMailAlertFlags(verb, args[1:])
	if !ok {
		_, _ = fmt.Fprintln(errOut, mailAlertUsage)
		return exitUsage
	}
	ctx, cancel := context.WithTimeout(identityctx.WithIdentityID(ctx, flags.identity), mailAlertProbeTimeout)
	defer cancel()
	caller, closeSession, err := open.mail(ctx)
	if err != nil {
		_, _ = fmt.Fprintln(errOut, "could not open the mail session")
		return 1
	}
	defer closeSession()
	if verb == "measure" {
		return measureMail(ctx, caller, flags, open.crm, out, errOut)
	}
	probe, err := mailalert.RunProbe(ctx, caller, time.Now().UTC(), flags.window)
	if err != nil {
		_, _ = fmt.Fprintln(errOut, err)
		return 1
	}
	probe.WriteText(out)
	return 0
}

func measureMail(ctx context.Context, caller mailalert.Caller, flags mailAlertFlags, openCRM mailCallerOpener, out, errOut io.Writer) int {
	crmCaller, closeCRM, err := openCRM(ctx)
	if err != nil {
		_, _ = fmt.Fprintln(errOut, "could not open the crm session")
		return 1
	}
	defer closeCRM()
	report, err := mailalert.Measure(ctx, caller, mailalert.CRMSearcher{Caller: crmCaller}, flags.tag, flags.from, flags.to)
	if err != nil {
		_, _ = fmt.Fprintln(errOut, err)
		return 1
	}
	report.WriteText(out)
	return 0
}

type mailAlertFlags struct {
	identity, tag string
	window        int
	from, to      time.Time
}

// parseMailAlertFlags reads --identity, required, and per verb --window, a positive count of
// mails (probe), or --tag and the dates --from and --to, the whole last day included (measure).
func parseMailAlertFlags(verb string, args []string) (mailAlertFlags, bool) {
	var f mailAlertFlags
	var from, to string
	set := flag.NewFlagSet("mail-alert", flag.ContinueOnError)
	set.SetOutput(io.Discard)
	set.StringVar(&f.identity, "identity", "", "")
	if verb == "probe" {
		set.IntVar(&f.window, "window", mailAlertWindow, "")
	} else {
		set.StringVar(&f.tag, "tag", "", "")
		set.StringVar(&from, "from", "", "")
		set.StringVar(&to, "to", "", "")
	}
	if err := set.Parse(args); err != nil || set.NArg() > 0 {
		return mailAlertFlags{}, false
	}
	f.identity, f.tag = strings.TrimSpace(f.identity), strings.TrimSpace(f.tag)
	if f.identity == "" {
		return mailAlertFlags{}, false
	}
	if verb == "probe" {
		return f, f.window > 0
	}
	start, errFrom := time.Parse(mailAlertDateLayout, from)
	end, errTo := time.Parse(mailAlertDateLayout, to)
	if f.tag == "" || errFrom != nil || errTo != nil || end.Before(start) {
		return mailAlertFlags{}, false
	}
	f.from, f.to = start, end.Add(24*time.Hour-time.Nanosecond)
	return f, true
}

// sessionCaller is a mailalert.Caller on one open session of the named mount.
type sessionCaller struct {
	session *sdkmcp.ClientSession
	server  string
}

// Call answers with the tool's text when that is a JSON object, else with its structured content,
// as the cockpit's CRM routes read an answer (agui crmBody): a server may send either.
func (s sessionCaller) Call(ctx context.Context, tool string, args map[string]any) (string, error) {
	if identityctx.IdentityID(ctx) == "" {
		return "", errors.New("the call has no identity to scope to")
	}
	res, err := s.session.CallTool(ctx, &sdkmcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		return "", err
	}
	payload, isErr := mcp.DecodeToolPayload(res)
	if isErr {
		return "", mcp.DecodeToolCallError(s.server, tool, payload.Text)
	}
	return jsonAnswer(payload), nil
}

func jsonAnswer(payload mcp.ToolPayload) string {
	text := strings.TrimSpace(payload.Text)
	textIsObject := strings.HasPrefix(text, "{") && json.Valid([]byte(text))
	if len(payload.Structured) > 0 && !textIsObject {
		return string(payload.Structured)
	}
	return payload.Text
}

func openMountCaller(name string) mailCallerOpener {
	return func(ctx context.Context) (mailalert.Caller, func(), error) {
		server, ok, err := effectiveManagedMCPServer(name)
		if err != nil {
			return nil, nil, err
		}
		if !ok {
			return nil, nil, fmt.Errorf("the %s MCP server is not configured or is disabled", name)
		}
		session, err := openManagedMCPSession(ctx, name, server)
		if err != nil {
			return nil, nil, err
		}
		return sessionCaller{session: session, server: name}, func() { _ = session.Close() }, nil
	}
}
