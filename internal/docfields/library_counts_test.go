package docfields

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/chetto1983/aura/internal/arcadedb"
)

// scanWarnings captures what the store logs, to tell an answer by facets from one by scan.
func scanWarnings(t *testing.T) *bytes.Buffer {
	t.Helper()
	var logged bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &logged
}

// faultyServer answers its first request with status and body, and every later one with no rows.
func faultyServer(t *testing.T, status int, body string) (*arcadedb.Client, *atomic.Int32) {
	t.Helper()
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		if requests.Add(1) == 1 {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
			return
		}
		_, _ = io.WriteString(w, `{"result":[]}`)
	}))
	t.Cleanup(srv.Close)
	c, err := arcadedb.New(arcadedb.Config{BaseURL: srv.URL, Database: "aura", User: "root", Password: "pw"})
	if err != nil {
		t.Fatal(err)
	}
	return c, &requests
}

// A server out of memory answers 500 or 503: a scan on top would need more of it, so the fault is
// the answer. Only a 400, the server refusing the FACETS, is counted again by scan.
func TestLibraryCountsReturnAServerFault(t *testing.T) {
	page := libraryPage{order: "source_key", limit: 1}
	for _, tc := range []struct {
		status            int
		exception, detail string
	}{
		{http.StatusInternalServerError, "java.lang.OutOfMemoryError", "Garbage-collected heap size exceeded"},
		{http.StatusServiceUnavailable, "com.arcadedb.exception.QueryHeapBudgetExceededException", "Query heap budget exceeded"},
	} {
		logged := scanWarnings(t)
		c, requests := faultyServer(t, tc.status, `{"error":"Error on command execution","detail":"`+tc.detail+`","exception":"`+tc.exception+`"}`)
		_, _, _, err := readLibrary(context.Background(), c, "1 = 1", nil, page, facetTop)
		fault, ok := errors.AsType[*arcadedb.ServerError](err)
		if !ok || fault.Status != tc.status {
			t.Errorf("http %d: err = %v, want the server's fault", tc.status, err)
		}
		if requests.Load() != 1 || logged.Len() > 0 {
			t.Errorf("http %d: %d requests, logged %q; want one and nothing", tc.status, requests.Load(), logged)
		}
	}

	logged := scanWarnings(t)
	c, requests := faultyServer(t, http.StatusOK, `{"result":[`)
	if _, _, _, err := readLibrary(context.Background(), c, "1 = 1", nil, page, facetTop); err == nil || requests.Load() != 1 || logged.Len() > 0 {
		t.Errorf("an undecodable answer: err %v after %d requests, logged %q; want an error after one", err, requests.Load(), logged)
	}

	c, requests = faultyServer(t, http.StatusBadRequest, `{"error":"Error on command execution","detail":"FACETS","exception":"com.arcadedb.exception.CommandSQLParsingException"}`)
	result, _, ingested, err := readLibrary(context.Background(), c, "1 = 1", nil, page, facetTop)
	if err != nil || !ingested || result.Rows == nil || requests.Load() != 3 {
		t.Errorf("a refusal: err %v, ingested %v after %d requests; want a scan and the page", err, ingested, requests.Load())
	}
	if got := logged.String(); strings.Count(got, "document library counted by scan") != 1 || !strings.Contains(got, "http 400") {
		t.Errorf("a refusal logged %q, want one warning", got)
	}
}

// A count the server did not give is an error, never a zero: an empty answer, a total that is no
// number, a fault, and a cancelled request.
func TestLibraryCountOnlyFailsClosed(t *testing.T) {
	for _, body := range []string{`{"result":[]}`, `{"result":[{"total":"7"}]}`, `{"result":[{}]}`, `{"result":[{"total":1},{"total":2}]}`} {
		c, _ := faultyServer(t, http.StatusOK, body)
		if total, ingested, err := countOnly(context.Background(), c, "1 = 1", nil); err == nil {
			t.Errorf("%s: counted %d (ingested %v), want an error", body, total, ingested)
		}
	}
	page := libraryPage{order: "source_key", limit: 1}
	for _, mode := range []CountMode{CountTotal, CountOnly, CountNone} {
		c, requests := faultyServer(t, http.StatusServiceUnavailable, `{"error":"x","exception":"com.arcadedb.exception.QueryHeapBudgetExceededException"}`)
		if result, _, err := readCounted(context.Background(), c, "1 = 1", nil, page, mode); err == nil || requests.Load() != 1 {
			t.Errorf("%q: %+v after %d requests, want the fault after one", mode, result, requests.Load())
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, _, err := readCounted(ctx, c, "1 = 1", nil, page, mode); !errors.Is(err, context.Canceled) {
			t.Errorf("%q cancelled: %v", mode, err)
		}
	}
}

// A fault's detail can quote the operator's search, so it never leaves the store: its status and
// exception stay.
func TestWithoutDetailKeepsTheFaultAndDropsTheSearch(t *testing.T) {
	c, _ := faultyServer(t, http.StatusInternalServerError,
		`{"error":"Error on command execution","detail":"Cannot parse fattura rossi","exception":"com.arcadedb.exception.CommandSQLParsingException"}`)
	_, _, err := readCounted(context.Background(), c, "1 = 1", nil, libraryPage{order: "source_key", limit: 1}, CountNone)
	err = withoutDetail(err)
	fault, ok := errors.AsType[*arcadedb.ServerError](err)
	if !ok || fault.Status != http.StatusInternalServerError || fault.Exception != "com.arcadedb.exception.CommandSQLParsingException" {
		t.Fatalf("err = %v, want the server's fault kept", err)
	}
	if strings.Contains(err.Error(), "fattura rossi") {
		t.Errorf("err = %q, still names the search", err)
	}
	if withoutDetail(nil) != nil {
		t.Error("withoutDetail(nil) is not nil")
	}
}
