//go:build db_integration

package webauth

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	authula "github.com/Authula/authula"
	coreerrors "github.com/Authula/authula/core/errors"
	authulamodels "github.com/Authula/authula/models"
)

// Aura's own settings, through Authula's own cleanup and the real tables: what has expired goes, and
// nobody who is signed in is signed out, on however many devices.
func TestExpiredSessionsAreDeletedAndLiveOnesKept(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	provider, _, _ := newMultiUserProvider(t, ctx)
	sessions := provider.CoreServices().SessionService
	userID := enrollUser(t, ctx, provider, "cleanup")

	const devices = 7
	live := make([]string, devices)
	for i := range live {
		live[i] = createSession(t, ctx, provider, userID, time.Hour)
	}
	ended := createSession(t, ctx, provider, userID, -time.Minute)

	config := &authulamodels.Config{Session: sessionConfig(), Verification: verificationConfig()}
	config.Session.CleanupInterval, config.Verification.CleanupInterval = 20*time.Millisecond, 20*time.Millisecond
	for _, system := range authula.InitCoreSystems(slog.New(slog.DiscardHandler), config, provider.CoreServices()) {
		if err := system.Init(ctx); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = system.Close() })
	}

	for {
		_, err := sessions.GetByToken(ctx, ended)
		if errors.Is(err, coreerrors.ErrSessionNotFound) {
			break
		}
		if ctx.Err() != nil {
			t.Fatalf("the ended session is still there: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	for i, hashed := range live {
		if _, err := sessions.GetByToken(ctx, hashed); err != nil {
			t.Errorf("device %d of %d was signed out: %v", i+1, devices, err)
		}
	}
}

func createSession(t *testing.T, ctx context.Context, provider *Provider, userID string, lasts time.Duration) (hashed string) {
	t.Helper()
	core := provider.CoreServices()
	raw, err := core.TokenService.Generate()
	if err != nil {
		t.Fatal(err)
	}
	hashed = core.TokenService.Hash(raw)
	if _, err := core.SessionService.Create(ctx, userID, hashed, nil, nil, lasts); err != nil {
		t.Fatal(err)
	}
	return hashed
}
