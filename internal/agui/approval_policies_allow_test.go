package agui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/approvalgrants"
	"github.com/chetto1983/aura/internal/approvalpolicies"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/gateway"
)

const (
	allowRoute = "/api/approvals/policies/allow"
	sendTool   = "mail__send_message"
)

// ruleBook keeps the rules and the "always" answers as the two tables do, and each write in order.
type ruleBook struct {
	mu                 sync.Mutex
	rules              map[string]approvalpolicies.Policy
	always             map[string]string // to the grant's title
	writes             []string
	clearErr, grantErr error
	granting           func() // runs just before a grant is written
}

func ruleKey(identity, tool, action string) string { return identity + "|" + tool + "|" + action }

func newRuleBook() *ruleBook {
	return &ruleBook{rules: map[string]approvalpolicies.Policy{}, always: map[string]string{}}
}

type ruleRows struct{ *ruleBook }

func (b ruleRows) Set(_ context.Context, id, tool, action string, p approvalpolicies.Policy, _ string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.writes = append(b.writes, "set "+string(p))
	b.rules[ruleKey(id, tool, action)] = p
	return nil
}

func (b ruleRows) Clear(_ context.Context, id, tool, action string) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.clearErr != nil {
		return false, b.clearErr
	}
	b.writes = append(b.writes, "clear")
	_, had := b.rules[ruleKey(id, tool, action)]
	delete(b.rules, ruleKey(id, tool, action))
	return had, nil
}

func (b ruleRows) List(context.Context, string) ([]approvalpolicies.Row, error) { return nil, nil }

func (b ruleRows) Get(_ context.Context, id, tool, action string) (gateway.Policy, bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	p, ok := b.rules[ruleKey(id, tool, action)]
	return gateway.Policy(p), ok, nil
}

type alwaysRows struct{ *ruleBook }

func (b alwaysRows) Grant(_ context.Context, id, tool, action, title, grantedBy string) error {
	if b.granting != nil {
		b.granting()
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.grantErr != nil {
		return b.grantErr
	}
	b.writes = append(b.writes, "grant by "+grantedBy)
	b.always[ruleKey(id, tool, action)] = title
	return nil
}

func (b alwaysRows) Has(_ context.Context, id, tool, action string) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	_, ok := b.always[ruleKey(id, tool, action)]
	return ok, nil
}

func (b alwaysRows) List(context.Context, string) ([]approvalgrants.Grant, error) { return nil, nil }

func (b alwaysRows) Revoke(_ context.Context, id, tool, action string) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	_, had := b.always[ruleKey(id, tool, action)]
	delete(b.always, ruleKey(id, tool, action))
	return had, nil
}

func rulesServer(book *ruleBook, profile config.RuntimeProfile, registered ...tools.Tool) *Server {
	gw := gateway.New(profile, nil)
	gw.SetPolicyStore(ruleRows{book})
	gw.SetGrantStore(alwaysRows{book})
	s := NewServer(nil, nil, ServerConfig{})
	s.SetApprovalPolicyStore(ruleRows{book})
	s.SetApprovalGrantStore(alwaysRows{book})
	s.SetPolicyTools(registeredTools(registered))
	s.SetToolStanding(gw)
	return s
}

func allowTool(t *testing.T, s *Server, identity, tool string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(map[string]string{"tool": tool})
	if err != nil {
		t.Fatal(err)
	}
	return policyRequest(t, s, http.MethodPost, allowRoute, string(body), identity)
}

func wantAnswer(t *testing.T, rec *httptest.ResponseRecorder, want gateway.Standing) {
	t.Helper()
	if got := strings.TrimSpace(rec.Body.String()); rec.Code != http.StatusOK || got != `{"answer":"`+string(want)+`"}` {
		t.Fatalf("allow = %d %s, want %q", rec.Code, got, want)
	}
}

func TestAllowToolRunsWhatAsksByNature(t *testing.T) {
	for name, rule := range map[string]approvalpolicies.Policy{
		"no rule": "", "asked first": approvalpolicies.PolicyAsk, "forbidden": approvalpolicies.PolicyDeny,
	} {
		t.Run(name, func(t *testing.T) {
			book := newRuleBook()
			if rule != "" {
				book.rules[ruleKey(toolsPerson, sendTool, "")] = rule
			}
			book.rules[ruleKey(toolsOther, sendTool, "")] = approvalpolicies.PolicyDeny
			s := rulesServer(book, config.ProfileSingleUserHardened, mailTools()...)
			wantAnswer(t, allowTool(t, s, toolsPerson, sendTool), gateway.StandingRuns)
			if got := strings.Join(book.writes, ", "); got != "clear, grant by "+toolsPerson {
				t.Errorf("writes = %s", got)
			}
			if title := book.always[ruleKey(toolsPerson, sendTool, "")]; title != "Send a message" || len(book.always) != 1 {
				t.Errorf("always = %v, want the person's own with the tool's title", book.always)
			}
			if len(book.rules) != 1 || book.rules[ruleKey(toolsOther, sendTool, "")] != approvalpolicies.PolicyDeny {
				t.Errorf("rules = %v, want only the other person's, untouched", book.rules)
			}
			wantAnswer(t, allowTool(t, s, toolsPerson, sendTool), gateway.StandingRuns)
			if len(book.always) != 1 {
				t.Errorf("always after a second press = %v", book.always)
			}
		})
	}
}

func TestAllowToolThatRunsByNatureOnlyLosesItsRule(t *testing.T) {
	book := newRuleBook()
	book.rules[ruleKey(toolsPerson, "mail__list_events", "")] = approvalpolicies.PolicyAsk
	s := rulesServer(book, config.ProfileSingleUserHardened, mailTools()...)
	wantAnswer(t, allowTool(t, s, toolsPerson, "mail__list_events"), gateway.StandingRuns)
	if len(book.rules) != 0 || len(book.always) != 0 {
		t.Fatalf("rules = %v, always = %v; want neither", book.rules, book.always)
	}
}

func TestAllowToolWhereGrantsDoNotApply(t *testing.T) {
	message := specTool{Name: "chat__post", MCPServer: "chat", Mutating: true, Destructive: true, DeclaresMessage: true}
	for profile, want := range map[config.RuntimeProfile]gateway.Standing{
		config.ProfileDev:              gateway.StandingAsks,
		config.ProfileServerProduction: gateway.StandingForbidden,
	} {
		book := newRuleBook()
		wantAnswer(t, allowTool(t, rulesServer(book, profile, message), toolsPerson, "chat__post"), want)
		if len(book.always) != 0 {
			t.Errorf("%s: always = %v, want none", profile, book.always)
		}
	}
}

func TestAllowToolRefusesWhatIsNoConnectorTool(t *testing.T) {
	book := newRuleBook()
	s := rulesServer(book, config.ProfileSingleUserHardened, mailTools()...)
	for body, want := range map[string]int{
		`{`:                                    http.StatusBadRequest,
		`{}`:                                   http.StatusBadRequest,
		`{"tool":""}`:                          http.StatusBadRequest,
		`{"tool":["mail__send_message"]}`:      http.StatusBadRequest,
		`{"tool":"ghost__send"}`:               http.StatusNotFound,
		`{"tool":"shell_exec"}`:                http.StatusNotFound,
		`{"tool":"send_message"}`:              http.StatusNotFound,
		`{"tool":"mail"}`:                      http.StatusNotFound,
		`{"tool":"MAIL__send_message"}`:        http.StatusNotFound,
		`{"tool":" mail__send_message"}`:       http.StatusNotFound,
		`{"tool":"mail__send_message\u0000"}`:  http.StatusNotFound,
		`{"tool":"mail__*"}`:                   http.StatusNotFound,
		`{"tool":"mail__bare","action":"one"}`: http.StatusNotFound,
	} {
		if rec := policyRequest(t, s, http.MethodPost, allowRoute, body, toolsPerson); rec.Code != want {
			t.Errorf("%s = %d %s, want %d", body, rec.Code, rec.Body, want)
		}
	}
	if len(book.writes) != 0 {
		t.Fatalf("writes = %v, want none", book.writes)
	}
}

// The session says who; nothing in the request can name another.
func TestAllowToolIsForWhoIsSignedIn(t *testing.T) {
	book := newRuleBook()
	s := rulesServer(book, config.ProfileSingleUserHardened, mailTools()...)
	policyRequest(t, s, http.MethodPost, allowRoute+"?identity="+toolsOther,
		`{"tool":"`+sendTool+`","identity":"`+toolsOther+`","identity_id":"`+toolsOther+`"}`, toolsPerson)
	if _, ok := book.always[ruleKey(toolsPerson, sendTool, "")]; !ok || len(book.always) != 1 {
		t.Fatalf("always = %v, want only the signed-in person's", book.always)
	}
}

func TestAllowToolStopsWhereAWriteFails(t *testing.T) {
	down := errors.New("dial tcp: postgres://aura_app:supersecret@db/aura refused")
	for name, c := range map[string]struct {
		clearErr, grantErr error
		left               approvalpolicies.Policy
	}{
		"the clear": {clearErr: down, left: approvalpolicies.PolicyDeny},
		"the grant": {grantErr: down},
	} {
		t.Run(name, func(t *testing.T) {
			book := newRuleBook()
			book.rules[ruleKey(toolsPerson, sendTool, "")] = approvalpolicies.PolicyDeny
			book.clearErr, book.grantErr = c.clearErr, c.grantErr
			rec := allowTool(t, rulesServer(book, config.ProfileSingleUserHardened, mailTools()...), toolsPerson, sendTool)
			if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "supersecret") {
				t.Fatalf("allow = %d %s, want a redacted 500", rec.Code, rec.Body)
			}
			if len(book.always) != 0 || book.rules[ruleKey(toolsPerson, sendTool, "")] != c.left {
				t.Fatalf("rules = %v, always = %v", book.rules, book.always)
			}
		})
	}
}

// A rule that lands between the reading and the grant wins, and no "always" waits behind it for the
// day the rule is cleared.
func TestAllowToolMeetsARuleOnItsWay(t *testing.T) {
	for rule, want := range map[approvalpolicies.Policy]gateway.Standing{
		approvalpolicies.PolicyAsk:  gateway.StandingAsks,
		approvalpolicies.PolicyDeny: gateway.StandingForbidden,
	} {
		t.Run(string(rule), func(t *testing.T) {
			book := newRuleBook()
			s := rulesServer(book, config.ProfileSingleUserHardened, mailTools()...)
			book.granting = func() {
				rec := policyRequest(t, s, http.MethodPut, "/api/approvals/policies", `{"tool":"`+sendTool+`","policy":"`+string(rule)+`"}`, toolsPerson)
				if rec.Code != http.StatusOK {
					t.Errorf("PUT %s = %d %s", rule, rec.Code, rec.Body)
				}
			}
			wantAnswer(t, allowTool(t, s, toolsPerson, sendTool), want)
			if len(book.always) != 0 || book.rules[ruleKey(toolsPerson, sendTool, "")] != rule {
				t.Fatalf("rules = %v, always = %v; want the rule alone", book.rules, book.always)
			}
		})
	}
}

func TestAllowToolUnwired(t *testing.T) {
	for name, unwire := range map[string]func(*Server){
		"no rules":    func(s *Server) { s.SetApprovalPolicyStore(nil) },
		"no grants":   func(s *Server) { s.SetApprovalGrantStore(nil) },
		"no registry": func(s *Server) { s.SetPolicyTools(nil) },
		"no gateway":  func(s *Server) { s.SetToolStanding(nil) },
	} {
		book := newRuleBook()
		s := rulesServer(book, config.ProfileSingleUserHardened, mailTools()...)
		unwire(s)
		if rec := allowTool(t, s, toolsPerson, sendTool); rec.Code != http.StatusServiceUnavailable || len(book.writes) != 0 {
			t.Errorf("%s: %d with writes %v, want 503 and none", name, rec.Code, book.writes)
		}
	}
}

func TestAllowToolByTwoPeopleAtOnce(t *testing.T) {
	book := newRuleBook()
	s := rulesServer(book, config.ProfileSingleUserHardened, mailTools()...)
	var wg sync.WaitGroup
	for i := range 40 {
		person, tool := toolsPerson, sendTool
		if i%2 == 1 {
			person, tool = toolsOther, "mail__delete_message"
		}
		wg.Go(func() {
			if rec := allowTool(t, s, person, tool); !strings.Contains(rec.Body.String(), `"runs"`) {
				t.Errorf("%s: %d %s", tool, rec.Code, rec.Body)
			}
		})
	}
	wg.Wait()
	if len(book.always) != 2 {
		t.Fatalf("always = %v, want one each", book.always)
	}
}
