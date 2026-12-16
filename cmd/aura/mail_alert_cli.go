// `aura mail-alert probe --identity=<uuid> [--window=200]` prints what Gofer's mail tools give on
// one identity's mail (docs/superpowers/specs/2026-12-16-important-mail-alerts-design.md, "Calls
// made"): counts, dates and yes/no answers. It prints no sender, subject or message id: §5.5 keeps
// the mail where it is, and no developer reads it to measure.
package main

import (
	"context"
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
	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
)

const (
	mailAlertUsage = "usage: aura mail-alert probe --identity=<uuid> [--window=200]"
	// mailAlertWindow is the count of newest inbox mails the measurement reads.
	mailAlertWindow = 200
	// mailAlertProbeTimeout bounds the whole probe: many reads and one sync.
	mailAlertProbeTimeout = 5 * time.Minute
)

// mailCallerOpener opens the identity's `mail` session; the returned func closes it.
type mailCallerOpener func(ctx context.Context) (mailalert.Caller, func(), error)

func runMailAlert(args []string) {
	os.Exit(mailAlertMain(context.Background(), args, os.Stdout, os.Stderr, openMailCaller))
}

// mailAlertMain is the testable core: a usage error exits 64 before any session is opened.
func mailAlertMain(ctx context.Context, args []string, out, errOut io.Writer, open mailCallerOpener) int {
	if len(args) == 0 || args[0] != "probe" {
		_, _ = fmt.Fprintln(errOut, mailAlertUsage)
		return exitUsage
	}
	identity, window, ok := parseMailAlertFlags(args[1:])
	if !ok {
		_, _ = fmt.Fprintln(errOut, mailAlertUsage)
		return exitUsage
	}
	ctx, cancel := context.WithTimeout(identityctx.WithIdentityID(ctx, identity), mailAlertProbeTimeout)
	defer cancel()
	caller, closeSession, err := open(ctx)
	if err != nil {
		_, _ = fmt.Fprintln(errOut, err)
		return 1
	}
	defer closeSession()
	probe, err := mailalert.RunProbe(ctx, caller, time.Now().UTC(), window)
	if err != nil {
		_, _ = fmt.Fprintln(errOut, err)
		return 1
	}
	probe.WriteText(out)
	return 0
}

// parseMailAlertFlags reads --identity, required, and --window, a positive count of mails.
func parseMailAlertFlags(args []string) (identity string, window int, ok bool) {
	flags := flag.NewFlagSet("mail-alert", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&identity, "identity", "", "")
	flags.IntVar(&window, "window", mailAlertWindow, "")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 {
		return "", 0, false
	}
	identity = strings.TrimSpace(identity)
	return identity, window, identity != "" && window > 0
}

// sessionCaller is a mailalert.Caller on one open `mail` session.
type sessionCaller struct {
	session *sdkmcp.ClientSession
}

func (s sessionCaller) Call(ctx context.Context, tool string, args map[string]any) (string, error) {
	return callSessionText(ctx, s.session, mcpmanager.MailServerName, tool, args, true)
}

func openMailCaller(ctx context.Context) (mailalert.Caller, func(), error) {
	server, ok, err := effectiveManagedMCPServer(mcpmanager.MailServerName)
	if err != nil {
		return nil, nil, err
	}
	if !ok {
		return nil, nil, errors.New("the mail MCP server is not configured or is disabled")
	}
	session, err := openManagedMCPSession(ctx, mcpmanager.MailServerName, server)
	if err != nil {
		return nil, nil, err
	}
	return sessionCaller{session: session}, func() { _ = session.Close() }, nil
}
