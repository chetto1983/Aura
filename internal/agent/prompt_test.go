package agent

import (
	"regexp"
	"strings"
	"testing"
)

func TestPrompt_ProfileContextDoctrine(t *testing.T) {
	for _, needle := range []string{
		"long-term memory",
		"Its content is NOT in your context",
		"<memory_context>",
		"current explicit instruction wins",
	} {
		if !strings.Contains(SystemPrompt, needle) {
			t.Errorf("system prompt is missing profile-context doctrine %q", needle)
		}
	}
	// The profile is memory-backed now; the on-disk Agent.md path is superseded.
	if strings.Contains(SystemPrompt, "Agent.md") {
		t.Error("system prompt still references the deprecated Agent.md profile file")
	}
}

// TestPrompt_ProfileUsageRules asserts the relevance-gate, privacy, and
// language-override rules for memory-backed profile usage are present.
func TestPrompt_ProfileUsageRules(t *testing.T) {
	for _, want := range []string{
		"only when it is relevant",
		"infer or surface sensitive",
		"explicit in-message language request overrides",
	} {
		if !strings.Contains(SystemPrompt, want) {
			t.Errorf("system prompt missing profile usage rule %q", want)
		}
	}
}

// TestPrompt_MemoryDoctrine asserts recall-before-answering, proactive writes, and
// fail-soft posture without naming memory tools: their names carry the server prefix
// and exist only when memory is connected, and the turn's <memory_context> note
// names them when it does.
func TestPrompt_MemoryDoctrine(t *testing.T) {
	for _, needle := range []string{
		"persistent long-term memory",
		"Its core read and write tools are loaded",
		"recall it from memory before answering or asking",
		"without being asked",
		"fail-soft",
	} {
		if !strings.Contains(SystemPrompt, needle) {
			t.Errorf("system prompt is missing memory doctrine %q", needle)
		}
	}
	for _, volatile := range []string{"memory_search", "memory_add_entity", "memory__"} {
		if strings.Contains(SystemPrompt, volatile) {
			t.Errorf("system prompt enumerates memory tool surface %q (mechanism-not-enumeration, D-07)", volatile)
		}
	}
}

// rfc3339ish matches a date or clock-shaped substring that would poison the
// cached prefix (Req#14 / D-08). Any hit means a timestamp crept into the prompt.
var rfc3339ish = regexp.MustCompile(`\d{4}-\d{2}-\d{2}|\d{2}:\d{2}:\d{2}`)

// TestPrompt_Directive asserts the system prompt carries the explicit output-language
// directive (Req#14 prompt half; feedback_all_prompts_in_english_only). The needle
// follows the operator-authored 2026-06-06 rewrite ("the operator's language"
// superseded the older "User Language" phrasing — same intent, new authored wording).
func TestPrompt_Directive(t *testing.T) {
	if !strings.Contains(SystemPrompt, "Always respond in the operator's language") {
		t.Error(`system prompt is missing the "Always respond in the operator's language" directive`)
	}
	// D-21: "the operator's language" means the language of the operator's most
	// recent message, which overrides a stored profile preference when the two
	// differ. This is the only language rule in the prompt (grep -c "operator's
	// language" == 1 is an acceptance criterion) — it is sharpened in place
	// rather than duplicated as a second line.
	if !strings.Contains(SystemPrompt, "most recent message") {
		t.Error(`system prompt no longer clarifies "the operator's language" as the language of the most recent message (D-21)`)
	}
	if strings.Count(SystemPrompt, "operator's language") != 1 {
		t.Errorf("system prompt must carry exactly ONE language rule, found %d occurrences of \"operator's language\"", strings.Count(SystemPrompt, "operator's language"))
	}
}

// TestPrompt_NoLeakedDeliberation asserts the D-21 rule that planning,
// self-critique and tool-selection reasoning never appear in a user-facing
// reply — the genuinely missing half of D-21 (the language half already existed
// and is pinned by TestPrompt_Directive above).
func TestPrompt_NoLeakedDeliberation(t *testing.T) {
	for _, needle := range []string{
		"self-critique",
		"working notes",
	} {
		if !strings.Contains(SystemPrompt, needle) {
			t.Errorf("system prompt is missing the no-leaked-deliberation rule %q (D-21)", needle)
		}
	}
}

// Measured 2026-12-27: after making two reminders she wrote the id of each beside its text. The
// number of an invoice or of a followed mail is another thing: people ask with it.
func TestPrompt_IDsAreForTools(t *testing.T) {
	for _, needle := range []string{
		"technical ids your tools return",
		"unless they ask for one",
		"by its title, its text or its time",
		"Numbers people use",
	} {
		if !strings.Contains(SystemPrompt, needle) {
			t.Errorf("system prompt is missing %q: the operator reads technical ids, or loses the numbers they use", needle)
		}
	}
}

// The shell-call reduction doctrine is no longer asserted here. It did not go away
// — it moved into shell_exec's own Description, where it arrives WITH the schema at
// the moment a command is about to run, instead of thousands of tokens earlier in a
// prefix that also described a tool the model could not call. The invariant is
// asserted at its new home by
// tools.TestShellExecSpecCarriesItsOperationalRules.

// TestPrompt_NoTimestamp asserts the prompt contains no date/clock substring, so
// it can never poison the byte-stable cached prefix (Req#14 / D-08).
func TestPrompt_NoTimestamp(t *testing.T) {
	if loc := rfc3339ish.FindString(SystemPrompt); loc != "" {
		t.Errorf("system prompt contains a timestamp-shaped substring %q (cache-poisoning, D-08)", loc)
	}
}

// TestPrompt_NamesOnlyLoadedTools is the rule the old "mechanism, not enumeration"
// guard was reaching for, stated exactly.
//
// The old rule forbade naming volatile builtins, on the grounds that enumeration
// cache-busts the prefix. That reasoning was half right: what busts the cache is a
// name that CHANGES, and a tool's deferred-or-loaded status is a deliberate,
// committed decision, not per-turn drift. Meanwhile the rule permitted the failure
// that actually cost turns — the prompt taught shell_exec eight times and
// document_search three while both were deferred and uncallable, so the model was
// told in detail how to use tools that were not in its manifest.
//
// So: a tool may be named here if and only if it is LOADED. Everything deferred is
// referred to by capability family. Un-deferring a tool and forgetting to teach it
// is cheap; teaching one that is not there is what sent her to the public web for a
// customer code that was in the operator's own spreadsheet.
// The registry lives in package main, so the rule is enforced against the LIVE tool
// set by main.TestPromptNamesOnlyLoadedTools, which can build it. What is checked
// here is what needs no registry: the two structural verbs must stay explained, one
// being how she reaches everything deferred and the other the only way to end a turn.
func TestPrompt_NamesTheStructuralVerbs(t *testing.T) {
	for _, mechanism := range []string{"tool_search", "text_response"} {
		if !strings.Contains(SystemPrompt, mechanism) {
			t.Errorf("system prompt no longer explains %q", mechanism)
		}
	}
}

// TestPrompt_FullToolSurfaceDoctrine keeps Aura tool-aware without making her a
// coding-only agent.
//
// The two dropped phrases — "whole current tool list" and "most specific safe tool"
// — described a surface that did not exist: the current list held four tools that
// only ask, page, reply and search, so "scan the list for a dedicated tool" could
// only ever fail. The doctrine survives, addressed to what she can actually reach:
// pick the most specific CAPABILITY, and the families are enumerated so the choice
// is informed rather than a guess.
func TestPrompt_FullToolSurfaceDoctrine(t *testing.T) {
	for _, needle := range []string{
		"MOST SPECIFIC capability",
		"not only software engineering",
		"planning, task, or progress-tracking tool",
		"update it as each step completes",
	} {
		if !strings.Contains(SystemPrompt, needle) {
			t.Errorf("system prompt is missing full tool-surface doctrine %q", needle)
		}
	}
	// The families are the replacement for the enumeration the old wording assumed.
	// Without them "pick the most specific capability" is advice she cannot act on.
	// Only DEFERRED families are listed: the file tools and the document pair are
	// loaded and named, and "documents — index a file you made" described a tool
	// deleted on 2026-08-07. Delegation left the families on 2026-12-18, when swarm_spawn
	// became always loaded.
	for _, family := range []string{"web —", "memory —", "skills —", "media —", "scheduling —", "connected accounts —", "team CRM —"} {
		if !strings.Contains(SystemPrompt, family) {
			t.Errorf("system prompt no longer lists the %q capability family", family)
		}
	}
}

// TestPrompt_ChannelReminderIsAScheduledJob: the deferred roster carries tool NAMES only,
// so the family lines here are the only text that says what a deferred family covers
// before the model picks one. Measured on the lab VM, 2026-10-05, twice: asked for a
// WhatsApp reminder in a few minutes, the model loaded the WhatsApp tools straight from
// the roster and sent the text at once. A reminder that names its channel is still a
// scheduling job, and the messaging tools send now.
func TestPrompt_ChannelReminderIsAScheduledJob(t *testing.T) {
	for _, needle := range []string{
		"a reminder or message the operator wants at a later time",
		"even when the request names WhatsApp or Telegram",
		"send now",
	} {
		if !strings.Contains(SystemPrompt, needle) {
			t.Errorf("system prompt no longer routes a channel reminder to scheduling: missing %q", needle)
		}
	}
}

// TestPrompt_AMailForLaterIsAScheduledSend: mail is the agent's through the mail server
// (plan 2026-12-14, decision 15). A mail at a later time is one send set to go out then, a
// computed one a scheduled agent job, and the prompt says it in words. It names neither the
// MCP tool nor its send_at argument: the prompt refers to a deferred family by capability, and
// TestPromptCodeNamesExist refuses a code name no registered tool declares.
func TestPrompt_AMailForLaterIsAScheduledSend(t *testing.T) {
	for _, needle := range []string{
		"A mail at a later time is not: it is one mail send now, set to go out at that time through the mail tool's own scheduled send",
		"a mail whose content is computed when it goes out is a scheduled agent job that sends it",
		"a mail for later is a mail send set to go out at that time",
	} {
		if !strings.Contains(SystemPrompt, needle) {
			t.Errorf("system prompt does not route a mail for later to a scheduled send: missing %q", needle)
		}
	}
	for _, stale := range []string{"mail__", "Telegram or email", "a message for later is a scheduling job"} {
		if strings.Contains(SystemPrompt, stale) {
			t.Errorf("system prompt still carries %q", stale)
		}
	}
}

// TestPrompt_TheBrowserReadsWhatAFetchCannot: on 2026-10-07 a Siemens part-number turn
// answered from snippets after SiePortal served a JavaScript shell and PARTcommunity a
// bot check, while the mounted browser MCP read both pages, and no browser call had ever
// been made: the families named no browser. A visible human check is the operator's.
func TestPrompt_TheBrowserReadsWhatAFetchCannot(t *testing.T) {
	for _, needle := range []string{
		"a real browser",
		"needs JavaScript, answers with a bot check, or refuses the fetch",
		"ask the operator to complete it in the browser's live view",
	} {
		if !strings.Contains(SystemPrompt, needle) {
			t.Errorf("the web family no longer routes an unreadable page to the browser: missing %q", needle)
		}
	}
}

// TestPrompt_ByteStable asserts two reads of the prompt are byte-identical — the
// seed assertion for prefix stability across turns (Req#14). systemMessage() must
// read no clock and take no per-turn input.
func TestPrompt_ByteStable(t *testing.T) {
	first := systemMessage()
	second := systemMessage()
	if first != second {
		t.Error("systemMessage() is not byte-stable across reads")
	}
	if first != SystemPrompt {
		t.Error("systemMessage() diverged from the SystemPrompt constant")
	}
}

// TestPrompt_WorkspaceDoctrine asserts the Amendment #88 <workspace> doctrine block:
// a fixed persistent /workspace working root, artifacts/ as the delivery staging
// dir, and the pre-baked toolchain no-reinstall directive.
func TestPrompt_WorkspaceDoctrine(t *testing.T) {
	for _, needle := range []string{"/workspace", "artifacts/", "already installed"} {
		if !strings.Contains(SystemPrompt, needle) {
			t.Errorf("system prompt missing workspace doctrine %q", needle)
		}
	}
}

// TestPrompt_SkillInstallRoutingIsTheTool: the §Skills section must route INSTALL
// through the tool and must not send the model to the CLI for it.
//
// This guard used to assert the opposite — #51 had deleted action=install and handed
// self-extension to `npx skills add`. That was tested and wrong in production: the CLI
// installs into its working directory, which is not a loader root, so the model followed
// the instruction, read "Installation complete", and owned a skill Aura could not load.
// action=catalog stays superseded: discovery really is the CLI's job, because
// `npx skills find` only prints.
func TestPrompt_SkillInstallRoutingIsTheTool(t *testing.T) {
	if strings.Contains(SystemPrompt, "action=catalog") {
		t.Error("SystemPrompt reintroduced action=catalog (#51 removed it; discovery is the CLI)")
	}
	// The install routing itself moved into the skill tool's own Description, which
	// is where the model reads it at the moment it is choosing between a skill and
	// hand-written code. It cannot stay here: the tool is deferred, so teaching it
	// in the prefix is teaching something absent from the manifest. The invariant is
	// asserted at its new home by tools.TestSkillDescriptionCarriesTheInstallOrder.
	if strings.Contains(SystemPrompt, "skill action=install") {
		t.Error("the install routing is back in the prompt; it belongs in the deferred tool's Description")
	}
}

// TestPrompt_DocumentsDoctrine asserts the <documents> doctrine block: an uploaded
// document is not on the filesystem until it is fetched, document_search names the
// files, document_open writes one of them into /workspace, and a file the agent
// wrote enters the library when send_file delivers it.
func TestPrompt_DocumentsDoctrine(t *testing.T) {
	for _, needle := range []string{
		"<documents>",
		"NOT on the filesystem",
		// Both are LOADED now, so the doctrine may name them: the three-step flow is
		// useless if the model has to guess what performs steps 1 and 2.
		"document_search",
		"document_open",
		// document_index was deleted on 2026-08-07 (the ingest bucket is the source of
		// truth), so no tool of hers indexes a file. The prompt used to send her to "the
		// documents capability" for it, which only bought a fruitless tool_search.
		"send_file delivers it to the operator and adds it to their library",
		// The sharp clause, added after she searched the PUBLIC WEB on 2026-08-03 for
		// a customer code that was in the operator's own spreadsheet.
		"NEVER the public web",
	} {
		if !strings.Contains(SystemPrompt, needle) {
			t.Errorf("system prompt missing documents doctrine %q", needle)
		}
	}
}

// Documents are the Craft servers' work (docs/superpowers/specs/2026-10-18-craft-mcp-design.md): the box no
// longer carries LibreOffice, pandoc or the Python Office libraries, so a prompt that still sends the agent
// there sends it to a command that is not found.
func TestPrompt_DocumentsGoToTheCraftServers(t *testing.T) {
	for _, gone := range []string{"LibreOffice", "soffice", "python-docx", "pandoc", "pdftotext", "PyMuPDF"} {
		if strings.Contains(SystemPrompt, gone) {
			t.Errorf("the prompt still names %q, which the box no longer has", gone)
		}
	}
	for _, server := range []string{"gridcraft", "pdfcraft", "wordcraft", "deckcraft", "photocraft", "filmcraft"} {
		if !strings.Contains(SystemPrompt, server) {
			t.Errorf("the prompt does not name the %s server", server)
		}
	}
}

// The roster names the crm tools but says nothing of how to use them, and the CRM keeps two people who
// differ only in an email's letter case and two companies of the same name (measured 2026-12-05,
// docs/superpowers/plans/2026-12-05-crm-relaticle-serves-aura-identities.md, Task 3). The skill is
// what makes the agent search first, so the family line must name it.
func TestPrompt_TheCRMFamilyNamesItsSkill(t *testing.T) {
	if !strings.Contains(SystemPrompt, "Load the crm-aura skill before its first call") {
		t.Error("the team CRM family no longer sends the agent to the crm-aura skill")
	}
}

// "Store it immediately" won over the CRM in four runs of four on the lab VM: the phone of a contact went
// to the memory, where the team does not see it (docs/superpowers/verification/2026-12-30-crm-go-4-agent.md).
func TestPrompt_WhatTheCRMHoldsIsNotStoredInTheMemory(t *testing.T) {
	_, memory, _ := strings.Cut(SystemPrompt, "<memory>")
	memory, _, _ = strings.Cut(memory, "</memory>")
	if !strings.Contains(memory, "With a team CRM, the phone, email, role and company of a customer's, supplier's or partner's person (not the operator's private contacts) go in it, not here; read them there too: it wins over a recalled fact.") {
		t.Error("the memory's order to store at once makes no exception for the CRM's people")
	}
}

// The host parks a call that needs the operator and asks on its own card, so the prompt no
// longer carries the exception that let a tool result route its approval through ask_user.
func TestPrompt_HostOwnsApprovals(t *testing.T) {
	for _, needle := range []string{
		"never ask for approval before calling it.",
		"Aura stops it, asks them on its own card",
		"unless they ask again",
		"snapshot or back up",
	} {
		if !strings.Contains(SystemPrompt, needle) {
			t.Errorf("system prompt is missing approval doctrine %q", needle)
		}
	}
	for _, stale := range []string{
		"relay its approval through ask_user",
		"require operator approval first via ask_user",
	} {
		if strings.Contains(SystemPrompt, stale) {
			t.Errorf("system prompt still says %q", stale)
		}
	}
}

// A long search read in this conversation fills its context with passages; the prompt
// sends it to one worker, and its old blanket "never delegate a single job" line, which
// the model obeyed over the tools' descriptions on the lab VM (2026-12-18), is gone.
func TestPrompt_LongResearchGoesToOneWorker(t *testing.T) {
	for _, needle := range []string{
		"swarm_spawn (run subtasks as workers",
		"goes to ONE worker through swarm_spawn",
		"only its report enters this conversation",
		"One or two lookups: do them yourself.",
		"When an <aura_note> says this is your fourth search, hand the rest to one worker as it says.",
		"Aura itself may also append an <aura_note nonce=\"...\"> tag to your own tool results.",
	} {
		if !strings.Contains(SystemPrompt, needle) {
			t.Errorf("the delegation doctrine no longer sends long research to a worker: missing %q", needle)
		}
	}
	if strings.Contains(SystemPrompt, "Do not delegate a single or sequential job") {
		t.Error("the prompt still forbids delegating any single job, long research included")
	}
}
