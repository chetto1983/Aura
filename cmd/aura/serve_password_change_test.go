package main

import (
	"context"
	"errors"
	"net/http"
	"testing"

	authulamodels "github.com/Authula/authula/models"
	authulaservices "github.com/Authula/authula/services"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/webauth"
)

type fakeAccountSecurityServer struct {
	reader  func(*http.Request) (agui.AccountState, error)
	changer agui.PasswordChanger
}

func (f *fakeAccountSecurityServer) SetAccountStateReader(read func(*http.Request) (agui.AccountState, error)) {
	f.reader = read
}

func (f *fakeAccountSecurityServer) SetPasswordChanger(c agui.PasswordChanger) { f.changer = c }

func TestWireAccountSecurity(t *testing.T) {
	reader := func(*http.Request) (agui.AccountState, error) { return agui.AccountState{}, nil }
	auth := agui.AuthDeps{AccountState: reader}
	provider := fakePasswordResetCoreProvider{core: &authulaservices.CoreServices{}}

	server := &fakeAccountSecurityServer{}
	wireAccountSecurity(server, auth, provider, &pgxpool.Pool{})
	if server.reader == nil || server.changer == nil {
		t.Fatalf("wired reader %v, changer %v; want both", server.reader != nil, server.changer)
	}

	var typedNil *panicPasswordResetCoreProvider
	for _, tc := range []struct {
		name     string
		provider passwordResetCoreProvider
		pool     *pgxpool.Pool
	}{
		{name: "no provider", pool: &pgxpool.Pool{}},
		{name: "typed nil provider", provider: typedNil, pool: &pgxpool.Pool{}},
		{name: "no core", provider: fakePasswordResetCoreProvider{}, pool: &pgxpool.Pool{}},
		{name: "no pool", provider: provider},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := &fakeAccountSecurityServer{}
			wireAccountSecurity(server, auth, tc.provider, tc.pool)
			if server.reader == nil {
				t.Fatal("/api/me lost the account reader")
			}
			if server.changer != nil {
				t.Fatal("a password changer was wired without its backend")
			}
		})
	}
}

// fakeUserService is the slice of Authula's UserService the marker clear calls.
type fakeUserService struct {
	authulaservices.UserService
	user      *authulamodels.User
	getErr    error
	updateErr error
	updated   *authulamodels.User
}

func (f *fakeUserService) GetByID(context.Context, string) (*authulamodels.User, error) {
	return f.user, f.getErr
}

func (f *fakeUserService) Update(_ context.Context, u *authulamodels.User) (*authulamodels.User, error) {
	f.updated = u
	return u, f.updateErr
}

func TestClearMustChangePassword(t *testing.T) {
	ctx := context.Background()
	t.Run("removes only the marker", func(t *testing.T) {
		users := &fakeUserService{user: &authulamodels.User{ID: "u", Metadata: map[string]any{
			webauth.MustChangePasswordKey: true, "other": "kept",
		}}}
		if err := clearMustChangePassword(ctx, users, "u"); err != nil {
			t.Fatalf("clear: %v", err)
		}
		if users.updated == nil {
			t.Fatal("the user was not written")
		}
		if _, still := users.updated.Metadata[webauth.MustChangePasswordKey]; still || users.updated.Metadata["other"] != "kept" {
			t.Fatalf("metadata written = %v", users.updated.Metadata)
		}
	})
	t.Run("an unmarked user is not written", func(t *testing.T) {
		users := &fakeUserService{user: &authulamodels.User{ID: "u"}}
		if err := clearMustChangePassword(ctx, users, "u"); err != nil || users.updated != nil {
			t.Fatalf("clear = %v, written %v; want no write", err, users.updated)
		}
	})
	for _, tc := range []struct {
		name  string
		users authulaservices.UserService
	}{
		{name: "no user service"},
		{name: "read fails", users: &fakeUserService{getErr: errors.New("db down")}},
		{name: "no such user", users: &fakeUserService{}},
		{name: "write fails", users: &fakeUserService{
			user:      &authulamodels.User{ID: "u", Metadata: map[string]any{webauth.MustChangePasswordKey: true}},
			updateErr: errors.New("db down"),
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := clearMustChangePassword(ctx, tc.users, "u"); err == nil {
				t.Fatal("clear succeeded")
			}
		})
	}
}

func TestPasswordChangerRefusesWithoutABackend(t *testing.T) {
	changer := newAuthulaPasswordChanger(nil, nil)
	if err := changer.ChangePassword(context.Background(), "00000000-0000-0000-0000-000000000001", "a", "b"); !errors.Is(err, errPasswordBackendUnavailable) {
		t.Fatalf("change = %v, want the backend refusal", err)
	}
}
