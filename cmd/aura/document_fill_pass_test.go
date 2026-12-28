package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/decide"
	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/docfill"
	"github.com/chetto1983/aura/internal/identity"
	"github.com/chetto1983/aura/internal/onboarding"
)

// fakePaper is one paper of fakeFiller, with what the last fill wrote on it.
type fakePaper struct {
	key, text       string
	filled, noModel bool
	noChat          bool
	values, guesses []docfields.Value
	fills           int
	held            []string
}

// fakeFiller keeps the state docfields.Store keeps on the rows: a paper is due until it is filled, and
// one that waits for a model is due again when there is one.
type fakeFiller struct {
	papers   []*fakePaper
	types    []docfields.Label
	senders  []docfields.Label
	left     []string
	writeErr error
}

func (f *fakeFiller) FillDue(_ context.Context, _ string, limit int, there docfields.Models) ([]docfields.DocumentText, error) {
	var out []docfields.DocumentText
	for _, p := range slices.Backward(f.papers) {
		if len(out) < limit && (!p.filled || there.Decision && p.noModel || there.Chat && p.noChat) {
			held := slices.Clone(p.held)
			for _, v := range p.values {
				held = append(held, v.Field)
			}
			out = append(out, docfields.DocumentText{SourceKey: p.key, FileName: p.key, Text: p.text, Held: held,
				Filled: p.filled, Waits: docfields.Models{Decision: !p.filled || p.noModel, Chat: !p.filled || p.noChat}})
		}
	}
	return out, nil
}

func (f *fakeFiller) FillTypes(context.Context, string) ([]docfields.Label, []string, error) {
	return f.types, f.left, nil
}

func (f *fakeFiller) Labels(_ context.Context, _ string, kind docfields.Kind) ([]docfields.Label, error) {
	if kind != docfields.KindCounterparty {
		return nil, fmt.Errorf("asked for the %s list", kind)
	}
	return f.senders, nil
}

func (f *fakeFiller) Fill(_ context.Context, _ string, doc docfields.DocumentText, found docfields.Filling) error {
	if f.writeErr != nil {
		return f.writeErr
	}
	i := slices.IndexFunc(f.papers, func(p *fakePaper) bool { return p.key == doc.SourceKey })
	p := f.papers[i]
	p.filled, p.noModel, p.noChat, p.values = true, found.Waits.Decision, found.Waits.Chat, append(p.values, found.Values...)
	if !found.SameGuesses {
		p.guesses = found.Guesses
	}
	p.guesses = slices.DeleteFunc(p.guesses, func(g docfields.Value) bool {
		return slices.ContainsFunc(p.values, func(v docfields.Value) bool { return v.Field == g.Field })
	})
	p.fills++
	return nil
}

func (f *fakeFiller) count(is func(*fakePaper) bool) int {
	n := 0
	for _, p := range f.papers {
		if is(p) {
			n++
		}
	}
	return n
}

func papers(n int) *fakeFiller {
	f := &fakeFiller{}
	for i := range n {
		f.papers = append(f.papers, &fakePaper{key: fmt.Sprintf("chat/segreto-%02d.pdf", i), text: "Fattura riservata\nData: 14/04/2026"})
	}
	return f
}

// fakeDecisions answers every type question "Fattura", and the sender's two with their first option,
// until reply says otherwise, and counts.
type fakeDecisions struct {
	mu    sync.Mutex
	n     int
	reply func(w http.ResponseWriter) bool
	// poison is a text whose paper is always answered with poisonCode, dose how often it was asked.
	poison           string
	poisonCode, dose int
	samples          int
	// unsure leaves every answer a guess.
	unsure bool
}

func (d *fakeDecisions) counts() (requests, dose, samples int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.n, d.dose, d.samples
}

func (d *fakeDecisions) requests() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.n
}

func (d *fakeDecisions) answer(reply func(w http.ResponseWriter) bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.reply = reply
}

func (d *fakeDecisions) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.n++
	var body struct {
		State     string `json:"state"`
		Questions map[string]struct {
			Criteria json.RawMessage `json:"criteria"`
		} `json:"questions"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if body.State == docfill.Sample {
		d.samples++
	}
	if d.reply != nil && d.reply(w) {
		return
	}
	if d.poison != "" && strings.Contains(body.State, d.poison) {
		d.dose++
		status(d.poisonCode)(w)
		return
	}
	answers := map[string]any{}
	for id, q := range body.Questions {
		probabilities := map[string]float64{}
		var criteria map[string]*string
		_ = json.Unmarshal(q.Criteria, &criteria)
		choice := "Fattura"
		if _, offered := criteria[choice]; !offered {
			choice, _, _ = strings.Cut(strings.TrimPrefix(string(q.Criteria), `{"`), `"`)
		}
		for name := range criteria {
			probabilities[name] = 0
		}
		if probabilities[choice] = 0.97; d.unsure {
			probabilities[choice] = 0.3
		}
		answers[id] = map[string]any{"choice": choice, "probabilities": probabilities}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"answers": answers})
}

func status(code int) func(http.ResponseWriter) bool {
	return func(w http.ResponseWriter) bool {
		w.WriteHeader(code)
		_, _ = w.Write([]byte(`{"error":{"message":"Fattura riservata"}}`))
		return true
	}
}

type fillBench struct {
	pass  *documentFillPass
	store *fakeFiller
	model *fakeDecisions
	route decide.Route
	clock time.Time
	// profile is the person's: with no name and no company, nobody's sender is asked.
	profile onboarding.Answers
}

func newFillBench(t *testing.T, store *fakeFiller) *fillBench {
	t.Helper()
	b := &fillBench{store: store, model: &fakeDecisions{}, profile: onboarding.Answers{Lang: "it"}, clock: time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)}
	srv := httptest.NewServer(b.model)
	t.Cleanup(srv.Close)
	b.route = decide.Route{BaseURL: srv.URL}
	b.pass = &documentFillPass{
		identityID: "a", fields: store,
		model: &decisionModel{
			route:  func(context.Context) (decide.Route, error) { return b.route, nil },
			client: decide.Client{HTTP: srv.Client()}, now: func() time.Time { return b.clock },
		},
		chat:    &chatModel{},
		profile: func(context.Context, string) (onboarding.Answers, error) { return b.profile, nil },
	}
	return b
}

// run runs the pass until it finds nothing to do, as the heat does.
func (b *fillBench) run(t *testing.T) {
	t.Helper()
	for range 200 {
		n, err := b.pass.ProcessOnce(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			return
		}
	}
	t.Fatal("the pass never rests")
}

func complete(p *fakePaper) bool {
	return p.filled && !p.noModel && len(p.values) == 2 && len(p.guesses) == 0
}

func byTheTextAlone(p *fakePaper) bool {
	return p.filled && p.noModel && len(p.values) == 1 && p.values[0].ValueKey == "2026-04-14" && len(p.guesses) == 1
}

func TestThePassFillsOnePaperAtATime(t *testing.T) {
	logged := captureLog(t)
	b := newFillBench(t, papers(3))
	if n, err := b.pass.ProcessOnce(t.Context()); n != 1 || err != nil || !complete(b.store.papers[2]) || b.store.papers[1].filled {
		t.Fatalf("one pass: %d, %v, %+v; want the newest paper alone", n, err, b.store.papers[2])
	}
	b.run(t)
	if b.store.count(complete) != 3 || b.model.requests() != 3 {
		t.Fatalf("%d of 3 filled with %d requests", b.store.count(complete), b.model.requests())
	}
	values := b.store.papers[0].values
	date, kind := values[0], values[1]
	if date.Field != docfields.FieldDocumentDate || date.SetBy != docfields.SetByExtractor || date.Evidence != "Data: [14/04/2026]" ||
		kind.Field != docfields.FieldType || kind.ValueKey != "new:Fattura" || kind.SetBy != docfields.SetByClassifier || kind.Evidence != "0.97" {
		t.Fatalf("values = %+v", values)
	}
	if !strings.Contains(logged.String(), "documents filled") || !strings.Contains(logged.String(), "values=2") {
		t.Fatalf("log = %s", logged)
	}
	for _, secret := range []string{"segreto", "Fattura", "riservata", "2026-04-14"} {
		if strings.Contains(logged.String(), secret) {
			t.Fatalf("%q reached the log: %s", secret, logged)
		}
	}
}

func TestTheTypesOfferedAreThePersons(t *testing.T) {
	store := papers(1)
	store.types = []docfields.Label{{ID: "lbl-1", Name: "FATTURA"}, {ID: "lbl-2", Name: "Bolletta"}}
	store.left = []string{"polizza"}
	b := newFillBench(t, store)
	b.model.answer(status(http.StatusBadRequest))
	b.run(t)
	if g := store.papers[0].guesses; len(g) != 1 || g[0].ValueKey != "lbl-1" || g[0].Display != "FATTURA" {
		t.Fatalf("the type named in the text = %+v, want the person's label with its name", g)
	}
}

// Off: the papers are filled by what needs no model and are not due again until there is one.
func TestWithTheModelOffThePapersWaitForIt(t *testing.T) {
	b := newFillBench(t, papers(3))
	on := b.route
	for name, route := range map[string]decide.Route{
		"off":            {},
		"with no key":    {BaseURL: on.BaseURL, Model: "vendor/m", Key: func(context.Context) (string, error) { return "", nil }},
		"key unreadable": {BaseURL: on.BaseURL, Model: "vendor/m", Key: func(context.Context) (string, error) { return "", errors.New("sealed") }},
	} {
		b.route = route
		b.run(t)
		if b.store.count(byTheTextAlone) != 3 || b.model.requests() != 0 {
			t.Fatalf("%s: %d of 3 by the text, %d requests", name, b.store.count(byTheTextAlone), b.model.requests())
		}
	}
	if fills := b.store.papers[0].fills; fills != 1 {
		t.Fatalf("a paper was filled %d times with no model", fills)
	}
	b.route = on
	b.run(t)
	if b.store.count(complete) != 3 || b.model.requests() != 3 {
		t.Fatalf("back on: %d of 3 complete with %d requests", b.store.count(complete), b.model.requests())
	}
}

// Down for an hour and a half with fifty papers waiting: each is filled by the text at once, and the
// service gets one request when each pause ends, for all of them.
func TestAServiceThatIsDownIsAskedAtLongerAndLongerPauses(t *testing.T) {
	for name, reply := range map[string]func(http.ResponseWriter) bool{
		"402": status(http.StatusPaymentRequired), "429": status(http.StatusTooManyRequests), "500": status(http.StatusInternalServerError),
		"no answer": func(http.ResponseWriter) bool { panic(http.ErrAbortHandler) },
	} {
		t.Run(name, func(t *testing.T) {
			logged := captureLog(t)
			b := newFillBench(t, papers(50))
			b.model.answer(reply)
			var asked []int
			for minute := range 4*60 + 1 {
				before := b.model.requests()
				b.run(t)
				if b.model.requests() > before {
					asked = append(asked, minute)
				}
				if b.model.requests()-before > 1 {
					t.Fatalf("minute %d: %d requests", minute, b.model.requests()-before)
				}
				if minute == 0 && b.store.count(byTheTextAlone) != 50 {
					t.Fatalf("%d of 50 filled at once by the text", b.store.count(byTheTextAlone))
				}
				b.clock = b.clock.Add(time.Minute)
			}
			if want := []int{0, 1, 6, 31, 91, 151, 211}; !slices.Equal(asked, want) {
				t.Fatalf("asked at minutes %v, want %v", asked, want)
			}
			if strings.Contains(logged.String(), "riservata") {
				t.Fatalf("the service's answer reached the log: %s", logged)
			}
			b.model.answer(nil)
			before := b.model.requests()
			b.clock = b.clock.Add(time.Hour)
			b.run(t)
			// One more than the papers: the sample that found the service back.
			if b.store.count(complete) != 50 || b.model.requests()-before != 51 {
				t.Fatalf("back: %d of 50 complete with %d requests", b.store.count(complete), b.model.requests()-before)
			}
		})
	}
}

// other is a second identity asking the same model.
func (b *fillBench) other(store *fakeFiller) *documentFillPass {
	return &documentFillPass{identityID: "b", fields: store, model: b.pass.model, chat: &chatModel{}, profile: b.pass.profile}
}

// sweep runs both passes until neither has work, then lets a minute go by, n times.
func (b *fillBench) sweep(t *testing.T, minutes int, passes ...*documentFillPass) {
	t.Helper()
	for range minutes {
		for worked := true; worked; {
			worked = false
			for _, pass := range passes {
				n, err := pass.ProcessOnce(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				worked = worked || n > 0
			}
		}
		b.clock = b.clock.Add(time.Minute)
	}
}

// OpenRouter answers 403 for a flagged text and 502 for a model's invalid answer, and a dense paper may
// time out every time. One such paper, the newest and so the first asked, stops nobody else's.
func TestOnePaperTheServiceAlwaysFailsOnStopsNobody(t *testing.T) {
	for _, code := range []int{http.StatusForbidden, http.StatusInternalServerError, http.StatusBadGateway} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			b := newFillBench(t, papers(4))
			b.model.poison, b.model.poisonCode = "veleno", code
			bad, theirs := b.store.papers[3], papers(4)
			bad.text = "veleno\n" + bad.text
			b.sweep(t, 3, b.pass, b.other(theirs))
			if b.store.count(complete) != 3 || theirs.count(complete) != 4 {
				t.Fatalf("%d of 3 and %d of 4 of the others complete", b.store.count(complete), theirs.count(complete))
			}
			if !bad.filled || bad.noModel || len(bad.values) != 1 || len(bad.guesses) != 1 {
				t.Fatalf("the bad paper = %+v, want it settled by its text", bad)
			}
			b.sweep(t, 24*60, b.pass)
			if n, dose, samples := b.model.counts(); n != 10 || dose != 2 || samples != 1 {
				t.Fatalf("%d requests, the bad paper asked %d times, %d samples; want 10, 2 and 1", n, dose, samples)
			}
		})
	}
}

// With no other paper to compare it with, the sample says that the service works.
func TestAPaperTheServiceFailsOnAloneIsAskedTwice(t *testing.T) {
	b := newFillBench(t, papers(1))
	b.model.poison, b.model.poisonCode = "riservata", http.StatusForbidden
	b.sweep(t, 24*60, b.pass)
	if n, dose, _ := b.model.counts(); n != 3 || dose != 2 || b.store.papers[0].noModel {
		t.Fatalf("%d requests, asked %d times, %+v", n, dose, b.store.papers[0])
	}
}

// Credits, the key and the rate are never one paper's fault: it stays due, at longer and longer pauses.
func TestAPaperIsNotBlamedForTheAccount(t *testing.T) {
	for _, code := range []int{http.StatusUnauthorized, http.StatusPaymentRequired, http.StatusTooManyRequests} {
		b := newFillBench(t, papers(1))
		b.model.poison, b.model.poisonCode = "riservata", code
		b.sweep(t, 4*60, b.pass)
		if _, dose, _ := b.model.counts(); dose != 7 || !b.store.papers[0].noModel {
			t.Fatalf("%d: asked %d times in four hours, %+v; want 7 and still due", code, dose, b.store.papers[0])
		}
		b.model.poison = ""
		b.clock = b.clock.Add(time.Hour)
		b.sweep(t, 1, b.pass)
		if b.store.count(complete) != 1 {
			t.Fatalf("%d: the account in order again: %+v", code, b.store.papers[0])
		}
	}
}

func TestAPaperWithItsFieldsHeldAsksNothing(t *testing.T) {
	store := papers(1)
	store.papers[0].held = []string{docfields.FieldType, docfields.FieldDocumentDate}
	b := newFillBench(t, store)
	b.run(t)
	if p := store.papers[0]; b.model.requests() != 0 || !p.filled || p.noModel || len(p.values)+len(p.guesses) != 0 {
		t.Fatalf("%d requests, %+v", b.model.requests(), p)
	}
}

// The pause is of the service that failed: another one chosen in Servizi, or the same turned off and
// on, is asked at once.
func TestAChangedRouteEndsThePause(t *testing.T) {
	b := newFillBench(t, papers(1))
	b.model.answer(status(http.StatusInternalServerError))
	b.run(t)
	b.model.answer(nil)
	b.run(t)
	if b.model.requests() != 1 {
		t.Fatalf("%d requests during the pause", b.model.requests())
	}
	on := b.route
	b.route = decide.Route{}
	b.run(t)
	b.route = on
	b.run(t)
	if b.store.count(complete) != 1 || b.model.requests() != 2 {
		t.Fatalf("turned off and on: %+v with %d requests", b.store.papers[0], b.model.requests())
	}

	b = newFillBench(t, papers(1))
	b.model.answer(status(http.StatusInternalServerError))
	b.run(t)
	b.model.answer(nil)
	b.route = decide.Route{BaseURL: b.route.BaseURL + "/api/v1", Model: "vendor/m", Key: func(context.Context) (string, error) { return "k", nil }}
	b.run(t)
	if b.store.count(complete) != 1 {
		t.Fatalf("another model: %+v", b.store.papers[0])
	}
}

// A paper the model refuses, or answers with nothing usable, gets the same answer again: it is settled
// by its text, asked for once, and the next one is asked.
func TestAPaperTheModelRefusesIsSettledAtOnce(t *testing.T) {
	malformed := func(w http.ResponseWriter) bool {
		_, _ = w.Write([]byte(`{"answers":{"00":{"choice":"Fattura","probabilities":{"Fattura":"NaN"}}}}`))
		return true
	}
	for name, refuse := range map[string]func(http.ResponseWriter) bool{
		"400": status(http.StatusBadRequest), "413": status(http.StatusRequestEntityTooLarge), "malformed": malformed,
	} {
		t.Run(name, func(t *testing.T) {
			b := newFillBench(t, papers(3))
			b.model.answer(func(w http.ResponseWriter) bool { return b.model.n == 2 && refuse(w) })
			b.run(t)
			b.clock = b.clock.Add(24 * time.Hour)
			b.run(t)
			refused := b.store.papers[1]
			if b.store.count(complete) != 2 || b.model.requests() != 3 || refused.noModel || len(refused.values) != 1 || len(refused.guesses) != 1 {
				t.Fatalf("%d complete, %d requests, the refused one %+v", b.store.count(complete), b.model.requests(), refused)
			}
		})
	}
}

// A store that refuses the write leaves the paper due: the model is not asked about it every time.
func TestAFailingWriteDoesNotAskTheModelEveryTime(t *testing.T) {
	b := newFillBench(t, papers(1))
	b.store.writeErr = errors.New("arcadedb is read-only")
	failures := 0
	for range 60 {
		if n, err := b.pass.ProcessOnce(t.Context()); err != nil {
			failures++
			if n != 0 {
				t.Fatalf("a failed write counts as %d papers done", n)
			}
		}
		b.clock = b.clock.Add(time.Minute)
	}
	if failures != 4 || b.model.requests() != 4 {
		t.Fatalf("an hour of failing writes: %d failures, %d requests; want 4 at minutes 0, 1, 6 and 31", failures, b.model.requests())
	}
	b.store.writeErr = nil
	b.clock = b.clock.Add(time.Hour)
	b.run(t)
	if b.store.count(complete) != 1 {
		t.Fatalf("written again: %+v", b.store.papers[0])
	}
}

func TestAStoppedDaemonLeavesThePaperDueAndDoesNotPauseTheModel(t *testing.T) {
	b := newFillBench(t, papers(1))
	ctx, stop := context.WithCancel(t.Context())
	b.model.answer(func(http.ResponseWriter) bool { stop(); time.Sleep(50 * time.Millisecond); return false })
	if n, err := b.pass.ProcessOnce(ctx); n != 0 || !errors.Is(err, context.Canceled) || b.store.papers[0].filled {
		t.Fatalf("stopped: %d, %v, %+v", n, err, b.store.papers[0])
	}
	b.model.answer(nil)
	b.run(t)
	if b.store.count(complete) != 1 {
		t.Fatalf("after it: %+v", b.store.papers[0])
	}
}

func TestAnUnreadableRouteOrProfileIsAnError(t *testing.T) {
	down := errors.New("postgres is down")
	b := newFillBench(t, papers(1))
	b.pass.profile = func(context.Context, string) (onboarding.Answers, error) { return onboarding.Answers{}, down }
	if n, err := b.pass.ProcessOnce(t.Context()); n != 0 || !errors.Is(err, down) || b.model.requests() != 0 {
		t.Fatalf("profile: %d, %v", n, err)
	}
	b.pass.model.route = func(context.Context) (decide.Route, error) { return decide.Route{}, down }
	if n, err := b.pass.ProcessOnce(t.Context()); n != 0 || !errors.Is(err, down) || b.store.papers[0].filled {
		t.Fatalf("route: %d, %v", n, err)
	}
}

// The rules pass wakes the fill pass for the identity whose papers it read: nothing else reads the
// library between sweeps.
func TestTheRulesPassWakesTheFillPass(t *testing.T) {
	heat := newIdentityHeat(0)
	heat.swept([]identity.Identity{{ID: "a"}, {ID: "b"}})
	for _, tc := range []struct {
		result docfields.PassResult
		want   int
	}{{docfields.PassResult{Completing: true}, 0}, {docfields.PassResult{Documents: 2}, 1}} {
		pass := documentFieldsPass{identityID: "b", fields: &fixedPass{result: tc.result}, fill: heat}
		if _, err := pass.ProcessOnce(t.Context()); err != nil {
			t.Fatal(err)
		}
		if warm, sweep := heat.due(); sweep || len(warm) != tc.want {
			t.Fatalf("%+v: warm %v, sweep %v", tc.result, warm, sweep)
		}
	}
	if warm, _ := heat.due(); len(warm) != 0 {
		t.Fatalf("still warm with nothing more to fill: %v", warm)
	}
}

type blockedProcessor struct{ started chan struct{} }

func (b blockedProcessor) ProcessOnce(ctx context.Context) (int, error) {
	close(b.started)
	<-ctx.Done()
	return 0, ctx.Err()
}

// A question to the model can take a minute: a stopping daemon does not wait for it.
func TestStoppingTheFillWorkerInterruptsItsRequest(t *testing.T) {
	processor := blockedProcessor{started: make(chan struct{})}
	worker := newRuntimeIngestionWorker("document fill pass", processor, time.Hour)
	worker.interruptible = true
	worker.Start(t.Context())
	<-processor.started
	stopped := make(chan struct{})
	go func() { worker.Stop(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("Stop waited for the request")
	}
}
