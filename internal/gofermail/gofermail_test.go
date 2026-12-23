package gofermail

import (
	"context"
	"errors"
	"testing"

	"github.com/chetto1983/aura/internal/mcp"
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
	for kind, want := range map[string]string{"gmail": "Gmail", "outlook": "Microsoft", "imap": "IMAP", "fastmail": "fastmail", "": "Posta"} {
		if got := ProviderName(kind); got != want {
			t.Errorf("ProviderName(%q) = %q, want %q", kind, got, want)
		}
	}
}

// One account's folders are asked of Gofer by account and filtered by it again, so another's never
// counts; "" is every account's, asked with no argument.
func TestFoldersOfAnAccountAndARole(t *testing.T) {
	var asked []any
	c := callerFunc(func(_ context.Context, _ string, args map[string]any) (string, error) {
		asked = append(asked, args["account_id"])
		return `{"folders":[{"id":"1","account_id":"a1","role":"sent"},{"id":"2","account_id":"a2","role":"sent"},{"id":"3","account_id":"a1","role":"drafts"}]}`, nil
	})
	all, err := Folders(context.Background(), c, "")
	if err != nil || len(all) != 3 || len(WithRole(all, "sent")) != 2 {
		t.Fatalf("all %+v, %v", all, err)
	}
	one, err := Folders(context.Background(), c, "a1")
	if err != nil || len(one) != 2 || len(WithRole(one, "sent")) != 1 || WithRole(one, "sent")[0].ID != "1" || WithRole(one, "trash") != nil {
		t.Fatalf("one %+v, %v", one, err)
	}
	if asked[0] != nil || asked[1] != "a1" {
		t.Fatalf("asked %v", asked)
	}
}

// Only the tool's own whole answer says that a message is gone, and it needs no second call.
func TestOnlyTheToolsWholeAnswerIsNoMessage(t *testing.T) {
	const answer = "no message with that ID"
	for name, c := range map[string]struct {
		err   error
		gone  bool
		calls int
	}{
		"the answer":         {mcp.DecodeToolCallError("mail", "read_message", answer), true, 1},
		"inside another one": {mcp.DecodeToolCallError("mail", "read_message", "the message's body couldn't be downloaded: "+answer), false, 2},
		"another answer":     {mcp.DecodeToolCallError("mail", "read_message", "not signed in"), false, 2},
		"not an answer":      {errors.New(answer), false, 2},
	} {
		calls := 0
		mail := callerFunc(func(context.Context, string, map[string]any) (string, error) {
			calls++
			return "", c.err
		})
		err := Call(context.Background(), mail, "read_message", nil, &Message{})
		if err == nil || errors.Is(err, ErrNoMessage) != c.gone || calls != c.calls {
			t.Errorf("%s: %v after %d calls", name, err, calls)
		}
	}
}
