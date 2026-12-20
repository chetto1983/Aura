package runner

import (
	"context"
	"sync"
	"testing"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/gateway"
)

// titledGrants is a durable grant store that keeps the title each grant was recorded with.
type titledGrants struct {
	mu     sync.Mutex
	titles map[string]string
}

func (g *titledGrants) Grant(_ context.Context, _, tool, action, title, _ string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.titles[tool+" "+action] = title
	return nil
}

func (*titledGrants) Has(context.Context, string, string, string) (bool, error) { return false, nil }

// An "always" accept records its grant under the title of the card that created it, the one its
// record kept when the call was parked.
func TestAnAlwaysGrantKeepsTheTitleOfItsCard(t *testing.T) {
	h, c := newApprovalHarness(t)
	grants := &titledGrants{titles: map[string]string{}}
	h.r.gateway.SetGrantStore(grants)
	c.records[0].Title = "Elimina una skill"
	token := c.tokenOf(t, "G")
	if _, err := h.r.SubmitAnswer(ownedCtx(), token, ResponseInput{
		Action: askuser.ActionAccept, Content: optionValue(t, h.pause, token, gateway.ScopeAlways),
	}); err != nil {
		t.Fatalf("SubmitAnswer: %v", err)
	}
	if got, ok := grants.titles["skill_manage delete"]; !ok || got != "Elimina una skill" {
		t.Fatalf("grants = %v, want skill_manage delete recorded as %q", grants.titles, "Elimina una skill")
	}
}
