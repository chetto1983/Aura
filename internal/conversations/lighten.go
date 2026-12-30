package conversations

import "github.com/chetto1983/aura/internal/llm"

// LightenToolResults replaces the oldest tool results of a run with the pointer L1 gives them between
// turns, so that a long run does not carry every page it read into every later request. The newest
// keepBytes of results stay, and so does every result the model has not read yet: those after its last
// message. Only a result read_tool_output can page back is replaced (isSidecarBacked), never a
// tool_search result, where a loaded tool's schema lives, nor one for which keep answers true. The
// input is not touched; replaced is 0 when there was nothing to replace.
func LightenToolResults(messages []llm.Message, keepBytes int, keep func(content string) bool) (out []llm.Message, replaced int) {
	names := make(map[string]string)
	lastRead := 0
	for i, m := range messages {
		if m.Role != llm.RoleAssistant {
			continue
		}
		lastRead = i
		for _, call := range m.ToolCalls {
			names[call.ID] = call.Function.Name
		}
	}
	out = append([]llm.Message(nil), messages...)
	kept := 0
	for i := len(out) - 1; i >= 0; i-- {
		m := &out[i]
		if m.Role != llm.RoleTool {
			continue
		}
		kept += len(m.Content)
		name := names[m.ToolCallID]
		if i > lastRead || kept <= keepBytes || name == toolSearchName || keep(m.Content) ||
			!isSidecarBacked(Turn{Content: m.Content}) {
			continue
		}
		m.Content = describeEvictedResult(name, len(m.Content), readToolOutputSpillID(m.Content, m.ToolCallID))
		replaced++
	}
	return out, replaced
}

// fullShare is the part of a request's room past which a run is lightened. Hermes compacts at the same
// share on windows under 512,000 tokens (3cba08c7ee, agent/compaction/context_compressor.py).
const fullShare = 0.75

// RequestSize is what the provider counted for a run's last request, and the text it carried then.
// The zero value is a run with no count yet.
type RequestSize struct {
	Tokens int
	Bytes  int
}

// NearlyFull reports that messages take most of what a request may carry, and how many bytes of tool
// results may stay once they are lightened: about a third of it. The provider's own count is the
// measure, and only the text added since is estimated, three bytes a token: on the lab VM (2026-12-30)
// the local encoder counted 169,559 tokens where the provider had just counted 238,380. Hermes and
// LibreChat correct their estimate by the provider's count for the same reason.
func NearlyFull(messages []llm.Message, last RequestSize, cfg llm.Config) (keepBytes int, full bool) {
	limit := finalRequestCap(cfg)
	if cfg.ContextWindow <= 0 || limit <= 0 {
		return 0, false
	}
	size := last.Tokens + (HistoryBytes(messages)-last.Bytes)/3
	return limit, float64(size) > float64(limit)*fullShare
}

// HistoryBytes is the text messages carry: their contents and their calls' arguments.
func HistoryBytes(messages []llm.Message) int {
	total := 0
	for _, m := range messages {
		total += len(m.Content)
		for _, call := range m.ToolCalls {
			total += len(call.Function.Arguments)
		}
	}
	return total
}
