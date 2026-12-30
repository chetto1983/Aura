package main

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/decide"
	"github.com/chetto1983/aura/internal/docfill"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/llm/openai_compat"
	"github.com/chetto1983/aura/internal/runner"
)

// modelTimeout bounds one request to either model. On four threads of a laptop the fields of a paper take
// about 20 s in one request, and ten tags about 67 s: 4.8 s for the type, 9.0 for the sender, 5.4 for the
// date and 6.7 for each tag (spikes/documents-fill/FINDINGS.md, "Time and calls"). One worker reads
// everybody's papers, so a slow model holds the others back no longer than that for each request.
const modelTimeout = 2 * time.Minute

// chatTokens bounds an answer of three short values, and the thoughts of a model that cannot be kept from
// thinking or does not say that it does: the spike's longest answer took 865 with them.
const chatTokens = 2448

// fillPauses are the waits after each failure in a row; the last one repeats.
var fillPauses = []time.Duration{time.Minute, 5 * time.Minute, 25 * time.Minute, time.Hour}

// pause holds back what keeps failing. It lives in memory: a restart begins again from the first wait.
type pause struct {
	failures int
	until    time.Time
}

func (p *pause) failed(now time.Time) {
	p.until = now.Add(fillPauses[min(p.failures, len(fillPauses)-1)])
	p.failures++
}

// modelService holds back a model that fails. The pass's single worker is its only user.
//
// A failure can be the service's or one paper's: OpenRouter answers 403 for a flagged text too, and
// a dense paper may time out every time. So a paused service is tried again with docfill.Sample,
// which is nobody's paper: while the sample fails the service is down, and a paper that fails again
// once the sample was answered is at fault itself.
type modelService struct {
	now func() time.Time

	name  string
	pause pause
	down  bool
	// failed are the papers that failed once, each with the time its second try may come.
	failed map[string]time.Time
}

// use names the service asked now. Another one than before is not held back by its failures.
func (s *modelService) use(name string) {
	if name != s.name {
		s.name, s.pause, s.down, s.failed = name, pause{}, false, map[string]time.Time{}
	}
}

func (s *modelService) paused() bool { return s.now().Before(s.pause.until) }

// answers reports whether papers can be asked about: a service that failed is tried first.
func (s *modelService) answers(ctx context.Context, try func(context.Context) error) (bool, error) {
	if !s.down {
		return true, nil
	}
	err := try(ctx)
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if err != nil && !paperRefused(err) {
		s.pause.failed(s.now())
		return false, nil
	}
	// The count of failures stays until a paper is answered.
	s.down = false
	return true, nil
}

// heard keeps what came of asking about a paper, and reports whether that was the last time: it was
// answered, or refused, or failed for a second time with the service working in between. That second
// failure leaves the count as it is: a service that loses every paper is tried less and less.
func (s *modelService) heard(paper string, err error) (settled bool) {
	_, again := s.failed[paper]
	switch {
	case err == nil || paperRefused(err):
		s.pause = pause{}
	case !again || ofTheAccount(err):
		s.failed[paper], s.down = time.Time{}, true
		s.pause.failed(s.now())
		return false
	}
	delete(s.failed, paper)
	return true
}

// heardTags is heard for a paper's tags when its fields have just been answered: the service works, so its
// count starts there, and the paper has two tries of its own, the second no sooner than the first pause:
// an outage of a minute would otherwise take the tags of every paper read in it. The key, the credits and
// the rate are still the service's.
func (s *modelService) heardTags(paper string, err error) (settled bool) {
	if paperRefused(err) || ofTheAccount(err) {
		return s.heard(paper, err)
	}
	s.pause = pause{}
	s.failed[paper] = s.now().Add(fillPauses[0])
	return false
}

// held reports whether a paper's second try has still to wait.
func (s *modelService) held(paper string) bool { return s.now().Before(s.failed[paper]) }

// forget lets go of an identity's papers that failed once. It is for when none of them is due: they
// were confirmed, removed or indexed again before their second try.
func (s *modelService) forget(identityID string) {
	maps.DeleteFunc(s.failed, func(paper string, _ time.Time) bool { return strings.HasPrefix(paper, paperKey(identityID)) })
}

// paperKey names a version of a paper, or the beginning of all of an identity's.
func paperKey(identityID string, paper ...string) string {
	return identityID + "\x00" + strings.Join(paper, "\x00")
}

// paperRefused is a failure of one paper, which the same request gets again. No status of a chat model
// is one by itself: a 400 can be the route's or the account's as well, and the sample tells.
func paperRefused(err error) bool { return decide.RequestRefused(err) || errors.Is(err, llm.ErrCut) }

// ofTheAccount is a failure no paper can cause: the key, the credits or the rate.
func ofTheAccount(err error) bool {
	status := decide.ErrorStatus(err)
	if httpErr, ok := errors.AsType[*openai_compat.HTTPError](err); ok {
		status = httpErr.StatusCode
	}
	switch status {
	case http.StatusUnauthorized, http.StatusPaymentRequired, http.StatusTooManyRequests:
		return true
	}
	return false
}

// fillErrorClass names a model's failure for the log, "" when there is none. A chat provider's message
// can quote the paper: nothing of it is kept.
func fillErrorClass(err error) string {
	if errors.Is(err, llm.ErrCut) {
		return "cut"
	}
	if httpErr, ok := errors.AsType[*openai_compat.HTTPError](err); ok {
		return httpErr.ErrorClass()
	}
	return decide.ErrorClass(err)
}

// decisionModel is the installation's decision model as the fill pass asks it: one for every
// identity, so one failure pauses it for all.
type decisionModel struct {
	modelService
	route  func(context.Context) (decide.Route, error)
	client decide.Client
}

// asker is the model to ask now, nil when it is off, has no key (decide.ErrNoCredential) or is down.
// waiting says that it is down: the papers wait for it. The route is read each time, so a change in
// Servizi counts at once.
func (m *decisionModel) asker(ctx context.Context) (asker *routedAsker, waiting bool, err error) {
	route, err := m.route(ctx)
	if err != nil {
		return nil, false, err
	}
	m.use(route.BaseURL + " " + route.Model)
	if route.Off() {
		return nil, false, nil
	}
	if m.paused() {
		return nil, true, nil
	}
	if route.Hosted() {
		if key, err := route.Key(ctx); err != nil || key == "" {
			return nil, false, decide.ErrNoCredential
		}
	}
	asker = &routedAsker{client: m.client, route: route}
	up, err := m.answers(ctx, func(ctx context.Context) error { return docfill.TryService(ctx, asker) })
	if err != nil || !up {
		return nil, true, err
	}
	asker.asked = false
	return asker, false, nil
}

// routedAsker puts one paper's questions to a route. asked says that there were any.
type routedAsker struct {
	client decide.Client
	route  decide.Route
	asked  bool
}

func (a *routedAsker) Ask(ctx context.Context, state string, qs []decide.Question) ([]decide.Answer, error) {
	a.asked = true
	ctx, cancel := context.WithTimeout(ctx, modelTimeout)
	defer cancel()
	return a.client.Ask(ctx, a.route, state, qs)
}

// chatModel is one person's chat model as the fill pass asks it. Each identity has its own: the key and
// its limit are theirs, and one person's spent credit holds back nobody else.
type chatModel struct {
	modelService
	// snapshot resolves the client a person's own turns use, so its cost is theirs in the same way. It
	// is nil when the installation has no such resolver.
	snapshot func(ctx context.Context, identityID string) (llm.RuntimeSnapshot, error)
}

// writer is the model to ask now, nil when the person has none or it is down. An error is a model that
// could not be read; it holds back nothing else.
func (m *chatModel) writer(ctx context.Context, identityID string) (docfill.Writer, error) {
	if m.snapshot == nil {
		return nil, nil
	}
	route, err := m.snapshot(ctx, identityID)
	if errors.Is(err, runner.ErrNoIdentityLLMKey) || err == nil && route.Client == nil {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	m.use(route.Config.Provider + " " + route.Config.BaseURL + " " + route.Config.Model)
	if m.paused() {
		return nil, nil
	}
	writer := chatWriter{route}
	if up, err := m.answers(ctx, func(ctx context.Context) error { return docfill.TryChat(ctx, writer) }); err != nil || !up {
		return nil, err
	}
	return writer, nil
}

// chatWriter makes one call to a chat model: no conversation, no memory, no tool.
type chatWriter struct{ route llm.RuntimeSnapshot }

func (w chatWriter) Write(ctx context.Context, system, prompt string) (string, error) {
	cfg := w.route.Config
	ctx, cancel := context.WithTimeout(ctx, min(cfg.CallTimeout(), modelTimeout))
	defer cancel()
	text, _, err := llm.Collect(ctx, w.route.Client, llm.Request{
		Model: cfg.Model,
		Messages: []llm.Message{
			{Role: llm.RoleSystem, Content: system},
			{Role: llm.RoleUser, Content: prompt},
		},
		MaxTokens:  chatTokens,
		Reasoning:  llm.ReasoningConfig{Effort: cfg.ClampReasoningEffort(llm.ReasoningEffortNone)},
		ToolChoice: "none",
	})
	return text, err
}
