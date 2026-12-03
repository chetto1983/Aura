package main

import (
	"context"
	"errors"
	"testing"
	"time"

	authulamodels "github.com/Authula/authula/models"
	authulaservices "github.com/Authula/authula/services"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/webauth"
)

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

type fakeSessionService struct {
	authulaservices.SessionService
	err   error
	ended int
}

func (f *fakeSessionService) DeleteAllByUserID(context.Context, string) error {
	f.ended++
	return f.err
}

func markedUser() *authulamodels.User {
	return &authulamodels.User{ID: "u", Metadata: map[string]any{webauth.MustChangePasswordKey: true, "other": "kept"}}
}

func TestClearMustChangePassword(t *testing.T) {
	ctx := context.Background()
	t.Run("removes only the marker", func(t *testing.T) {
		users := &fakeUserService{user: markedUser()}
		cleared, err := clearMustChangePassword(ctx, users, "u")
		if err != nil || !cleared {
			t.Fatalf("clear = %v, %v; want cleared", cleared, err)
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
		if cleared, err := clearMustChangePassword(ctx, users, "u"); err != nil || cleared || users.updated != nil {
			t.Fatalf("clear = %v, %v, written %v; want no write", cleared, err, users.updated)
		}
	})
	for _, tc := range []struct {
		name  string
		users authulaservices.UserService
	}{
		{name: "no user service"},
		{name: "read fails", users: &fakeUserService{getErr: errors.New("db down")}},
		{name: "no such user", users: &fakeUserService{}},
		{name: "write fails", users: &fakeUserService{user: markedUser(), updateErr: errors.New("db down")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if cleared, err := clearMustChangePassword(ctx, tc.users, "u"); err == nil || cleared {
				t.Fatalf("clear = %v, %v; want an error", cleared, err)
			}
		})
	}
}

func TestFinishFirstChange(t *testing.T) {
	ctx := context.Background()
	created := time.Date(2026, 12, 3, 13, 41, 26, 0, time.UTC)
	rewritten := &authulamodels.Account{CreatedAt: created, UpdatedAt: created.Add(time.Second)}
	resetter := func(users *fakeUserService, sessions *fakeSessionService) authulaPasswordResetter {
		return authulaPasswordResetter{core: &authulaservices.CoreServices{UserService: users, SessionService: sessions}}
	}

	t.Run("an account never rewritten keeps the admin-set password refused", func(t *testing.T) {
		users, sessions := &fakeUserService{user: markedUser()}, &fakeSessionService{}
		untouched := &authulamodels.Account{CreatedAt: created, UpdatedAt: created}
		if err := resetter(users, sessions).finishFirstChange(ctx, "u", untouched); !errors.Is(err, agui.ErrPasswordResetSamePassword) {
			t.Fatalf("finish = %v, want the same-password refusal", err)
		}
		if users.updated != nil || sessions.ended != 0 {
			t.Fatal("a refused finish wrote the user or ended the sessions")
		}
	})
	t.Run("an unmarked account is the same password", func(t *testing.T) {
		users, sessions := &fakeUserService{user: &authulamodels.User{ID: "u"}}, &fakeSessionService{}
		if err := resetter(users, sessions).finishFirstChange(ctx, "u", rewritten); !errors.Is(err, agui.ErrPasswordResetSamePassword) {
			t.Fatalf("finish = %v, want the same-password refusal", err)
		}
		if sessions.ended != 0 {
			t.Fatal("a refused finish ended the sessions")
		}
	})
	t.Run("a failed clear fails closed", func(t *testing.T) {
		users, sessions := &fakeUserService{user: markedUser(), updateErr: errors.New("db down")}, &fakeSessionService{}
		err := resetter(users, sessions).finishFirstChange(ctx, "u", rewritten)
		if err == nil || errors.Is(err, agui.ErrPasswordResetSamePassword) {
			t.Fatalf("finish = %v, want a backend error", err)
		}
		if sessions.ended != 0 {
			t.Fatal("a failed finish ended the sessions")
		}
	})
	t.Run("clears the marker and ends the sessions", func(t *testing.T) {
		for _, endErr := range []error{nil, errors.New("sessions down")} {
			users, sessions := &fakeUserService{user: markedUser()}, &fakeSessionService{err: endErr}
			if err := resetter(users, sessions).finishFirstChange(ctx, "u", rewritten); err != nil {
				t.Fatalf("finish with session error %v = %v", endErr, err)
			}
			if _, still := users.updated.Metadata[webauth.MustChangePasswordKey]; still || sessions.ended != 1 {
				t.Fatalf("marker still set %v, sessions ended %d", still, sessions.ended)
			}
		}
	})
}
