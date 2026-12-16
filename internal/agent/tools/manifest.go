package tools

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/chetto1983/aura/internal/llm"
)

// ManifestEntry is one row in the LLM-visible tool manifest. Deferred tools
// contribute only Name + Summary; non-deferred contribute the full Description
// + Parameters schema.
type ManifestEntry struct {
	Name        string
	Summary     string
	Description string
	Parameters  []byte
	Deferred    bool
}

// Render returns the manifest as a stable-ordered slice — alphabetical by Name
// for cache stability. Stable ordering matters: any reshuffle invalidates the
// provider-side prompt cache. See [[feedback_aura_cache_poisoning_sites_2026-05-27]].
func (r *Registry) Render() []ManifestEntry {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]ManifestEntry, 0, len(r.tools))
	for _, t := range r.tools {
		s := t.Spec()
		entry := ManifestEntry{
			Name:     s.Name,
			Summary:  s.Summary,
			Deferred: s.Deferred,
		}
		if !s.Deferred {
			entry.Description = s.Description
			entry.Parameters = []byte(s.Parameters)
		}
		out = append(out, entry)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// RenderToolDefs maps the registry to the []llm.ToolDef wire shape LlmAgent.Run
// puts in req.Tools, applying the full-promotion deferred-tool filter (Claude
// Code / OpenAI Agents parity): a deferred tool is EXCLUDED from the callable set
// entirely until tool_search loads its schema — its name must be a key in the
// per-run `activated` set to appear. This is the fix for the empty-schema footgun:
// the old code emitted every deferred tool as a callable function with an EMPTY
// parameter schema, which made the model hallucinate arguments (e.g. send_file
// {"file":...} instead of {"path":...}). A callable function with no schema is a
// trap; keeping deferred tools hidden until their schema is loaded mirrors Claude
// Code ("remain hidden until the model explicitly requests them") and matches
// Aura's own system prompt, which already tells the model deferred tools are
// "absent from the current list… discover with tool_search first".
//
// It iterates the registry directly (NOT via Render(), which strips a deferred
// tool's Description + Parameters) so a PROMOTED deferred tool ships its FULL
// Description + Parameters schema. `activated` is nil-safe: a nil map makes every
// lookup a miss, so all deferred tools are omitted. The final alphabetical sort
// is cache-stability-load-bearing (manifest.go — feedback_aura_cache_poisoning_sites):
// any reshuffle invalidates the provider-side prompt cache, so the order is fixed
// regardless of which tools are promoted.
func (r *Registry) RenderToolDefs(activated map[string]struct{}) []llm.ToolDef {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]llm.ToolDef, 0, len(r.tools))
	for _, t := range r.tools {
		s := t.Spec()
		if s.Deferred {
			if _, ok := activated[s.Name]; !ok {
				continue // hidden until tool_search promotes it (schema-load-before-call)
			}
		}
		var def llm.ToolDef
		def.Type = "function"
		def.Function.Name = s.Name
		if s.Description != "" {
			def.Function.Description = s.Description
		} else {
			def.Function.Description = s.Summary
		}
		if len(s.Parameters) > 0 {
			def.Function.Parameters = append([]byte(nil), s.Parameters...)
		}
		if s.Name == toolSearchName {
			if roster := r.deferredRosterLocked(); roster != "" {
				def.Function.Description += "\n\n" + deferredRosterHeader + "\n" + roster
			}
		}
		out = append(out, def)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Function.Name < out[j].Function.Name })
	return out
}

// deferredRosterHeader introduces the roster at the end of tool_search's definition.
const deferredRosterHeader = "Deferred tools, by source (load before calling; " +
	"one loaded earlier in this conversation stays callable):"

// DeferredRoster renders every deferred tool, grouped by source ("<namespace>__<tool>"
// prefix when present, else "built-in") and sorted, or "" when there is none.
//
// RenderToolDefs appends it to tool_search's definition, which ships in the cached tools
// prefix. It lists loaded tools too, so it does not change as tool_search promotes them: a
// roster that shrank would rewrite the tools prefix and lose the cache on every load.
//
// It sat there until 2026-08-03, when a live turn called shell_exec unloaded with the
// roster at token ~0 of a 5.8k-token prefix, and moved to the per-round tail next to the
// decision. Measured 2026-12-16 on the lab VM, that tail was paid at full price on every
// call: 19% of the input not read from the cache. The dispatch gate now answers an unloaded
// call with the schema and loads it, so a miss costs one round trip, and the tail keeps the
// rule while the names came back here (prd.md §4, 2026-12-16).
func (r *Registry) DeferredRoster() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.deferredRosterLocked()
}

// HasDeferred reports whether any registered tool is deferred.
func (r *Registry) HasDeferred() bool {
	return r.DeferredRoster() != ""
}

// deferredRosterLocked is DeferredRoster for a caller already holding r.mu. It never calls
// tool_search's Spec through the roster: the roster is built here, outside any Spec.
func (r *Registry) deferredRosterLocked() string {
	const builtin = "built-in"
	sources := map[string][]string{}
	for _, t := range r.tools {
		s := t.Spec()
		if !s.Deferred {
			continue
		}
		src := builtin
		if pre, _, ok := strings.Cut(s.Name, nsDelimiterStr); ok && pre != "" {
			src = pre
		}
		sources[src] = append(sources[src], s.Name)
	}
	if len(sources) == 0 {
		return ""
	}
	names := make([]string, 0, len(sources))
	for src := range sources {
		names = append(names, src)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, src := range names {
		tools := sources[src]
		sort.Strings(tools)
		fmt.Fprintf(&b, "- %s: %s\n", src, strings.Join(tools, ", "))
	}
	return strings.TrimRight(b.String(), "\n")
}

// ManifestEntryJSON is one tool as the offline tooling needs it: the exact fields
// searchDocument feeds to BM25 and to the embedding bank (Name, Description,
// Parameters), plus Deferred so a consumer can reproduce the frozen candidate set.
// Summary rides along for human reading only.
type ManifestEntryJSON struct {
	Name        string          `json:"name"`
	Deferred    bool            `json:"deferred"`
	Summary     string          `json:"summary,omitempty"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

// RenderJSON dumps the full specs of the live manifest.
//
// It exists because the adaptive tool-discovery dataset must derive its expected
// labels FROM the running registry instead of having them typed by hand. The frozen
// benchmark dataset was hand-written, and 8 of its 12 tool_discovery scenarios name
// tools Aura has never had (`weather_now`, `send_email`, `finance_quote`) or use the
// un-namespaced form of ones it does (`memory_add_preference` vs
// `memory__memory_add_preference`). The evaluator compares by exact string equality,
// so those scenarios can never pass under ANY ranking strategy — every arm scores the
// same zero and the benchmark cannot tell them apart. A label generated from this
// dump cannot make that mistake.
//
// Name/Description/Parameters are exactly what searchDocument consumes, so a consumer
// can rebuild a byte-identical ranking document offline.
func (r *Registry) RenderJSON() ([]byte, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	entries := make([]ManifestEntryJSON, 0, len(r.tools))
	for _, t := range r.tools {
		s := t.Spec()
		entries = append(entries, ManifestEntryJSON{
			Name:        s.Name,
			Deferred:    s.Deferred,
			Summary:     s.Summary,
			Description: s.Description,
			Parameters:  s.Parameters,
		})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })
	return json.MarshalIndent(entries, "", "  ")
}

// RenderText is a human-readable rendering of the manifest, useful for boot
// logs and `aura tools` CLI subcommand.
func (r *Registry) RenderText() string {
	var b strings.Builder
	for _, e := range r.Render() {
		if e.Deferred {
			b.WriteString("[deferred] ")
		} else {
			b.WriteString("[active]   ")
		}
		b.WriteString(e.Name)
		b.WriteString(" — ")
		b.WriteString(e.Summary)
		b.WriteByte('\n')
	}
	return b.String()
}
