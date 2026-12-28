package main

import (
	"context"
	"slices"

	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/docfill"
)

// reading is what one reading of a paper gives the store and the log: byModel and byChat say which
// model answered.
type reading struct {
	docfields.Filling
	byModel, byChat bool
	err             error
}

// mayChange reports whether a reading of doc may replace v, or take it off. Of a paper read against lists
// that did not change only what is empty is asked, and of one that waits for the chat model again, what
// the chat model had said.
func mayChange(doc docfields.DocumentText, v docfields.Value) bool {
	return v.ByAura() && (doc.Again || doc.Waits.Chat && v.SetBy == docfields.SetByLLM)
}

// paperOf is doc as docfill reads it, with the fields that keep what they have, and tags those it is
// asked about: not one it keeps, nor one the person took off it.
func paperOf(doc docfields.DocumentText, tags []docfill.Name) (docfill.Paper, []docfill.Name) {
	paper := docfill.Paper{FileName: doc.FileName, Text: doc.Text, HeaderPairs: doc.HeaderPairs}
	settled := map[string]bool{}
	for _, v := range doc.Record.Values {
		switch {
		case mayChange(doc, v):
		case v.Field == docfields.FieldTag:
			settled[v.ValueKey] = true
		default:
			paper.Held = append(paper.Held, v.Field)
		}
	}
	for _, refused := range doc.Record.Rejections {
		settled[refused.ValueKey] = settled[refused.ValueKey] || refused.Field == docfields.FieldTag
	}
	return paper, slices.DeleteFunc(slices.Clone(tags), func(tag docfill.Name) bool { return settled[tag.ID] })
}

// forTheChat is what of a paper the chat model is asked: the fields it waits for, and the tags when there
// is no decision model to put them. A tag alone never sends it a paper it has read.
func forTheChat(doc docfields.DocumentText, paper docfill.Paper, lists docfill.Lists, decision bool) (docfill.Paper, docfill.Lists) {
	if len(doc.ChatFor) > 0 {
		for _, field := range []string{docfields.FieldType, docfields.FieldCounterparty, docfields.FieldDocumentDate} {
			if !slices.Contains(doc.ChatFor, field) {
				paper.Held = append(paper.Held, field)
			}
		}
	}
	if decision || len(doc.ChatFor) > 0 {
		lists.Tags = nil
	}
	return paper, lists
}

// recognise reads a paper with the decision model, or by its text alone when asker is nil. What its header
// says comes first.
func (p *documentFillPass) recognise(ctx context.Context, asker *routedAsker, doc docfields.DocumentText, lists docfill.Lists) reading {
	var model docfill.Asker
	if asker != nil {
		model = asker
	}
	paper, tags := paperOf(doc, lists.Tags)
	lists.Tags = tags
	var values []docfields.Value
	for _, v := range doc.Header {
		if !slices.Contains(paper.Held, v.Field) {
			values, paper.Held = append(values, v), append(paper.Held, v.Field)
		}
	}
	result, err := docfill.Recognise(ctx, model, docfill.Measured, paper, lists)
	if ctx.Err() != nil {
		return reading{err: ctx.Err()}
	}
	asked := asker != nil && asker.asked
	settled := asker != nil && (!asked || p.model.heard(versionOf(p.identityID, doc), err))
	read := reading{Values: append(values, valuesOf(result.Values)...), byModel: asked && err == nil, err: err}
	for _, v := range read.Values {
		paper.Held = append(paper.Held, v.Field)
	}
	read.Stale, read.Again = notFound(doc, read.Values, result, lists.Tags)
	// What an earlier reading guessed says more than the text alone.
	for _, guess := range doc.Record.Guesses {
		if slices.Contains(result.Unasked, guess.Field) {
			read.SameGuesses = append(read.SameGuesses, guess.Field)
		}
	}
	read.Guesses = slices.DeleteFunc(valuesOf(result.Guesses), func(g docfields.Value) bool { return slices.Contains(read.SameGuesses, g.Field) })
	paper, lists = forTheChat(doc, paper, lists, asker != nil)
	read.Waits = docfields.Models{Decision: !settled, Chat: doc.Waits.Chat && docfill.OpenToChat(paper, lists)}
	return read
}

// notFound is the values of Aura's that a reading does not stand by, but for those it finds again. One
// no model could be asked about stays, and again says so. So does the chat model's where the decision model
// is not sure: the chat model alone takes it back.
func notFound(doc docfields.DocumentText, found []docfields.Value, result docfill.Result, asked []docfill.Name) (stale []docfields.ValueRef, again bool) {
	for _, v := range doc.Record.Values {
		if !mayChange(doc, v) {
			continue
		}
		replaced := v.Field != docfields.FieldTag && slices.ContainsFunc(found, func(f docfields.Value) bool { return f.Field == v.Field })
		switch {
		case replaced:
		case slices.Contains(result.Unasked, v.Field):
			again = true
			continue
		case v.SetBy == docfields.SetByLLM && slices.Contains(result.Answered, v.Field):
			continue
		case v.Field == docfields.FieldTag && !slices.ContainsFunc(asked, func(tag docfill.Name) bool { return tag.ID == v.ValueKey }):
			// It is not among the most used any more.
			continue
		}
		stale = append(stale, docfields.ValueRef{Field: v.Field, ValueKey: v.ValueKey})
	}
	return stale, again
}

// askChat asks the chat model for the fields still empty. The guesses stay under those it leaves so.
func (p *documentFillPass) askChat(ctx context.Context, writer docfill.Writer, doc docfields.DocumentText, lists docfill.Lists, decision bool) reading {
	paper, tags := paperOf(doc, lists.Tags)
	lists.Tags = tags
	paper, lists = forTheChat(doc, paper, lists, decision)
	asked := docfill.OpenToChat(paper, lists)
	result, err := docfill.AskChat(ctx, writer, paper, lists)
	if ctx.Err() != nil {
		return reading{err: ctx.Err()}
	}
	settled := !asked || p.chat.heard(versionOf(p.identityID, doc), err)
	read := reading{byChat: asked && err == nil, err: err}
	read.Values, read.Guesses = saidByChat(result.Values), saidByChat(result.Guesses)
	read.Waits = docfields.Models{Decision: doc.Waits.Decision, Chat: !settled}
	for _, v := range doc.Record.Values {
		if !mayChange(doc, v) {
			continue
		}
		if slices.Contains(result.Answered, v.Field) {
			read.Stale = append(read.Stale, docfields.ValueRef{Field: v.Field, ValueKey: v.ValueKey})
		} else {
			read.Again = read.Again || doc.Again
		}
	}
	for _, guess := range doc.Record.Guesses {
		if guess.Field != docfields.FieldTag || !slices.Contains(result.Answered, docfields.FieldTag) {
			read.SameGuesses = append(read.SameGuesses, guess.Field)
		}
	}
	return read
}

func saidByChat(found []docfill.Found) []docfields.Value {
	values := valuesOf(found)
	for i := range values {
		values[i].SetBy = docfields.SetByLLM
	}
	return values
}

func valuesOf(found []docfill.Found) []docfields.Value {
	out := make([]docfields.Value, 0, len(found))
	for _, f := range found {
		v := docfields.Value{Field: f.Field, ValueKey: f.Name.ID}
		switch {
		case f.Date != "":
			v.ValueKey = f.Date
		case f.Name.ID == "":
			v = docfields.Proposed(f.Field, f.Name.Name)
		default:
			v.Display = f.Name.Name
		}
		v.SetBy, v.Evidence = docfields.SetByExtractor, f.Evidence
		if f.ByModel {
			v.SetBy = docfields.SetByClassifier
		}
		out = append(out, v)
	}
	return out
}
