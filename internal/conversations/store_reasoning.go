package conversations

import (
	"context"
	"regexp"

	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/jackc/pgx/v5/pgtype"
)

// TurnReasoning is the DISPLAY-ONLY projection of one answer-shaped assistant
// turn's reasoning columns (amendment #91 / fix-plan 1.12). It deliberately does
// NOT ride Turn/llm.Message: the history rebuild (LoadHistory/loadTurns) must stay
// structurally incapable of carrying CoT back into the model context. Reasoning is
// "" for a NULL column (pre-migration turns, redacted or disabled streams) — the
// caller renders no drawer for those, the correct degrade.
type TurnReasoning struct {
	Seq          int
	Reasoning    string
	DurationMS   int64
	WorkerReport bool
	// Record says Aura wrote the turn by herself (a run's result, a notice, a worker's report):
	// only those carry a delivery key, and no run can write one of them again.
	Record bool
}

// ListTurnReasoning returns one row per answer-shaped assistant turn of the span (role
// assistant, no tool_calls payload) in seq order — the SAME conversation-wide,
// branch-unfiltered scope LoadDisplayTurns reads — so a snapshot consumer can put each
// row on the message of the same seq.
func (s *Store) ListTurnReasoning(ctx context.Context, conversationID string, span SeqSpan) ([]TurnReasoning, error) {
	from, before := span.bounds()
	rows, err := listConversationRows(ctx, s, "turn reasoning", conversationID,
		func(q *sqlc.Queries, ctx context.Context, id pgtype.UUID) ([]sqlc.ListAssistantTurnReasoningRow, error) {
			return q.ListAssistantTurnReasoning(ctx, sqlc.ListAssistantTurnReasoningParams{ConversationID: id, FromSeq: from, BeforeSeq: before})
		})
	if err != nil {
		return nil, err
	}
	out := make([]TurnReasoning, 0, len(rows))
	for _, r := range rows {
		out = append(out, TurnReasoning{
			Seq:          int(r.Seq),
			Reasoning:    r.Reasoning.String,
			DurationMS:   r.ReasoningDurationMs.Int64,
			WorkerReport: isWorkerReportDeliveryKey(r.DeliveryKey.String),
			Record:       r.DeliveryKey.String != "",
		})
	}
	return out, nil
}

// workerReportKey is what the host writes a background job's record under, never model text: the
// job's own key, or its worker's row for one that was stopped. The message that stands in for an
// answer carries the job's key with more after it, and a person reads it.
var workerReportKey = regexp.MustCompile(`\A(?:f-[0-9a-f]{16}|[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}:terminal)\z`)

func isWorkerReportDeliveryKey(key string) bool { return workerReportKey.MatchString(key) }
