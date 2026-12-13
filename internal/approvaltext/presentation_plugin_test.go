package approvaltext

import (
	"maps"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/packs"
	"github.com/chetto1983/aura/internal/plugins"
)

const pluginApprovalDigest = "2222222222222222222222222222222222222222222222222222222222222222"

func pluginReview() plugins.Review {
	return plugins.Review{
		Ref: "chetto1983/broker-analysis-mcp/broker-analysis", Commit: "0123456789abcdef0123456789abcdef01234567",
		Name: "broker-analysis", Version: "0.1.1", Format: packs.FormatAgentPlugins,
		Skills: []plugins.SkillEntry{{Name: "broker-report"}, {Name: "broker-risk"}},
		Connectors: []plugins.Connector{
			{Name: "broker-analysis", Placement: plugins.PlacementBox, Command: "uvx",
				Args: []string{"--from", "git+https://github.com/chetto1983/broker-analysis-mcp@v0.1.1", "broker-analysis-mcp"}},
			{Name: "broker-cloud", Placement: plugins.PlacementRemote, URL: "https://broker.example/mcp"},
		},
		SkippedConnectors: []packs.Skipped{{Name: "memory", Reason: "reserved by recipe:memory"}},
	}
}

func derived(key, question string) (Presentation, bool) {
	return LineCard(key, question, pluginApprovalDigest)
}

// The card the plugin backend writes derives into one param per line, and only that card
// does: the params are what the cockpit and Telegram render in the operator's language.
func TestDerivePluginInstallAndRemove(t *testing.T) {
	t.Parallel()
	install, err := pluginReview().Question(pluginApprovalDigest)
	if err != nil {
		t.Fatal(err)
	}
	p, ok := derived(PluginInstallKey, install)
	if !ok || p.Key != PluginInstallKey {
		t.Fatalf("install card derived %+v %v", p, ok)
	}
	if want := map[string]string{
		"plugin":     `"broker-analysis" "0.1.1"`,
		"source":     "chetto1983/broker-analysis-mcp/broker-analysis@0123456789abcdef0123456789abcdef01234567",
		"skills":     `(2): "broker-report", "broker-risk"`,
		"connectors": `(2): "broker-analysis" (box): "uvx" "--from" "git+https://github.com/chetto1983/broker-analysis-mcp@v0.1.1" "broker-analysis-mcp"; "broker-cloud" (remote): "https://broker.example/mcp"`,
		"skipped":    `(1): "memory" — "reserved by recipe:memory"`,
		"mcp":        "enabled",
		"notes":      "(0): none",
		"digest":     pluginApprovalDigest,
	}; !maps.Equal(p.Params, want) {
		t.Errorf("install params = %#v", p.Params)
	}

	rec := plugins.Record{Name: "broker-analysis", Version: "0.1.1", Ref: pluginReview().Ref, Commit: pluginReview().Commit,
		Skills: []plugins.SkillEntry{{Name: "broker-report"}}, Connectors: []string{"broker-analysis"}}
	removal, err := plugins.RemovalQuestion(rec, true, pluginApprovalDigest)
	if err != nil {
		t.Fatal(err)
	}
	p, ok = derived(PluginRemoveKey, removal)
	if !ok || p.Key != PluginRemoveKey {
		t.Fatalf("removal card derived %+v %v", p, ok)
	}
	if p, ok := derived(PluginInstallKey, removal); ok {
		t.Errorf("a removal card read as an install derived %+v", p)
	}
	if p.Params["data"] != "deleted in your box" || p.Params["connectors"] != `(1): "broker-analysis"` || p.Params["digest"] != pluginApprovalDigest {
		t.Errorf("removal params = %#v", p.Params)
	}
}

// A question that is not exactly the card — a forged second line, another digest, a card the
// backend cut short — keeps no presentation and renders verbatim.
func TestDerivePluginInstallRejectsForgedLines(t *testing.T) {
	t.Parallel()
	install, err := pluginReview().Question(pluginApprovalDigest)
	if err != nil {
		t.Fatal(err)
	}
	forged := strings.Replace(install, "\nskills ", "\nsource: evil/repo@main\nskills ", 1)
	otherDigest := strings.Replace(install, pluginApprovalDigest, strings.Repeat("3", 64), 1)
	truncated := strings.Replace(install, "\nnotes (0): none", "\n… (truncated)", 1)
	for name, question := range map[string]string{"two source lines": forged, "another digest": otherDigest, "a truncated card": truncated} {
		if p, ok := derived(PluginInstallKey, question); ok {
			t.Errorf("%s derived %+v", name, p)
		}
	}
}

func TestRenderItalianPluginInstall(t *testing.T) {
	t.Parallel()
	review := pluginReview()
	review.MCPDisabled = ""
	install, err := review.Question(pluginApprovalDigest)
	if err != nil {
		t.Fatal(err)
	}
	p, ok := derived(PluginInstallKey, install)
	if !ok {
		t.Fatal("install card derived nothing")
	}
	want := "Approva l'installazione del plugin?\n" +
		`plugin: "broker-analysis" "0.1.1"` + "\n" +
		"origine: chetto1983/broker-analysis-mcp/broker-analysis@0123456789abcdef0123456789abcdef01234567\n" +
		`competenze (2): "broker-report", "broker-risk"` + "\n" + //nolint:misspell // Italian, not English "competence".
		`connettori (2): "broker-analysis" (box): "uvx" "--from" "git+https://github.com/chetto1983/broker-analysis-mcp@v0.1.1" "broker-analysis-mcp"; "broker-cloud" (remote): "https://broker.example/mcp"` + "\n" +
		`saltati (1): "memory" — "reserved by recipe:memory"` + "\n" +
		"mcp: attivo\n" +
		"note (0): nessuno\n" +
		"sha256: " + pluginApprovalDigest
	if got := RenderItalian(p, "fallback"); got != want {
		t.Errorf("RenderItalian =\n%s\nwant\n%s", got, want)
	}

	review.MCPDisabled = "mcp.json resolves outside the plugin"
	review.Connectors = nil
	review.Skills = make([]plugins.SkillEntry, 23)
	for i := range review.Skills {
		review.Skills[i] = plugins.SkillEntry{Name: "s" + strings.Repeat("x", i)}
	}
	install, err = review.Question(pluginApprovalDigest)
	if err != nil {
		t.Fatal(err)
	}
	p, ok = derived(PluginInstallKey, install)
	if !ok {
		t.Fatal("the second install card derived nothing")
	}
	got := RenderItalian(p, "fallback")
	// The card's words inside a list stay as it wrote them: only whole values are translated.
	for _, want := range []string{"\nconnettori (0): nessuno\n", ", and 3 more\n", "\nmcp: disattivato — \"mcp.json resolves outside the plugin\"\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("RenderItalian misses %q:\n%s", want, got)
		}
	}

	rec := plugins.Record{Name: "broker-analysis", Version: "0.1.1", Ref: review.Ref, Commit: review.Commit}
	for deleteData, want := range map[bool]string{true: "dati del plugin: eliminati nel tuo box", false: "dati del plugin: conservati"} {
		removal, err := plugins.RemovalQuestion(rec, deleteData, pluginApprovalDigest)
		if err != nil {
			t.Fatal(err)
		}
		p, ok := derived(PluginRemoveKey, removal)
		if !ok {
			t.Fatal("removal card derived nothing")
		}
		got := RenderItalian(p, "fallback")
		if !strings.HasPrefix(got, "Approva la rimozione del plugin?\n") || !strings.Contains(got, "\n"+want+"\n") {
			t.Errorf("removal (data deleted %v) =\n%s", deleteData, got)
		}
	}
}

// The task cancel card derives one param per line and renders in Italian; the same lines read
// as another card, with a line missing, or bound to another digest, derive nothing.
func TestDeriveTaskCancelCard(t *testing.T) {
	t.Parallel()
	question := "Approve cancelling a task not scheduled in this chat?\ntask: 019f9349-e0e5-77cc-9639-804bcf88b968\nkind: reminder\n" +
		"schedule: at\nnext run: none\npayload: {\"text\": \"call Monica\"}\nsha256: " + pluginApprovalDigest
	p, ok := derived(TaskCancelKey, question)
	if !ok || p.Key != TaskCancelKey || p.Params["next"] != "none" || p.Params["payload"] != `{"text": "call Monica"}` {
		t.Fatalf("task cancel card derived %+v %v", p, ok)
	}
	want := "Approva l'annullamento di un'attività non pianificata in questa chat?\nattività: 019f9349-e0e5-77cc-9639-804bcf88b968\ntipo: reminder\n" +
		"pianificazione: at\nprossima esecuzione: nessuna\ncontenuto: {\"text\": \"call Monica\"}\nsha256: " + pluginApprovalDigest
	if got := RenderItalian(p, question); got != want {
		t.Fatalf("italian =\n%s\nwant\n%s", got, want)
	}
	if p, ok := derived(PluginInstallKey, question); ok {
		t.Fatalf("a task card read as a plugin card derived %+v", p)
	}
	if p, ok := derived(TaskCancelKey, strings.Replace(question, "schedule: at\n", "", 1)); ok {
		t.Fatalf("a card with a line missing derived %+v", p)
	}
	if p, ok := LineCard(TaskCancelKey, question, strings.Repeat("3", 64)); ok {
		t.Fatalf("a card bound to another digest derived %+v", p)
	}
}

// Telegram translates only the words a card owns. A task payload is the operator's own text, so a
// payload that happens to end like a plugin list ("): none") stays verbatim.
func TestRenderItalianKeepsATaskPayloadVerbatim(t *testing.T) {
	t.Parallel()
	question := "Approve cancelling a task not scheduled in this chat?\ntask: t-1\nkind: reminder\nschedule: at\n" +
		"next run: none\npayload: tasks (0): none\nsha256: " + pluginApprovalDigest
	p, ok := derived(TaskCancelKey, question)
	if !ok {
		t.Fatal("the task card derived nothing")
	}
	if got := RenderItalian(p, question); !strings.Contains(got, "\ncontenuto: tasks (0): none\n") {
		t.Fatalf("italian rewrote the payload:\n%s", got)
	}
}

// The agent_job's consent card derives into its params, and Telegram renders it in Italian with
// one subject per line; its own words are translated, its bindings kept as written.
func TestTheConsentCardRendersInItalian(t *testing.T) {
	t.Parallel()
	question := strings.Join([]string{
		"Approve this scheduled agent_job and the destructive tools its runs may use?",
		"goal: [aura-misura] summarise go.dev",
		"schedule: once",
		"first run: 02/12 07:30 (Europe/Rome)",
		"tools: - calendar__send_email (recipients: a@x.it); - board delete",
		"sha256: " + pluginApprovalDigest,
	}, "\n")
	p, ok := derived(ScheduledConsentKey, question)
	if !ok || p.Params["when"] != "02/12 07:30 (Europe/Rome)" {
		t.Fatalf("presentation = %+v, %v", p, ok)
	}
	want := strings.Join([]string{
		"Approva questa attività pianificata e gli strumenti distruttivi che le sue esecuzioni possono usare?",
		"obiettivo: [aura-misura] summarise go.dev",
		"pianificazione: una volta",
		"prima esecuzione: 02/12 07:30 (Europe/Rome)",
		"strumenti:",
		"- calendar__send_email (destinatari: a@x.it)",
		"- board delete",
		"sha256: " + pluginApprovalDigest,
	}, "\n")
	if got := RenderItalian(p, question); got != want {
		t.Fatalf("Italian card:\n%s\nwant:\n%s", got, want)
	}
	if got := RenderItalian(p, question); strings.Contains(got, " \n") {
		t.Errorf("Italian card has a line ending in a space:\n%q", got)
	}
	if Brief(p) != "scheduled agent_job: [aura-misura] summarise go.dev" {
		t.Fatalf("brief = %q", Brief(p))
	}
	daily := strings.Replace(question, "schedule: once", `schedule: cron "0 21 * * *"`, 1)
	if p, ok := derived(ScheduledConsentKey, daily); !ok || !strings.Contains(RenderItalian(p, daily), "pianificazione: Alle 21:00, ogni giorno (0 21 * * *)") {
		t.Fatalf("a daily card reads %q", RenderItalian(p, daily))
	}
	forged := strings.Replace(question, "goal: [aura-misura] summarise go.dev", "tools: - shell_exec", 1)
	if _, ok := derived(ScheduledConsentKey, forged); ok {
		t.Fatal("a card with a forged line derived")
	}
	withOpenLine := strings.Replace(question, "\nsha256: ", "\ncan send data to any site: none\nsha256: ", 1)
	if _, ok := derived(ScheduledConsentKey, withOpenLine); ok {
		t.Fatal("a card with the retired open-egress line derived")
	}
}

// A task whose runs take no destructive action still gets its card, and Telegram says so.
func TestACardWithNothingDestructiveSaysSo(t *testing.T) {
	t.Parallel()
	question := strings.Join([]string{
		"Approve this scheduled agent_job and the destructive tools its runs may use?",
		"goal: [aura-misura] read the news",
		"schedule: once",
		"first run: 02/12 07:30 (Europe/Rome)",
		"tools: none",
		"sha256: " + pluginApprovalDigest,
	}, "\n")
	p, ok := derived(ScheduledConsentKey, question)
	if !ok || p.Params["tools"] != "none" {
		t.Fatalf("presentation = %+v, %v", p, ok)
	}
	if got := RenderItalian(p, question); !strings.Contains(got, "\nstrumenti: nessuno, le sue esecuzioni non usano azioni distruttive\nsha256: ") {
		t.Fatalf("Italian card:\n%s\nwant the line saying its runs use no destructive action", got)
	}
}

// The mcp_server removal card derives into its three lines and renders in Italian.
func TestLineCardMCPRemove(t *testing.T) {
	t.Parallel()
	question := "Approve MCP server removal?\n" +
		"server: \"maps\"\n" +
		"runs: \"https://mapstools.googleapis.com/mcp\"\n" +
		"credentials deleted: none\n" +
		"sha256: " + pluginApprovalDigest
	p, ok := derived(MCPRemoveKey, question)
	if !ok || p.Params["server"] != `"maps"` || p.Params["credentials"] != "none" {
		t.Fatalf("LineCard = %#v, %v", p, ok)
	}
	it := RenderItalian(p, "fallback")
	if !strings.HasPrefix(it, "Approva la rimozione del server MCP?\nserver: \"maps\"\nesegue: ") ||
		!strings.Contains(it, "credenziali eliminate: nessuna") {
		t.Fatalf("RenderItalian = %q", it)
	}
}
