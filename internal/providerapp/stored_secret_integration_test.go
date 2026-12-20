//go:build db_integration

package providerapp

import (
	"context"
	"testing"

	"github.com/chetto1983/aura/internal/secret"
	"github.com/chetto1983/aura/internal/testenv"
)

// A secret saved by the package's earlier name must still open: the key derivation label is
// written out here, not read from the package, so renaming it in store.go fails this test.
func TestTheStoredSecretStillOpensAfterTheRename(t *testing.T) {
	store, pool := liveStore(t)
	ctx := context.Background()
	sealer, err := secret.NewSealer(testenv.Require(t, "AURA_AUTHULA_SECRET"), "aura-pim-provider-app-key-v1")
	if err != nil {
		t.Fatalf("NewSealer: %v", err)
	}
	ciphertext, err := sealer.Seal([]byte("sealed-before-the-rename"))
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO aura.pim_provider_app (provider, client_id, client_secret_ciphertext, updated_by)
		VALUES ('google', 'old-cid', $1, 'admin')`, ciphertext); err != nil {
		t.Fatalf("insert the old row: %v", err)
	}
	got, err := store.Get(ctx, Google)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.ClientID != "old-cid" || got.ClientSecret != "sealed-before-the-rename" || !got.SecretSet {
		t.Fatalf("Get = %+v, want the old row with its secret opened", got)
	}
}
