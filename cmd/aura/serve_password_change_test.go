package main

import (
	"context"
	"errors"
	"net/http"
	"testing"

	authulaservices "github.com/Authula/authula/services"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/agui"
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

func TestPasswordChangerRefusesWithoutABackend(t *testing.T) {
	changer := newAuthulaPasswordChanger(nil, nil)
	if err := changer.ChangePassword(context.Background(), "00000000-0000-0000-0000-000000000001", "a", "b"); !errors.Is(err, errPasswordBackendUnavailable) {
		t.Fatalf("change = %v, want the backend refusal", err)
	}
}
