package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	authulamodels "github.com/Authula/authula/models"
	authulaservices "github.com/Authula/authula/services"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/webauth"
)

// passwordWrites runs one password write at a time, by reset or by change. Two writes racing on
// one account would each act on the password they read and the later would win while both
// answered success; serialized, the second meets the first's password (a change is then told its
// current password is wrong). It also keeps the argon2id work (64 MiB a hash) to one at a time.
// The lock is per process, which holds because a deployment runs one `aura serve`; a second
// replica would need a database lock instead.
var passwordWrites sync.Mutex

type authulaPasswordResetter struct {
	core *authulaservices.CoreServices
	pool *pgxpool.Pool
}

// errPasswordBackendUnavailable hides which Authula step failed: the caller answers 503 either way.
var errPasswordBackendUnavailable = errors.New("password reset backend unavailable")

// SetPassword is the reset's write, once the reset token has been claimed. The reset reaches it
// holding the claim transaction (one pool connection and the token's row lock) while it waits for
// passwordWrites. Those waiters are bounded: each holds a live reset token, earned with a code
// delivered through Telegram, that lasts 10 minutes and is used once.
func (r authulaPasswordResetter) SetPassword(ctx context.Context, identityID, password string) error {
	passwordWrites.Lock()
	defer passwordWrites.Unlock()
	userID, account, err := r.emailAccount(ctx, identityID)
	if err != nil {
		return err
	}
	return r.writePassword(ctx, identityID, userID, account, password)
}

// emailAccount resolves the identity's Authula user and its email-and-password account.
func (r authulaPasswordResetter) emailAccount(ctx context.Context, identityID string) (string, *authulamodels.Account, error) {
	if r.core == nil || r.core.PasswordService == nil || r.core.AccountService == nil ||
		r.core.SessionService == nil || r.pool == nil {
		return "", nil, errPasswordBackendUnavailable
	}
	id, err := parsePasswordResetIdentityID(identityID)
	if err != nil {
		return "", nil, errPasswordBackendUnavailable
	}
	var authulaUserID string
	if err := r.pool.QueryRow(ctx,
		`SELECT authula_user_id FROM aura.identity_auth_links WHERE identity_id=$1`,
		pgtype.UUID{Bytes: id, Valid: true},
	).Scan(&authulaUserID); err != nil {
		return "", nil, errPasswordBackendUnavailable
	}
	account, err := r.core.AccountService.GetByUserIDAndProvider(ctx, authulaUserID, authulamodels.AuthProviderEmail.String())
	if err != nil || account == nil {
		return "", nil, errPasswordBackendUnavailable
	}
	return authulaUserID, account, nil
}

// writePassword replaces the password, then clears the admin-set-password marker. Never the
// other way round: a failure in between leaves the marker over a password the person chose,
// never cleared over the admin's. A failed clear is reported, not returned, because the password
// stands either way: the next sign-in meets the change screen again, where the person chooses
// another password, or a reset clears the marker.
func (r authulaPasswordResetter) writePassword(ctx context.Context, identityID, userID string, account *authulamodels.Account, password string) error {
	if err := r.replacePassword(ctx, userID, account, password); err != nil {
		return err
	}
	if err := clearMustChangePassword(ctx, r.core.UserService, userID); err != nil {
		slog.Error("aura auth: the password changed but the must-change marker is still set", "identity_id", identityID, "err", err)
	}
	return nil
}

// replacePassword refuses the account's own password, then ends every session before it
// writes the new hash, so no session outlives the password it was opened with.
func (r authulaPasswordResetter) replacePassword(ctx context.Context, userID string, account *authulamodels.Account, password string) error {
	if account.Password != nil && r.core.PasswordService.Verify(password, *account.Password) {
		return agui.ErrPasswordResetSamePassword
	}
	hash, err := r.core.PasswordService.Hash(password)
	if err != nil {
		return errPasswordBackendUnavailable
	}
	account.Password = &hash
	if err := r.core.SessionService.DeleteAllByUserID(ctx, userID); err != nil {
		return errPasswordBackendUnavailable
	}
	if _, err := r.core.AccountService.Update(ctx, account); err != nil {
		return errPasswordBackendUnavailable
	}
	return nil
}

// clearMustChangePassword removes webauth.MustChangePasswordKey from the Authula user's
// metadata, the inverse of authulaCoreAdapter.EnforceFirstLogin. An unmarked user is not written.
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
