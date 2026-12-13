package arcadedb

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type scriptedAnswer struct {
	status int
	body   string
}

// scriptedClient answers the n-th statement it receives with answers[n], and counts them.
func scriptedClient(t *testing.T, answers ...scriptedAnswer) (*Client, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var received []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		received = append(received, string(raw))
		n := len(received) - 1
		mu.Unlock()
		if n >= len(answers) {
			t.Errorf("statement %d was not expected: %s", n, raw)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(answers[n].status)
		_, _ = io.WriteString(w, answers[n].body)
	}))
	t.Cleanup(srv.Close)
	c, err := New(Config{BaseURL: srv.URL, Database: "aura", User: "root"})
	if err != nil {
		t.Fatal(err)
	}
	return c, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), received...)
	}
}

func updated(n int) scriptedAnswer {
	return scriptedAnswer{http.StatusOK, fmt.Sprintf(`{"result":[{"count":%d}]}`, n)}
}

var refused = scriptedAnswer{http.StatusInternalServerError, `{"error":"refused","exception":"com.arcadedb.exception.ConcurrentModificationException"}`}

// A batch that fails, or that found a full batch to write, reports not done and never writes the
// mark: only a call that found nothing left in either walk does.
func TestCompleteDocumentFieldsMarksOnlyAnEmptyWalk(t *testing.T) {
	for _, tc := range []struct {
		name       string
		answers    []scriptedAnswer
		wantDone   bool
		wantErr    bool
		statements int
	}{
		{"the re-stamp fails", []scriptedAnswer{refused}, false, true, 1},
		{"a full re-stamp batch", []scriptedAnswer{updated(completeBatch)}, false, false, 1},
		{"the walk fails", []scriptedAnswer{updated(3), refused}, false, true, 2},
		{"a full walk batch", []scriptedAnswer{updated(0), updated(completeBatch)}, false, false, 2},
		{"the mark fails", []scriptedAnswer{updated(0), updated(499), refused}, false, true, 3},
		{"nothing left", []scriptedAnswer{updated(499), updated(0), updated(1)}, true, false, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, received := scriptedClient(t, tc.answers...)
			done, err := c.CompleteDocumentFields(t.Context())
			if done != tc.wantDone || (err != nil) != tc.wantErr {
				t.Fatalf("done %v, err %v; want done %v, an error %v", done, err, tc.wantDone, tc.wantErr)
			}
			statements := received()
			if len(statements) != tc.statements {
				t.Fatalf("%d statements, want %d: %v", len(statements), tc.statements, statements)
			}
			if tc.statements == 3 && !strings.Contains(statements[2], "UPSERT WHERE id = 'library'") {
				t.Fatalf("the third statement is not the mark: %s", statements[2])
			}
		})
	}
}

func TestDocumentFieldsCompleteReadsTheMark(t *testing.T) {
	current := DocumentFieldsStampVersion()
	for _, tc := range []struct {
		name    string
		answer  scriptedAnswer
		want    bool
		wantErr bool
	}{
		{"no mark", scriptedAnswer{http.StatusOK, `{"result":[]}`}, false, false},
		{"an older version", scriptedAnswer{http.StatusOK, `{"result":[{"version":"old"}]}`}, false, false},
		{"the current version", scriptedAnswer{http.StatusOK, `{"result":[{"version":"` + current + `"}]}`}, true, false},
		{"the read fails", refused, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := scriptedClient(t, tc.answer)
			complete, err := c.DocumentFieldsComplete(t.Context())
			if complete != tc.want || (err != nil) != tc.wantErr {
				t.Fatalf("complete %v, err %v; want %v, an error %v", complete, err, tc.want, tc.wantErr)
			}
		})
	}
}
