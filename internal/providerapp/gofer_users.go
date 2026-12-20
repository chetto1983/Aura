package providerapp

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// PurgeMailboxes asks Gofer to delete the user it holds for identityID, with its mailboxes,
// store and sealed credentials, and to refuse that subject's imports from then on. Gofer answers
// 202 once the deletion is durable and under way (its worker finishes it, after a restart too)
// and 200 when it has no such user; both are success. Any other answer is an error naming the
// status, never the secret.
func (g *GoferApps) PurgeMailboxes(ctx context.Context, identityID string) error {
	status, err := g.call(ctx, http.MethodDelete, "/instance/users/"+url.PathEscape(identityID), nil)
	if err != nil {
		return fmt.Errorf("providerapp: ask Gofer to remove identity %s: %w", identityID, err)
	}
	if status != http.StatusAccepted && status != http.StatusOK {
		return fmt.Errorf("providerapp: Gofer answered %d to the removal of identity %s", status, identityID)
	}
	return nil
}
