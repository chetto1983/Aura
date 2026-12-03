//go:build db_integration

// The security-question reset against a real Authula on the isolated schema: a completed reset
// clears the admin-set-password marker, keeps the rest of the user's metadata, and serializes
// with a change of the same account.
//
//	go test -tags db_integration ./cmd/aura -run TestPasswordReset -count=1 -p 1
//
// Env (no-skip-as-green): POSTGRES_PASSWORD, AURA_DB_URL, AURA_DB_MIGRATE_URL.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/webauth"
)

var markerTestPepper = []byte("marker-test-reset-token-pepper-32")

// issueResetToken stores a verified challenge and its reset token, as VerifyChallenge leaves
// them once the Telegram code checked out, and answers the token the person would hold.
func issueResetToken(t *testing.T, ctx context.Context, pool *pgxpool.Pool, identityID string) string {
	t.Helper()
	id := pgtype.UUID{Bytes: uuid.MustParse(identityID), Valid: true}
	expires := pgtype.Timestamptz{Time: time.Now().Add(10 * time.Minute), Valid: true}
	q := sqlc.New(pool)
	challenge, err := q.InsertPasswordResetChallenge(ctx, sqlc.InsertPasswordResetChallengeParams{
		IdentityID: id, CodeHash: "unused-code-hash", ExpiresAt: expires, MaxAttempts: passwordResetChallengeMaxAttempts,
	})
	if err != nil {
		t.Fatalf("insert the reset challenge: %v", err)
	}
	token := "reset-token-" + uuid.NewString()
	if _, err := q.InsertPasswordResetToken(ctx, sqlc.InsertPasswordResetTokenParams{
		TokenHash: agui.HashLookupToken(token, markerTestPepper), ChallengeID: challenge.ID,
		IdentityID: id, ExpiresAt: expires, MaxAttempts: passwordResetTokenMaxAttempts,
	}); err != nil {
		t.Fatalf("insert the reset token: %v", err)
	}
	return token
}

func newMarkerResetService(provider *webauth.Provider, pool *pgxpool.Pool) *agui.PasswordResetService {
	return agui.NewPasswordResetService(agui.PasswordResetDeps{
		Store:       recoveryStoreAdapter{pool: pool, pepper: markerTestPepper},
		Resetter:    authulaPasswordResetter{core: provider.CoreServices(), pool: pool},
		TokenPepper: markerTestPepper,
	})
}

func TestPasswordResetCompleteClearsTheMarker(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	const adminSet, reset = "admin-set-Secret1", "reset-by-me-Secret6"
	stack, provider, pool := newChangeTestStack(t, ctx, adminSet)
	user, err := stack.users.GetByID(ctx, stack.userID)
	if err != nil || user == nil {
		t.Fatalf("read the authula user: %v", err)
	}
	user.Metadata["aura_other"] = "kept"
	user.Metadata["aura_nested"] = map[string]any{"n": 2, "list": []any{"a", true}}
	if _, err := stack.users.Update(ctx, user); err != nil {
		t.Fatalf("seed the other metadata: %v", err)
	}

	service := newMarkerResetService(provider, pool)
	token := issueResetToken(t, ctx, pool, stack.identityID)
	if _, err := service.Complete(ctx, agui.PasswordResetCompleteRequest{ResetToken: token, Password: reset}); err != nil {
		t.Fatalf("complete the reset: %v", err)
	}

	after, err := stack.users.GetByID(ctx, stack.userID)
	if err != nil || after == nil {
		t.Fatalf("read the authula user back: %v", err)
	}
	if _, marked := after.Metadata[webauth.MustChangePasswordKey]; marked {
		t.Fatalf("the marker survived the reset: %v", after.Metadata)
	}
	got, _ := json.Marshal(map[string]any{"o": after.Metadata["aura_other"], "n": after.Metadata["aura_nested"]})
	if want := `{"n":{"list":["a",true],"n":2},"o":"kept"}`; string(got) != want {
		t.Fatalf("the other metadata after the clear = %s, want %s", got, want)
	}
	fresh := stack.signIn(t, reset)
	if fresh == nil {
		t.Fatal("the reset password does not sign in")
	}
	if me := stack.get("/api/me", fresh); !strings.Contains(me.Body.String(), `"password_change_required":false`) {
		t.Fatalf("/api/me after the reset = %d %s", me.Code, me.Body.String())
	}
	requireAnswer(t, "an API route after the reset", stack.get("/api/conversations", fresh), http.StatusOK, "")
}

// A reset and a change racing on one account: whichever runs second meets the first's password,
// so the reset's password is the one in force and the change either went first or was refused.
func TestPasswordResetSerializesWithAChange(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	const adminSet, reset, changed = "admin-set-Secret1", "reset-by-me-Secret6", "changed-by-me-Secret7"
	stack, provider, pool := newChangeTestStack(t, ctx, adminSet)
	service := newMarkerResetService(provider, pool)
	changer := newAuthulaPasswordChanger(provider.CoreServices(), pool)
	token := issueResetToken(t, ctx, pool, stack.identityID)

	var wg sync.WaitGroup
	var resetErr, changeErr error
	wg.Go(func() {
		_, resetErr = service.Complete(ctx, agui.PasswordResetCompleteRequest{ResetToken: token, Password: reset})
	})
	wg.Go(func() {
		changeErr = changer.ChangePassword(ctx, stack.identityID, adminSet, changed)
	})
	wg.Wait()
	if resetErr != nil {
		t.Fatalf("the reset failed: %v", resetErr)
	}
	if changeErr != nil && !errors.Is(changeErr, agui.ErrWrongCurrentPassword) {
		t.Fatalf("the change failed otherwise: %v", changeErr)
	}
	if stack.signIn(t, reset) == nil {
		t.Fatalf("the reset password is not in force (the change answered %v)", changeErr)
	}
	if stack.marked(t, ctx) {
		t.Fatal("the marker is still set")
	}
}
