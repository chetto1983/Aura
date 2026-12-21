package webauth

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/goleak"
)

type countingPurger struct {
	keys, tokens atomic.Int32
	keyErr       error
	tokenErr     error
	ran          chan struct{}
}

func (c *countingPurger) PurgeExpiredKeys(context.Context) error {
	c.keys.Add(1)
	return c.keyErr
}

func (c *countingPurger) CleanupExpiredTokens(context.Context) error {
	c.tokens.Add(1)
	if c.ran != nil {
		select {
		case c.ran <- struct{}{}:
		default:
		}
	}
	return c.tokenErr
}

func TestPurgeExpiredMCPCredentialsCleansTokensEvenWhenKeyPurgeFails(t *testing.T) {
	var logged strings.Builder
	logger := slog.New(slog.NewTextHandler(&logged, nil))
	purger := &countingPurger{keyErr: errors.New("keys down"), tokenErr: errors.New("tokens down")}

	purgeExpiredMCPCredentials(context.Background(), purger, purger, logger)

	if purger.keys.Load() != 1 || purger.tokens.Load() != 1 {
		t.Fatalf("keys purged %d times, tokens %d times; want 1 and 1", purger.keys.Load(), purger.tokens.Load())
	}
	for _, want := range []string{"keys down", "tokens down"} {
		if !strings.Contains(logged.String(), want) {
			t.Fatalf("log %q does not report %q", logged.String(), want)
		}
	}
}

func TestMCPTokenPluginCleanupRunsUntilClose(t *testing.T) {
	defer goleak.VerifyNone(t, goleak.IgnoreCurrent())
	purger := &countingPurger{ran: make(chan struct{}, 1)}
	plugin := newMCPTokenPlugin()

	plugin.startCleanup(time.Millisecond, purger, purger, slog.New(slog.DiscardHandler))
	select {
	case <-purger.ran:
	case <-time.After(5 * time.Second):
		t.Fatal("cleanup never ran")
	}
	if err := plugin.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := plugin.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if purger.keys.Load() == 0 {
		t.Fatal("cleanup ran without purging expired keys")
	}
}

func TestMCPTokenPluginCloseBeforeInitIsANoop(t *testing.T) {
	if err := newMCPTokenPlugin().Close(); err != nil {
		t.Fatalf("Close before Init: %v", err)
	}
}

func TestMCPTokenOptionsKeepRotatedKeysForTheRefreshTokenLifetime(t *testing.T) {
	options := mcpTokenOptions()
	if options.RefreshExpiresIn <= 0 {
		t.Fatalf("refresh lifetime %v; want the Authula default applied", options.RefreshExpiresIn)
	}
	if options.KeyRotationGracePeriod < options.RefreshExpiresIn {
		t.Fatalf("rotated keys verify for %v but refresh tokens live %v: a rotation strands live refresh tokens",
			options.KeyRotationGracePeriod, options.RefreshExpiresIn)
	}
}
