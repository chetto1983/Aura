package telegram

import (
	"html"
	"strings"

	tgmd2html "github.com/PaulSonOfLars/gotg_md2html"
	xhtml "golang.org/x/net/html"
)

// RenderTelegramHTML converts the model's Markdown-ish answer to the subset of
// HTML accepted by the Telegram Bot API. The converter escapes raw HTML before
// adding Telegram-safe entity tags, so user/model text like "<script>" remains
// text, not markup.
func RenderTelegramHTML(s string) string {
	return tgmd2html.MD2HTMLV2(normalizeTelegramBlockMarkdown(s))
}

// RenderTelegramPushHTML renders a push as a chat answer is rendered, with every link written
// out as its words followed by its address: a push can quote a mail's subject, which its sender
// wrote, and a link there must not hide where it goes. "[words](address)" becomes
// "words (address)", one character shorter, so a chunk split for Telegram's cap still fits.
func RenderTelegramPushHTML(s string) string {
	return showLinkAddresses(RenderTelegramHTML(s))
}

// showLinkAddresses replaces each <a href> of the converter's output with its contents and,
// unless they already read as the address, the address in brackets. Every other token is
// copied as it came, so Telegram's own tags and the converter's escaping are untouched.
func showLinkAddresses(rendered string) string {
	var out, words strings.Builder
	href, inLink := "", false
	z := xhtml.NewTokenizer(strings.NewReader(rendered))
	for {
		tt := z.Next()
		if tt == xhtml.ErrorToken {
			return out.String()
		}
		raw := string(z.Raw())
		name, _ := z.TagName()
		switch {
		case tt == xhtml.StartTagToken && string(name) == "a":
			href, inLink = linkHref(z), true
			words.Reset()
		case tt == xhtml.EndTagToken && string(name) == "a" && inLink:
			inLink = false
			if words.String() != href {
				out.WriteString(" (" + html.EscapeString(href) + ")")
			}
		case inLink:
			if tt == xhtml.TextToken {
				words.Write(z.Text())
			}
			out.WriteString(raw)
		default:
			out.WriteString(raw)
		}
	}
}

func linkHref(z *xhtml.Tokenizer) string {
	for {
		key, val, more := z.TagAttr()
		if string(key) == "href" {
			return string(val)
		}
		if !more {
			return ""
		}
	}
}

func normalizeTelegramBlockMarkdown(s string) string {
	if s == "" {
		return ""
	}
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		if isMarkdownThematicBreak(line) {
			lines[i] = ""
			continue
		}
		if heading, ok := normalizeMarkdownHeading(line); ok {
			lines[i] = heading
		}
	}
	return strings.Join(lines, "\n")
}

func normalizeMarkdownHeading(line string) (string, bool) {
	trimmedLeft := strings.TrimLeft(line, " ")
	if len(line)-len(trimmedLeft) > 3 || !strings.HasPrefix(trimmedLeft, "#") {
		return line, false
	}
	hashes := 0
	for hashes < len(trimmedLeft) && trimmedLeft[hashes] == '#' {
		hashes++
	}
	if hashes > 6 {
		return line, false
	}
	if hashes < len(trimmedLeft) && trimmedLeft[hashes] != ' ' && trimmedLeft[hashes] != '\t' {
		return line, false
	}
	text := stripClosingHeadingHashes(strings.TrimSpace(trimmedLeft[hashes:]))
	if text == "" {
		return "", true
	}
	return "**" + text + "**", true
}

func stripClosingHeadingHashes(s string) string {
	s = strings.TrimRight(s, " \t")
	last := len(s) - 1
	if last < 0 || s[last] != '#' {
		return s
	}
	start := last
	for start >= 0 && s[start] == '#' {
		start--
	}
	if start < 0 || (s[start] != ' ' && s[start] != '\t') {
		return s
	}
	return strings.TrimRight(s[:start], " \t")
}

func isMarkdownThematicBreak(line string) bool {
	trimmed := strings.TrimSpace(line)
	if len(trimmed) < 3 {
		return false
	}
	marker := trimmed[0]
	if marker != '-' && marker != '*' && marker != '_' {
		return false
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] != marker {
			return false
		}
	}
	return true
}
