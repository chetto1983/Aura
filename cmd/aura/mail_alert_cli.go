// `aura mail-alert probe --identity=<uuid> [--window=200]` prints what Gofer's mail tools give on
// one identity's mail (docs/superpowers/specs/2026-12-16-important-mail-alerts-design.md, "Calls
// made"): counts, dates and yes/no answers. `aura mail-alert measure --identity=<uuid> --tag=<tag>
// --from=<date> --to=<date> [--model [--sentence=<text>] [--arm=memory|documents]]` scores the
// baseline on the mail the operator tagged, and with --model the decision model's arms on the same
// halves, a context arm among them when asked. Neither prints a sender, subject, address, message
// id, memory or document text: §5.5 keeps the mail where it is, and no developer reads it to
// measure.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/chetto1983/aura/internal/gofermail"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/decide"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mailalert"
	"github.com/chetto1983/aura/internal/mcp"
	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
	"github.com/chetto1983/aura/internal/settings"
)

const (
	mailAlertUsage = "usage: aura mail-alert probe --identity=<uuid> [--window=200]\n" +
		"       aura mail-alert measure --identity=<uuid> --tag=<tag> --from=<YYYY-MM-DD> --to=<YYYY-MM-DD> [--model [--sentence=<text>] [--arm=memory|documents]]"
	// mailAlertWindow is the count of newest inbox mails the measurement reads.
	mailAlertWindow = 200
	// mailAlertRunTimeout bounds probe, and measure without --model: many reads, one sync, or a CRM
	// lookup per mail.
	mailAlertRunTimeout = 5 * time.Minute
	// mailAlertModelTimeout bounds measure --model: a body read per mail, then one decision call per
	// mail and arm, one after the other, and with --arm one lookup per mail. Not measured: on the
	// Task 2 window, about 240 scored mails and two arms, it allows 15 s a call on average.
	mailAlertModelTimeout = 2 * time.Hour
	// mailAlertDecideTimeout bounds one decision call.
	mailAlertDecideTimeout = time.Minute
)

// mailCallerOpener opens the identity's session on one mount; the returned func closes it.
type mailCallerOpener func(ctx context.Context) (gofermail.Caller, func(), error)

// deciderOpener reads the decision model's route; a route that is off is a nil Decider. The
// returned func closes what the route's key is read from.
type deciderOpener func(ctx context.Context) (mailalert.Decider, func(), error)

// armOpener opens the named context arm's lookup; the returned func closes what it reads from.
type armOpener func(ctx context.Context, name string) (mailalert.ArmLookup, func(), error)

// mailAlertOpeners opens the `mail` session, the `crm` one that `measure` also needs, the
// decision route that `measure --model` asks, and the context arm of `--arm`.
type mailAlertOpeners struct {
	mail, crm mailCallerOpener
	decide    deciderOpener
	arm       armOpener
}

func runMailAlert(args []string) {
	open := mailAlertOpeners{
		mail:   openMountCaller(mcpmanager.MailServerName),
		crm:    openMountCaller(mcpmanager.CRMServerName),
		decide: openDecider,
		arm:    openMailAlertArm,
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
	timeout := mailAlertRunTimeout
	if flags.model {
		timeout = mailAlertModelTimeout
	}
	ctx, cancel := context.WithTimeout(identityctx.WithIdentityID(ctx, flags.identity), timeout)
	defer cancel()
	caller, closeSession, err := open.mail(ctx)
	if err != nil {
		_, _ = fmt.Fprintln(errOut, "could not open the mail session")
		return 1
	}
	defer closeSession()
	if verb == "measure" {
		return measureMail(ctx, caller, flags, open, out, errOut)
	}
	probe, err := mailalert.RunProbe(ctx, caller, time.Now().UTC(), flags.window)
	if err != nil {
		_, _ = fmt.Fprintln(errOut, err)
		return 1
	}
	probe.WriteText(out)
	return 0
}

// measureMail prints the report. The decision route is read, and the context arm opened, before any
// mail body is. A route that cannot be read or is off, or a model arm that stopped, still prints
// the baseline, then exits 1; an arm that cannot be opened exits 1 before any decision call.
func measureMail(ctx context.Context, caller gofermail.Caller, flags mailAlertFlags, open mailAlertOpeners, out, errOut io.Writer) int {
	crmCaller, closeCRM, err := open.crm(ctx)
	if err != nil {
		_, _ = fmt.Fprintln(errOut, "could not open the crm session")
		return 1
	}
	defer closeCRM()
	req := mailalert.Request{Tag: flags.tag, From: flags.from, To: flags.to, Sentence: flags.sentence}
	noModel := ""
	if flags.model {
		decider, closeRoute, err := open.decide(ctx)
		switch {
		case err != nil:
			noModel = "route_unreadable"
		case decider == nil:
			noModel = "no_route"
		default:
			req.Decide = decider
		}
		if closeRoute != nil {
			defer closeRoute()
		}
	}
	if req.Decide != nil && flags.arm != "" {
		lookup, closeArm, err := open.arm(ctx, flags.arm)
		if err != nil {
			_, _ = fmt.Fprintf(errOut, "could not open the %s arm\n", flags.arm)
			return 1
		}
		defer closeArm()
		req.ArmName, req.Arm = flags.arm, lookup
	}
	report, err := mailalert.Measure(ctx, caller, mailalert.CRMSearcher{Caller: crmCaller}, req)
	if err != nil {
		_, _ = fmt.Fprintln(errOut, err)
		return 1
	}
	report.WriteText(out)
	if noModel != "" {
		_, _ = fmt.Fprintf(out, "model_stopped: %s\n", noModel)
		return 1
	}
	if report.Model != nil && (report.Model.Stopped != "" || report.Model.ArmStopped != nil) {
		return 1
	}
	return 0
}

// openDecider reads the route once for the run, as the mail alerts' tick reads it per tick
// (mailAlertHandler): the settings store stays open because a hosted route reads its key per call.
func openDecider(ctx context.Context) (mailalert.Decider, func(), error) {
	store, closeStore, why := settingsListerForCLI(ctx)
	if store == nil {
		return nil, nil, fmt.Errorf("decision route: %s", why)
	}
	route, err := settings.DecideRoute(ctx, store, bootDecideLookup)
	if err != nil {
		closeStore()
		return nil, nil, err
	}
	if route.Off() || route.BaseURL == "" {
		return nil, closeStore, nil
	}
	client := decide.Client{HTTP: &http.Client{Timeout: mailAlertDecideTimeout}}
	return func(ctx context.Context, state string, q decide.Question) (decide.Answer, error) {
		return client.Choose(ctx, route, state, q)
	}, closeStore, nil
}

type mailAlertFlags struct {
	identity, tag, sentence, arm string
	window                       int
	from, to                     time.Time
	model                        bool
}

// parseMailAlertFlags reads --identity, required, and per verb --window, a positive count of
// mails (probe), or --tag and the dates --from and --to, the whole last day included, then
// --model with its optional --sentence of at most mailalert.SentenceRunes characters and --arm,
// memory or documents (measure).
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
		set.BoolVar(&f.model, "model", false, "")
		set.StringVar(&f.sentence, "sentence", "", "")
		set.StringVar(&f.arm, "arm", "", "")
	}
	if err := set.Parse(args); err != nil || set.NArg() > 0 {
		return mailAlertFlags{}, false
	}
	f.identity, f.tag, f.sentence = strings.TrimSpace(f.identity), strings.TrimSpace(f.tag), strings.TrimSpace(f.sentence)
	if f.identity == "" {
		return mailAlertFlags{}, false
	}
	if verb == "probe" {
		return f, f.window > 0
	}
	start, errFrom := time.Parse(time.DateOnly, from)
	end, errTo := time.Parse(time.DateOnly, to)
	if f.tag == "" || errFrom != nil || errTo != nil || end.Before(start) {
		return mailAlertFlags{}, false
	}
	if utf8.RuneCountInString(f.sentence) > mailalert.SentenceRunes || (f.sentence != "" && !f.model) {
		return mailAlertFlags{}, false
	}
	if f.arm != "" && (!f.model || (f.arm != mailalert.ArmMemory && f.arm != mailalert.ArmDocuments)) {
		return mailAlertFlags{}, false
	}
	f.from, f.to = start, end.Add(24*time.Hour-time.Nanosecond)
	return f, true
}

// sessionCaller is a gofermail.Caller on one open session of the named mount.
type sessionCaller struct {
	session *sdkmcp.ClientSession
	server  string
}

// Call answers with the tool's text when that is a JSON object, else with its structured content,
// as the cockpit's CRM routes read an answer (agui crmBody): a server may send either.
func (s sessionCaller) Call(ctx context.Context, tool string, args map[string]any) (string, error) {
	payload, err := callSessionPayload(ctx, s.session, s.server, tool, args)
	if err != nil {
		return "", err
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
	return func(ctx context.Context) (gofermail.Caller, func(), error) {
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
