package approvaltext

import (
	"slices"
	"strings"
)

// maxCardLineBytes bounds one line of a line card, which the plugin backend caps at 3500 bytes
// in all (internal/plugins card.go) and the task cancel card well under that.
const maxCardLineBytes = 4096

// cardLine is one line of a line card after its header: the param it derives into, the English
// prefix the card writes, and the Italian one Telegram renders.
type cardLine struct {
	param, prefix, italian string
}

// lineCard is an approval question written as a header, one `prefix: value` line per param and
// a closing `sha256: <digest>` line.
type lineCard struct {
	key, header, italianHeader string
	lines                      []cardLine
}

// pluginCards mirror plugins.Review.Question and plugins.RemovalQuestion line by line.
var pluginCards = []lineCard{
	{
		key: PluginInstallKey, header: "Approve plugin install?", italianHeader: "Approva l'installazione del plugin?",
		lines: []cardLine{
			{"plugin", "plugin: ", "plugin: "},
			{"source", "source: ", "origine: "},
			{"skills", "skills ", "competenze "}, //nolint:misspell // "competenze" is the Italian plural of "competenza", not English "competence".
			{"connectors", "connectors ", "connettori "},
			{"skipped", "skipped ", "saltati "},
			{"mcp", "mcp: ", "mcp: "},
			{"notes", "notes ", "note "},
		},
	},
	{
		key: PluginRemoveKey, header: "Approve plugin removal?", italianHeader: "Approva la rimozione del plugin?",
		lines: []cardLine{
			{"plugin", "plugin: ", "plugin: "},
			{"source", "source: ", "origine: "},
			{"skills", "skills ", "competenze "}, //nolint:misspell // "competenze" is the Italian plural of "competenza", not English "competence".
			{"connectors", "connectors ", "connettori "},
			{"data", "plugin data: ", "dati del plugin: "},
		},
	},
}

// taskCancelCards mirror the task tool's cancel approval (tools.taskCancelQuestion).
var taskCancelCards = []lineCard{{
	key:           TaskCancelKey,
	header:        "Approve cancelling a task not scheduled in this chat?",
	italianHeader: "Approva l'annullamento di un'attività non pianificata in questa chat?",
	lines: []cardLine{
		{"task", "task: ", "attività: "},
		{"kind", "kind: ", "tipo: "},
		{"schedule", "schedule: ", "pianificazione: "},
		{"next", "next run: ", "prossima esecuzione: "},
		{"payload", "payload: ", "contenuto: "},
	},
}}

// scheduledConsentCards mirror the task tool's agent_job card (tools.consentQuestion): what the
// task does, when, and the destructive subjects its runs may use, each a "- " line with the
// recipients of a send, or "none" when its runs take no destructive action.
var scheduledConsentCards = []lineCard{{
	key:           ScheduledConsentKey,
	header:        "Approve this scheduled agent_job and the destructive tools its runs may use?",
	italianHeader: "Approva questa attività pianificata e gli strumenti distruttivi che le sue esecuzioni possono usare?",
	lines: []cardLine{
		{"goal", "goal: ", "obiettivo: "},
		{"schedule", "schedule: ", "pianificazione: "},
		{"when", "first run: ", "prima esecuzione: "},
		// No space after the Italian label: italianConsentTools starts the subjects on their own line.
		{"tools", "tools: ", "strumenti:"},
	},
}}

// mcpRemoveCards mirror the mcp_server tool's removal card (tools.mcpRemoveQuestion).
var mcpRemoveCards = []lineCard{{
	key:           MCPRemoveKey,
	header:        "Approve MCP server removal?",
	italianHeader: "Approva la rimozione del server MCP?",
	lines: []cardLine{
		{"server", "server: ", "server: "},
		{"runs", "runs: ", "esegue: "},
		{"credentials", "credentials deleted: ", "credenziali eliminate: "},
	},
}}

func cardFor(key string) (lineCard, bool) {
	for _, card := range slices.Concat(pluginCards, taskCancelCards, scheduledConsentCards, mcpRemoveCards) {
		if card.key == key {
			return card, true
		}
	}
	return lineCard{}, false
}

// LineCard is the presentation of the line card key names, read from the question its tool
// wrote and bound to digest. A question that is not exactly that card (a forged line, another
// digest, a card the backend cut short) has none.
func LineCard(key, question, digest string) (Presentation, bool) {
	card, ok := cardFor(key)
	got := strings.Split(question, "\n")
	if !ok || digest == "" || len(got) != len(card.lines)+2 || got[0] != card.header || got[len(got)-1] != "sha256: "+digest {
		return Presentation{}, false
	}
	params := map[string]string{"digest": digest}
	for i, line := range card.lines {
		value, ok := strings.CutPrefix(got[i+1], line.prefix)
		if !ok {
			return Presentation{}, false
		}
		params[line.param] = value
	}
	p := Presentation{Key: card.key, Params: params}
	return p, Valid(p)
}

func cardLimits(key string) map[string]int {
	card, ok := cardFor(key)
	if !ok {
		return nil
	}
	limits := map[string]int{"digest": maxShortParamBytes}
	for _, line := range card.lines {
		limits[line.param] = maxCardLineBytes
	}
	return limits
}

func cardRequired(key string) []string {
	card, _ := cardFor(key)
	required := []string{"digest"}
	for _, line := range card.lines {
		required = append(required, line.param)
	}
	return required
}

func renderCardItalian(p Presentation) string {
	card, _ := cardFor(p.Key)
	lines := []string{card.italianHeader}
	for _, line := range card.lines {
		lines = append(lines, line.italian+italianCardValue(line.param, p.Params[line.param]))
	}
	return strings.Join(append(lines, "sha256: "+p.Params["digest"]), "\n")
}

// italianCardValue translates the words a card owns: an empty plugin list, the mcp state, what
// happens to the plugin's data, a task's schedule, a task with no next run and an MCP server with
// no stored credential. Words inside a list stay as the card
// wrote them, beside the plugin's own quoted strings, and every other value (a task's payload
// above all, the operator's own text) is rendered verbatim.
func italianCardValue(param, value string) string {
	switch param {
	case "mcp":
		if value == "enabled" {
			return "attivo"
		}
		if reason, ok := strings.CutPrefix(value, "disabled — "); ok {
			return "disattivato — " + reason
		}
	case "data":
		switch value {
		case "kept":
			return "conservati"
		case "deleted in your box":
			return "eliminati nel tuo box"
		}
	case "next", "credentials":
		if value == "none" {
			return "nessuna"
		}
	case "schedule":
		return italianCadence(value)
	case "tools":
		return italianConsentTools(value)
	case "skills", "connectors", "skipped", "notes":
		if count, ok := strings.CutSuffix(value, "): none"); ok {
			return count + "): nessuno"
		}
	}
	return value
}

// italianConsentTools puts each subject of a consent card on its own line and translates the
// words the card owns. A subject's recipients are canonical (no space, no parenthesis:
// tools.declaredSubjects refuses any other), so the card's words are the only match. A card whose
// runs take no destructive action says so on the label's line.
func italianConsentTools(value string) string {
	if value == "none" {
		return " nessuno, le sue esecuzioni non usano azioni distruttive"
	}
	value = strings.ReplaceAll(value, " (recipients: ", " (destinatari: ")
	return "\n" + strings.ReplaceAll(value, "; ", "\n")
}
