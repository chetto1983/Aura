package docfields

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/arcadedb"
)

// scriptedServer answers its requests with the given bodies in turn, the one at fault with a 500.
func scriptedServer(t *testing.T, fault int, bodies ...string) *arcadedb.Client {
	t.Helper()
	var n int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		n++
		if n == fault {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"error":"x","exception":"java.lang.OutOfMemoryError"}`)
			return
		}
		_, _ = io.WriteString(w, bodies[min(n, len(bodies))-1])
	}))
	t.Cleanup(srv.Close)
	c, err := arcadedb.New(arcadedb.Config{BaseURL: srv.URL, Database: "aura", User: "root", Password: "pw"})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func neighborsOf(c *arcadedb.Client, documentID string) (Neighbors, error) {
	ctx, params := context.Background(), map[string]any{}
	found, answered, err := neighborsOnPage(ctx, c, "1 = 1", params, orderBy("file_name", false, false), documentID, 0, 5)
	if answered || err != nil {
		return found, err
	}
	return neighborsByPlace(ctx, c, "1 = 1", params, "file_name", false, documentID)
}

func idRows(names ...string) string {
	rows := make([]string, 0, len(names))
	for _, name := range names {
		rows = append(rows, `{"search_document_id":"`+name+`"}`)
	}
	return `{"result":[` + strings.Join(rows, ",") + `]}`
}

// A fault at any of the five reads, or a count that is no number, is the answer: never a list
// without the document, which the page would show as its end.
func TestNeighborsFailClosed(t *testing.T) {
	place := []string{idRows("x"), `{"result":[{"source_key":"k","at_value":"m.pdf"}]}`, `{"result":[{"total":3}]}`, idRows("p"), idRows("n")}
	for fault := 1; fault <= len(place); fault++ {
		if got, err := neighborsOf(scriptedServer(t, fault, place...), "d"); err == nil {
			t.Errorf("a fault at read %d: %v, no error", fault, got)
		}
	}
	got, err := neighborsOf(scriptedServer(t, 0, place...), "d")
	if err != nil || got.Position == nil || *got.Position != 3 || got.Previous != "p" || got.Next != "n" {
		t.Fatalf("by its place: %v, %v", got, err)
	}
	place[2] = `{"result":[{"total":"3"}]}`
	if got, err := neighborsOf(scriptedServer(t, 0, place...), "d"); err == nil {
		t.Errorf("a count that is no number: %v, no error", got)
	}
}

// The page answers alone unless the document sits where a neighbour may lie outside what was read.
func TestNeighborsOnThePageEdges(t *testing.T) {
	window := idRows("a", "b", "c", "d", "e", "f", "g", "h", "i")
	for _, c := range []struct {
		name, id, page string
		offset         int
		answered       bool
	}{
		{"inside", "e", window, 5, true},
		{"first row, the list's first", "a", window, 0, true},
		{"first row of a later window", "a", window, 5, false},
		{"last row of a full window", "i", window, 5, false},
		{"last row of the list", "c", idRows("a", "b", "c"), 5, true},
		{"not there", "z", window, 5, false},
	} {
		_, answered, err := neighborsOnPage(context.Background(), scriptedServer(t, 0, c.page), "1 = 1", map[string]any{},
			"file_name, source_key", c.id, c.offset, 5)
		if err != nil || answered != c.answered {
			t.Errorf("%s: answered %v, %v; want %v", c.name, answered, err, c.answered)
		}
	}
}
