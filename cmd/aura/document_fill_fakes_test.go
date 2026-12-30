package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/docfill"
)

// fakePaper is one paper of fakeFiller, with what the last fill wrote on it.
type fakePaper struct {
	key, text       string
	filled, noModel bool
	noChat, again   bool
	tagsOnly        bool
	// changed says that a list changed since it was read, and chatFor what that opened to the chat model.
	changed         bool
	chatFor         []string
	values, guesses []docfields.Value
	header          []docfields.Value
	refused         []docfields.ValueRef
	fills           int
}

// holds gives a paper a value as the person set it.
func (p *fakePaper) holds(field, key string) {
	p.values = append(p.values, docfields.Value{Field: field, ValueKey: key, SetBy: docfields.SetByOperator})
}

// lookAgain makes a paper due as docfields.Store.LookAgain does.
func (p *fakePaper) lookAgain(chatFor ...string) {
	p.changed = true
	if !p.noChat {
		// What was open to the chat model counts only while the paper waits for it.
		p.chatFor = nil
	}
	if len(chatFor) > 0 && (!p.noChat || len(p.chatFor) > 0) {
		p.chatFor = append(p.chatFor, chatFor...)
		p.noChat = true
	}
}

// fakeFiller keeps the state docfields.Store keeps on the rows: a paper is due until it is filled, and
// one that waits for a model is due again when there is one.
type fakeFiller struct {
	papers   []*fakePaper
	types    []docfields.Label
	senders  []docfields.Label
	tags     []docfields.Label
	left     []string
	writeErr error
}

func (f *fakeFiller) FillDue(_ context.Context, _ string, limit int, there docfields.Models) ([]docfields.DocumentText, error) {
	var out []docfields.DocumentText
	for turn := range 3 {
		for _, p := range slices.Backward(f.papers) {
			first := !p.filled || p.changed
			forModel := !first && there.Decision && p.noModel
			due := []bool{first, forModel, !first && !forModel && there.Chat && p.noChat}[turn]
			if !due || len(out) == limit {
				continue
			}
			out = append(out, docfields.DocumentText{SourceKey: p.key, FileName: p.key, Text: p.text, Header: p.header,
				Record: docfields.Fields{Values: slices.Clone(p.values), Guesses: slices.Clone(p.guesses), Rejections: p.refused},
				Filled: !first, Again: first || p.again, ChatFor: p.chatFor, TagsOnly: !first && p.tagsOnly,
				Waits: docfields.Models{Decision: first || p.noModel, Chat: !p.filled || p.noChat}})
		}
	}
	return out, nil
}

func (f *fakeFiller) FillTypes(context.Context, string) ([]docfields.Label, []string, error) {
	return f.types, f.left, nil
}

func (f *fakeFiller) FillTags(context.Context, string) ([]docfields.Label, error) { return f.tags, nil }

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
	p.filled, p.changed, p.noModel, p.noChat, p.again = true, false, found.Waits.Decision, found.Waits.Chat, found.Again
	p.chatFor, p.tagsOnly = found.ChatFor, found.TagsOnly
	isOf := func(v docfields.Value, ref docfields.ValueRef) bool {
		return v.Field == ref.Field && v.ValueKey == ref.ValueKey
	}
	p.values = slices.DeleteFunc(p.values, func(v docfields.Value) bool {
		return slices.ContainsFunc(found.Stale, func(ref docfields.ValueRef) bool { return isOf(v, ref) })
	})
	for _, v := range found.Values {
		held := slices.ContainsFunc(p.values, func(h docfields.Value) bool {
			return h.Field == v.Field && (v.Field != docfields.FieldTag || h.ValueKey == v.ValueKey)
		})
		if !held {
			p.values = append(p.values, v)
		}
	}
	p.guesses = append(slices.DeleteFunc(p.guesses, func(g docfields.Value) bool { return !slices.Contains(found.SameGuesses, g.Field) }), found.Guesses...)
	p.guesses = slices.DeleteFunc(p.guesses, func(g docfields.Value) bool {
		return slices.ContainsFunc(p.values, func(v docfields.Value) bool {
			return v.Field == g.Field && (g.Field != docfields.FieldTag || v.ValueKey == g.ValueKey)
		})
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
	// tags is how sure it is of each tag, by its name, and tagsFail the status of a request about them.
	tags     map[string]float64
	tagsFail int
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
			Type         string          `json:"type"`
			Instructions string          `json:"instructions"`
			Criteria     json.RawMessage `json:"criteria"`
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
		if q.Type == "noul" && d.tagsFail != 0 {
			status(d.tagsFail)(w)
			return
		}
		if q.Type == "noul" {
			_, tag, _ := strings.Cut(q.Instructions, "'")
			answers[id] = map[string]any{"noul": d.tags[strings.TrimSuffix(tag, "'?")]}
			continue
		}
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
