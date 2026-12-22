package gofermail

import (
	"context"
	"errors"
	"testing"
)

type callerFunc func(ctx context.Context, tool string, args map[string]any) (string, error)

func (f callerFunc) Call(ctx context.Context, tool string, args map[string]any) (string, error) {
	return f(ctx, tool, args)
}

// A mount that is not there is not asked again, and neither is a read cut by the run's end.
func TestAReadIsNotRetriedWhenNothingCanAnswer(t *testing.T) {
	calls := 0
	absent := callerFunc(func(context.Context, string, map[string]any) (string, error) {
		calls++
		return "", ErrNotConfigured
	})
	if _, err := MailAccounts(context.Background(), absent); !errors.Is(err, ErrNotConfigured) || calls != 1 {
		t.Fatalf("err %v after %d calls", err, calls)
	}
	ctx, cancel := context.WithCancel(context.Background())
	calls = 0
	ending := callerFunc(func(context.Context, string, map[string]any) (string, error) {
		calls++
		cancel()
		return "", errors.New("connection reset")
	})
	if _, err := MailAccounts(ctx, ending); !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("err %v after %d calls", err, calls)
	}
}

// A notice names an account by its kind: an unknown kind as Gofer gives it, none as mail.
func TestProviderName(t *testing.T) {
	for kind, want := range map[string]string{"gmail": "Gmail", "microsoft": "Microsoft", "imap": "IMAP", "fastmail": "fastmail", "": "Posta"} {
		if got := ProviderName(kind); got != want {
			t.Errorf("ProviderName(%q) = %q, want %q", kind, got, want)
		}
	}
}
