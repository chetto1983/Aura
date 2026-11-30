// Unit tier (no build tag) for the D-09 / CHAT-05 branch path walk (store_branch.go),
// driven through the in-memory sqlc.DBTX fake (store_fakedbtx_test.go) so the
// projection + error-classification + sidecar-rehydration branches run under plain
// `go test` without a live Postgres.
package conversations

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// sqlcBranchPathRowFixture builds a ListTurnsByBranchPathRow with every column non-zero
// so branchPathRowAsSeqRow's field copy is fully exercised.
func sqlcBranchPathRowFixture(conv pgtype.UUID) sqlc.ListTurnsByBranchPathRow {
	return sqlc.ListTurnsByBranchPathRow{
		ConversationID:     conv,
		Seq:                2,
		Role:               "assistant",
		Content:            pgtype.Text{String: "body", Valid: true},
		ContentSidecarPath: pgtype.Text{String: "/tmp/x.content", Valid: true},
		ToolCallID:         pgtype.Text{String: "call_1", Valid: true},
		ToolCalls:          []byte(`[]`),
		InputTokens:        3,
		OutputTokens:       4,
		CachedTokens:       1,
	}
}

// TestLatestTurnSeq_FakeSuccess projects the scalar leaf seq.
func TestLatestTurnSeq_FakeSuccess(t *testing.T) {
	t.Parallel()
	id := uuid.Must(uuid.NewV7()).String()
	fake := &fakeDBTX{queryRowVal: &fakeRow{values: []any{int32(7)}}}
	s := fakeStore(t, fake)
	leaf, err := s.LatestTurnSeq(context.Background(), id)
	if err != nil {
		t.Fatalf("LatestTurnSeq: %v", err)
	}
	if leaf != 7 {
		t.Errorf("leaf: want 7, got %d", leaf)
	}
}

// TestLatestTurnSeq_FakeBadID rejects a malformed conversation id at the boundary.
func TestLatestTurnSeq_FakeBadID(t *testing.T) {
	t.Parallel()
	s := fakeStore(t, &fakeDBTX{})
	if _, err := s.LatestTurnSeq(context.Background(), "not-a-uuid"); err == nil {
		t.Fatal("LatestTurnSeq with bad id: want error, got nil")
	}
}

// TestLatestTurnSeq_FakeDBError wraps a failing scan.
func TestLatestTurnSeq_FakeDBError(t *testing.T) {
	t.Parallel()
	boom := errors.New("leaf query failed")
	fake := &fakeDBTX{queryRowVal: &fakeRow{scanErr: boom}}
	s := fakeStore(t, fake)
	if _, err := s.LatestTurnSeq(context.Background(), uuid.Must(uuid.NewV7()).String()); !errors.Is(err, boom) {
		t.Errorf("LatestTurnSeq DB error must propagate: %v", err)
	}
}

// TestLoadBranchHistory_FakeInlinePath reconstructs llm.Messages from an inline
// branch-path result set (root->leaf order).
func TestLoadBranchHistory_FakeInlinePath(t *testing.T) {
	t.Parallel()
	_, conv := mustUUID(t)
	calls := []byte(`[{"id":"call_1","type":"function","function":{"name":"text_response","arguments":"{}"}}]`)
	fake := &fakeDBTX{queryRows: &fakeRows{rows: [][]any{
		turnRowValues(conv, 1, "system", "you are aura", "", "", nil),
		turnRowValues(conv, 2, "user", "hi", "", "", nil),
		turnRowValues(conv, 3, "assistant", "", "", "", calls),
		turnRowValues(conv, 4, "tool", "ok", "", "call_1", nil),
	}}}
	s := fakeStore(t, fake)
	hist, err := s.branchMessages(context.Background(), uuid.UUID(conv.Bytes).String(), 4)
	if err != nil {
		t.Fatalf("LoadBranchHistory: %v", err)
	}
	if len(hist) != 4 {
		t.Fatalf("want 4 messages, got %d", len(hist))
	}
	if hist[0].Role != llm.RoleSystem || hist[3].Role != llm.RoleTool || hist[3].ToolCallID != "call_1" {
		t.Errorf("branch reconstruction wrong: %+v", hist)
	}
}

// TestLoadBranchHistory_FakeSidecarRehydration reads spilled content back from disk.
func TestLoadBranchHistory_FakeSidecarRehydration(t *testing.T) {
	t.Parallel()
	convStr, conv := mustUUID(t)
	s := fakeStore(t, nil) // queryRows set below after we know the sidecar path
	dir := filepath.Join(s.runDir, "conversations", convStr)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatalf("mkdir sidecar: %v", err)
	}
	sidecar := filepath.Join(dir, "2.content")
	if err := os.WriteFile(sidecar, []byte("spilled body"), 0o600); err != nil {
		t.Fatalf("write sidecar: %v", err)
	}
	s.q = fakeStore(t, &fakeDBTX{queryRows: &fakeRows{rows: [][]any{
		turnRowValues(conv, 1, "system", "you are aura", "", "", nil),
		turnRowValues(conv, 2, "user", "", sidecar, "", nil), // content NULL, sidecar set
	}}}).q

	hist, err := s.branchMessages(context.Background(), convStr, 2)
	if err != nil {
		t.Fatalf("LoadBranchHistory: %v", err)
	}
	if len(hist) != 2 || hist[1].Content != "spilled body" {
		t.Errorf("sidecar rehydration failed: %+v", hist)
	}
}

// TestLoadBranchHistory_FakeSidecarMissing surfaces a read error for an absent sidecar.
func TestLoadBranchHistory_FakeSidecarMissing(t *testing.T) {
	t.Parallel()
	convStr, conv := mustUUID(t)
	missing := filepath.Join(t.TempDir(), "nope.content")
	fake := &fakeDBTX{queryRows: &fakeRows{rows: [][]any{
		turnRowValues(conv, 1, "user", "", missing, "", nil),
	}}}
	s := fakeStore(t, fake)
	if _, err := s.branchMessages(context.Background(), convStr, 1); err == nil || !strings.Contains(err.Error(), "read sidecar") {
		t.Errorf("want read-sidecar error, got %v", err)
	}
}

// TestLoadBranchHistory_FakeBadToolCalls surfaces a tool_calls decode failure.
func TestLoadBranchHistory_FakeBadToolCalls(t *testing.T) {
	t.Parallel()
	convStr, conv := mustUUID(t)
	fake := &fakeDBTX{queryRows: &fakeRows{rows: [][]any{
		turnRowValues(conv, 1, "assistant", "", "", "", []byte("{not json")),
	}}}
	s := fakeStore(t, fake)
	if _, err := s.branchMessages(context.Background(), convStr, 1); err == nil {
		t.Fatal("LoadBranchHistory with bad tool_calls: want error, got nil")
	}
}

// TestLoadBranchHistory_FakeBadID rejects a malformed id before the query.
func TestLoadBranchHistory_FakeBadID(t *testing.T) {
	t.Parallel()
	s := fakeStore(t, &fakeDBTX{})
	if _, err := s.branchMessages(context.Background(), "bad", 1); err == nil {
		t.Fatal("LoadBranchHistory with bad id: want error, got nil")
	}
}

// TestLoadBranchHistory_FakeQueryError wraps a failing Query.
func TestLoadBranchHistory_FakeQueryError(t *testing.T) {
	t.Parallel()
	boom := errors.New("path query failed")
	fake := &fakeDBTX{queryErr: boom}
	s := fakeStore(t, fake)
	if _, err := s.branchMessages(context.Background(), uuid.Must(uuid.NewV7()).String(), 1); !errors.Is(err, boom) {
		t.Errorf("LoadBranchHistory query error must propagate: %v", err)
	}
}

// TestForkBranch_FakeBadID rejects a malformed id at the boundary (before any tx).
func TestForkBranch_FakeBadID(t *testing.T) {
	t.Parallel()
	s := fakeStore(t, &fakeDBTX{})
	if _, err := s.ForkBranch(context.Background(), "bad", 2, llm.RoleUser, "x"); err == nil {
		t.Fatal("ForkBranch with bad id: want error, got nil")
	}
}

// TestBranchPathRowAsSeqRow asserts the field-identical adapter copies all 11 columns.
func TestBranchPathRowAsSeqRow(t *testing.T) {
	t.Parallel()
	_, conv := mustUUID(t)
	src := sqlcBranchPathRowFixture(conv)
	got := branchPathRowAsSeqRow(src)
	if got.ConversationID != src.ConversationID || got.Seq != src.Seq || got.Role != src.Role ||
		got.Content != src.Content || got.ContentSidecarPath != src.ContentSidecarPath ||
		got.ToolCallID != src.ToolCallID || got.InputTokens != src.InputTokens ||
		got.OutputTokens != src.OutputTokens || got.CachedTokens != src.CachedTokens {
		t.Errorf("adapter lost a field: src=%+v got=%+v", src, got)
	}
}

// TestLoadBranchHistory_FailsWhenTheCodesCannotBeRead: the branch loads, then the read of its
// interrupted rounds' codes fails, and the whole load fails rather than freezing a share without
// them.
func TestLoadBranchHistory_FailsWhenTheCodesCannotBeRead(t *testing.T) {
	t.Parallel()
	convStr, conv := mustUUID(t)
	boom := errors.New("interrupted turns read failed")
	fake := &fakeDBTX{
		queryRows: &fakeRows{rows: [][]any{turnRowValues(conv, 1, "user", "hi", "", "", nil)}},
		queryErrs: []error{nil, boom},
	}
	s := fakeStore(t, fake)
	if msgs, codes, err := s.LoadBranchHistory(context.Background(), convStr, 1); !errors.Is(err, boom) || msgs != nil || codes != nil {
		t.Fatalf("LoadBranchHistory = %v, %v, %v; want the codes read's error and nothing else", msgs, codes, err)
	}
	if fake.queryCalls != 2 {
		t.Fatalf("queries = %d, want the branch read then the codes read", fake.queryCalls)
	}
}

// branchMessages is the message half of LoadBranchHistory: the rebuild these fakes script, without
// the interrupted-round read they do not.
func (s *Store) branchMessages(ctx context.Context, conversationID string, leafSeq int) ([]llm.Message, error) {
	turns, err := s.loadBranchDisplayTurns(ctx, conversationID, leafSeq)
	if err != nil {
		return nil, err
	}
	return DisplayMessages(turns), nil
}
