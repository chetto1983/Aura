package main

import (
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/mcp"
)

var (
	frontdoorSnippet = regexp.MustCompile(`(?ms)^\(aura_frontdoor\)\s*\{\n(.*?)^\}`)
	mailClientBlock  = regexp.MustCompile(`(?ms)^\thandle /MailClient/\* \{\n.*?^\t\}\n`)
	// mailClientSection adds the comment above the block, which names the directives it explains.
	mailClientSection = regexp.MustCompile(`(?ms)^\t# The mail client: .*?^\thandle /MailClient/\* \{\n.*?^\t\}\n`)
	cookieStrip       = regexp.MustCompile("header_up Cookie `([^`]+)` \"\"")
)

// mailClientSignIn is every /MailClient request but a read of a signed message-file link.
const mailClientSignIn = "\t@mailClientSignIn {\n\t\tnot {\n\t\t\tmethod GET HEAD\n\t\t\tpath /MailClient/api/message-file/*\n\t\t}\n\t}\n"

// goferInstanceRefused keeps the browser off the routes where Aura and the PIM hand Gofer the
// provider apps and the PIM's accounts.
const goferInstanceRefused = "\thandle /MailClient/instance/* {\n\t\trespond 404\n\t}\n"

// withoutMailClientBlock is a Caddyfile minus the mail client's forward_auth, the one place a
// proxy-level sign-in is allowed: it signs a person into Gofer, never into the cockpit.
func withoutMailClientBlock(caddyfile string) string {
	return mailClientSection.ReplaceAllString(strings.ReplaceAll(caddyfile, "\r\n", "\n"), "")
}

// Both frontdoors send /MailClient to Gofer with the person Aura signed in, in this order: a
// forged assertion is dropped, Aura is asked, Gofer gets the request without the cockpit's
// session cookies. Order inside `route` is the order Caddy runs it. Only reads of signed
// message-file links skip forward_auth: the message frame sends no cookie, and each link
// carries its own owner, session and expiry.
func TestFrontdoorsSignTheMailClientInThroughAura(t *testing.T) {
	root := repoRootForTest(t)
	for _, file := range []string{"caddy/Caddyfile", "caddy/Caddyfile.domain"} {
		t.Run(file, func(t *testing.T) {
			config := strings.ReplaceAll(readProjectFile(t, root, file), "\r\n", "\n")
			frontdoor := frontdoorSnippet.FindStringSubmatch(config)
			if len(frontdoor) != 2 {
				t.Fatalf("%s has no (aura_frontdoor) snippet", file)
			}
			block := mailClientBlock.FindString(frontdoor[1])
			if block == "" {
				t.Fatalf("%s: (aura_frontdoor) has no handle /MailClient/* block", file)
			}
			catchAll := strings.LastIndex(frontdoor[1], "\treverse_proxy aura:9080 {")
			if strings.Index(frontdoor[1], block) > catchAll || !strings.Contains(frontdoor[1], "redir /MailClient /MailClient/ 308") {
				t.Fatalf("%s: the mail client must be routed before the cockpit catch-all", file)
			}
			// Gofer's instance routes take a shared secret, never a browser's request.
			if !strings.Contains(frontdoor[1], goferInstanceRefused) {
				t.Fatalf("%s: (aura_frontdoor) must answer 404 for /MailClient/instance/*:\n%s", file, frontdoor[1])
			}
			if !strings.Contains(frontdoor[1], mailClientSignIn) || strings.Count(block, "forward_auth") != 1 {
				t.Fatalf("%s: forward_auth must skip exactly GET and HEAD of /MailClient/api/message-file/*:\n%s", file, frontdoor[1])
			}
			at := 0
			for _, step := range []string{
				"route {",
				"request_header -" + agui.MailEdgeIdentityHeader,
				"forward_auth @mailClientSignIn aura:9080 {",
				"uri " + strings.TrimPrefix(mailEdgeIdentityRoute, "GET "),
				"copy_headers " + agui.MailEdgeIdentityHeader,
				"reverse_proxy aura-gofer:8090 {",
				"header_up Cookie ",
			} {
				next := strings.Index(block[at:], step)
				if next < 0 {
					t.Fatalf("%s: %q missing or out of order in:\n%s", file, step, block)
				}
				at += next + len(step)
			}
		})
	}
}

func TestFrontdoorCookieStripDropsOnlyTheCockpitSession(t *testing.T) {
	root := repoRootForTest(t)
	cases := []struct{ header, want string }{
		{"__Host-authula.session_token=s1; gofer_session=g1", "gofer_session"},
		{"theme=dark; __Host-authula.session_token=s1; gofer_session=g1", "theme gofer_session"},
		{"gofer_session=g1; __Host-authula.session_token=s1", "gofer_session"},
		{"__Host-authula.session_token=s1", ""},
		{"__Host-authula.a=1;__Host-authula.b=2;gofer_session=g1", "gofer_session"},
		{"gofer_session=g1; note=__Host-authula.session_token", "gofer_session note"},
		{"x__Host-authula=1; gofer_session=g1", "x__Host-authula gofer_session"},
	}
	for _, file := range []string{"caddy/Caddyfile", "caddy/Caddyfile.domain"} {
		match := cookieStrip.FindStringSubmatch(readProjectFile(t, root, file))
		if len(match) != 2 {
			t.Fatalf("%s: no header_up Cookie regex", file)
		}
		strip := regexp.MustCompile(match[1]) // Caddy's header replace is Go RE2's ReplaceAllString.
		for _, c := range cases {
			request := &http.Request{Header: http.Header{"Cookie": {strip.ReplaceAllString(c.header, "")}}}
			var names []string
			for _, cookie := range request.Cookies() {
				names = append(names, cookie.Name)
			}
			if want := strings.Fields(c.want); !slices.Equal(names, want) {
				t.Fatalf("%s: %q leaves %v, want %v", file, c.header, names, want)
			}
		}
	}
}

func TestComposeSignsGoferInBehindTheEdge(t *testing.T) {
	root := repoRootForTest(t)
	gofer := composeServiceBlock(t, readProjectFile(t, root, "compose.yaml"), "aura-gofer")
	for _, want := range []string{
		"GOFER_BASE_URL: https://${AURA_PUBLIC_HOST:-localhost}/MailClient",
		"GOFER_EDGE_IDENTITY_HEADER: " + agui.MailEdgeIdentityHeader,
		"GOFER_EDGE_IDENTITY_AUDIENCE: " + mcp.MailEdgeAudience,
	} {
		if !hasActiveEnvLine(gofer, want) {
			t.Fatalf("aura-gofer is missing %q:\n%s", want, gofer)
		}
	}
}

// One secret opens Gofer's instance routes: Aura hands over the provider apps with it and the PIM
// its accounts, at the address the import route answers on.
func TestComposeSharesGoferAdminSecret(t *testing.T) {
	compose := readProjectFile(t, repoRootForTest(t), "compose.yaml")
	for service, wants := range map[string][]string{
		"aura":       {"AURA_GOFER_ADMIN_SECRET: ${AURA_GOFER_ADMIN_SECRET:-}"},
		"aura-gofer": {"GOFER_ADMIN_SECRET: ${AURA_GOFER_ADMIN_SECRET:-}"},
		"aura-pim-mcp": {
			"CALENDAR_MCP_CalendarMcp__GoferImport__Url: http://aura-gofer:8090/MailClient",
			"CALENDAR_MCP_CalendarMcp__GoferImport__Secret: ${AURA_GOFER_ADMIN_SECRET:-}",
		},
	} {
		block := composeServiceBlock(t, compose, service)
		for _, want := range wants {
			if !hasActiveEnvLine(block, want) {
				t.Fatalf("%s is missing %q:\n%s", service, want, block)
			}
		}
	}
}
