package runner

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// needsGatedCard reports whether the next gated call of the conversation would show a card.
func needsGatedCard(t *testing.T, r *Runner, ctx context.Context, convID string) bool {
	t.Helper()
	review, err := r.gateway.Review(gateway.WithResponder(ctx), parkFixtureSpec("skill_manage", true),
		json.RawMessage(gatedDeleteArgs), gateway.ReservationKey{ConversationID: convID, ToolCallID: "next"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return review.Needed
}

// The card of the main chat, as the chat's own run parks it, offers no "for this conversation".
func TestTheMainChatsCardOffersNoSession(t *testing.T) {
	for kind, want := range map[string]string{
		conversations.KindChat: "once,session,always",
		conversations.KindMain: "once,always",
	} {
		h := newParkHarness(t, nil, agenttest.MakeToolCall("G", "skill_manage", gatedDeleteArgs))
		h.conv.convs[h.convID].Kind = kind
		if _, err := drain(h.r.Turn(ownedCtx(), h.convID, new("tidy up"))); err != nil {
			t.Fatal(err)
		}
		pending, err := h.pause.ListPending(ownedCtx(), h.convID)
		if err != nil || len(pending) != 1 {
			t.Fatalf("%s: %d cards, %v", kind, len(pending), err)
		}
		var options []gateway.ScopeOption
		if err := json.Unmarshal(pending[0].Options, &options); err != nil {
			t.Fatal(err)
		}
		var scopes []string
		for _, o := range options {
			scopes = append(scopes, strings.Split(o.Value, ":")[1])
		}
		if got := strings.Join(scopes, ","); got != want {
			t.Errorf("the card of a %s chat offers %s, want %s", kind, got, want)
		}
	}
}

// unreadableConv is a conversation store whose read of a conversation fails.
type unreadableConv struct{ ConversationStore }

func (unreadableConv) Get(context.Context, string) (conversations.Conversation, error) {
	return conversations.Conversation{}, errors.New("postgres is down")
}

// An old page still offers "for this conversation" on a card of the main chat. The yes is taken and
// covers the one call, also when the chat cannot be read; a chat that ends keeps the choice.
func TestASessionYesInTheMainChatIsOnce(t *testing.T) {
	for name, tc := range map[string]struct {
		arrange func(*parkHarness)
		again   bool
	}{
		"a chat that ends": {func(*parkHarness) {}, false},
		"the main chat":    {func(h *parkHarness) { h.conv.convs[h.convID].Kind = conversations.KindMain }, true},
		"an unread chat":   {func(h *parkHarness) { h.r.Conv = unreadableConv{h.r.Conv} }, true},
	} {
		t.Run(name, func(t *testing.T) {
			h, c := newApprovalHarness(t)
			token := c.tokenOf(t, "G")
			answer := optionValue(t, h.pause, token, gateway.ScopeSession)
			tc.arrange(h)
			directive, err := h.r.SubmitAnswer(ownedCtx(), token, ResponseInput{Action: askuser.ActionAccept, Content: answer})
			if err != nil {
				t.Fatalf("the yes is refused: %v (%+v)", err, directive)
			}
			if s := c.statusOf(token); s != toolapprovals.StatusAccepted {
				t.Errorf("record = %s, want accepted", s)
			}
			if got := needsGatedCard(t, h.r, ownedCtx(), h.convID); got != tc.again {
				t.Errorf("the next call needs a card: %v, want %v", got, tc.again)
			}
		})
	}
}
