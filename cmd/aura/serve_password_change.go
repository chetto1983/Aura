package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"

	authulaservices "github.com/Authula/authula/services"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/webauth"
)

// authulaPasswordChanger is POST /api/me/password's backend: the reset's setter, behind a check
// of the current password, followed by clearing the admin-set-password marker.
//
// One change runs at a time. Two concurrent changes of one account would both verify the old
// password and the later write would win while both answered 204; serialized, the second meets
// the new password and is told the current one is wrong. It also keeps the argon2id work this
// route does (64 MiB a hash) to one at a time.
type authulaPasswordChanger struct {
	resetter authulaPasswordResetter
	mu       *sync.Mutex
}

func newAuthulaPasswordChanger(core *authulaservices.CoreServices, pool *pgxpool.Pool) authulaPasswordChanger {
	return authulaPasswordChanger{resetter: authulaPasswordResetter{core: core, pool: pool}, mu: &sync.Mutex{}}
}

func (c authulaPasswordChanger) ChangePassword(ctx context.Context, identityID, current, next string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	userID, account, err := c.resetter.emailAccount(ctx, identityID)
	if err != nil {
		return err
	}
	if account.Password == nil || !c.resetter.core.PasswordService.Verify(current, *account.Password) {
		return agui.ErrWrongCurrentPassword
	}
	if err := c.resetter.replacePassword(ctx, userID, account, next); err != nil {
		return err
	}
	if err := clearMustChangePassword(ctx, c.resetter.core.UserService, userID); err != nil {
		reportMarkerLeftSet(identityID, err)
	}
	return nil
}

// reportMarkerLeftSet records a change whose password was written but whose marker was not.
// The change stands: the next sign-in, with the new password, meets the change screen again.
func reportMarkerLeftSet(identityID string, err error) {
	slog.Error("aura auth: the password changed but the must-change marker is still set", "identity_id", identityID, "err", err)
}

// clearMustChangePassword removes webauth.MustChangePasswordKey from the Authula user's
// metadata, the inverse of authulaCoreAdapter.EnforceFirstLogin.
func clearMustChangePassword(ctx context.Context, users authulaservices.UserService, userID string) error {
	if users == nil {
		return errors.New("clear the must-change marker: authula user service unavailable")
	}
	user, err := users.GetByID(ctx, userID)
	if err != nil {
		return fmt.Errorf("clear the must-change marker: read authula user: %w", err)
	}
	if user == nil {
		return fmt.Errorf("clear the must-change marker: authula user %q not found", userID)
	}
	if _, marked := user.Metadata[webauth.MustChangePasswordKey]; !marked {
		return nil
	}
	delete(user.Metadata, webauth.MustChangePasswordKey)
	if _, err := users.Update(ctx, user); err != nil {
		return fmt.Errorf("clear the must-change marker: update authula user: %w", err)
	}
	return nil
}

type accountSecurityServer interface {
	SetAccountStateReader(func(*http.Request) (agui.AccountState, error))
	SetPasswordChanger(agui.PasswordChanger)
}

// wireAccountSecurity gives /api/me the account facts RequireAuth gates on, and mounts the
// password change. Without Authula the change answers 503, and says why in the log.
func wireAccountSecurity(server accountSecurityServer, auth agui.AuthDeps, provider passwordResetCoreProvider, pool *pgxpool.Pool) {
	server.SetAccountStateReader(auth.AccountState)
	var core *authulaservices.CoreServices
	if !isNilDependency(provider) {
		core = provider.CoreServices()
	}
	if core == nil || pool == nil {
		slog.Warn("aura serve: password change DISABLED — POST /api/me/password will answer 503",
			"authula", core != nil, "postgres", pool != nil)
		return
	}
	server.SetPasswordChanger(newAuthulaPasswordChanger(core, pool))
}
