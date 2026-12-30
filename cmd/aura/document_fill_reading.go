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

// tagsOf names the tries of a paper's tags, apart from those of its fields.
func tagsOf(version string) string { return version + "\x00tags" }

// modelFields are the single fields a model is asked about. A custom field is only the header's.
var modelFields = []string{docfields.FieldType, docfields.FieldCounterparty, docfields.FieldDocumentDate}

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

// chatFor is what the chat model may be asked of doc: all of a paper it has not read, the tags among it.
// The tags in the list say that it has not read it, also when there are none yet: one alone never sends it
// a paper it has read.
func chatFor(doc docfields.DocumentText) []string {
	if len(doc.ChatFor) == 0 {
		return append(slices.Clone(modelFields), docfields.FieldTag)
	}
	return doc.ChatFor
}

// forTheChat leaves only fields open to the chat model, the tags only when there is no decision model to
// put them.
func forTheChat(paper docfill.Paper, lists docfill.Lists, fields []string, decision bool) (docfill.Paper, docfill.Lists) {
	for _, field := range modelFields {
		if !slices.Contains(fields, field) {
			paper.Held = append(paper.Held, field)
		}
	}
	if decision || !slices.Contains(fields, docfields.FieldTag) {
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
	if doc.TagsOnly {
		paper.Held = modelFields
	}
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
	version, tagsOnly := versionOf(p.identityID, doc), doc.TagsOnly || result.OnlyTagsLeft
	if tagsOnly {
		// They fail on their own: a paper whose fields failed once has two tries for its tags all the same.
		version = tagsOf(version)
	}
	var settled bool
	switch {
	case asker == nil:
	case !asked:
		settled = true
	case result.OnlyTagsLeft && slices.ContainsFunc(result.Answered, func(field string) bool { return slices.Contains(modelFields, field) }):
		settled = p.model.heardTags(version, err)
	default:
		settled = p.model.heard(version, err)
	}
	read := reading{Values: append(values, valuesOf(result.Values)...), byModel: asked && err == nil, err: err}
	for _, v := range read.Values {
		paper.Held = append(paper.Held, v.Field)
	}
	read.Stale, read.Again = notFound(doc, read.Values, result, lists.Tags)
	// A reading for the tags alone says nothing of what the fields left to be found again.
	read.Again = read.Again || doc.TagsOnly && doc.Again
	// What an earlier reading guessed says more than the text alone.
	for _, guess := range doc.Record.Guesses {
		if slices.Contains(result.Unasked, guess.Field) || doc.TagsOnly && guess.Field != docfields.FieldTag {
			read.SameGuesses = append(read.SameGuesses, guess.Field)
		}
	}
	read.Guesses = slices.DeleteFunc(valuesOf(result.Guesses), func(g docfields.Value) bool { return slices.Contains(read.SameGuesses, g.Field) })
	read.TagsOnly = tagsOnly && !settled
	read.Waits, read.ChatFor = docfields.Models{Decision: !settled, Chat: doc.Waits.Chat}, doc.ChatFor
	if doc.TagsOnly || !doc.Waits.Chat {
		return read
	}
	// The chat model is asked what this reading left open, and nothing it has settled.
	fields := chatFor(doc)
	unread := slices.Contains(fields, docfields.FieldTag)
	if unread {
		fields = chatFor(docfields.DocumentText{})
	}
	paper, lists = forTheChat(paper, lists, fields, asker != nil)
	read.ChatFor = docfill.OpenToChat(paper, lists)
	read.Waits.Chat = len(read.ChatFor) > 0
	if unread && !slices.Contains(read.ChatFor, docfields.FieldTag) {
		read.ChatFor = append(read.ChatFor, docfields.FieldTag)
	}
	return read
}

// notFound is the values of Aura's that a reading does not stand by, but for those it finds again. One
// no model could be asked about stays, and again says so. So does the chat model's where the decision model
// is not sure: the chat model alone takes it back.
func notFound(doc docfields.DocumentText, found []docfields.Value, result docfill.Result, asked []docfill.Name) (stale []docfields.ValueRef, again bool) {
	for _, v := range doc.Record.Values {
		if !mayChange(doc, v) || doc.TagsOnly && v.Field != docfields.FieldTag {
			continue
		}
		replaced := v.Field != docfields.FieldTag && slices.ContainsFunc(found, func(f docfields.Value) bool { return f.Field == v.Field })
		switch {
		case replaced:
		case v.Field != docfields.FieldTag && !slices.Contains(modelFields, v.Field):
			// Its custom field may have another name now, or be on no list any more: the value stays.
			continue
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
	paper, lists = forTheChat(paper, lists, chatFor(doc), decision)
	asked := len(docfill.OpenToChat(paper, lists)) > 0
	result, err := docfill.AskChat(ctx, writer, paper, lists)
	if ctx.Err() != nil {
		return reading{err: ctx.Err()}
	}
	settled := !asked || p.chat.heard(versionOf(p.identityID, doc), err)
	read := reading{byChat: asked && err == nil, err: err}
	read.Values, read.Guesses = saidByChat(result.Values), saidByChat(result.Guesses)
	read.Waits, read.ChatFor, read.TagsOnly = docfields.Models{Decision: doc.Waits.Decision, Chat: !settled}, doc.ChatFor, doc.TagsOnly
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
