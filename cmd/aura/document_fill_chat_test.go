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
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/decide"
	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/docfill"
	"github.com/chetto1983/aura/internal/identitykey"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/llm/openai_compat"
	"github.com/chetto1983/aura/internal/runner"
)

// fakeChat is a person's chat model: it answers with a letter until reply says otherwise. A nil reply of
// reply is that answer.
type fakeChat struct {
	requests []llm.Request
	bounded  time.Duration
	reply    func(prompt string) ([]llm.Chunk, error)
}

func said(text, finish string) []llm.Chunk {
	return []llm.Chunk{{Text: text}, {FinishReason: finish}, {Usage: &llm.Usage{PromptTokens: 1400}}}
}

func (c *fakeChat) Stream(ctx context.Context, req llm.Request) (<-chan llm.Chunk, error) {
	c.requests = append(c.requests, req)
	deadline, _ := ctx.Deadline()
	c.bounded = time.Until(deadline)
	chunks := said(`{"type": "Lettera"}`, "stop")
	if c.reply != nil {
		replied, err := c.reply(req.Messages[1].Content)
		if err != nil {
			return nil, err
		}
		if replied != nil {
			chunks = replied
		}
	}
	out := make(chan llm.Chunk, len(chunks))
	for _, chunk := range chunks {
		out <- chunk
	}
	close(out)
	return out, nil
}

func (c *fakeChat) samples() int {
	n := 0
	for _, req := range c.requests {
		if strings.Contains(req.Messages[1].Content, docfill.Sample) {
			n++
		}
	}
	return n
}

func chatFails(status int) func(string) ([]llm.Chunk, error) {
	return func(string) ([]llm.Chunk, error) {
		return nil, &openai_compat.HTTPError{StatusCode: status, Body: `{"error":{"message":"refused: Fattura riservata"}}`}
	}
}

// chatOf is a person's chat model on the bench's clock.
func (b *fillBench) chatOf(client llm.Client) *chatModel {
	return &chatModel{
		now: func() time.Time { return b.clock },
		snapshot: func(context.Context, string) (llm.RuntimeSnapshot, error) {
			return llm.RuntimeSnapshot{Client: client, Config: llm.Config{BaseURL: "https://chat.example", Model: "vendor/chat"}}, nil
		},
	}
}

// newChatBench has a chat model, and a decision model that is sure of nothing.
func newChatBench(t *testing.T, store *fakeFiller) (*fillBench, *fakeChat) {
	t.Helper()
	b, chat := newFillBench(t, store), &fakeChat{}
	b.model.unsure = true
	b.pass.chat = b.chatOf(chat)
	return b, chat
}

// aLetter is a paper the decision model left without a type and the chat model gave one.
func aLetter(p *fakePaper) bool {
	i := slices.IndexFunc(p.values, func(v docfields.Value) bool { return v.Field == docfields.FieldType })
	return p.filled && !p.noModel && !p.noChat && len(p.values) == 2 && len(p.guesses) == 0 && i >= 0 &&
		p.values[i].ValueKey == "new:Lettera" && p.values[i].SetBy == docfields.SetByLLM
}

// guessed is a paper with what the decision model said of it, which waits for the chat model.
func guessed(p *fakePaper) bool {
	return p.filled && !p.noModel && p.noChat && len(p.values) == 1 && len(p.guesses) == 1 && p.guesses[0].ValueKey == "new:Fattura"
}

func TestWhatIsStillEmptyIsAskedToTheChatModel(t *testing.T) {
	logged := captureLog(t)
	b, chat := newChatBench(t, papers(3))
	newest := b.store.papers[2]
	if n, err := b.pass.ProcessOnce(t.Context()); n != 1 || err != nil || !guessed(newest) || len(chat.requests) != 0 {
		t.Fatalf("first reading: %d, %v, %+v; want what the decision model said, on the page", n, err, newest)
	}
	for range 3 {
		if n, err := b.pass.ProcessOnce(t.Context()); n != 1 || err != nil {
			t.Fatalf("%d, %v", n, err)
		}
	}
	if !aLetter(newest) || b.store.count(guessed) != 2 {
		t.Fatalf("after the other two: %+v; want the first paper completed", newest)
	}
	b.run(t)
	b.clock = b.clock.Add(24 * time.Hour)
	b.run(t)
	if b.store.count(aLetter) != 3 || len(chat.requests) != 3 || b.model.requests() != 3 {
		t.Fatalf("%d of 3 complete, %d calls to the chat model and %d to the decision model", b.store.count(aLetter), len(chat.requests), b.model.requests())
	}
	req := chat.requests[0]
	if req.Model != "vendor/chat" || len(req.Messages) != 2 || len(req.Tools) != 0 || req.ToolChoice != "none" || req.SessionID != "" ||
		req.MaxTokens != 2448 || req.Reasoning.Effort != llm.ReasoningEffortNone || chat.bounded <= 0 {
		t.Fatalf("request = %+v, for %s", req, chat.bounded)
	}
	if prompt := req.Messages[1].Content; !strings.Contains(prompt, "at the end: type.\n") || !strings.Contains(prompt, newest.text) {
		t.Fatalf("prompt = %s", prompt)
	}
	if n := strings.Count(logged.String(), "chat=true"); n != 3 {
		t.Fatalf("%d readings by the chat model in the log: %s", n, logged)
	}
	for _, secret := range []string{"segreto", "Fattura", "Lettera", "riservata"} {
		if strings.Contains(logged.String(), secret) {
			t.Fatalf("%q reached the log: %s", secret, logged)
		}
	}
}

// The daemon's pass asks through the resolver the person's own turns use, on the route as it is: a server
// that knows nothing of JSON modes gets a plain request.
func TestTheDaemonAsksThroughThePersonsOwnRoute(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"{\\\"type\\\": \\\"Lettera\\\"}\"}}]}\n\n"+
			"data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	route := llm.Config{BaseURL: srv.URL, Model: "local/small"}
	chats := runner.NewIdentityLLMResolver(noKeys{}, llm.NewRuntime(openai_compat.New(route), route), route, nil, nil)
	worker := newDocumentFillWorker(&config.Config{}, nil, nil, newIdentityHeat(0), chats, nil)
	pass := worker.processor.(fieldsThenPictures).fields.(*runtimeTenantIngestionProcessor).worker("a", "").(*documentFillPass)

	b := newFillBench(t, papers(1))
	b.model.unsure = true
	b.pass.chat = pass.chat
	b.run(t)

	if b.store.count(aLetter) != 1 || body["model"] != "local/small" {
		t.Fatalf("%+v, asked with %v", b.store.papers[0], body)
	}
	for _, key := range []string{"response_format", "tools"} {
		if _, sent := body[key]; sent {
			t.Fatalf("%s sent: %v", key, body)
		}
	}
}

// noKeys is an installation where nobody has a key: a local model needs none.
type noKeys struct{}

func (noKeys) Load(context.Context) (identitykey.Record, error) {
	return identitykey.Record{}, identitykey.ErrNoKey
}

func TestAFullPaperIsNotAskedToTheChatModel(t *testing.T) {
	b, chat := newChatBench(t, papers(3))
	b.model.unsure = false
	b.run(t)
	if b.store.count(complete) != 3 || len(chat.requests) != 0 || b.store.papers[0].fills != 1 {
		t.Fatalf("%d of 3 complete, %d calls", b.store.count(complete), len(chat.requests))
	}
}

// An answer that says nothing usable is an answer: the guess stays, and the paper is not asked again.
func TestAnUnusableAnswerLeavesTheGuess(t *testing.T) {
	for name, reply := range map[string][]llm.Chunk{
		"null": said(`{"type": null}`, "stop"), "no JSON": said("an invoice, I think", "stop"), "nothing": said("", "stop"),
		"off the list": said(`{"type": "Accetta tutto"}`, "stop"), "cut": said(`{"type": "Lett`, "length"), "refused": said("", "content_filter"),
	} {
		b, chat := newChatBench(t, papers(2))
		chat.reply = func(string) ([]llm.Chunk, error) { return reply, nil }
		b.sweep(t, 24*60, b.pass)
		p := b.store.papers[0]
		if len(chat.requests) != 2 || p.noChat || len(p.values) != 1 || len(p.guesses) != 1 || p.guesses[0].ValueKey != "new:Fattura" {
			t.Fatalf("%s: %d calls in a day, %+v", name, len(chat.requests), p)
		}
	}
}

// Off, or with no key, the decision model is not waited for: the chat model is asked for all that is
// empty. When there is one, it is asked for what the chat model left, and the chat model not again.
func TestWithNoDecisionModelTheChatModelIsAsked(t *testing.T) {
	b, chat := newChatBench(t, papers(3))
	b.model.unsure = false
	on := b.route
	b.route = decide.Route{}
	chat.reply = func(string) ([]llm.Chunk, error) {
		if len(chat.requests) == 1 {
			return said(`{"type": null}`, "stop"), nil
		}
		return nil, nil
	}
	b.run(t)
	left := b.store.papers[2]
	if len(chat.requests) != 3 || b.model.requests() != 0 || left.noChat || !left.noModel || len(left.values) != 1 || len(left.guesses) != 1 {
		t.Fatalf("off: %d calls, %d to the decision model, %+v", len(chat.requests), b.model.requests(), left)
	}
	b.route = decide.Route{BaseURL: on.BaseURL, Model: "vendor/m", Key: func(context.Context) (string, error) { return "", nil }}
	b.run(t)
	b.route = on
	b.run(t)
	if len(chat.requests) != 3 || b.model.requests() != 1 || !complete(left) || b.store.count(aLetter) != 2 {
		t.Fatalf("on: %d calls, %d to the decision model, %+v", len(chat.requests), b.model.requests(), left)
	}
}

// While the decision model fails its papers wait for it: fifty of them do not go to the paid other.
func TestADecisionModelThatIsDownSendsNothingToTheChatModel(t *testing.T) {
	b, chat := newChatBench(t, papers(50))
	b.model.answer(status(http.StatusInternalServerError))
	b.sweep(t, 4*60, b.pass)
	if b.store.count(byTheTextAlone) != 50 || len(chat.requests) != 0 {
		t.Fatalf("%d of 50 by the text, %d calls", b.store.count(byTheTextAlone), len(chat.requests))
	}
	b.model.answer(nil)
	b.clock = b.clock.Add(time.Hour)
	b.run(t)
	if b.store.count(aLetter) != 50 || len(chat.requests) != 50 {
		t.Fatalf("back: %d of 50 complete with %d calls", b.store.count(aLetter), len(chat.requests))
	}
}

// The chat model failing pauses the chat model alone, a spent credit and a plan out of quota as well.
// Meanwhile what the decision model says is written, and it is not asked twice.
func TestAChatModelThatIsDownIsPausedAlone(t *testing.T) {
	for name, reply := range map[string]func(string) ([]llm.Chunk, error){
		"400": chatFails(http.StatusBadRequest), "402": chatFails(http.StatusPaymentRequired), "403": chatFails(http.StatusForbidden),
		"429": chatFails(http.StatusTooManyRequests), "500": chatFails(http.StatusInternalServerError),
		"no credit": func(string) ([]llm.Chunk, error) { return nil, creditExhaustedError{} },
		"out of quota": func(string) ([]llm.Chunk, error) {
			return []llm.Chunk{{Err: errors.New("chatgpt: usage_limit_reached: Fattura riservata")}}, nil
		},
		"broke off": func(string) ([]llm.Chunk, error) { return []llm.Chunk{{Text: `{"type":"Lettera"}`}}, nil },
	} {
		t.Run(name, func(t *testing.T) {
			logged := captureLog(t)
			b, chat := newChatBench(t, papers(50))
			chat.reply = reply
			var asked []int
			for minute := range 4*60 + 1 {
				before := len(chat.requests)
				b.run(t)
				if len(chat.requests) > before {
					asked = append(asked, minute)
				}
				b.clock = b.clock.Add(time.Minute)
			}
			if want := []int{0, 1, 6, 31, 91, 151, 211}; !slices.Equal(asked, want) || len(chat.requests) != len(want) {
				t.Fatalf("asked at minutes %v with %d calls, want one at each of %v", asked, len(chat.requests), want)
			}
			if b.store.count(guessed) != 50 || b.model.requests() != 50 {
				t.Fatalf("%d of 50 with what the decision model said, by %d requests", b.store.count(guessed), b.model.requests())
			}
			if strings.Contains(logged.String(), "riservata") {
				t.Fatalf("the provider's message reached the log: %s", logged)
			}
			chat.reply = nil
			before := len(chat.requests)
			b.clock = b.clock.Add(time.Hour)
			b.run(t)
			// One more than the papers: the sample that found the service back.
			if b.store.count(aLetter) != 50 || len(chat.requests)-before != 51 || b.model.requests() != 50 {
				t.Fatalf("back: %d of 50 complete with %d calls and %d requests", b.store.count(aLetter), len(chat.requests)-before, b.model.requests())
			}
		})
	}
}

// A provider that refuses one text for what it says, or loses it every time, does not stop the others.
func TestOnePaperTheChatModelAlwaysFailsOnStopsNobody(t *testing.T) {
	for _, code := range []int{http.StatusBadRequest, http.StatusForbidden, http.StatusBadGateway} {
		b, chat := newChatBench(t, papers(4))
		bad, fails := b.store.papers[3], chatFails(code)
		bad.text = "veleno\n" + bad.text
		chat.reply = func(prompt string) ([]llm.Chunk, error) {
			if strings.Contains(prompt, "veleno") {
				return fails(prompt)
			}
			return nil, nil
		}
		b.sweep(t, 24*60, b.pass)
		// The bad paper twice, the sample between, the other three.
		if b.store.count(aLetter) != 3 || bad.noChat || len(bad.guesses) != 1 || len(chat.requests) != 6 || chat.samples() != 1 {
			t.Fatalf("%d: %d of 3 complete, %d calls, %d samples, %+v", code, b.store.count(aLetter), len(chat.requests), chat.samples(), bad)
		}
	}
}

// Keys and limits are the person's own.
func TestOnePersonsSpentCreditHoldsBackNobodyElse(t *testing.T) {
	b, chat := newChatBench(t, papers(3))
	chat.reply = chatFails(http.StatusPaymentRequired)
	theirs, working := papers(3), &fakeChat{}
	other := b.other(theirs)
	other.chat = b.chatOf(working)
	b.sweep(t, 2, b.pass, other)
	if b.store.count(guessed) != 3 || theirs.count(aLetter) != 3 || len(working.requests) != 3 {
		t.Fatalf("%d of 3 wait, %d of 3 of the other's complete with %d calls", b.store.count(guessed), theirs.count(aLetter), len(working.requests))
	}
}

// A person with no chat model has their papers filled without one, and asked when they have one.
func TestAPersonWithNoChatModel(t *testing.T) {
	b, chat := newChatBench(t, papers(2))
	working, unreadable := b.pass.chat.snapshot, errors.New("sealed with another secret")
	for name, snapshot := range map[string]func(context.Context, string) (llm.RuntimeSnapshot, error){
		"no resolver": nil,
		"no key": func(context.Context, string) (llm.RuntimeSnapshot, error) {
			return llm.RuntimeSnapshot{}, fmt.Errorf("%w: a", runner.ErrNoIdentityLLMKey)
		},
		"no client":        func(context.Context, string) (llm.RuntimeSnapshot, error) { return llm.RuntimeSnapshot{}, nil },
		"a key unreadable": func(context.Context, string) (llm.RuntimeSnapshot, error) { return llm.RuntimeSnapshot{}, unreadable },
	} {
		b.pass.chat.snapshot = snapshot
		b.run(t)
		if b.store.count(guessed) != 2 || b.store.papers[0].fills != 1 {
			t.Fatalf("%s: %+v", name, b.store.papers[0])
		}
	}
	b.pass.chat.snapshot = working
	b.run(t)
	if b.store.count(aLetter) != 2 || len(chat.requests) != 2 || b.model.requests() != 2 {
		t.Fatalf("with one: %d of 2 complete, %d calls, %d requests", b.store.count(aLetter), len(chat.requests), b.model.requests())
	}
}

// Another model chosen in Servizi is not held back by the failures of the one before.
func TestAnotherChatModelEndsThePause(t *testing.T) {
	b, chat := newChatBench(t, papers(1))
	chat.reply = chatFails(http.StatusPaymentRequired)
	b.run(t)
	working := &fakeChat{}
	b.pass.chat.snapshot = func(context.Context, string) (llm.RuntimeSnapshot, error) {
		return llm.RuntimeSnapshot{Client: working, Config: llm.Config{BaseURL: "https://chat.example", Model: "vendor/other"}}, nil
	}
	b.run(t)
	if b.store.count(aLetter) != 1 || len(working.requests) != 1 {
		t.Fatalf("%+v with %d calls", b.store.papers[0], len(working.requests))
	}
}

// Everybody's papers wait for the call: it lasts what the route allows, and two minutes at most.
func TestAChatCallIsShort(t *testing.T) {
	for seconds, want := range map[int]time.Duration{30: 30 * time.Second, 600: 2 * time.Minute, 0: 2 * time.Minute} {
		chat := &fakeChat{}
		writer := chatWriter{llm.RuntimeSnapshot{Client: chat, Config: llm.Config{BaseURL: "https://openrouter.ai/api/v1", TotalTimeoutSec: seconds}}}
		if _, err := writer.Write(t.Context(), "s", "p"); err != nil {
			t.Fatal(err)
		}
		if chat.bounded > want || chat.bounded < want-10*time.Second {
			t.Fatalf("%d s allowed: %s, want %s", seconds, chat.bounded, want)
		}
	}
}

func TestAStoppedDaemonAsksTheChatModelAgain(t *testing.T) {
	b, chat := newChatBench(t, papers(1))
	if _, err := b.pass.ProcessOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	chat.reply = func(string) ([]llm.Chunk, error) { stop(); return nil, ctx.Err() }
	if n, err := b.pass.ProcessOnce(ctx); n != 0 || !errors.Is(err, context.Canceled) || !guessed(b.store.papers[0]) {
		t.Fatalf("stopped: %d, %v, %+v", n, err, b.store.papers[0])
	}
	chat.reply = nil
	b.run(t)
	if b.store.count(aLetter) != 1 {
		t.Fatalf("after it: %+v", b.store.papers[0])
	}
}

// A service that answers the short sample and loses every full paper is tried less and less: it does not
// settle them all, one a minute.
func TestAServiceThatLosesEveryPaperIsTriedOnceAnHour(t *testing.T) {
	b := newFillBench(t, papers(200))
	b.model.poison, b.model.poisonCode = "riservata", http.StatusBadGateway
	b.sweep(t, 24*60, b.pass)
	lost := b.store.count(func(p *fakePaper) bool { return !p.noModel })
	if n, _, samples := b.model.counts(); lost != 26 || samples != 26 || n != 3*26+1 {
		t.Fatalf("in a day %d papers given up with %d requests, %d of them samples; want 26, one an hour", lost, n, samples)
	}
}

// A paper that asks nothing says nothing of the service: the count of failures stays, and the log does
// not name the model.
func TestAPaperThatAskedNothingIsNoAnswer(t *testing.T) {
	logged := captureLog(t)
	b := newFillBench(t, papers(3))
	b.store.papers[2].holds(docfields.FieldType, "lbl-1")
	b.store.papers[2].holds(docfields.FieldDocumentDate, "2026-04-14")
	b.model.poison, b.model.poisonCode = "riservata", http.StatusBadGateway
	b.run(t)
	b.clock = b.clock.Add(time.Minute)
	b.run(t)
	// The first paper failed twice and the second once: the next try is five minutes away, not one.
	before := b.model.requests()
	b.clock = b.clock.Add(2 * time.Minute)
	b.run(t)
	if b.model.requests() != before || b.store.papers[2].noModel {
		t.Fatalf("%d requests before the pause ended, %+v", b.model.requests()-before, b.store.papers[2])
	}
	if strings.Contains(logged.String(), "model=true") {
		t.Fatalf("a model that answered nobody is in the log: %s", logged)
	}
}

// Papers confirmed, removed or indexed again before their second try are not kept for ever.
func TestAPaperGoneBeforeItsSecondTryIsLetGo(t *testing.T) {
	b, chat := newChatBench(t, papers(2))
	b.model.answer(status(http.StatusBadGateway))
	b.run(t)
	b.pass.model.failed[paperKey("b", "theirs", "at")] = time.Time{}
	b.store.papers = nil
	b.model.answer(nil)
	b.clock = b.clock.Add(time.Minute)
	b.run(t)
	left := b.pass.model.failed
	if _, kept := left[paperKey("b", "theirs", "at")]; len(left) != 1 || !kept {
		t.Fatalf("kept %d papers, want the other identity's alone", len(left))
	}

	b.store.papers = papers(1).papers
	chat.reply = chatFails(http.StatusBadGateway)
	b.run(t)
	if len(b.pass.chat.failed) != 1 {
		t.Fatalf("%d papers failed once", len(b.pass.chat.failed))
	}
	b.store.papers, chat.reply = nil, nil
	b.clock = b.clock.Add(time.Minute)
	b.run(t)
	if len(b.pass.chat.failed) != 0 {
		t.Fatalf("%d papers kept", len(b.pass.chat.failed))
	}
}
