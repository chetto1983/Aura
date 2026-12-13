package tools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/identityctx"
)

// CallReviewer is a tool whose call can need the operator by its own reading, whatever the
// gateway's: the host parks such a call before it runs (D6). The review runs on the call's own
// context (WithToolCallContext), the one Execute will see, so it reads the same conversation state.
//
// The gateway judges the model's arguments while an accepted call runs ExecuteArgs, so a review may
// not change what the gateway reads from them: the call's subject (its tool and action) and its
// risk tier.
type CallReviewer interface {
	ReviewCall(ctx context.Context, raw json.RawMessage) (CallReview, error)
}

// GatewayCardReviewer is a tool that shows a call the gateway asks about (an ask policy) on its
// own card when its own review does not ask: the card's text, presentation, executed arguments,
// binding and ran-note come from the tool, the options and subject from the gateway. A review
// that is not Needed leaves the gateway's card.
type GatewayCardReviewer interface {
	GatewayCard(ctx context.Context, raw json.RawMessage) (CallReview, error)
}

// CallReview is a tool's answer to "does this call need the operator?". When Needed it carries
// the card and the arguments that will execute on accept, which may differ from the model's: the
// card shows exactly what will run.
type CallReview struct {
	Needed       bool
	Question     string
	Presentation approvaltext.Presentation
	ExecuteArgs  json.RawMessage
	// Binding is state the tool re-checks at execution before it runs the accepted call; "" is none.
	Binding string
	// RanNote tells the model what ran, when ExecuteArgs differ from its own arguments (AM-9).
	RanNote string
	// StandingAction is the subject an "always" on this call is kept under; "" offers none.
	StandingAction string
}

// OperatorRequiredError refuses a call that needs the operator's accept and has none: a run with
// nobody to park it for (headless, delegated) dispatched it. It is a refusal, never an execution.
type OperatorRequiredError struct{ Tool, What string }

func (e *OperatorRequiredError) Error() string {
	return strings.TrimSpace(e.Tool+" "+e.What) + " needs the operator's approval and the operator is not in this run: " +
		"it was not run. Do not retry it; tell the operator what you would do."
}

// RequireApproval lets a call run only on the operator's accept of exactly this call: the
// dispatch's accepted call for toolName with these arguments. what names the call for the model.
func RequireApproval(ctx context.Context, toolName string, raw json.RawMessage, what string) error {
	if call, ok := ApprovedCallFor(ctx); ok && call.Authorizes(toolName, raw) {
		return nil
	}
	return &OperatorRequiredError{Tool: toolName, What: what}
}

// approvalDigest hashes what a review's card names, its parts kept apart by NUL.
func approvalDigest(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}

// requireAdministratorAccept lets a call run only on the accept of exactly this call by an
// identity mayAdminister allows; notOperator refuses any other. The caller is checked before:
// an accept by the caller itself needs no second lookup.
func requireAdministratorAccept(ctx context.Context, toolName string, raw json.RawMessage, what string,
	mayAdminister func(context.Context, string) (bool, error), notOperator error) error {
	if err := RequireApproval(ctx, toolName, raw, what); err != nil {
		return err
	}
	call, _ := ApprovedCallFor(ctx)
	if call.OperatorID == identityctx.IdentityID(ctx) {
		return nil
	}
	ok, err := mayAdminister(ctx, call.OperatorID)
	if err != nil {
		return fmt.Errorf("%s: check who approved: %w", toolName, err)
	}
	if !ok {
		return notOperator
	}
	return nil
}
