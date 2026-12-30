//go:build mcp_live_integration

package webauth

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.uber.org/goleak"

	"github.com/chetto1983/aura/internal/testenv"
)

const liveCRMResource = "http://127.0.0.1:8098/mcp"

// The team CRM (Relaticle, docker/aura-crm) is one workspace every person shares, so the property
// is not isolation: it is that each identity is signed in as its own person, by tokens Aura's
// own plugin mints and aura serve's JWKS verifies (plan 2026-12-05-crm-relaticle-serves-aura-identities,
// Task 1). The running image must also serve exactly the tools the CRM risk tables pin.
func TestCRMLiveSignsEachIdentityIntoTheTeam(t *testing.T) {
	ignoreExisting := goleak.IgnoreCurrent()
	t.Cleanup(func() { goleak.VerifyNone(t, ignoreExisting) })
	t.Cleanup(http.DefaultClient.CloseIdleConnections)

	tokens := newLiveTokenIssuer(t)
	crm := openLiveCRMDatabase(t)
	a := newLiveCRMPerson("a", "Misura A")
	b := newLiveCRMPerson("b", "Misura B")

	t.Run("the image serves the pinned tools", func(t *testing.T) { testLiveCRMTools(t, a.session(t, tokens)) })
	t.Run("a token that names nobody is refused", func(t *testing.T) { testLiveCRMRefusals(t, tokens, a) })
	t.Run("racing first calls make one person", func(t *testing.T) { testLiveCRMFirstSightRace(t, tokens, crm) })
	t.Run("two people write the same records", func(t *testing.T) { testLiveCRMTeam(t, tokens, crm, a, b) })
	t.Run("each call seats the role Aura sends", func(t *testing.T) { testLiveCRMRole(t, tokens, crm) })
	t.Run("an administrator's field, hidden, shown and deleted", func(t *testing.T) { testLiveCRMFieldSettings(t, tokens, crm, a) })
	t.Run("a currency field offers the currencies in use", func(t *testing.T) { testLiveCRMFieldCurrency(t, tokens, crm) })
	t.Run("a record's history tells the agent from a click", func(t *testing.T) { testLiveCRMActivity(t, tokens, crm) })
}

type liveCRMPerson struct {
	subject string
	profile MCPProfile
}

// newLiveCRMPerson is a person no earlier run has met: the guard refuses a new subject whose email
// a linked Relaticle user already holds, so a fixed email would fail every run after the first
// against a CRM database that is kept.
func newLiveCRMPerson(tag, name string) liveCRMPerson {
	subject := uuid.NewString()
	return liveCRMPerson{subject: subject, profile: MCPProfile{Email: "misura-" + tag + "-" + subject[:8] + "@aura-misura.test", Name: name}}
}

func (p liveCRMPerson) token(t *testing.T, tokens *LiveMCPTokenIssuer) string {
	t.Helper()
	token, err := tokens.AccessToken(t.Context(), liveCRMResource, p.subject, p.profile)
	if err != nil {
		t.Fatalf("issue a CRM token for %s: %v", p.subject, err)
	}
	return token
}

func (p liveCRMPerson) session(t *testing.T, tokens *LiveMCPTokenIssuer) *sdkmcp.ClientSession {
	t.Helper()
	return openLiveResourceSessionWithToken(t, liveCRMResource, p.token(t, tokens), "crm-"+p.profile.Name)
}

func openLiveCRMDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), testenv.Require(t, "AURA_CRM_DB_URL"))
	if err != nil {
		t.Fatalf("open the CRM database: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// The tools the running image lists are the ones testdata/crm/relaticle.json pins, which the risk and
// hidden tables are checked against (bridge_risk_crm_test.go). A Relaticle bump that adds a tool turns
// this red before the tool reaches a turn, where it would run as destructive. No email tool is listed,
// and one called by name is refused: the guard's token carries no email grant.
func testLiveCRMTools(t *testing.T, session *sdkmcp.ClientSession) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	listed, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("list the CRM tools: %v", err)
	}
	var served []string
	for _, tool := range listed.Tools {
		served = append(served, tool.Name)
	}
	// Each server words a tool it does not have its own way.
	pinned, unknown := pinnedCRMToolNames(t), "not found"
	if os.Getenv("AURA_CRM_LIVE_SERVER") == "go" {
		unknown = "unknown tool"
		// The two of Relaticle's that the service in Go drops.
		pinned = slices.DeleteFunc(pinned, func(name string) bool { return name == "fetch" || name == "list-custom-fields-tool" })
	}
	if !slices.Equal(slices.Sorted(slices.Values(served)), pinned) {
		t.Fatalf("the image serves %v\nthe tables pin %v", slices.Sorted(slices.Values(served)), pinned)
	}
	if _, err := session.CallTool(ctx, &sdkmcp.CallToolParams{Name: "list-emails-tool", Arguments: map[string]any{}}); err == nil || !strings.Contains(err.Error(), unknown) {
		t.Fatalf("an email tool called by name answered %v, want %s", err, unknown)
	}
}

func pinnedCRMToolNames(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "agent", "mcptools", "testdata", "crm", "relaticle.json"))
	if err != nil {
		t.Fatal(err)
	}
	var tools []struct{ Name string }
	if err := json.Unmarshal(raw, &tools); err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(tools))
	for _, tool := range tools {
		names = append(names, tool.Name)
	}
	return slices.Sorted(slices.Values(names))
}

// A token Aura minted for another resource, one with no person in it, and one signed by a key aura
// serve does not publish: each is answered 401, as a missing bearer is.
func testLiveCRMRefusals(t *testing.T, tokens *LiveMCPTokenIssuer, person liveCRMPerson) {
	good := person.token(t, tokens)
	if status := liveCRMStatus(t, good); status != http.StatusOK {
		t.Fatalf("a good token: %d", status)
	}
	otherResource, err := tokens.AccessToken(t.Context(), liveMemoryResource, person.subject, person.profile)
	if err != nil {
		t.Fatal(err)
	}
	nobody, err := tokens.AccessToken(t.Context(), liveCRMResource, person.subject, MCPProfile{})
	if err != nil {
		t.Fatal(err)
	}
	for name, token := range map[string]string{
		"another resource": otherResource, "no person": nobody, "another key": resignedWithAnotherKey(t, good), "no bearer": "",
	} {
		if status := liveCRMStatus(t, token); status != http.StatusUnauthorized {
			t.Errorf("%s: %d, want 401", name, status)
		}
	}
}

// resignedWithAnotherKey keeps the token's header, kid included, and its claims, and signs them with a
// key nobody published.
func resignedWithAnotherKey(t *testing.T, token string) string {
	t.Helper()
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("not a JWS: %q", token)
	}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signed := parts[0] + "." + parts[1]
	return signed + "." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(key, []byte(signed)))
}

func liveCRMStatus(t *testing.T, token string) int {
	t.Helper()
	status, err := initializeLiveCRM(t.Context(), token)
	if err != nil {
		t.Fatal(err)
	}
	return status
}

// initializeLiveCRM answers the status of an MCP initialize; it never fails the test, so racing
// goroutines can call it.
func initializeLiveCRM(ctx context.Context, token string) (int, error) {
	return initializeLiveCRMAs(ctx, token, "")
}

// initializeLiveCRMAs is initializeLiveCRM with the role header Aura sends beside the token
// (internal/agent/mcptools/crm_role.go); an empty role sends none.
func initializeLiveCRMAs(ctx context.Context, token, role string) (int, error) {
	body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"aura-misura","version":"0"}}}`
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, liveCRMResource, bytes.NewBufferString(body))
	if err != nil {
		return 0, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	if role != "" {
		request.Header.Set("X-Aura-Identity-Role", role)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	_ = readLiveBody(response.Body)
	return response.StatusCode, nil
}

// The guard seats the role Aura sends on each call, from the first call on: admin is Admin, and
// member, a missing header or any other value is Member (prd.md §13, 2026-12-06).
func testLiveCRMRole(t *testing.T, tokens *LiveMCPTokenIssuer, crm *pgxpool.Pool) {
	person := newLiveCRMPerson("role", "Misura Role")
	token := person.token(t, tokens)
	for _, step := range []struct{ sent, want string }{
		{"admin", "admin"}, {"member", "member"}, {"admin", "admin"}, {"", "member"}, {"admin", "admin"}, {"owner", "member"},
	} {
		status, err := initializeLiveCRMAs(t.Context(), token, step.sent)
		if err != nil || status != http.StatusOK {
			t.Fatalf("sent %q: %d %v", step.sent, status, err)
		}
		var role string
		err = crm.QueryRow(t.Context(), `
			SELECT wu.role FROM workspace_user wu JOIN aura_identities i ON i.user_id = wu.user_id
			 WHERE i.subject = $1`, person.subject).Scan(&role)
		if err != nil {
			t.Fatal(err)
		}
		if role != step.want {
			t.Fatalf("sent %q, seated %q, want %q", step.sent, role, step.want)
		}
	}
}

// Eight first calls of one new person, at once: one user, one link to the identity, one token.
// The service in Go makes no token and has no table for one (spec 2026-12-27-crm-go, section 12).
func testLiveCRMFirstSightRace(t *testing.T, tokens *LiveMCPTokenIssuer, crm *pgxpool.Pool) {
	person := newLiveCRMPerson("race", "Misura Race")
	token := person.token(t, tokens)
	statuses, errs := make([]int, 8), make([]error, 8)
	var wg sync.WaitGroup
	for i := range statuses {
		wg.Go(func() { statuses[i], errs[i] = initializeLiveCRM(t.Context(), token) })
	}
	wg.Wait()
	if slices.ContainsFunc(statuses, func(status int) bool { return status != http.StatusOK }) {
		t.Fatalf("racing first calls answered %v %v", statuses, errs)
	}
	var users, links int
	err := crm.QueryRow(t.Context(), `
		SELECT (SELECT count(*) FROM users WHERE email = $2),
		       (SELECT count(*) FROM aura_identities WHERE subject = $1)`, person.subject, person.profile.Email).Scan(&users, &links)
	if err != nil {
		t.Fatal(err)
	}
	if users != 1 || links != 1 {
		t.Fatalf("users %d, links %d, want one of each", users, links)
	}
	if os.Getenv("AURA_CRM_LIVE_SERVER") == "go" {
		return
	}
	var personalTokens int
	err = crm.QueryRow(t.Context(), `
		SELECT count(*) FROM personal_access_tokens p JOIN aura_identities i ON i.user_id = p.tokenable_id
		 WHERE i.subject = $1 AND p.name = 'aura'`, person.subject).Scan(&personalTokens)
	if err != nil {
		t.Fatal(err)
	}
	if personalTokens != 1 {
		t.Fatalf("tokens %d, want one", personalTokens)
	}
}

// A writes a company, B finds the same company and writes a note on it, and the CRM names each as the
// writer of their own record. whoami names B as the token's claims do.
func testLiveCRMTeam(t *testing.T, tokens *LiveMCPTokenIssuer, crm *pgxpool.Pool, a, b liveCRMPerson) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	sessionA, sessionB := a.session(t, tokens), b.session(t, tokens)

	name := "Acme " + uuid.NewString()[:8] + " [aura-misura]"
	companyID := liveCRMRecordID(t, callLiveToolText(t, ctx, sessionA, "create-company-tool", map[string]any{"name": name}))
	t.Cleanup(func() {
		callLiveToolText(t, context.Background(), sessionA, "delete-company-tool", map[string]any{"id": companyID})
	})
	if got := callLiveToolText(t, ctx, sessionB, "get-company-tool", map[string]any{"id": companyID}); !strings.Contains(got, name) {
		t.Fatalf("B does not read A's company: %s", got)
	}
	noteID := liveCRMRecordID(t, callLiveToolText(t, ctx, sessionB, "create-note-tool",
		map[string]any{"title": "Nota [aura-misura]", "company_ids": []string{companyID}}))
	t.Cleanup(func() {
		callLiveToolText(t, context.Background(), sessionB, "delete-note-tool", map[string]any{"id": noteID})
	})

	for table, want := range map[string]struct{ id, email string }{
		"companies": {companyID, a.profile.Email}, "notes": {noteID, b.profile.Email},
	} {
		var email string
		query := "SELECT u.email FROM " + table + " r JOIN users u ON u.id = r.creator_id WHERE r.id = $1"
		if err := crm.QueryRow(ctx, query, want.id).Scan(&email); err != nil {
			t.Fatalf("%s %s: %v", table, want.id, err)
		}
		if email != want.email {
			t.Errorf("%s %s was written by %s, want %s", table, want.id, email, want.email)
		}
	}
	if whoami := callLiveToolText(t, ctx, sessionB, "who-ami-tool", map[string]any{}); !strings.Contains(whoami, b.profile.Email) || !strings.Contains(whoami, b.profile.Name) {
		t.Fatalf("whoami does not name B: %s", whoami)
	}
}

func liveCRMRecordID(t *testing.T, text string) string {
	t.Helper()
	var record struct {
		Data struct{ ID string } `json:"data"`
	}
	if err := json.Unmarshal([]byte(text), &record); err != nil || record.Data.ID == "" {
		t.Fatalf("no record id in %s (%v)", text, err)
	}
	return record.Data.ID
}
