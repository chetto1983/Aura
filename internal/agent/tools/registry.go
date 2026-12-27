package tools

import "slices"

// Without returns a FRESH registry holding every tool in parent EXCEPT those whose
// Spec().Name is listed in names. The parent registry is never mutated (it is
// immutable for the lifetime of a run — spec.go), so a derived registry that drops
// a tool (e.g. swarm_spawn for swarm workers per D-08/D-10, or swarm_spawn for an
// agent_job child per D-13) can be built per call without touching the parent.
//
// Promoted out of internal/swarm so internal/cron can consume it without importing
// internal/swarm (D-24 forbids that import; OQ2 carve-out).
//
// Its tool_search sees tools registered after Without returns too (workerRegistry re-adds
// swarm_spawn when depth allows).
func Without(parent *Registry, names ...string) *Registry {
	return Only(parent, func(spec Spec) bool { return !slices.Contains(names, spec.Name) })
}

// Only is Without by a rule: a FRESH registry holding the tools of parent that keep accepts.
//
// The parent's tool_search is replaced by one bound to the derived registry: the copied
// instance would keep searching the parent, offering schemas of tools this registry cannot
// dispatch. Its index builds on first search.
func Only(parent *Registry, keep func(Spec) bool) *Registry {
	out := NewRegistry()
	for _, t := range parent.All() {
		if !keep(t.Spec()) {
			continue
		}
		if _, isSearch := t.(*ToolSearch); isSearch {
			t = &ToolSearch{Registry: out}
		}
		out.Register(t)
	}
	return out
}
