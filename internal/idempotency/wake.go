package idempotency

import (
	"context"
	"fmt"

	"github.com/google/uuid"
)

// WithWake mints the trusted root the tool operations of a turn Aura starts by herself derive from:
// a finished background shell, video or tool call, or a worker's report. Such a turn has no
// ingress operation, and without one the gateway denies every mutating call in it. Each wake gets a
// fresh key: a later wake of the same conversation is a different operation, never a replay of this
// one's results.
func WithWake(ctx context.Context, identityID, conversationID, source, text string) (context.Context, error) {
	wakeID := uuid.NewString()
	fingerprint, err := FingerprintTyped(struct {
		WakeID         string `json:"wake_id"`
		ConversationID string `json:"conversation_id"`
		Source         string `json:"source"`
		Text           string `json:"text"`
	}{WakeID: wakeID, ConversationID: conversationID, Source: source, Text: text})
	if err != nil {
		return nil, fmt.Errorf("wake operation fingerprint: %w", err)
	}
	return WithOperation(ctx, Operation{
		Key:         OperationKey{IdentityID: identityID, Scope: ScopeBackgroundWake, Key: conversationID + ":" + wakeID},
		Fingerprint: fingerprint,
		Correlation: wakeID,
	})
}
