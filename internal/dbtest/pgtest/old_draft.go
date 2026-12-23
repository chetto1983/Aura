//go:build db_integration

package pgtest

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/db"
)

// OldImmediateDraft writes the row an older version of Aura left for a WhatsApp send it held to go at
// once: pending, for an hour, with no task and no send time. The store no longer creates one, and an
// upgrade can still find it. The row is deleted when the test ends.
func OldImmediateDraft(t testing.TB, pool *pgxpool.Pool, owner, conversationID, toolCallID string) string {
	t.Helper()
	var id string
	asOwner(t, pool, owner, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `INSERT INTO aura.message_drafts
  (identity_id, conversation_id, tool_call_id, recipe, tool_name, registered_tool_name, action,
   original_args, original_fingerprint, expires_at)
VALUES ($1, $2, $3, 'recipe:whatsapp', 'send_message', 'whatsapp__send_message', '',
   '{"recipient":"12345","message":"private text"}', repeat('a', 64), now() + interval '1 hour')
RETURNING id`, owner, conversationID, toolCallID).Scan(&id)
	})
	t.Cleanup(func() {
		asOwner(t, pool, owner, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `DELETE FROM aura.message_drafts WHERE id = $1`, id)
			return err
		})
	})
	return id
}

// StartOldDispatch moves an OldImmediateDraft to the state the older version left while it was sending.
func StartOldDispatch(t testing.TB, pool *pgxpool.Pool, owner, draftID string) {
	t.Helper()
	asOwner(t, pool, owner, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE aura.message_drafts SET status = 'dispatching', dispatch_started_at = now(),
  effective_args = original_args, effective_fingerprint = original_fingerprint WHERE id = $1`, draftID)
		return err
	})
}

func asOwner(t testing.TB, pool *pgxpool.Pool, owner string, act func(context.Context, pgx.Tx) error) {
	t.Helper()
	ctx := context.Background()
	if err := db.WithIdentityTxRaw(ctx, pool, owner, func(tx pgx.Tx) error { return act(ctx, tx) }); err != nil {
		t.Fatalf("old draft: %v", err)
	}
}
