package consent

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestDomainAllowedReducesAHostAsDomainsDoes(t *testing.T) {
	t.Parallel()
	c := Consent{Subjects: []Subject{{Tool: "web_fetch", Domains: []string{"go.dev", "https://www.ansa.it/", "93.184.216.34"}}}}
	for host, want := range map[string]bool{
		"go.dev":        true,
		"blog.go.dev":   true,
		"GO.DEV.":       true,
		"ansa.it":       true,
		"93.184.216.34": true,
		"example.org":   false,
		"go.dev.evil":   false,
		"xn--g-1fa.dev": false,
		"gö.dev":        false,
		"dev":           false,
		"":              false,
		"go.dev,x.org":  false,
		"2001:db8::1":   false,
		"10.0.0.1":      false,
	} {
		if got := DomainAllowed(c, "web_fetch", "", host); got != want {
			t.Errorf("DomainAllowed(%q) = %v, want %v", host, got, want)
		}
	}
	if DomainAllowed(c, "agent_browser_open", "", "go.dev") {
		t.Error("a subject the consent does not list allowed a host")
	}
	if DomainAllowed(Consent{}, "web_fetch", "", "go.dev") {
		t.Error("an empty consent allowed a host")
	}
}

func TestARefusedHostIsNamedByItsDomain(t *testing.T) {
	t.Parallel()
	if got := RefuseHost("web_fetch", "Blog.Go.Dev"); got.Domain != "go.dev" || !strings.Contains(got.Error(), "`go.dev`") ||
		!strings.HasSuffix(got.Error(), "Report it; do not retry.") {
		t.Errorf("RefuseHost(Blog.Go.Dev) = %+v %q, want it named go.dev", got, got.Error())
	}
}

// A host with no registrable domain is refused naming no domain, so its words never reach the
// run's consent log as one.
func TestARefusedHostWithNoDomainIsNamedByNone(t *testing.T) {
	t.Parallel()
	for _, host := range []string{"localhost", "*", "go.dev,evil.org", "co.uk", "", "go.dev;x"} {
		got := RefuseHost("web_fetch", host)
		if got.Domain != "" || !strings.Contains(got.Error(), "no registrable domain") || strings.Contains(got.Error(), "``") ||
			!strings.HasSuffix(got.Error(), "Report it; do not retry.") {
			t.Errorf("RefuseHost(%q) = %+v %q, want no domain and the no-domain reason", host, got, got.Error())
		}
		if host != "" && strings.Contains(got.Error(), host) {
			t.Errorf("RefuseHost(%q): reason %q repeats the host", host, got.Error())
		}
	}
}

func TestTheConsentRidesTheContext(t *testing.T) {
	t.Parallel()
	if _, ok := FromContext(context.Background()); ok {
		t.Fatal("a context outside a run carries a consent")
	}
	c, ok := FromContext(WithContext(context.Background(), Consent{TaskID: "t"}))
	if !ok || c.TaskID != "t" {
		t.Fatalf("FromContext = %+v, %v; want the run's consent", c, ok)
	}
}

func TestAnySiteBindsEveryDomainAndTheTrialDoesNotNarrowIt(t *testing.T) {
	t.Parallel()
	c := Consent{Subjects: []Subject{{Tool: "web_fetch", Domains: []string{AnySite}}}}
	for _, host := range []string{"example.org", "news.ansa.it", "93.184.216.34"} {
		if !DomainAllowed(c, "web_fetch", "", host) {
			t.Errorf("any site refused %q", host)
		}
	}
	if DomainAllowed(c, "web_fetch", "", "") || DomainAllowed(c, "agent_browser_open", "", "go.dev") {
		t.Error("any site allowed a host with no domain, or a subject it does not list")
	}
	marked := Mark([]Subject{{Tool: "web_fetch", Domains: []string{AnySite}}, {Tool: "web_fetch", Action: "x", Domains: []string{"go.dev"}}},
		[]Evidence{{Tool: "web_fetch", Domains: []string{"go.dev"}}, {Tool: "web_fetch", Action: "x", Domains: []string{"ansa.it"}}})
	if !slices.Equal(marked[0].Domains, []string{AnySite}) || !marked[0].Tried || !slices.Equal(marked[1].Domains, []string{"ansa.it", "go.dev"}) {
		t.Errorf("Mark = %+v, want * kept alone and a named subject merged", marked)
	}
}
