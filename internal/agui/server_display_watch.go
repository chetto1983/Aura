package agui

import (
	"encoding/json"
	"strings"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/mailfollow"
	"github.com/chetto1983/aura/internal/multimodal"
)

// server_display_watch.go shows a person the text an assistant turn records from someone else. It
// reaches the model framed as untrusted data; the cockpit shows it without the frame or its
// escaping. A watched mail's lines are attacker text (spec 2026-10-31-mail-calendar-watch-design.md
// §5.7), and the cockpit renders an assistant turn as Markdown, images and links included, so
// they go in a code fence: plain text, as §5.6 requires. The fence's language, "quoted", has the cockpit
// draw and copy it as ordinary words (web/src/chat/quoted.ts), and speech read it. A delegated worker's or a scheduled run's
// report renders as it did before its record was framed (2026-11-28).

func displayRecord(content string) (text, undelivered string) {
	return agent.ShowRecord(content, plainTextBlock)
}

// undeliveredOn names the channel the push of m's record failed on, "" for any other turn. The cockpit
// says it in the reader's language, so the text it is given does not.
func undeliveredOn(m llm.Message) string {
	if m.Role != llm.RoleAssistant {
		return ""
	}
	_, undelivered := displayRecord(m.Content)
	return undelivered
}

// toldFollows is what the sweep that wrote m told, nil for any other turn.
func toldFollows(m llm.Message) []mailfollow.Told {
	var told []mailfollow.Told
	if m.Role != llm.RoleAssistant || json.Unmarshal([]byte(agent.FollowRecord(m.Content)), &told) != nil {
		return nil
	}
	return told
}

// plainTextBlock fences text with a fence longer than any it holds, so no line can close it.
func plainTextBlock(text string) string {
	fence := "```"
	for strings.Contains(text, fence) {
		fence += "`"
	}
	return fence + multimodal.QuotedLanguage + "\n" + text + "\n" + fence
}
