package agent

import (
	"slices"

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
// and its answer starts another, which must go on with the same numbers. A new question ends
// the history with a user message, so its list starts empty.
func (a *LlmAgent) seedSources(hist []llm.Message) {
	turn := hist
	for i, m := range slices.Backward(hist) {
		if m.Role == llm.RoleUser {
			turn = hist[i+1:]
			break
		}
	}
	calls := make(map[string]llm.ToolCall)
	for i := range turn {
		for _, call := range turn[i].ToolCalls {
			calls[call.ID] = call
		}
		call, ok := calls[turn[i].ToolCallID]
		if turn[i].Role != llm.RoleTool || !ok {
			continue
		}
		_, _ = a.deriveDisplay(display.PreviewInput{
			ToolCallID: call.ID, ToolName: call.Function.Name,
			Arguments: call.Function.Arguments, ResultPreview: PlainToolOutput(turn[i].Content),
		})
	}
}
