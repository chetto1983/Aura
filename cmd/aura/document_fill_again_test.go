package main

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/decide"
	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/llm"
)

func tagNamed(names ...string) []docfields.Label {
	out := make([]docfields.Label, 0, len(names))
	for _, name := range names {
		out = append(out, docfields.Label{ID: "tag-" + name, Kind: docfields.KindTag, Name: name})
	}
	return out
}

func auras(field, key, by string) docfields.Value {
	return docfields.Value{Field: field, ValueKey: key, SetBy: by}
}

// said is what a paper holds of a field: its values, and after a "?" its guesses.
func (p *fakePaper) said(field string) string {
	var out []string
	for _, v := range p.values {
		if v.Field == field {
			out = append(out, v.ValueKey)
		}
	}
	for _, g := range p.guesses {
		if g.Field == field {
			out = append(out, "?"+g.ValueKey)
		}
	}
	return strings.Join(out, " ")
}

// The tags go with the other questions, and the ones the person put or took off are not asked about.
func TestTheTagsAreThePersons(t *testing.T) {
	store := papers(2)
	store.tags = tagNamed("Furgone", "Urgente", "Casa", "Mia", "Tolta")
	store.papers[0].holds(docfields.FieldTag, "tag-Mia")
	store.papers[0].refused = []docfields.ValueRef{{Field: docfields.FieldTag, ValueKey: "tag-Tolta"}}
	b, chat := newChatBench(t, store)
	b.model.unsure = false
	b.model.tags = map[string]float64{"Furgone": 0.95, "Urgente": 0.6, "Casa": 0.03, "Mia": 0.9, "Tolta": 0.99}
	b.run(t)
	if got := store.papers[0].said(docfields.FieldTag); got != "tag-Mia tag-Furgone ?tag-Urgente" {
		t.Fatalf("tags = %q", got)
	}
	if got := store.papers[1].said(docfields.FieldTag); got != "tag-Tolta tag-Furgone tag-Mia ?tag-Urgente" {
		t.Fatalf("tags = %q", got)
	}
	if b.model.requests() != 2 || len(chat.requests) != 0 {
		t.Fatalf("%d requests and %d calls for two full papers", b.model.requests(), len(chat.requests))
	}
}

// With no decision model the one call to the chat model offers the tags too, and they stand as guesses.
// With one, a tag is never what a call is made for.
func TestTheChatModelOffersTheTagsAlone(t *testing.T) {
	store := papers(1)
	store.tags = tagNamed("Furgone", "Urgente")
	b, chat := newChatBench(t, store)
	on := b.route
	b.route = decide.Route{}
	chat.reply = func(string) ([]llm.Chunk, error) {
		return said(`{"type": "Lettera", "tags": ["Urgente"]}`, "stop"), nil
	}
	b.run(t)
	p := store.papers[0]
	if len(chat.requests) != 1 || p.said(docfields.FieldTag) != "?tag-Urgente" || p.said(docfields.FieldType) != "new:Lettera" || p.noChat {
		t.Fatalf("%d calls, %+v", len(chat.requests), p)
	}
	if prompt := chat.requests[0].Messages[1].Content; !strings.Contains(prompt, "at the end: type, tags.\n") {
		t.Fatalf("prompt = %s", prompt)
	}
	// A new tag does not send it the paper again.
	p.lookAgain()
	b.run(t)
	if len(chat.requests) != 1 || p.said(docfields.FieldTag) != "?tag-Urgente" {
		t.Fatalf("a new tag: %d calls, %+v", len(chat.requests), p)
	}
	b.route = on
	b.model.tags = map[string]float64{"Furgone": 0.95}
	b.run(t)
	if len(chat.requests) != 1 || p.said(docfields.FieldTag) != "tag-Furgone" || p.said(docfields.FieldType) != "new:Lettera" {
		t.Fatalf("a decision model again: %d calls, %+v", len(chat.requests), p)
	}
}

// What each kind of change does to what Aura had put, by who had put it and what the models say now.
func TestLookingAgainReplacesOrWithdraws(t *testing.T) {
	kind, chatModel, model, text := docfields.FieldType, docfields.SetByLLM, docfields.SetByClassifier, docfields.SetByExtractor
	for name, c := range map[string]struct {
		held    docfields.Value
		change  []string
		unsure  bool
		chat    string
		want    string
		calls   int
		request int
	}{
		"another answer":                           {auras(kind, "new:Contratto", model), nil, false, "", "new:Fattura", 0, 1},
		"no answer any more":                       {auras(kind, "new:Contratto", model), nil, true, "", "?new:Fattura", 0, 1},
		"the chat model's, a tag":                  {auras(kind, "new:Lettera", chatModel), nil, true, "", "new:Lettera", 0, 1},
		"the chat model's, a tag, and sure":        {auras(kind, "new:Lettera", chatModel), nil, false, "", "new:Fattura", 0, 1},
		"the chat model's, a type":                 {auras(kind, "new:Lettera", chatModel), []string{kind}, true, `{"type": "Manuale"}`, "new:Manuale", 1, 1},
		"the chat model's, a type, none":           {auras(kind, "new:Lettera", chatModel), []string{kind}, true, `{"type": null}`, "", 1, 1},
		"the chat model's, a type, unreadable":     {auras(kind, "new:Lettera", chatModel), []string{kind}, true, `sorry`, "new:Lettera", 1, 1},
		"the decision model's, a type":             {auras(kind, "new:Contratto", model), []string{kind}, true, `{"type": "Manuale"}`, "new:Manuale", 1, 1},
		"the person's":                             {auras(kind, "lbl-1", docfields.SetByOperator), []string{kind}, false, "", "lbl-1", 0, 0},
		"a rule's":                                 {auras(kind, "lbl-1", "rule:lbl-1"), []string{kind}, false, "", "lbl-1", 0, 0},
		"a copy's":                                 {auras(kind, "lbl-1", docfields.SetByCopied), []string{kind}, false, "", "lbl-1", 0, 0},
		"a tag it asks about":                      {auras(docfields.FieldTag, "tag-Furgone", model), nil, false, "", "", 0, 1},
		"a tag not among the most used any more":   {auras(docfields.FieldTag, "tag-Altra", model), nil, false, "", "tag-Altra", 0, 1},
		"a date the paper does not write any more": {auras(docfields.FieldDocumentDate, "2020-01-01", text), nil, false, "", "2026-04-14", 0, 1},
	} {
		t.Run(name, func(t *testing.T) {
			store := papers(1)
			p := store.papers[0]
			p.filled, p.values = true, []docfields.Value{c.held}
			if c.held.Field == docfields.FieldTag || c.request == 0 {
				store.tags = tagNamed("Furgone")
			}
			b, chat := newChatBench(t, store)
			b.model.unsure = c.unsure
			chat.reply = func(string) ([]llm.Chunk, error) { return said(c.chat, "stop"), nil }
			if c.request == 0 {
				store.tags = nil
				p.holds(docfields.FieldDocumentDate, "2026-04-14")
			}
			p.lookAgain(c.change...)
			b.run(t)
			if got := p.said(c.held.Field); got != c.want || len(chat.requests) != c.calls || b.model.requests() != c.request || p.again {
				t.Fatalf("%q with %d calls and %d requests, want %q, %d and %d: %+v", got, len(chat.requests), b.model.requests(), c.want, c.calls, c.request, p)
			}
			b.run(t)
			if len(chat.requests) != c.calls || b.model.requests() != c.request {
				t.Fatal("asked again with nothing changed")
			}
		})
	}
}

// The model fails half way through: each paper keeps what it had, and has its new answer once it is back.
func TestAFailureWhileLookingAgainLosesNothing(t *testing.T) {
	store := papers(4)
	store.tags = tagNamed("Furgone")
	for _, p := range store.papers {
		p.filled, p.values = true, []docfields.Value{auras(docfields.FieldType, "new:Contratto", docfields.SetByClassifier), auras(docfields.FieldTag, "tag-Furgone", docfields.SetByClassifier)}
		p.guesses = []docfields.Value{auras(docfields.FieldCounterparty, "new:Ferrobruno", docfields.SetByClassifier)}
		p.lookAgain()
	}
	b := newFillBench(t, store)
	b.model.tags = map[string]float64{"Furgone": 0.9}
	b.model.answer(func(w http.ResponseWriter) bool { return b.model.n > 2 && status(http.StatusBadGateway)(w) })
	b.run(t)
	for i, want := range []string{"new:Contratto", "new:Contratto", "new:Fattura", "new:Fattura"} {
		p := store.papers[i]
		if p.said(docfields.FieldType) != want || p.said(docfields.FieldTag) != "tag-Furgone" || p.said(docfields.FieldDocumentDate) != "2026-04-14" ||
			p.said(docfields.FieldCounterparty) != "?new:Ferrobruno" && i < 2 || p.again != (i < 2) {
			t.Fatalf("paper %d: %+v, want %s", i, p, want)
		}
	}
	b.model.answer(nil)
	b.clock = b.clock.Add(time.Hour)
	b.run(t)
	if left := store.count(func(p *fakePaper) bool { return p.said(docfields.FieldType) != "new:Fattura" || p.again || p.noModel }); left != 0 {
		t.Fatalf("back, and %d papers are as they were", left)
	}
}

// With the model turned off a paper keeps what it had put, but for what its text settles; the chat model is
// asked for the type when a type changed, though the decision model had given one.
func TestLookingAgainWithoutADecisionModel(t *testing.T) {
	store := papers(1)
	p := store.papers[0]
	p.filled, p.values = true, []docfields.Value{auras(docfields.FieldType, "new:Contratto", docfields.SetByClassifier), auras(docfields.FieldDocumentDate, "2020-01-01", docfields.SetByLLM)}
	b, chat := newChatBench(t, store)
	b.route = decide.Route{}
	p.lookAgain()
	b.run(t)
	if p.said(docfields.FieldType) != "new:Contratto" || p.said(docfields.FieldDocumentDate) != "2026-04-14" || len(chat.requests) != 0 || !p.again {
		t.Fatalf("a tag: %d calls, %+v", len(chat.requests), p)
	}
	p.lookAgain(docfields.FieldType)
	b.run(t)
	if p.said(docfields.FieldType) != "new:Lettera" || p.said(docfields.FieldDocumentDate) != "2026-04-14" || len(chat.requests) != 1 {
		t.Fatalf("a type: %d calls, %+v", len(chat.requests), p)
	}
}

// What a spreadsheet's header says holds, whatever the models would answer, while it says it.
func TestLookingAgainReadsTheHeader(t *testing.T) {
	store := papers(1)
	p := store.papers[0]
	p.filled = true
	p.values = []docfields.Value{auras(docfields.FieldCounterparty, "lbl-own", docfields.SetByExtractor), auras("custom:cf-1", "pagata", docfields.SetByExtractor),
		auras("custom:cf-2", "7", docfields.SetByExtractor)}
	p.header = []docfields.Value{auras(docfields.FieldCounterparty, "lbl-verdi", docfields.SetByExtractor), auras("custom:cf-1", "pagata", docfields.SetByExtractor),
		auras(docfields.FieldCounterparty, "lbl-second", docfields.SetByExtractor)}
	b := newFillBench(t, store)
	b.worksForTwoFirms()
	p.lookAgain()
	b.run(t)
	if p.said(docfields.FieldCounterparty) != "lbl-verdi" || p.said("custom:cf-1") != "pagata" || p.said("custom:cf-2") != "" || b.model.requests() != 1 {
		t.Fatalf("%d requests, %+v", b.model.requests(), p)
	}
}

// A profile that had no name: nobody was asked who the paper is from. With one, both models are.
func TestAProfileWithANameOpensTheSender(t *testing.T) {
	store := papers(1)
	b, chat := newChatBench(t, store)
	b.store.papers[0].text = fromFerrobruno
	b.run(t)
	p := store.papers[0]
	if p.said(docfields.FieldCounterparty) != "" || len(chat.requests) != 1 {
		t.Fatalf("with no name: %d calls, %+v", len(chat.requests), p)
	}
	b.profile.Name, b.profile.Company = "Davide Prova", "Impianti Sorgente S.p.A."
	chat.reply = func(string) ([]llm.Chunk, error) {
		return said(`{"correspondent": "Ferrobruno Utensili S.r.l."}`, "stop"), nil
	}
	p.lookAgain(docfields.FieldCounterparty, docfields.FieldDocumentDate)
	b.run(t)
	if p.said(docfields.FieldCounterparty) != "new:Ferrobruno Utensili S.r.l." || p.said(docfields.FieldType) != "new:Lettera" || len(chat.requests) != 2 {
		t.Fatalf("with a name: %d calls, %+v", len(chat.requests), p)
	}
	if prompt := chat.requests[1].Messages[1].Content; !strings.Contains(prompt, "at the end: correspondent.\n") {
		t.Fatalf("prompt = %s", prompt)
	}
}

// Two hundred papers waiting and a tag added: one request each, and a paper that arrives is the next read.
func TestATagOverTwoHundredPapers(t *testing.T) {
	store := papers(200)
	b, chat := newChatBench(t, store)
	b.model.unsure = false
	b.run(t)
	store.tags = tagNamed("Furgone")
	b.model.tags = map[string]float64{"Furgone": 0.95}
	for _, p := range store.papers {
		p.lookAgain()
	}
	before := b.model.requests()
	for i := range 10 {
		if _, err := b.pass.ProcessOnce(t.Context()); err != nil {
			t.Fatal(i, err)
		}
	}
	arrived := &fakePaper{key: "chat/nuovo.pdf", text: "Fattura\nData: 14/04/2026"}
	store.papers = append(store.papers, arrived)
	if _, err := b.pass.ProcessOnce(t.Context()); err != nil || !arrived.filled {
		t.Fatalf("the new paper waits: %+v, %v", arrived, err)
	}
	readings := 11
	for n := 1; n > 0; readings++ {
		var err error
		if n, err = b.pass.ProcessOnce(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	tagged := store.count(func(p *fakePaper) bool {
		return slices.Contains(strings.Fields(p.said(docfields.FieldTag)), "tag-Furgone")
	})
	if tagged != 201 || b.model.requests()-before != 201 || readings != 202 || len(chat.requests) != 0 {
		t.Fatalf("%d tagged with %d requests in %d readings, %d calls", tagged, b.model.requests()-before, readings, len(chat.requests))
	}
}

// A paper nobody has read comes before the ones that only wait for the chat model.
func TestNewPapersComeBeforeTheChatModel(t *testing.T) {
	store := papers(3)
	b, chat := newChatBench(t, store)
	var order []int
	for range 6 {
		if _, err := b.pass.ProcessOnce(t.Context()); err != nil {
			t.Fatal(err)
		}
		order = append(order, len(chat.requests))
	}
	if want := []int{0, 0, 0, 1, 2, 3}; !slices.Equal(order, want) {
		t.Fatalf("calls after each reading = %v, want %v", order, want)
	}
}
