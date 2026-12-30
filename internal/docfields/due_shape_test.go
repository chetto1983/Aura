package docfields

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/chetto1983/aura/internal/arcadedb"
)

type oneTenant struct{ c *arcadedb.Client }

func (o oneTenant) For(context.Context, string) (*arcadedb.Client, error) { return o.c, nil }

// statementsOf is a store over a server that keeps every statement, and answers no rows to the ones it
// does not know.
func statementsOf(t *testing.T) (s *Store, c *arcadedb.Client, asked func() []string) {
	t.Helper()
	var mu sync.Mutex
	var statements []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Command string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		statements = append(statements, body.Command)
		mu.Unlock()
		switch {
		case strings.Contains(body.Command, "schema:types"):
			_, _ = io.WriteString(w, `{"result":[{"name":"IndexedDocument"}]}`)
		case body.Command == libraryVersionStatement:
			_, _ = io.WriteString(w, `{"result":[{"passages":3,"latest":"2026-12-30 10:00:00.000"}]}`)
		case strings.Contains(body.Command, "AS at_value"):
			_, _ = io.WriteString(w, `{"result":[{"source_key":"chat/a.pdf","at_value":"2026-12-30"}]}`)
		case strings.Contains(body.Command, "count(*) AS total"):
			_, _ = io.WriteString(w, `{"result":[{"total":1}]}`)
		default:
			_, _ = io.WriteString(w, `{"result":[]}`)
		}
	}))
	t.Cleanup(srv.Close)
	c, err := arcadedb.New(arcadedb.Config{BaseURL: srv.URL, Database: "aura", User: "root", Password: "pw"})
	if err != nil {
		t.Fatal(err)
	}
	s = New(oneTenant{c})
	s.ensured["id"], s.beforeMarked["id"] = schemaComplete, true
	return s, c, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return statements
	}
}

// asColumn is admittedBy's shape: the condition is a column of the subquery, and the outer WHERE filters
// on that column alone. As a WHERE of its own the condition took seconds after a mass deletion.
var asColumn = regexp.MustCompile(`FROM \(SELECT .+, if\(\(.+\), true, false\) AS due FROM IndexedDocument( WHERE source_key = :k)?\) WHERE due = true( ORDER BY [a-z_, DESC]+ LIMIT \d+)?$`)

func TestTheConditionsOfWhatIsDueAreAColumnOfASubquery(t *testing.T) {
	ctx := context.Background()
	for name, read := range map[string]func(*Store, *arcadedb.Client) error{
		"the next paper to fill": func(s *Store, _ *arcadedb.Client) error {
			_, err := s.FillDue(ctx, "id", 1, Models{Decision: true, Chat: true})
			return err
		},
		"the guard before a write": func(s *Store, _ *arcadedb.Client) error {
			return s.Fill(ctx, "id", DocumentText{SourceKey: "chat/a.pdf", IndexedAt: "2026-12-27 10:00:00.000"}, Filling{})
		},
		"the rules pass's read": func(_ *Store, c *arcadedb.Client) error {
			_, err := documentsDue(ctx, c, passBatch)
			return err
		},
	} {
		s, c, asked := statementsOf(t)
		if err := read(s, c); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var due []string
		for _, statement := range asked() {
			if strings.Contains(statement, "df_passed_at") && strings.HasPrefix(statement, "SELECT") {
				due = append(due, statement)
			}
		}
		if len(due) != 1 || !asColumn.MatchString(due[0]) {
			t.Errorf("%s asked %q", name, due)
		}
	}
}

// max() of the type itself answered from the indexed_at index, over its deleted entries too.
func TestTheNewestStampIsReadOverASubquery(t *testing.T) {
	const overSubquery = "max(indexed_at) AS m FROM (SELECT indexed_at FROM IndexedDocument)"
	_, c, asked := statementsOf(t)
	if _, err := librarySignatureOf(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	if got := asked(); len(got) != 2 || !strings.HasSuffix(got[1], overSubquery) {
		t.Errorf("the gate asked %q", got)
	}
	if !strings.Contains(libraryVersionStatement, "max(indexed_at) AS at FROM (SELECT indexed_at FROM IndexedDocument)") {
		t.Errorf("the library's version asks %q", libraryVersionStatement)
	}
}
