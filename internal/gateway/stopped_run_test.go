package gateway

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/tools"
)

// A Stop is not an approval question (measured on the lab VM 2026-11-29: after a Stop, a
// sibling web_search's policy lookup failed on the cancelled ctx, fell back to PolicyAsk and
// was denied approval_not_parked, which the model reported as "blocked by policy").

// ctxPolicies answers a lookup as a real store does once its ctx is done.
type ctxPolicies struct{}

func (ctxPolicies) Get(ctx context.Context, _, _, _ string) (Policy, bool, error) {
	return "", false, ctx.Err()
}

// cancellingGrants cancels the run during the always-grant lookup, which then fails.
type cancellingGrants struct {
	*fakeGrants
	cancel context.CancelFunc
}

func (g cancellingGrants) Has(ctx context.Context, _, _, _ string) (bool, error) {
	g.cancel()
	return false, ctx.Err()
}

func TestAStoppedRunIsNotAskedForApproval(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		spec tools.Spec
		args []byte
	}{
		{"a read", readOnlySpec(), []byte(`{"path":"x"}`)},
		{"a gated call with a person", gatedSpec(), gatedArgs()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g, store, ctx := approvedGateway()
			g.SetPolicyStore(ctxPolicies{})
			ctx, cancel := context.WithCancel(ctx)
			cancel()

			v, err := g.Decide(ctx, tc.spec, tc.args, testKey())
			if !errors.Is(err, tools.ErrRunStopped) {
				t.Fatalf("Decide = %+v, %v; want the run-stopped answer", v, err)
			}
			if v.Decision != "" || len(store.reserves()) != 0 || len(store.calls()) != 0 {
				t.Fatalf("verdict %+v, reservations %d, facts %d; want nothing written", v, len(store.reserves()), len(store.calls()))
			}
		})
	}
}

// A deadline is the run's end too, and so is a cancel that lands during the grant lookup.
func TestARunEndingDuringALookupIsStopped(t *testing.T) {
	t.Parallel()
	g, store, ctx := approvedGateway()
	ctx, cancel := context.WithDeadline(ctx, time.Now().Add(-time.Second))
	defer cancel()
	g.SetPolicyStore(ctxPolicies{})
	if v, err := g.Decide(ctx, gatedSpec(), gatedArgs(), testKey()); !errors.Is(err, tools.ErrRunStopped) {
		t.Fatalf("past the deadline: %+v, %v; want stopped", v, err)
	}

	stopCtx, stop := context.WithCancel(headlessContext())
	g.SetPolicyStore(nil)
	g.SetGrantStore(cancellingGrants{fakeGrants: newFakeGrants(), cancel: stop})
	if v, err := g.Decide(stopCtx, gatedSpec(), gatedArgs(), testKey()); !errors.Is(err, tools.ErrRunStopped) {
		t.Fatalf("cancelled during the grant lookup: %+v, %v; want stopped, never a refusal for want of an approver", v, err)
	}
	if n := len(store.reserves()); n != 0 {
		t.Fatalf("%d reservations on a stopped run", n)
	}
}

// A store failure while the run lives still asks: only the run's own end is not a question.
func TestAPolicyStoreErrorOnALiveRunStillAsks(t *testing.T) {
	t.Parallel()
	g, _, ctx := approvedGateway()
	g.SetPolicyStore(&fakePolicies{err: errors.New("connection reset")})
	v, err := g.Decide(ctx, readOnlySpec(), []byte(`{"path":"x"}`), testKey())
	if err != nil || v.Decision != Deny || v.Reason != approvalNotParkedReason {
		t.Fatalf("Decide = %+v, %v; want the ask fallback refusing an unparked call", v, err)
	}
}
