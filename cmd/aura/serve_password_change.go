package main

import (
	"context"
	"log/slog"
	"net/http"

	authulaservices "github.com/Authula/authula/services"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/agui"
)

// authulaPasswordChanger is POST /api/me/password's backend: the reset's write, behind a check
// of the current password. It takes passwordWrites like the reset, so a change and a reset of
// one account never both act on the password they read.
type authulaPasswordChanger struct {
	resetter authulaPasswordResetter
}

func newAuthulaPasswordChanger(core *authulaservices.CoreServices, pool *pgxpool.Pool) authulaPasswordChanger {
	return authulaPasswordChanger{resetter: authulaPasswordResetter{core: core, pool: pool}}
}

func (c authulaPasswordChanger) ChangePassword(ctx context.Context, identityID, current, next string) error {
	passwordWrites.Lock()
	defer passwordWrites.Unlock()
	userID, account, err := c.resetter.emailAccount(ctx, identityID)
	if err != nil {
		return err
	}
	if account.Password == nil || !c.resetter.core.PasswordService.Verify(current, *account.Password) {
		return agui.ErrWrongCurrentPassword
	}
	if next == current {
		return c.resetter.finishFirstChange(ctx, userID, account)
	}
	return c.resetter.writePassword(ctx, identityID, userID, account, next)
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
