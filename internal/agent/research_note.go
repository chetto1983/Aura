package agent

// researchNote is appended to the fourth search result of a run. On the lab VM (2026-12-18/19) a
// delegation rule read at the start of the turn never sent long research to a worker: the model
// decides when a question looks like one lookup, so the note arrives when it has turned long.
const researchNote = "[Aura note: this is your fourth search in this turn. If the answer still needs more searching or reading, hand the rest to ONE worker through swarm_spawn: one goal with the question, the answer format, and a source for each fact. Then answer from its report. If you are ready to answer now, ignore this note.]"

// researchNoteSuffix is what noteResearch appends to the result the model reads.
const researchNoteSuffix = "\n\n" + researchNote

const researchNoteAfter = 4

var researchTools = map[string]bool{"document_search": true, "web_search": true}

// noteResearch counts a search that ran and returns its preview, with the note on the run's
// fourth one when this agent can call swarm_spawn.
func (a *LlmAgent) noteResearch(name string, ran bool, preview string) string {
	if !ran || !researchTools[name] {
		return preview
	}
	a.researchCalls++
	if a.researchCalls != researchNoteAfter {
		return preview
	}
	if _, ok := a.registry.Get("swarm_spawn"); !ok {
		return preview
	}
	return preview + researchNoteSuffix
}
