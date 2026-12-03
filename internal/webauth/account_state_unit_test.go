package webauth

import (
	"context"
	"errors"
	"testing"
	"time"

	authulamodels "github.com/Authula/authula/models"
	authulaservices "github.com/Authula/authula/services"
)

// fakeUsers answers GetByID only; any other UserService call panics on the nil embed.
type fakeUsers struct {
	authulaservices.UserService
	user *authulamodels.User
	err  error
}

func (f fakeUsers) GetByID(context.Context, string) (*authulamodels.User, error) {
	return f.user, f.err
}

func TestAccountStateFailsClosed(t *testing.T) {
	const cookie = "rawtoken"
	const uid = "authula-user-1"
	live := fakeSession{byToken: map[string]*authulamodels.Session{
		"h:" + cookie: {UserID: uid, CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour)},
	}}
	resolver := fakeResolver{byUser: map[string]string{uid: "identity-1"}}
	marked := &authulamodels.User{ID: uid, Metadata: map[string]any{MustChangePasswordKey: true}}
	backend := func(users authulaservices.UserService, totp bool, totpErr error) fakeCore {
		return fakeCore{
			cs:      &authulaservices.CoreServices{TokenService: fakeToken{}, SessionService: live, UserService: users},
			totp:    totp,
			totpErr: totpErr,
		}
	}

	tests := []struct {
		name    string
		backend fakeCore
		cookie  string
		want    AccountState
		fails   bool
		wantErr error
	}{
		{name: "no cookie", backend: backend(fakeUsers{user: marked}, true, nil), fails: true, wantErr: ErrNoSession},
		{name: "no user service", backend: backend(nil, false, nil), cookie: cookie, fails: true},
		{name: "user read fails", backend: backend(fakeUsers{err: errors.New("db down")}, false, nil), cookie: cookie, fails: true},
		{name: "user missing", backend: backend(fakeUsers{}, false, nil), cookie: cookie, fails: true},
		{name: "totp read fails", backend: backend(fakeUsers{user: marked}, false, errors.New("db down")), cookie: cookie, fails: true},
		{
			name:    "marked with totp",
			backend: backend(fakeUsers{user: marked}, true, nil),
			cookie:  cookie,
			want:    AccountState{TOTPEnabled: true, PasswordChangeRequired: true},
		},
		{
			name:    "no metadata",
			backend: backend(fakeUsers{user: &authulamodels.User{ID: uid}}, false, nil),
			cookie:  cookie,
			want:    AccountState{},
		},
		{
			name: "marker not a true boolean",
			backend: backend(fakeUsers{user: &authulamodels.User{ID: uid, Metadata: map[string]any{
				MustChangePasswordKey: "true",
			}}}, false, nil),
			cookie: cookie,
			want:   AccountState{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NewValidator(tt.backend, resolver).AccountState(reqWithCookie(tt.cookie))
			switch {
			case tt.wantErr != nil && !errors.Is(err, tt.wantErr):
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			case tt.fails && err == nil:
				t.Fatalf("AccountState = %+v with no error, want a failure", got)
			case !tt.fails && err != nil:
				t.Fatalf("AccountState: %v", err)
			case got != tt.want:
				t.Fatalf("AccountState = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestProviderTOTPEnabledWithoutAuthula(t *testing.T) {
	if _, err := (&Provider{}).totpEnabled(context.Background(), "user"); err == nil {
		t.Fatal("totpEnabled on a provider with no Authula returned no error")
	}
}
