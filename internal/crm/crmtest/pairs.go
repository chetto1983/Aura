//go:build db_integration || crm_oracle

package crmtest

import (
	"maps"
	"regexp"
	"slices"
	"testing"
)

// numbered is a mark that counts what the scenario made: `<id 3>`, `<uuid 1>`, `<activity_log 2>`.
var numbered = regexp.MustCompile(`<[a-z_]+ \d+>`)

// Pairs binds the numbered marks of a recorded scenario to those of this run: the first time one meets
// the other the two are the same thing, and from then on neither is anything else. Their numbers alone
// would not do: a step that makes one record less than the recorded one would shift all that follow.
type Pairs struct{ ours, recorded map[string]string }

// NewPairs starts a scenario, where nothing is bound.
func NewPairs() *Pairs { return &Pairs{ours: map[string]string{}, recorded: map[string]string{}} }

// Bind pairs the marks that stand in the same place of a recorded value and of ours.
func (p *Pairs) Bind(recorded, ours any) {
	switch recorded := recorded.(type) {
	case map[string]any:
		if ours, ok := ours.(map[string]any); ok {
			for _, name := range slices.Sorted(maps.Keys(recorded)) {
				p.Bind(recorded[name], ours[name])
			}
		}
	case []any:
		if ours, ok := ours.([]any); ok {
			for i := range min(len(recorded), len(ours)) {
				p.Bind(recorded[i], ours[i])
			}
		}
	case string:
		ours, ok := ours.(string)
		if !ok || numbered.ReplaceAllString(recorded, "<>") != numbered.ReplaceAllString(ours, "<>") {
			return
		}
		marks := numbered.FindAllString(ours, -1)
		for i, mark := range numbered.FindAllString(recorded, -1) {
			if p.ours[mark] == "" && p.recorded[marks[i]] == "" {
				p.ours[mark], p.recorded[marks[i]] = marks[i], mark
			}
		}
	}
}

// BindRows pairs changed rows, the first of a table with the first of that table, so that a row too
// many in one does not shift the others.
func (p *Pairs) BindRows(recorded, ours []any) {
	tables := map[any][]any{}
	for _, row := range ours {
		table := row.(map[string]any)["table"]
		tables[table] = append(tables[table], row)
	}
	for _, row := range recorded {
		table := row.(map[string]any)["table"]
		if len(tables[table]) > 0 {
			p.Bind(row, tables[table][0])
			tables[table] = tables[table][1:]
		}
	}
}

// Recorded is a value of ours with the recorded marks in it. What no recorded mark was bound to is
// `<our id 7>`, which nothing recorded equals.
func (p *Pairs) Recorded(ours any) any {
	return walk(ours, func(text string) string {
		return numbered.ReplaceAllStringFunc(text, func(mark string) string {
			if p.recorded[mark] == "" {
				return "<our " + mark[1:]
			}
			return p.recorded[mark]
		})
	})
}

// Ours is a value of a recorded call with our marks in it, for Names.Unmark.
func (p *Pairs) Ours(t testing.TB, recorded any) any {
	t.Helper()
	return walk(recorded, func(text string) string {
		return numbered.ReplaceAllStringFunc(text, func(mark string) string {
			if p.ours[mark] == "" {
				t.Fatalf("this run has made nothing for %s", mark)
			}
			return p.ours[mark]
		})
	})
}
