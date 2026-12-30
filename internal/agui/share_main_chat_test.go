//go:build db_integration

package agui

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/identity"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/jackc/pgx/v5"
)

// The main chat is not shared whole: no link is made of it, and one that exists is not renewed. That
// link still opens, is listed and can be revoked, and the other chats are shared as before.
func TestShareOfTheMainChatIsRefused(t *testing.T) {
	env := newShareAPIEnv(t, migratedPool(t), true)
	owner, convID := seedOwnerAndConversation(t, env, oneTurn())
	if err := identity.New(env.pool).GrantCapability(ownerCtx(), owner, "share.public"); err != nil {
		t.Fatal(err)
	}
	main, err := env.convStore.EnsureMain(identityctx.WithIdentityID(t.Context(), owner), owner)
	if err != nil {
		t.Fatal(err)
	}
	// A link made of the main chat before it was refused.
	link := createShare(t, env, owner, convID, "internal", http.StatusCreated)
	if err := db.WithIdentityTxRaw(t.Context(), env.pool, owner, func(tx pgx.Tx) error {
		tag, err := tx.Exec(t.Context(), `UPDATE aura.shared_links SET conversation_id=$1 WHERE id=$2`, main.ID, link.ID)
		if err == nil && tag.RowsAffected() != 1 {
			err = pgx.ErrNoRows
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}

	refused := map[string][3]string{
		"an internal link": {http.MethodPost, "/api/shares", `{"conversation_id":"` + main.ID + `","tier":"internal"}`},
		"a public link":    {http.MethodPost, "/api/shares", `{"conversation_id":"` + main.ID + `","tier":"public"}`},
		"a renewal":        {http.MethodPatch, "/api/shares/" + link.ID + "/snapshot", ""},
	}
	for name, c := range refused {
		rec := shareReq(env.server, c[0], c[1], owner, c[2])
		if rec.Code != http.StatusConflict || strings.TrimSpace(rec.Body.String()) != `{"error":"main_chat"}` {
			t.Errorf("%s = %d %s, want 409 main_chat", name, rec.Code, rec.Body)
		}
	}
	stranger := seedShareExportIdentity(t, env.pool)
	for _, name := range []string{"an internal link", "a renewal"} {
		c := refused[name]
		if rec := shareReq(env.server, c[0], c[1], stranger, c[2]); rec.Code != http.StatusNotFound {
			t.Errorf("a stranger's try at %s = %d %s, want 404", name, rec.Code, rec.Body)
		}
	}

	listed := func() (links []shareLinkResponse) {
		t.Helper()
		rec := shareReq(env.server, http.MethodGet, "/api/shares", owner, "")
		if err := json.Unmarshal(rec.Body.Bytes(), &links); err != nil {
			t.Fatalf("list = %d %s: %v", rec.Code, rec.Body, err)
		}
		return links
	}
	if got := listed(); len(got) != 1 || got[0].ID != link.ID || got[0].RevokedAt != nil {
		t.Errorf("the links are %+v, want the old one alone and live", got)
	}
	if _, _, err := env.adapter.ResolveInternal(t.Context(), link.ID, stranger); err != nil {
		t.Errorf("the old link does not open: %v", err)
	}
	if rec := shareReq(env.server, http.MethodDelete, "/api/shares/"+link.ID, owner, ""); rec.Code != http.StatusNoContent {
		t.Errorf("revoking the old link = %d %s, want 204", rec.Code, rec.Body)
	}
	if _, _, err := env.adapter.ResolveInternal(t.Context(), link.ID, stranger); err == nil {
		t.Error("the revoked link still opens")
	}
	createShare(t, env, owner, convID, "internal", http.StatusCreated)
}
