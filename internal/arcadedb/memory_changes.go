package arcadedb

import (
	"context"
	"fmt"
	"time"
)

// FactsChangedSince reports whether the person's memory gained or closed a fact after since; a zero
// since asks whether it holds any. An identity with no memory yet has nothing that changed. A fact
// erased leaves nothing to see, and folding two entities moves facts without dating them, so
// neither counts.
func (b *TenantBackfill) FactsChangedSince(ctx context.Context, identityID string, since time.Time) (bool, error) {
	if !b.wired() {
		return false, fmt.Errorf("arcadedb: the memory change check is not configured")
	}
	found, _, err := b.sweepTenant(ctx, identityID, func(ctx context.Context, client *Client, _ string) (int, error) {
		changed, err := client.factsChangedSince(ctx, since)
		if err != nil || !changed {
			return 0, err
		}
		return 1, nil
	})
	return found > 0, err
}

// factsChangedSince compares with > on bound RFC3339 text, which ArcadeDB coerces to a DATETIME for
// the range operators (rfc3339Instant says what it does for equality).
func (c *Client) factsChangedSince(ctx context.Context, since time.Time) (bool, error) {
	statement, params := "SELECT @rid FROM "+factEdgeType+" LIMIT 1", map[string]any(nil)
	if !since.IsZero() {
		statement = "SELECT @rid FROM " + factEdgeType + " WHERE created_at > :since OR expired_at > :since LIMIT 1"
		params = map[string]any{"since": since.UTC().Format(time.RFC3339)}
	}
	rows, err := c.Query(ctx, statement, params)
	if err != nil {
		return false, fmt.Errorf("facts changed since %s: %w", since.UTC().Format(time.RFC3339), err)
	}
	return len(rows) > 0, nil
}
