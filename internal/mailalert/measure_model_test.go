package mailalert

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	openai "github.com/openai/openai-go/v3"

	"github.com/chetto1983/aura/internal/decide"
)

// modelWorld is n inbox mails on one account, the even ones tagged; read_message gives each a
// subject ending in its mark, which the fake decider reads.
func modelWorld(now time.Time, n int) *fakeGofer {
	g := twoAccounts()
	g.sent = []map[string]any{}
	g.inbox["a2"] = []map[string]any{}
	g.read = map[string]map[string]any{}
	for i := range n {
		id, mark := strconv.Itoa(i), "no"
		var tags []string
		if i%2 == 0 {
			mark, tags = "yes", []string{"avviso"}
		}
		from := "p" + id + "@x.it"
		g.inbox["a1"] = append(g.inbox["a1"], row(id, "a1", from, now.Add(-time.Duration(i+1)*time.Minute), tags...))
		g.read[id] = map[string]any{
			"id": id, "from": map[string]any{"name": "P " + id, "email": from}, "subject": "subject-" + id + " " + mark,
			"body": "line one\n\nline two " + strings.Repeat("x", 700) + cutMark, "truncated": true,
		}
	}
	g.all = g.inbox["a1"]
	return g
}

type fakeDecider struct {
	calls, failAt int
	err           error
	noAlert       float64
	dropAlert     bool
	nanAlert      bool
	states        []string
	instructions  []string
}

func (f *fakeDecider) decide(_ context.Context, state string, q decide.Question) (decide.Answer, error) {
	f.calls++
	f.states, f.instructions = append(f.states, state), append(f.instructions, q.Instructions)
	if f.failAt > 0 && f.calls >= f.failAt {
		return decide.Answer{}, f.err
	}
	p := 0.2
	if f.noAlert > 0 {
		p = f.noAlert
	}
	if strings.Contains(state[strings.Index(state, judgedHeader):], "yes\nLead:") {
		p = 0.8
	}
	probabilities := map[string]float64{optionAlert: p, optionSkip: 1 - p}
	if f.dropAlert {
		delete(probabilities, optionAlert)
	}
	if f.nanAlert {
		probabilities[optionAlert] = math.NaN()
	}
	return decide.Answer{Choice: optionSkip, Probabilities: probabilities, InputTokens: 10}, nil
}

func measureModel(t *testing.T, d *fakeDecider, sentence string) Report {
	t.Helper()
	now := fixedNow()
	req := lastDay(now)
	req.Decide, req.Sentence = d.decide, sentence
	r, err := Measure(context.Background(), modelWorld(now, 8), &fakeCRM{}, req)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestModelArmScoresBothArmsOnTheTestHalf(t *testing.T) {
	d := &fakeDecider{}
	sentence := "Avvisami per i clienti."
	r := measureModel(t, d, sentence)
	if r.Model == nil || r.Model.Stopped != "" || len(r.Model.Arms) != 2 || r.Tune != 4 || r.Test != 4 {
		t.Fatalf("report %+v, model %+v", r, r.Model)
	}
	for _, arm := range r.Model.Arms {
		if arm.Score != (Score{TP: 2, TN: 2}) || arm.Threshold != 0.3 || arm.InputTokens != 80 {
			t.Fatalf("arm %+v", arm)
		}
	}
	if d.calls != 16 {
		t.Fatalf("calls %d, want one per mail per arm", d.calls)
	}
	judgedSubject := func(state string) string {
		judged := state[strings.Index(state, judgedHeader):]
		return judged[strings.Index(judged, "Subject: "):strings.Index(judged, "\nLead:")]
	}
	tuneSubjects := map[string]bool{}
	for _, state := range d.states[:r.Tune] {
		tuneSubjects[judgedSubject(state)] = true
	}
	for i, state := range d.states {
		judged := state[strings.Index(state, judgedHeader):]
		subject := judgedSubject(state)
		if strings.Count(state, subject+"\n") != 1 {
			t.Fatalf("call %d shows the judged mail as an example: %q", i, state)
		}
		for line := range strings.SplitSeq(state[:strings.Index(state, judgedHeader)], "\n") {
			if strings.HasPrefix(line, "Subject: ") && !tuneSubjects[line] {
				t.Fatalf("call %d shows a mail of the test half as an example: %q", i, line)
			}
		}
		if lead := judged[strings.Index(judged, "Lead: ")+len("Lead: "):]; strings.Contains(lead[:strings.Index(lead, "\n")], "[…]") ||
			len([]rune(lead[:strings.Index(lead, "\n")])) != leadRunes {
			t.Fatalf("call %d lead is not the body's first %d characters: %q", i, leadRunes, lead)
		}
		if strings.Contains(d.instructions[i], sentence) != (i >= 8) {
			t.Fatalf("call %d: the sentence belongs to the second arm only: %q", i, d.instructions[i])
		}
	}
	var out bytes.Buffer
	r.WriteText(&out)
	for _, want := range []string{"read_errors_yes: 0", "model_examples_threshold: 0.30", "model_examples_f05: 1.000",
		"model_examples_input_tokens: 80", "model_sentence_f05: 1.000", "baseline_f05:"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q in %s", want, out.String())
		}
	}
}

func TestModelArmWithoutSentenceRunsOneArm(t *testing.T) {
	d := &fakeDecider{}
	r := measureModel(t, d, " \n ")
	if len(r.Model.Arms) != 1 || r.Model.Arms[0].Name != "model_examples" || d.calls != 8 {
		t.Fatalf("model %+v, calls %d", r.Model, d.calls)
	}
}

func TestModelArmStopsWithTheErrorClass(t *testing.T) {
	r := measureModel(t, &fakeDecider{failAt: 3, err: decide.ErrNoCredential}, "Avvisami.")
	if len(r.Model.Arms) != 0 || r.Model.Stopped != "no_credential" || r.Test != 4 {
		t.Fatalf("model %+v, report %+v", r.Model, r)
	}
	var out bytes.Buffer
	r.WriteText(&out)
	if !strings.Contains(out.String(), "baseline_f05:") || !strings.Contains(out.String(), "model_stopped: no_credential") ||
		strings.Contains(out.String(), "model_examples") {
		t.Fatalf("output %s", out.String())
	}
	for _, d := range []*fakeDecider{{dropAlert: true}, {nanAlert: true}} {
		if r := measureModel(t, d, ""); r.Model.Stopped != "malformed" || len(r.Model.Arms) != 0 || d.calls != 1 {
			t.Fatalf("a missing or NaN alert probability must stop the arm at once: %+v, calls %d", r.Model, d.calls)
		}
	}
	refused := measureModel(t, &fakeDecider{failAt: 1, err: fmt.Errorf("choose: %w", &openai.Error{StatusCode: 429})}, "")
	out.Reset()
	refused.WriteText(&out)
	if !strings.Contains(out.String(), "model_stopped: rejected\nmodel_stopped_status: 429\n") {
		t.Fatalf("a refused call prints its HTTP status after the stop line: %s", out.String())
	}
	out.Reset()
	r.WriteText(&out)
	if strings.Contains(out.String(), "_status") {
		t.Fatalf("an error with no HTTP status prints none: %s", out.String())
	}
	second := measureModel(t, &fakeDecider{failAt: 10, err: context.DeadlineExceeded}, "Avvisami.")
	if len(second.Model.Arms) != 1 || second.Model.Stopped != "timeout" {
		t.Fatalf("a failure in the second arm keeps the first: %+v", second.Model)
	}
}
