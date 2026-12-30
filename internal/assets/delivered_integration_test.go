//go:build db_integration

package assets

import (
	"context"
	"slices"
	"testing"

	"github.com/chetto1983/aura/internal/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// The files Aura delivered are an identity's own: not the other channels', not another's.
func TestAgentObjectKeysAreTheIdentitysOwn(t *testing.T) {
	pool := migratedAssetPool(t)
	ctx := context.Background()
	a, b := uuid.Must(uuid.NewV7()).String(), uuid.Must(uuid.NewV7()).String()
	seedAssetRLSIdentity(t, pool, a, "delivered-a-"+a[:8])
	seedAssetRLSIdentity(t, pool, b, "delivered-b-"+b[:8])
	for identityID, rows := range map[string]map[string]string{
		a: {"chat/hers.pdf": "agent", "chat/loaded.pdf": "web", "chat/gone.pdf": "agent"},
		b: {"chat/theirs.pdf": "agent"},
	} {
		for key, kind := range rows {
			err := db.WithIdentityTxRaw(ctx, pool, identityID, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, `
INSERT INTO aura.assets (id, identity_id, source_kind, source_ref, thread_id, scope, modality,
                         status, file_name, mime_type, declared_size_bytes, object_bucket, object_key, deleted_at)
VALUES ($1, $2, $3, $4, 'delivered-thread', 'thread', 'document', 'accepted', 'x.pdf', 'application/pdf', 1,
        'delivered-bucket', $4, CASE WHEN $4 = 'chat/gone.pdf' THEN now() END)`,
					uuid.Must(uuid.NewV7()).String(), identityID, kind, key)
				return err
			})
			if err != nil {
				t.Fatalf("seed %s: %v", key, err)
			}
		}
	}
	keys, err := NewStore(pool).AgentObjectKeys(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(keys)
	// A row on its way out is still of a file of hers while the object is there.
	if !slices.Equal(keys, []string{"chat/gone.pdf", "chat/hers.pdf"}) {
		t.Fatalf("keys = %v", keys)
	}
	if _, err := NewStore(pool).AgentObjectKeys(ctx, "no-identity"); err == nil {
		t.Fatal("a caller that is no identity was answered")
	}
}
