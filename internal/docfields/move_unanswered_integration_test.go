//go:build arcadedb_integration

package docfields

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"sync/atomic"
	"testing"

	"github.com/chetto1983/aura/internal/arcadedb"
)

// How a move's script goes wrong: the server does it and the answer is lost, the request is lost, or the
// server refuses it.
const (
	answerLost  = "answer lost"
	requestLost = "request lost"
	refused     = "refused"
)

// overABadLine is s reached through a line on which the next script goes wrong. alive says whether the
// server can still be asked after it.
func overABadLine(t *testing.T, s *Store, ctx context.Context, identityID, fault string, alive bool) *Store {
	t.Helper()
	c, err := s.tenants.For(ctx, identityID)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := c.Query(ctx, "SELECT name FROM schema:database", nil)
	if err != nil || len(rows) != 1 {
		t.Fatalf("the database is %v, %v", rows, err)
	}
	server, err := url.Parse(os.Getenv("ARCADEDB_URL"))
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(server)
	var broken atomic.Bool
	line := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(raw))
		var body struct{ Language string }
		_ = json.Unmarshal(raw, &body)
		if broken.Load() && !alive {
			panic(http.ErrAbortHandler)
		}
		if body.Language != "sqlscript" || broken.Swap(true) {
			proxy.ServeHTTP(w, r)
			return
		}
		switch fault {
		case refused:
			http.Error(w, `{"error":"Cannot execute command"}`, http.StatusInternalServerError)
			return
		case answerLost:
			proxy.ServeHTTP(httptest.NewRecorder(), r)
		}
		panic(http.ErrAbortHandler)
	}))
	t.Cleanup(line.Close)
	far, err := arcadedb.New(arcadedb.Config{BaseURL: line.URL, Database: str(rows[0]["name"]),
		User: envOr("ARCADEDB_USER", "root"), Password: os.Getenv("ARCADEDB_PASSWORD")})
	if err != nil {
		t.Fatal(err)
	}
	over := New(oneTenant{far})
	over.ensured[identityID] = s.state(identityID)
	return over
}

// The file manager removes the copy of a failed rename only when it is told that nothing moved.
func TestAMoveSaysWhatItKnowsWhenItsAnswerIsLost(t *testing.T) {
	for name, tc := range map[string]struct {
		fault           string
		alive           bool
		moved, notMoved bool
		done            bool
	}{
		"done, and read back":            {fault: answerLost, alive: true, moved: true, done: true},
		"done, and nobody to ask":        {fault: answerLost, moved: true},
		"it may still be done":           {fault: requestLost, alive: true},
		"refused":                        {fault: refused, alive: true, notMoved: true},
		"refused, and nobody to ask now": {fault: refused, notMoved: true},
	} {
		t.Run(name, func(t *testing.T) {
			s, ctx, id, c := ingestedLibrary(t)
			filledScan(t, s, ctx, id, c)
			before, _ := recordOf(t, c, oldKey)
			err := overABadLine(t, s, ctx, id, tc.fault, tc.alive).Move(ctx, id, oldKey, newKey)
			if (err == nil) != tc.done || errors.Is(err, ErrNotMoved) != tc.notMoved {
				t.Fatalf("err = %v, want done %v, not moved %v", err, tc.done, tc.notMoved)
			}
			on := oldKey
			if tc.moved {
				on = newKey
			}
			if after, held := recordOf(t, c, on); !held || after.RecordID != before.RecordID {
				t.Fatalf("the record on %s is %+v (%v), want %s", on, after, held, before.RecordID)
			}
		})
	}
}

func TestAMoveThatCannotReadItsRecordSaysThatNothingMoved(t *testing.T) {
	s, _, _ := statementsOf(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := s.Move(ctx, "id", oldKey, newKey); !errors.Is(err, ErrNotMoved) || !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want ErrNotMoved with its cause", err)
	}
}
