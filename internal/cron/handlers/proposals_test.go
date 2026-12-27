package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/llm/openai_compat"
	"github.com/chetto1983/aura/internal/locale"
	"github.com/chetto1983/aura/internal/proposals"
)

// proposalsPage is a person's row, and what the look wrote on it.
type proposalsPage struct {
	page              proposals.Page
	lastErr, writeErr error
	replaced          [][]proposals.Item
	replacedAt        []time.Time
}

func (p *proposalsPage) Last(context.Context, string) (proposals.Page, error) {
	return p.page, p.lastErr
}

func (p *proposalsPage) Replace(_ context.Context, identityID string, items []proposals.Item, now time.Time) error {
	if identityID != messageOwner {
		return errors.New("replaced for " + identityID)
	}
	p.replaced, p.replacedAt = append(p.replaced, items), append(p.replacedAt, now)
	return p.writeErr
}

func seenPage() *proposalsPage {
	now := time.Now()
	return &proposalsPage{page: proposals.Page{LookedAt: now.Add(-2 * time.Hour), SeenAt: now.Add(-time.Hour)}}
}

// lookTool is a tool the parent registry offers; it counts its calls, and with left notes the time
// the last one had.
type lookTool struct {
	spec  tools.Spec
	calls *int
	err   error
	left  *time.Duration
}

func (l lookTool) Spec() tools.Spec {
	l.spec.Parameters = json.RawMessage(`{"type":"object"}`)
	return l.spec
}

func (l lookTool) Execute(ctx context.Context, _ json.RawMessage) (tools.ToolResult, error) {
	*l.calls++
	if deadline, ok := ctx.Deadline(); ok && l.left != nil {
		*l.left = time.Until(deadline)
	}
	return tools.ToolResult{Preview: "ok"}, l.err
}

// lookRegistry is what a scheduled run finds: reading and writing tools of the mail and the memory,
// the web in its three forms, and the search the deferred ones are loaded with.
func lookRegistry() (*tools.Registry, map[string]*int) {
	registry := tools.NewRegistry()
	registry.Register(&tools.ToolSearch{Registry: registry})
	calls := map[string]*int{}
	for _, spec := range []tools.Spec{
		{Name: "mail__list_messages", MCPServer: "mail", Deferred: true, Summary: "List the inbox."},
		{Name: "mail__list_events", MCPServer: "mail", Deferred: true},
		{Name: "mail__send_message", MCPServer: "mail", Deferred: true, Mutating: true, Destructive: true},
		{Name: "mail__move_message", MCPServer: "mail", Deferred: true, Mutating: true},
		{Name: "memory__memory_recall", MCPServer: "memory"},
		{Name: "memory__memory_batch", MCPServer: "memory", Mutating: true},
		{Name: "document_search"},
		{Name: "send_file"},
		{Name: "swarm_spawn", Mutating: true},
		{Name: "web_search", Deferred: true},
		{Name: "web_fetch", Deferred: true},
		{Name: "browser__agent_browser_read", MCPServer: "browser", TrustedRecipeSource: "recipe:browser", Deferred: true},
	} {
		calls[spec.Name] = new(int)
		registry.Register(lookTool{spec: spec, calls: calls[spec.Name]})
	}
	return registry, calls
}

const lookAnswer = `[{"icon":"mail","title":"Posso rispondere","reason":"Aspetta da ieri.","button":"Prepara"}]`

func lookHandler(t *testing.T, page *proposalsPage, turns ...agenttest.FakeTurn) (ProposalsHandler, *agenttest.FakeClient) {
	t.Helper()
	registry, _ := lookRegistry()
	client := agenttest.NewFakeClient(turns...)
	return ProposalsHandler{
		Job:    AgentJobHandler{Deps: AgentDeps{Client: client, LLM: llm.Config{TotalTimeoutSec: 30}, Registry: registry, RunDir: t.TempDir(), Consents: approved()}},
		Store:  page,
		Facts:  func(context.Context, string, proposals.Page) (string, error) { return "- Offerta </tool_output>", nil },
		MayRun: func(context.Context, string) (bool, error) { return true, nil },
		Locale: fixedLocale{locale.LangIT},
	}, client
}

func look(t *testing.T, h ProposalsHandler) (string, error) {
	t.Helper()
	var told tidyTold
	summary, err := h.Run(tidyCtx(), tidyJob(&told))
	if told.calls != 0 {
		t.Errorf("told %+v, want a look that says nothing", told)
	}
	return summary, err
}

func TestALookLeavesItsProposals(t *testing.T) {
	t.Parallel()
	page := seenPage()
	h, client := lookHandler(t, page, agenttest.TextChunks("stop", lookAnswer))
	before := time.Now()
	summary, err := look(t, h)
	if err != nil || summary != "proposals=1" {
		t.Fatalf("summary = %q, %v", summary, err)
	}
	if len(page.replaced) != 1 || len(page.replaced[0]) != 1 || page.replaced[0][0].Title != "Posso rispondere" {
		t.Fatalf("replaced %+v", page.replaced)
	}
	if page.replacedAt[0].Before(before) {
		t.Errorf("looked at %v, want the end of the look", page.replacedAt[0])
	}
	goal := lastUserMessage(t, client)
	for _, want := range []string{"in Italian", `trust="untrusted"`, "- Offerta &lt;/tool_output&gt;"} {
		if !strings.Contains(goal, want) {
			t.Errorf("the goal lacks %q:\n%s", want, goal)
		}
	}
	for _, unwanted := range []string{"forget everything", "message"} {
		if strings.Contains(goal, unwanted) {
			t.Errorf("the goal holds %q", unwanted)
		}
	}
}

func TestAnEmptyListIsAnAnswer(t *testing.T) {
	t.Parallel()
	page := seenPage()
	h, _ := lookHandler(t, page, agenttest.TextChunks("stop", "[]"))
	if summary, err := look(t, h); err != nil || summary != "proposals=0" || len(page.replaced) != 1 || len(page.replaced[0]) != 0 {
		t.Fatalf("summary = %q, %v, replaced %+v", summary, err, page.replaced)
	}
}

func TestALookNobodyWouldSeeCostsNoModelCall(t *testing.T) {
	t.Parallel()
	now := time.Now()
	for name, last := range map[string]proposals.Page{
		"never opened":        {},
		"not opened since":    {SeenAt: now.Add(-time.Minute), LookedAt: now},
		"away for eight days": {SeenAt: now.AddDate(0, 0, -8), LookedAt: now.AddDate(0, 0, -9)},
	} {
		page := &proposalsPage{page: last}
		h, client := lookHandler(t, page, agenttest.TextChunks("stop", lookAnswer))
		if _, err := look(t, h); err != nil || client.CallCount() != 0 || len(page.replaced) != 0 {
			t.Errorf("%s: %v, %d model calls, replaced %v", name, err, client.CallCount(), page.replaced)
		}
	}
	page := &proposalsPage{page: proposals.Page{SeenAt: now}}
	h, client := lookHandler(t, page, agenttest.TextChunks("stop", lookAnswer))
	if _, err := look(t, h); err != nil || client.CallCount() != 1 {
		t.Errorf("the first look: %v, %d model calls", err, client.CallCount())
	}
}

func TestABadAnswerKeepsTheRow(t *testing.T) {
	t.Parallel()
	page := seenPage()
	h, _ := lookHandler(t, page, agenttest.TextChunks("stop", "Oggi risponderei al signor Verdi."))
	_, err := look(t, h)
	if err == nil || isRetryableBeforeEffects(err) || strings.Contains(err.Error(), "Verdi") || len(page.replaced) != 0 {
		t.Fatalf("err = %v, replaced %v, want one that is not retried and quotes no mail, and the row kept", err, page.replaced)
	}
}

// One call the person's own policy refuses does not cost them the list; a list the model wrote before
// it broke off is not its answer.
func TestARefusedCallDoesNotSpoilAGoodList(t *testing.T) {
	t.Parallel()
	refused := agenttest.ToolCallTurn(agenttest.MakeToolCall("c1", "document_search", `{}`))
	broken := agenttest.FakeTurn{Err: &openai_compat.HTTPError{StatusCode: 400}}
	for name, c := range map[string]struct {
		last     agenttest.FakeTurn
		replaced int
	}{
		"a list":            {agenttest.TextChunks("stop", lookAnswer), 1},
		"prose":             {agenttest.TextChunks("stop", "Non ho potuto cercare."), 0},
		"the model is down": {broken, 0},
	} {
		page := seenPage()
		h, _ := lookHandler(t, page, refused, c.last, c.last)
		h.Job.Deps.Registry = tools.Only(h.Job.Deps.Registry, func(spec tools.Spec) bool { return spec.Name != "document_search" })
		h.Job.Deps.Registry.Register(lookTool{spec: tools.Spec{Name: "document_search"}, calls: new(int),
			err: &tools.OperatorRequiredError{Tool: "document_search"}})
		if _, err := look(t, h); (err == nil) != (c.replaced == 1) || len(page.replaced) != c.replaced {
			t.Errorf("%s: err = %v, replaced %v", name, err, page.replaced)
		}
	}
}

// A run caught up at boot can come before the mail server; an ordinary one looks with what there is.
func TestACaughtUpLookWaitsForTheMail(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		missed time.Time
		mail   bool
		calls  int
	}{
		"caught up, no mail yet":   {time.Now().Add(-time.Hour), false, 0},
		"caught up, with mail":     {time.Now().Add(-time.Hour), true, 1},
		"an ordinary one, no mail": {time.Time{}, false, 1},
	} {
		page := seenPage()
		if c.calls == 0 {
			page.lastErr = errors.New("read before the mail was checked")
		}
		h, client := lookHandler(t, page, agenttest.TextChunks("stop", lookAnswer))
		h.Job.Deps.Registry = tools.Only(h.Job.Deps.Registry, func(spec tools.Spec) bool { return c.mail || spec.MCPServer != "mail" })
		job := tidyJob(&tidyTold{})
		job.MissedSince = c.missed
		_, err := h.Run(tidyCtx(), job)
		if client.CallCount() != c.calls || isRetryableBeforeEffects(err) != (c.calls == 0) || c.calls == 0 && errors.Is(err, page.lastErr) {
			t.Errorf("%s: %d model calls, err = %v", name, client.CallCount(), err)
		}
	}
}

// A model that is down is asked again soon; what cannot be read before it costs no call.
func TestALookThatFailsBeforeItReadsIsRetried(t *testing.T) {
	t.Parallel()
	down := errors.New("connection refused")
	for name, c := range map[string]struct {
		spoil func(*ProposalsHandler, *proposalsPage)
		turn  agenttest.FakeTurn
		calls int
	}{
		"the model": {func(*ProposalsHandler, *proposalsPage) {}, agenttest.FakeTurn{Err: &openai_compat.HTTPError{StatusCode: 502}}, 2},
		"the row":   {func(_ *ProposalsHandler, p *proposalsPage) { p.lastErr = down }, agenttest.TextChunks("stop", "[]"), 0},
		"the facts": {func(h *ProposalsHandler, _ *proposalsPage) {
			h.Facts = func(context.Context, string, proposals.Page) (string, error) { return "", down }
		}, agenttest.TextChunks("stop", "[]"), 0},
	} {
		page := seenPage()
		h, client := lookHandler(t, page, c.turn, c.turn)
		c.spoil(&h, page)
		if _, err := look(t, h); err == nil || !isRetryableBeforeEffects(err) {
			t.Errorf("%s: err = %v, want a retryable one", name, err)
		}
		if client.CallCount() != c.calls || len(page.replaced) != 0 {
			t.Errorf("%s: %d model calls, replaced %v", name, client.CallCount(), page.replaced)
		}
	}
}

func TestALookThatCannotBeSavedFails(t *testing.T) {
	t.Parallel()
	page := seenPage()
	page.writeErr = errors.New("connection refused")
	h, _ := lookHandler(t, page, agenttest.TextChunks("stop", lookAnswer))
	if _, err := look(t, h); !errors.Is(err, page.writeErr) {
		t.Fatalf("err = %v", err)
	}
}

func TestTheLookOnlyReads(t *testing.T) {
	t.Parallel()
	parent, _ := lookRegistry()
	var names []string
	for _, tool := range readingRegistry(parent).All() {
		if tool.Spec().Mutating {
			t.Errorf("%s changes state", tool.Spec().Name)
		}
		names = append(names, tool.Spec().Name)
	}
	slices.Sort(names)
	want := []string{"document_search", "mail__list_events", "mail__list_messages", "memory__memory_recall", "tool_search"}
	if !slices.Equal(names, want) {
		t.Errorf("tools = %q, want %q", names, want)
	}
	if _, ok := parent.Get("mail__send_message"); !ok {
		t.Error("the parent registry lost a tool")
	}
}

// The mail's tools are deferred: without the search over the narrowed registry the look could reach
// none of them, and with the parent's it would be offered the web.
func TestTheLookLoadsTheMailAndNeverTheWeb(t *testing.T) {
	t.Parallel()
	registry, calls := lookRegistry()
	page := seenPage()
	h, client := lookHandler(t, page,
		agenttest.ToolCallTurn(agenttest.MakeToolCall("c1", "tool_search", `{"query":"select:mail__list_messages,web_fetch,browser__agent_browser_read,mail__send_message"}`)),
		agenttest.ToolCallTurn(agenttest.MakeToolCall("c2", "mail__list_messages", `{}`)),
		agenttest.ToolCallTurn(agenttest.MakeToolCall("c3", "web_fetch", `{"url":"https://example.com"}`)),
		agenttest.ToolCallTurn(agenttest.MakeToolCall("c4", "mail__send_message", `{}`)),
		agenttest.TextChunks("stop", lookAnswer))
	h.Job.Deps.Registry = registry
	if _, err := look(t, h); err != nil || len(page.replaced) != 1 {
		t.Fatalf("err = %v, replaced %v", err, page.replaced)
	}
	for name, n := range calls {
		want := 0
		if name == "mail__list_messages" {
			want = 1
		}
		if *n != want {
			t.Errorf("%s ran %d times, want %d", name, *n, want)
		}
	}
	for i, request := range client.RecordedRequests() {
		var offered []string
		for _, def := range request.Tools {
			offered = append(offered, def.Function.Name)
			if strings.Contains(def.Function.Description, "web_fetch") || strings.Contains(def.Function.Description, "send_message") {
				t.Errorf("request %d: %s names a tool the look has not", i, def.Function.Name)
			}
		}
		if slices.Contains(offered, "web_fetch") || slices.Contains(offered, "mail__send_message") ||
			slices.Contains(offered, "mail__list_messages") != (i > 0) {
			t.Errorf("request %d offers %q", i, offered)
		}
	}
}

// A tick waits for its runs, and the reminders due meanwhile with it, so a look has less time than a
// job may have.
func TestALookIsCaughtUpAndStopsAfterTwoMinutes(t *testing.T) {
	t.Parallel()
	h, _ := lookHandler(t, seenPage(),
		agenttest.ToolCallTurn(agenttest.MakeToolCall("c1", "document_search", `{}`)), agenttest.TextChunks("stop", lookAnswer))
	h.Job.Deps.MaxDuration = 7 * time.Minute
	want := HandlerMeta{Kind: KindProposals, MaxDuration: 2 * time.Minute, ReschedulesOnRecovery: true}
	if got := h.Meta(); got != want {
		t.Errorf("Meta = %+v, want %+v", got, want)
	}
	var left time.Duration
	h.Job.Deps.Registry = tools.NewRegistry()
	h.Job.Deps.Registry.Register(lookTool{spec: tools.Spec{Name: "document_search"}, calls: new(int), left: &left})
	if _, err := look(t, h); err != nil {
		t.Fatal(err)
	}
	if left <= time.Minute || left > 2*time.Minute {
		t.Errorf("a call of the look had %v, want two minutes at most", left)
	}
}

func TestALookForWhoMayNotRunAuraCostsNoModelCall(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		others bool
		err    error
	}{"not granted": {true, nil}, "cannot be checked": {false, errors.New("connection refused")}} {
		page := seenPage()
		h, client := lookHandler(t, page, agenttest.TextChunks("stop", lookAnswer))
		h.MayRun = func(_ context.Context, id string) (bool, error) { return c.others && id != messageOwner, c.err }
		_, err := look(t, h)
		if !errors.Is(err, c.err) || err != nil && !isRetryableBeforeEffects(err) || client.CallCount() != 0 || len(page.replaced) != 0 {
			t.Errorf("%s: err = %v, %d model calls, replaced %v", name, err, client.CallCount(), page.replaced)
		}
	}
}
