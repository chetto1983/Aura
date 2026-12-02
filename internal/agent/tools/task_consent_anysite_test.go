package tools

import (
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/consent"
)

// A task whose goal needs sites it cannot name (the day's news) declares its URL tool for any
// site, "*", and the card says so on the open-egress line (spec 2026-12-01, egress subjects, "Any
// site (operator, 2026-12-02)").

func TestAStarMixedWithDomainsIsRefusedAtSchedule(t *testing.T) {
	t.Parallel()
	for name, tools := range map[string]string{
		"in one entry":   `[{"tool":"web_fetch","domains":["*","go.dev"]}]`,
		"across entries": `[{"tool":"web_fetch","domains":["*"]},{"tool":"web_fetch","domains":["go.dev"]}]`,
	} {
		tool, store, _ := consentTool()
		review, err := tool.ReviewCall(trialCtx(t), agentJobArgs(tools))
		if err == nil || !strings.Contains(err.Error(), `mix "*" (any site) with named sites`) ||
			!strings.Contains(err.Error(), "Nothing was scheduled") || review.Needed || store.creates != 0 {
			t.Errorf("%s: review = %+v, %v; want a refusal of * mixed with domains", name, review, err)
		}
	}
	tool, _, _ := consentTool()
	review, err := tool.ReviewCall(trialCtx(t), agentJobArgs(`[{"tool":"shell_exec","domains":["*"]}]`))
	if err == nil || !strings.Contains(err.Error(), `shell_exec opens no URL, so it takes no domains in tools, "*" (any site) included`) || review.Needed {
		t.Errorf("* on a tool that opens no URL: review = %+v, %v; want a refusal", review, err)
	}
	review, err = tool.ReviewCall(trialCtx(t), agentJobArgs(`[{"tool":"web_fetch","domains":["*","*"]}]`))
	if err != nil || !review.Needed {
		t.Errorf("* declared twice: review = %+v, %v; want one card", review, err)
	}
}

func TestAStarRecipientIsRefusedAtSchedule(t *testing.T) {
	t.Parallel()
	tool, store, _ := consentTool()
	review, err := tool.ReviewCall(trialCtx(t), agentJobArgs(`[{"tool":"calendar__send_email","recipients":["*"]}]`))
	if err == nil || !strings.Contains(err.Error(), `a recipient is never "*"`) ||
		!strings.Contains(err.Error(), "Nothing was scheduled") || review.Needed || store.creates != 0 {
		t.Fatalf("review = %+v, %v; want a refusal of a * recipient", review, err)
	}
}

func TestAnAnySiteSubjectShowsTheOpenEgressLine(t *testing.T) {
	t.Parallel()
	tool, store, _ := consentTool(consent.Evidence{Tool: "web_fetch", Domains: []string{"ansa.it", "go.dev"}})
	ctx := trialCtx(t)
	raw := agentJobArgs(`[{"tool":"web_fetch","domains":[" * "]},{"tool":"shell_exec"},{"tool":"lookup"}]`)
	review, err := tool.ReviewCall(ctx, raw)
	if err != nil || !review.Needed {
		t.Fatalf("review = %+v, %v", review, err)
	}
	lines := strings.Split(review.Question, "\n")
	if lines[4] != "tools: ✓ web_fetch (any site); ⚠ shell_exec; ⚠ lookup" || lines[5] != "can send data to any site: web_fetch, shell_exec" {
		t.Fatalf("card:\n%s\nwant web_fetch reading any site and on the open-egress line", review.Question)
	}
	italian := approvaltext.RenderItalian(review.Presentation, "fallback")
	if !strings.Contains(italian, "✓ web_fetch (qualunque sito)") || !strings.Contains(italian, "può inviare dati a qualunque sito: web_fetch, shell_exec") ||
		strings.Contains(italian, "domini: *") {
		t.Fatalf("Italian card:\n%s\nwant web_fetch reading qualunque sito, with no *", italian)
	}
	subjects := cardConsent(t, review.ExecuteArgs)
	if !slices.Equal(subjects[0].Domains, []string{consent.AnySite}) || !subjects[0].Tried {
		t.Fatalf("card consent = %+v, want web_fetch bound to * alone, the trial's domains not narrowing it", subjects)
	}
	if _, err := tool.Execute(WithApprovedCalls(ctx, []ApprovedCall{acceptCard(review)}), review.ExecuteArgs); err != nil {
		t.Fatal(err)
	}
	if got := store.inputs[0].Consent[0].Domains; !slices.Equal(got, []string{"*"}) {
		t.Fatalf("stored domains = %v, want {*}", got)
	}
}
