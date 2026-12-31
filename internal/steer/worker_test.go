package steer

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/idempotency"
	"github.com/chetto1983/aura/internal/identityctx"
)

func TestWorkerScopeRejectsUntrustedOrMalformedCoordinates(t *testing.T) {
	const owner = "11111111-1111-1111-1111-111111111111"
	const conv = "22222222-2222-2222-2222-222222222222"
	const run = "run-33333333-3333-3333-3333-333333333333"
	ctx := identityctx.WithIdentityID(context.Background(), owner)
	for _, tc := range []struct {
		name             string
		ctx              context.Context
		conv, child, run string
	}{
		{"missing context", nil, conv, "w1", run},
		{"missing identity", context.Background(), conv, "w1", run},
		{"flat conversation", ctx, conv + "-swarm-w1", "w2", run},
		{"missing child", ctx, conv, "", run},
		{"missing run", ctx, conv, "w1", ""},
		{"malformed run", ctx, conv, "w1", "run-w1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := newWorkerScope(tc.ctx, tc.conv, tc.child, tc.run); err == nil {
				t.Fatal("invalid scope was accepted")
			}
		})
	}
	var missing *PostgresStore
	if err := missing.PushWorker(ctx, conv, "w1", run, "change output"); err == nil {
		t.Fatal("missing operation was accepted")
	}
	if _, err := missing.ForWorker(ctx, conv, "w1", run); err == nil {
		t.Fatal("missing store was accepted")
	}
	var inbox *WorkerInbox
	if len(inbox.Drain("anything")) != 0 {
		t.Fatal("nil inbox returned messages")
	}
	if err := inbox.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestCorrectionIDNamesTheOwnersOperation(t *testing.T) {
	const owner, other = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
	under := func(key string) context.Context {
		ctx, err := idempotency.WithWake(identityctx.WithIdentityID(t.Context(), owner), owner, "33333333-3333-4333-8333-333333333333", key, "")
		if err != nil {
			t.Fatal(err)
		}
		return ctx
	}
	ctx := under("one")
	first, err := CorrectionID(ctx, owner)
	again, againErr := CorrectionID(ctx, owner)
	second, secondErr := CorrectionID(under("two"), owner)
	if err := errors.Join(err, againErr, secondErr); err != nil || first == "" || first != again || first == second {
		t.Fatalf("%q, %q and %q, %v; want one name an operation", first, again, second, err)
	}
	if _, err := CorrectionID(ctx, other); !errors.Is(err, idempotency.ErrOperationContext) {
		t.Errorf("under another person's operation: %v", err)
	}
	if _, err := CorrectionID(t.Context(), owner); !errors.Is(err, idempotency.ErrOperationContext) {
		t.Errorf("under no operation: %v", err)
	}
}

func TestCheckTextRefusesWhatPushWould(t *testing.T) {
	var none *PostgresStore
	for name, store := range map[string]*PostgresStore{"configured": NewPostgresStore(nil, Config{MaxBytes: 4}), "no store": none} {
		over := strings.Repeat("x", 5)
		if store == nil {
			over = strings.Repeat("x", defaultMaxBytes+1)
		}
		if err := store.CheckText(over); !errors.Is(err, ErrTooLarge) {
			t.Errorf("%s, too long: %v", name, err)
		}
		if err := store.CheckText(" \n"); !errors.Is(err, ErrEmpty) {
			t.Errorf("%s, blank: %v", name, err)
		}
		if err := store.CheckText("€x"); err != nil {
			t.Errorf("%s, within the limit: %v", name, err)
		}
	}
}
