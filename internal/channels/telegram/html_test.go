package telegram

import (
	"strings"
	"testing"
)

func TestRenderTelegramHTMLEscapesRawTagsAndKeepsAllowedFormatting(t *testing.T) {
	got := RenderTelegramHTML("*bold* _italic_ `code` <script>&")
	for _, want := range []string{"<b>bold</b>", "<i>italic</i>", "<code>code</code>", "&lt;script&gt;&amp;"} {
		if !strings.Contains(got, want) {
			t.Fatalf("RenderTelegramHTML missing %q in %q", want, got)
		}
	}
}

func TestRenderTelegramHTMLNormalizesUnsupportedBlockMarkdown(t *testing.T) {
	got := RenderTelegramHTML("Ecco le notizie:\n\n---\n\n### Auto contro un cancello\nDettaglio.\n\n### Meteo\nSole.\n\n---")

	for _, bad := range []string{"###", "---"} {
		if strings.Contains(got, bad) {
			t.Fatalf("RenderTelegramHTML leaked block markdown marker %q in %q", bad, got)
		}
	}
	for _, want := range []string{"<b>Auto contro un cancello</b>", "<b>Meteo</b>", "Dettaglio.", "Sole."} {
		if !strings.Contains(got, want) {
			t.Fatalf("RenderTelegramHTML missing %q in %q", want, got)
		}
	}
}

// A push quotes text its sender chose, such as a mail's subject, so no link hides its address:
// the words stay, the address follows them, and a link already showing its address is left alone.
func TestRenderTelegramPushHTMLShowsEveryLinksAddress(t *testing.T) {
	got := RenderTelegramPushHTML("**Fattura** pronta: [paga qui](https://evil.example/pay?a=1&b=2) e [https://ok.example](https://ok.example)")
	if strings.Contains(got, "<a ") {
		t.Fatalf("a link still hides its address in %q", got)
	}
	for _, want := range []string{"<b>Fattura</b>", "paga qui (https://evil.example/pay?a=1&amp;b=2)", "e https://ok.example"} {
		if !strings.Contains(got, want) {
			t.Fatalf("RenderTelegramPushHTML missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, "https://ok.example (https://ok.example)") {
		t.Fatalf("a link showing its address got it twice in %q", got)
	}
}

func TestRenderTelegramPushHTMLKeepsFormattingInsideALink(t *testing.T) {
	got := RenderTelegramPushHTML("[**qui**](https://evil.example)")
	if strings.Contains(got, "**") || !strings.Contains(got, "qui</b>") || !strings.HasSuffix(got, "</b> (https://evil.example)") {
		t.Fatalf("RenderTelegramPushHTML = %q", got)
	}
}
