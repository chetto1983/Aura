package webauth

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	totprepository "github.com/Authula/authula/plugins/totp/repository"
)

// MustChangePasswordKey is the Authula user-metadata marker an identity created with an
// admin-set password carries until that password is changed.
const MustChangePasswordKey = "aura_must_change_password"

// AccountState is what the cockpit shows about the signed-in session's own Authula account.
type AccountState struct {
	TOTPEnabled            bool
	PasswordChangeRequired bool
}

// AccountState reads the session's account facts. Every read error is returned rather than
// a zero value: a false TOTPEnabled would offer to enable over an enabled record.
func (v *Validator) AccountState(r *http.Request) (AccountState, error) {
	session, err := v.SessionIdentity(r)
	if err != nil {
		return AccountState{}, err
	}
	ctx := r.Context()
	users := v.provider.CoreServices().UserService
	if users == nil {
		return AccountState{}, errors.New("webauth: authula user service unavailable")
	}
	user, err := users.GetByID(ctx, session.UserID)
	if err != nil {
		return AccountState{}, fmt.Errorf("webauth: read the session's user: %w", err)
	}
	if user == nil {
		return AccountState{}, errors.New("webauth: the session's user does not exist")
	}
	totpEnabled, err := v.provider.totpEnabled(ctx, session.UserID)
	if err != nil {
		return AccountState{}, fmt.Errorf("webauth: read two-step sign-in status: %w", err)
	}
	return AccountState{
		TOTPEnabled:            totpEnabled,
		PasswordChangeRequired: user.Metadata[MustChangePasswordKey] == true,
	}, nil
}

// totpEnabled reads Authula's TOTP record through its own repository: no plugin route says
// whether TOTP is on, and the record exists, disabled, between /totp/enable and /totp/verify.
func (p *Provider) totpEnabled(ctx context.Context, userID string) (bool, error) {
	if p == nil || p.auth == nil {
		return false, errors.New("webauth: authula provider not built")
	}
	return totprepository.NewTOTPRepository(p.auth.DB()).IsEnabled(ctx, userID)
}
