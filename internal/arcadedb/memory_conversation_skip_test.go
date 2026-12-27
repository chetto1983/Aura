package arcadedb

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// storedTurn is how the fake graph holds one turn: what the state query reads back.
type storedTurn struct {
	hash                        string
	linked                      int
	predecessors                []int
	deleted, noVector, untraced bool
}

func skipProjection() ConversationProjection {
	p := ConversationProjection{IdentityID: "identity-a", ConversationID: "conversation-1"}
	for seq, content := range []string{"Lunch on Friday?", "Friday works, 12:30.", "See you then."} {
		p.Turns = append(p.Turns, ConversationTurnProjection{
			IdentityID: p.IdentityID, ConversationID: p.ConversationID, Seq: seq + 1,
			Role: []string{"user", "assistant"}[seq%2], Content: content,
			ContentHash: conversationContentHash(content),
			OccurredAt:  time.Date(2026, 12, 26, 12, seq, 0, 123456789, time.UTC),
			SourceRef:   fmt.Sprintf("postgres://conversation/conversation-1/turn/%d", seq+1),
		})
	}
	return p
}

// currentGraph holds every turn of p as the last Apply left it.
func currentGraph(p ConversationProjection) map[int]*storedTurn {
	graph := make(map[int]*storedTurn)
	for _, turn := range p.Turns {
		graph[turn.Seq] = &storedTurn{hash: turnProjectionHash(turn), linked: 1}
		if turn.Seq > 1 {
			graph[turn.Seq].predecessors = []int{turn.Seq - 1}
		}
	}
	return graph
}

type sentStatement struct {
	command string
	params  map[string]any
}

// applyAgainst runs one Apply of p against a fake that answers the reads from graph, and
// returns the statements it sent.
func applyAgainst(t *testing.T, p ConversationProjection, graph map[int]*storedTurn) []sentStatement {
	t.Helper()
	var statements []sentStatement
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if handleTransactionEndpoints(w, r) {
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var payload struct {
			Command string         `json:"command"`
			Params  map[string]any `json:"params"`
		}
		_ = json.Unmarshal(raw, &payload)
		statements = append(statements, sentStatement{payload.Command, payload.Params})
		var rows []map[string]any
		if payload.Command == storedConversationStatement && len(graph) > 0 {
			rows = append(rows, map[string]any{"source_ref": conversationSourceRef(p.ConversationID),
				"projected_through_seq": slices.Max(slices.Collect(maps.Keys(graph)))})
		}
		for _, turn := range p.Turns {
			stored, ok := graph[turn.Seq]
			if !ok {
				continue
			}
			switch payload.Command {
			case storedTurnStateStatement:
				var deleted any
				if stored.deleted {
					deleted = "2026-12-26 12:00:00.000"
				}
				rows = append(rows, map[string]any{"turn_seq": turn.Seq, "projection_hash": stored.hash,
					"linked": stored.linked, "predecessors": stored.predecessors, "deleted_at": deleted})
			case unlinkedTracesStatement:
				if stored.untraced {
					rows = append(rows, map[string]any{"turn_seq": turn.Seq})
				}
			case storedTurnVectorsStatement:
				if !stored.noVector {
					rows = append(rows, map[string]any{"turn_seq": turn.Seq, "content_hash": turn.ContentHash})
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"result": rows})
	}))
	t.Cleanup(srv.Close)
	client, err := New(Config{BaseURL: srv.URL, Database: "aura", User: "root"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := client.ApplyConversationProjection(context.Background(), p); err != nil {
		t.Fatalf("ApplyConversationProjection: %v", err)
	}
	return statements
}

// seqsOf names, in order, the turns the statements that pass keep wrote.
func seqsOf(statements []sentStatement, keep func(string) bool) []int {
	var seqs []int
	for _, s := range statements {
		if keep(s.command) {
			seqs = append(seqs, int(s.params["turn_seq"].(float64)))
		}
	}
	return seqs
}

func isTurnUpsert(command string) bool {
	return strings.HasPrefix(command, "UPDATE "+conversationTurnType+" ")
}

func TestAReplayOfAnUnchangedConversationWritesNothing(t *testing.T) {
	p := skipProjection()
	statements := applyAgainst(t, p, currentGraph(p))
	for _, s := range statements {
		if strings.HasPrefix(s.command, "UPDATE ") || strings.HasPrefix(s.command, "CREATE EDGE") {
			t.Fatalf("an unchanged conversation was written again: %s", s.command)
		}
	}
}

// A new turn writes the conversation once, before the turn its HAS_TURN starts from, and raises
// the watermark to it.
func TestAReplayWithANewTurnWritesTheConversationAndRaisesTheWatermark(t *testing.T) {
	p := skipProjection()
	graph := currentGraph(p)
	delete(graph, 3)
	statements := applyAgainst(t, p, graph)
	var writes []string
	for _, s := range statements {
		if strings.HasPrefix(s.command, "UPDATE ") {
			writes = append(writes, s.command)
		}
	}
	want := []string{upsertConversationProjectionStatement, "turn", raiseConversationWatermarkStatement}
	if len(writes) != len(want) || writes[0] != want[0] || !isTurnUpsert(writes[1]) || writes[2] != want[2] {
		t.Fatalf("writes = %q, want the conversation, turn 3, the watermark", writes)
	}
	if got := statements[len(statements)-1].params["projected_through_seq"]; got != float64(3) {
		t.Fatalf("watermark raised to %v, want 3", got)
	}
}

func TestAReplayWritesEachTurnTheGraphHoldsDifferently(t *testing.T) {
	for name, change := range map[string]struct {
		apply func(map[int]*storedTurn)
		want  []int
	}{
		"missing turn":               {func(g map[int]*storedTurn) { delete(g, 2) }, []int{2}},
		"edited turn":                {func(g map[int]*storedTurn) { g[2].hash = "older" }, []int{2}},
		"turn written before hashes": {func(g map[int]*storedTurn) { g[2].hash = "" }, []int{2}},
		"lost HAS_TURN":              {func(g map[int]*storedTurn) { g[3].linked = 0 }, []int{3}},
		"lost NEXT_TURN":             {func(g map[int]*storedTurn) { g[2].predecessors = nil }, []int{2}},
		"NEXT_TURN skips a turn":     {func(g map[int]*storedTurn) { g[3].predecessors = []int{1} }, []int{3}},
		"deleted turn":               {func(g map[int]*storedTurn) { g[3].deleted = true }, []int{3}},
		"turn without a vector":      {func(g map[int]*storedTurn) { g[1].noVector = true }, []int{1}},
	} {
		t.Run(name, func(t *testing.T) {
			p := skipProjection()
			graph := currentGraph(p)
			change.apply(graph)
			statements := applyAgainst(t, p, graph)
			if got := seqsOf(statements, isTurnUpsert); !slices.Equal(got, change.want) {
				t.Fatalf("turns written = %v, want %v", got, change.want)
			}
			ordered := seqsOf(statements, func(c string) bool { return c == createNextTurnStatement })
			if !slices.Equal(ordered, change.want) {
				t.Fatalf("NEXT_TURN written for %v, want %v", ordered, change.want)
			}
		})
	}
}

// A trace that landed before its turn, and whose link from the turn's side failed, is linked by
// the next replay even though its turn is current.
func TestAReplayLinksATraceItsTurnLeftUnlinked(t *testing.T) {
	p := skipProjection()
	graph := currentGraph(p)
	graph[2].untraced = true
	statements := applyAgainst(t, p, graph)
	if got := seqsOf(statements, isTurnUpsert); len(got) != 0 {
		t.Fatalf("turns written = %v, want none", got)
	}
	linked := seqsOf(statements, func(c string) bool { return c == linkReasoningInitiatorFromTurnStatement })
	if !slices.Equal(linked, []int{2}) {
		t.Fatalf("reasoning link sent for %v, want [2]", linked)
	}
}
