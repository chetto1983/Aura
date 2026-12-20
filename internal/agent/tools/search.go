package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
)

// ToolSearch is the built-in hook tool that lets the LLM fetch full specs of
// deferred tools. The pattern mirrors Claude Code's ToolSearch behavior: the
// model sees only Name+Summary by default, then calls `tool_search` with a
// `select:<name>,<name>` argument or a free-text query to load the full
// Description+Parameters into context.
//
// Resolution is exact names first, lexical ranking second (see match). Both are
// in-process and allocation-cheap: discovery costs no network call, so it cannot
// fail, cannot go stale against a sidecar, and cannot vary between two identical
// queries. It replaced an embedding ranker that cost 330-440 ms per query and
// answered 50% of the measured production queries correctly against this one's 96%
// — dense retrieval wins on corpora of hundreds of tools, and this one holds 54.
//
// This is a NON-DEFERRED tool — always visible — so the model can find it without
// recursion.
type ToolSearch struct {
	Registry *Registry

	mu     sync.Mutex
	bm25   *bm25Index      // lexical index over the deferred retrieval documents
	specs  []Spec          // bm25-aligned deferred specs (sorted by Name)
	byName map[string]Tool // bm25-aligned name -> tool
}

const defaultMaxResults = 5

// InvalidateIndex signals that the deferred tool set may have changed (an MCP
// reconnect advertised new specs). It stays a ZERO-ARG signal (the bridge seam is
// unchanged) and now costs one dropped pointer: the next search rebuilds the whole
// index over the current deferred set, which is a few hundred microseconds of pure
// CPU. The incremental-delta bookkeeping it used to carry existed only because a
// rebuild meant re-embedding every tool over the network.
func (ts *ToolSearch) InvalidateIndex() {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.bm25 = nil
	ts.specs = nil
	ts.byName = nil
}

type toolSearchArgs struct {
	Query      string `json:"query"`
	MaxResults *int   `json:"max_results"`
}

func (ts *ToolSearch) Spec() Spec {
	params := json.RawMessage(`{
  "type": "object",
  "properties": {
    "query": {
      "type": "string",
      "description": "Either 'select:Name1,Name2' to load specific tools by name, or a natural-language phrase matched by keyword against deferred tool names, summaries, and argument names. Example: a phrase like 'search the current web for prices or news' or 'send a file to the user'; or 'select:web_fetch,web_search' to load specific tools by exact name."
    },
    "max_results": {
      "type": "integer",
      "description": "Optional cap on the number of keyword matches returned (default 5, must be greater than zero). Ignored for 'select:' queries, which are never capped."
    }
  },
  "required": ["query"]
}`)
	return Spec{
		Name:        "tool_search",
		Summary:     "Load full specifications for deferred tools by name or keyword.",
		Description: toolSearchLeadIn,
		Parameters:  params,
		Deferred:    false,
	}
}

// toolSearchLeadIn states the contract rather than suggesting it. The soft form —
// "some tools are not provided upfront; use this tool to discover them" — left the
// model to find the rule by breaking it: knowing perfectly well that a tool like
// fs_write exists, it called it straight, guessed the argument names, and was
// refused. Measured on a live turn 2026-08-03, writing and re-reading one 8-byte
// file cost FOUR model calls and 33,393 tokens, two of them spent entirely on
// "the tool is now loaded, let me call it again with the correct parameter names".
// One wasted round trip per distinct tool, per conversation.
//
// So the cost of a direct call is spelled out where the model reads it, in the
// imperative, before it can pay it once.
const toolSearchLeadIn = "# Tool discovery\n\n" +
	"Your manifest does NOT list every tool you have. The rest are deferred: their schemas load on demand, " +
	"which is what keeps the manifest small enough to stay cached between turns.\n\n" +
	"CALL `tool_search` FIRST for any tool you do not see in your manifest — including one you are confident " +
	"exists and whose name you already know. A deferred tool called before its schema is loaded is REFUSED: " +
	"it does not run, its side effect does not happen, and the turn is spent. Guessing the argument names " +
	"never works; it only costs a round trip.\n\n" +
	"Use 'select:Name1,Name2' when you know the names — several at once, uncapped — or a natural-language phrase " +
	"ranked over deferred tool names, summaries, and argument names when you do not. Load everything the task " +
	"will need in ONE call rather than one search per tool."

// noMatchOrientation is the fixed no-result reply (amendment #49, retargeted #52/D-41).
//
// An empty ranking is NOT proof the capability is missing: a lexical ranker misses every
// phrasing that shares no word with the tool. Measured 2026-10-06 on the live stack, an
// Italian reminder request (TestRetrievalKeywordsRecoverLiveStackMisses) ranked nothing
// while `task` was listed in the roster, and this reply then sent the model to install a skill — its old list even
// named "recurring workflows", which IS task. So the roster comes first: the model reads
// the deferred names and loads by select:. Only when none fits is it a capability gap,
// and the find-skills-aura skill is the designed path for that, loaded on demand
// (prd.md §14, 2026-10-03), so the reply names the call that loads it.
//
// This is the CAPABILITY-GAP path (no tool matched the query) — distinct from the
// NAMING path (a select: named a tool that is not registered), which reports the bad
// name and the closest registered ones.
const noMatchOrientation = "no matching tools. " +
	"Keyword matching misses phrasings that share no word with a tool, so read the list under \"" + deferredRosterHeader +
	"\" in tool_search's description first: " +
	"if one fits, load it with tool_search 'select:<name>'. " +
	"Only if none fits is the capability missing. If it is a packaged task family (spreadsheets, documents, file formats, integrations), " +
	"load the find-skills-aura skill (skill action=use name=find-skills-aura): it teaches how to discover and install skills from the open ecosystem — " +
	"installable skills ship tested instructions and bundled scripts that beat ad-hoc code."

// nsDelimiterStr is the "<namespace>__<tool>" delimiter from the mcptools
// namespacing (08.1-03). It is duplicated as a literal here, NOT imported, because
// package tools must not depend on internal/agent/mcptools (import cycle); a 2-char
// delimiter is a stable cross-package contract, not shared state.
const nsDelimiterStr = "__"

// The roster of deferred tools is not part of this constant Description: the Registry
// appends it when it renders tool_search's definition (Registry.DeferredRoster), so Spec()
// never touches the Registry and cannot recurse into itself.

// Execute resolves the query to matching deferred specs and returns their full
// Description + Parameters as the result text. On a successful match it ALSO promotes
// the loaded tools: the matched names ride the result Meta under MetaActivatedTools,
// which the runner reads to make them callable (with their schema) on the next turn —
// the schema-load-before-call parity (a deferred tool is hidden from the callable set
// until tool_search loads it here). The no-match orientation and unknown-name paths
// load nothing and therefore set no promotion Meta.
func (ts *ToolSearch) Execute(ctx context.Context, raw json.RawMessage) (ToolResult, error) {
	var args toolSearchArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return ToolResult{}, fmt.Errorf("tool_search args: %w", err)
	}
	q := strings.TrimSpace(args.Query)
	if q == "" {
		return ToolResult{}, fmt.Errorf("tool_search: query is required")
	}

	limit := defaultMaxResults
	if args.MaxResults != nil {
		if *args.MaxResults <= 0 {
			return ToolResult{}, fmt.Errorf("tool_search: max_results must be greater than zero")
		}
		limit = *args.MaxResults
	}

	matches, unknown, byName := ts.match(q, limit)
	if len(matches) == 0 {
		if len(unknown) > 0 {
			// NAMING error, not a capability gap: the tools the model asked for do
			// not exist under those names. Say which, and what does exist.
			return NewResult(ctx, unknownNameReport(unknown))
		}
		// Orientation tail (amendment #49): the no-result moment IS the capability
		// gap — route the model into the skills system instead of ad-hoc code. The
		// string is a fixed literal (per-turn result, not a manifest surface; no
		// cache invariant rides on it).
		return NewResult(ctx, noMatchOrientation)
	}

	var b strings.Builder
	// A partially-good select: loads what exists AND reports what does not, FIRST:
	// several full specs overflow the preview cap and page out to the sidecar, so a
	// report appended after them is the part the model never reads.
	if len(unknown) > 0 {
		b.WriteString(unknownNameReport(unknown))
		b.WriteString("\n")
	}
	// Naming a tool and describing a capability are different questions, so they get
	// different answers for a match that needs no loading (D-03/D-05).
	//
	// select: asked for a SCHEMA by name — render it whether or not it is deferred,
	// in request order, so the model reads back exactly what it asked for. Refusing
	// it the schema because the tool happens to be in the manifest would push it to
	// guess argument names, the one thing the lead-in promises never works.
	//
	// A ranked capability query asked WHAT EXISTS. An always-loaded match is answered
	// with a pointer, not a re-render: its schema is already verbatim in the manifest,
	// and duplicating it on every search that grazes one is pure token waste.
	names := make([]string, 0, len(matches))
	if byName {
		for _, t := range matches {
			spec := t.Spec()
			b.WriteString(RenderSpec(spec))
			if spec.Deferred {
				names = append(names, spec.Name)
			}
		}
	} else {
		var deferred, loaded []Spec
		for _, t := range matches {
			if spec := t.Spec(); spec.Deferred {
				deferred = append(deferred, spec)
			} else {
				loaded = append(loaded, spec)
			}
		}
		if len(loaded) > 0 {
			b.WriteString(alwaysLoadedReport(loaded))
			b.WriteString("\n")
		}
		for _, spec := range deferred {
			names = append(names, spec.Name)
			b.WriteString(RenderSpec(spec))
		}
	}
	// A select of many large deferred specs can exceed the preview cap; route
	// through the shared spillover helper so big manifests page via the sidecar.
	res, err := NewResult(ctx, b.String())
	if err != nil {
		return res, err
	}
	// Full-promotion parity: attach the loaded tool names on the result Meta so the
	// runner promotes them into the callable set (MetaActivatedTools). Set on BOTH the
	// select: and free-text success paths (they share this tail); NOT on the no-match
	// orientation or unknown-name paths, which return earlier having loaded nothing.
	// This is the schema-load-before-call parity: a deferred tool becomes callable next
	// turn only after tool_search has loaded its schema here.
	// Only DEFERRED names are promoted. An always-loaded tool is already callable,
	// and the grant is bounded (maxPromotedDeferredTools, LRU): spending a slot on a
	// tool that is in the manifest anyway would evict one that is not.
	if len(names) == 0 {
		return res, nil
	}
	if res.Meta == nil {
		m := ToolResultMeta{}
		res.Meta = &m
	}
	(*res.Meta)[MetaActivatedTools] = names
	return res, nil
}

// alwaysLoadedReport answers for tools that matched but need no loading. It states
// the one thing the model has to do differently — call it, do not search again —
// because the alternative reply it used to get here was noMatchOrientation, which
// told it the capability did not exist and sent it off to install a skill.
func alwaysLoadedReport(specs []Spec) string {
	var b strings.Builder
	b.WriteString("Already active in your manifest - call these directly, no loading needed:\n")
	for _, s := range specs {
		fmt.Fprintf(&b, "- %s: %s\n", s.Name, s.Summary)
	}
	return b.String()
}

// RenderSpec is the one rendering of a deferred tool's schema for the model. It
// is shared because tool_search is no longer the only place a schema is handed
// over: the dispatch gate, which refuses a deferred tool called before its schema
// was read, answers with the schema itself rather than with instructions to go
// and fetch it — so both surfaces must produce the identical shape, or the model
// learns two formats for one thing.
func RenderSpec(s Spec) string {
	return fmt.Sprintf("## %s\n%s\n\nParameters:\n%s\n\n", s.Name, s.Description, string(s.Parameters))
}

// match resolves a query to tools, in two layers.
//
// Layer 1 is exact name resolution and is uncapped: `select:a,b`, and equally a
// bare phrase whose every token is a registered tool name — the model reads the
// full name list off this tool's own description, so it routinely writes the four
// names it wants as free text and must get those four tools, not a top-5 ranking.
// Names it got wrong come back as `unknown`, never silently dropped; explainUnknown
// says what each one was taken for.
//
// Layer 2 is the BM25 ranking over deferred tools, capped to limit. There is no
// layer 3, and no error: discovery is in-process, so the only two outcomes are
// tools and an empty result, and an empty result is a capability gap.
func (ts *ToolSearch) match(q string, limit int) (matches []Tool, unknown []unknownName, byName bool) {
	if sel, ok := strings.CutPrefix(q, "select:"); ok {
		found, missing := ts.resolveNames(strings.Split(sel, ","))
		found, unknown = ts.explainUnknown(found, missing)
		return found, unknown, true
	}
	if names, ok := ts.asNameList(q); ok {
		found, _ := ts.resolveNames(names)
		return found, nil, true
	}
	return ts.rankFreeText(q, limit), nil, false
}

// unknownName is a select: entry that names no registered tool, with what the reply
// offers instead: the registered names it resembles, or the tool loaded in its place.
type unknownName struct {
	name    string
	near    []string
	standIn string
}

// explainUnknown decides what each unregistered select: entry was meant to be. One that
// shares a token with a registered name is a misspelling: the reply names the closest
// ones and loads nothing, so the spelling error stays visible. One that shares none is
// a capability word — the system prompt's family labels read as names, and on
// 2026-10-05 4 of the 11 select: calls on the lab VM carried "scheduling", three of
// them paying a second search before `task` loaded. Its best ranked match loads in its
// place; suggesting it instead would still cost that second call.
func (ts *ToolSearch) explainUnknown(found []Tool, missing []string) ([]Tool, []unknownName) {
	unknown := make([]unknownName, 0, len(missing))
	for _, n := range missing {
		u := unknownName{name: n, near: ts.nearestNames(n)}
		if len(u.near) == 0 {
			if best, ok := ts.standInFor(n); ok {
				u.standIn = best.Spec().Name
				if !slices.ContainsFunc(found, func(t Tool) bool { return t.Spec().Name == u.standIn }) {
					found = append(found, best)
				}
			}
		}
		unknown = append(unknown, u)
	}
	return found, unknown
}

// standInFor picks the tool a capability word loads. A word Aura's own retrieval
// vocabulary declares for a tool goes to that tool before any ranked match: measured on
// 2026-12-20, "reminder" ranked Gofer's mail__update_event first (its short document
// takes a `reminders` argument) over task, the scheduler the system prompt's
// "scheduling — background tasks and reminders" family means.
func (ts *ToolSearch) standInFor(word string) (Tool, bool) {
	ranked := ts.rankFreeText(word, len(ts.Registry.All()))
	if len(ranked) == 0 {
		return nil, false
	}
	w := strings.ToLower(word)
	for _, t := range ranked {
		if slices.Contains(retrievalKeywords[t.Spec().Name], w) {
			return t, true
		}
	}
	return ranked[0], true
}

// asNameList reports whether every token of a free-text query is a registered tool
// name. It requires ALL of them: one ordinary word means the model wrote a
// capability phrase that happens to mention a tool, which is a ranking query.
func (ts *ToolSearch) asNameList(q string) ([]string, bool) {
	fields := strings.FieldsFunc(q, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n'
	})
	if len(fields) == 0 {
		return nil, false
	}
	for _, f := range fields {
		if _, ok := ts.Registry.Get(f); !ok {
			return nil, false
		}
	}
	return fields, true
}

// resolveNames splits requested names into the tools that exist and the names that
// do not. Order follows the request so the model reads back what it asked for.
func (ts *ToolSearch) resolveNames(names []string) (found []Tool, unknown []string) {
	for _, n := range names {
		n = strings.TrimSpace(n)
		if n == "" {
			continue
		}
		if t, ok := ts.Registry.Get(n); ok {
			found = append(found, t)
			continue
		}
		unknown = append(unknown, n)
	}
	return found, unknown
}

// unknownNameReport explains that a requested name is not registered, and what was done
// instead. A misspelled name is a naming error the model can fix on the next call;
// routing it to the skills-install orientation instead is wrong advice, and it was given
// in production for two tools that existed.
func unknownNameReport(unknown []unknownName) string {
	var b strings.Builder
	for _, u := range unknown {
		fmt.Fprintf(&b, "%q is not a registered tool.", u.name)
		switch {
		case u.standIn != "":
			fmt.Fprintf(&b, " Read as a capability it matches %s, loaded below.", u.standIn)
		case len(u.near) > 0:
			fmt.Fprintf(&b, " Closest registered names: %s.", strings.Join(u.near, ", "))
		}
		b.WriteString("\n")
	}
	return b.String()
}

const nearestNameSuggestions = 3

// nearestNames ranks registered names by how many tokens they share with the
// requested one, reusing the ranker's own tokenizer — a misspelling usually keeps
// the namespace and the verb ("memory__memory_add_entty"), and that is exactly what
// token overlap recovers. Names sharing nothing are not suggested.
func (ts *ToolSearch) nearestNames(want string) []string {
	if ts.Registry == nil {
		return nil
	}
	wantTokens := tokenize(want)
	type scored struct {
		name    string
		overlap int
	}
	var candidates []scored
	for _, t := range ts.Registry.All() {
		name := t.Spec().Name
		if name == toolSearchName {
			continue
		}
		have := tokenize(name)
		overlap := 0
		for _, w := range wantTokens {
			if slices.Contains(have, w) {
				overlap++
			}
		}
		if overlap > 0 {
			candidates = append(candidates, scored{name: name, overlap: overlap})
		}
	}
	sort.SliceStable(candidates, func(a, b int) bool {
		if candidates[a].overlap != candidates[b].overlap {
			return candidates[a].overlap > candidates[b].overlap
		}
		return candidates[a].name < candidates[b].name
	})
	out := make([]string, 0, nearestNameSuggestions)
	for _, c := range candidates[:min(nearestNameSuggestions, len(candidates))] {
		out = append(out, c.name)
	}
	return out
}

// rankFreeText ranks the deferred tools lexically and returns the top-limit. The
// index is built once and reused until an MCP mount invalidates it, so a query
// costs a scan of 54 short documents and nothing else.
func (ts *ToolSearch) rankFreeText(query string, limit int) []Tool {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.ensureIndexLocked()
	if len(ts.specs) == 0 {
		return nil
	}
	ranked := ts.bm25.rank(query)
	if len(ranked) > limit {
		ranked = ranked[:limit]
	}
	out := make([]Tool, 0, len(ranked))
	for _, score := range ranked {
		if tool, ok := ts.byName[ts.specs[score.doc].Name]; ok {
			out = append(out, tool)
		}
	}
	return out
}

// ensureIndexLocked builds the retrieval index if it is missing. Specs are
// sorted by Name so equal scores break deterministically: the same query returns
// the same order for the lifetime of a registry.
//
// The corpus is the WHOLE registry, not just the deferred slice. Deferral is not a
// fixed property of a tool: an MCP server under the D-27 ceiling earns an
// always-loaded manifest slot at mount (bridge_deferral.go), so the same tool is
// deferred in one deployment and loaded in the next. Indexing only the deferred set
// tied findability to that slot arithmetic, and on 2026-08-31 memory took slot 2
// (21670baff) and fell out of this index: `tool_search("memory")` answered "no
// matching tools" and sent the model off to install a skill for a capability sitting
// in its own manifest. Discovery answers what EXISTS; whether the schema still needs
// loading is a property of the answer, not a filter on the question.
//
// tool_search itself is the one exclusion: the model is already holding it.
func (ts *ToolSearch) ensureIndexLocked() {
	if ts.bm25 != nil {
		return
	}
	all := ts.Registry.All()
	sort.Slice(all, func(i, j int) bool {
		return all[i].Spec().Name < all[j].Spec().Name
	})
	ts.specs = nil
	ts.byName = make(map[string]Tool, len(all))
	for _, tool := range all {
		spec := tool.Spec()
		if spec.Name == toolSearchName {
			continue
		}
		ts.specs = append(ts.specs, spec)
		ts.byName[spec.Name] = tool
	}
	ts.bm25 = newBM25Index(ts.specs)
}
