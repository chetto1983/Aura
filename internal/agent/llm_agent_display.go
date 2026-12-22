package agent

import (
	"github.com/chetto1983/aura/internal/agent/display"
	"github.com/chetto1983/aura/internal/llm"
)

// deriveDisplay turns a completed tool run into a typed display.Payload while
// accumulating its sources into the per-run registry (D-05). It is the live emit site
// for the source list + the aura.display CUSTOM event: it delegates to the SHARED
// display.NormalizeToolPreview, which decodes the model-visible result preview (the same
// preview the runner persists, so the D-06 replay re-derive at projectMessages is
// identical by construction — Pitfall 4) and runs the normalizer with the per-run
// registry.
//
// Only exact known tool shapes are recognized; every other tool (and any decode
// failure) returns (nil, false) so the event keeps its raw card (D-FALLBACK) and the
// registry is untouched. The returned Payload is non-nil only when recognized.
func (a *LlmAgent) deriveDisplay(in display.PreviewInput) (*display.Payload, bool) {
	if a.sources == nil {
		return nil, false
	}
	p, ok := display.NormalizeToolPreview(in, a.sources)
	if !ok {
		return nil, false
	}
	out := p
	return &out, true
}

// seedSources lists again the sources this turn's earlier run found: an approval ends a run
// and its answer starts another, which must go on with the same numbers. A new question starts
// its list empty (display.TurnSources).
func (a *LlmAgent) seedSources(rows []llm.Message) {
	turn := display.NewTurnSources()
	calls := make(map[string]llm.ToolCall)
	for _, m := range rows {
		turn = turn.After(m)
		a.sources = turn.List
		for _, call := range m.ToolCalls {
			calls[call.ID] = call
		}
		call, ok := calls[m.ToolCallID]
		if m.Role != llm.RoleTool || !ok {
			continue
		}
		_, _ = a.deriveDisplay(display.PreviewInput{
			ToolCallID: call.ID, ToolName: call.Function.Name,
			Arguments: call.Function.Arguments, ResultPreview: PlainToolOutput(m.Content),
		})
	}
}
