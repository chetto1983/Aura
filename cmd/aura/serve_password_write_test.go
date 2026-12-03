package main

import (
	"context"
	"errors"
	"testing"

	authulamodels "github.com/Authula/authula/models"
	authulaservices "github.com/Authula/authula/services"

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

func markedUser() *authulamodels.User {
	return &authulamodels.User{ID: "u", Metadata: map[string]any{webauth.MustChangePasswordKey: true, "other": "kept"}}
}

func TestClearMustChangePassword(t *testing.T) {
	ctx := context.Background()
	t.Run("removes only the marker", func(t *testing.T) {
		users := &fakeUserService{user: markedUser()}
		if err := clearMustChangePassword(ctx, users, "u"); err != nil {
			t.Fatalf("clear = %v", err)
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
		{name: "write fails", users: &fakeUserService{user: markedUser(), updateErr: errors.New("db down")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := clearMustChangePassword(ctx, tc.users, "u"); err == nil {
				t.Fatal("clear = nil; want an error")
			}
		})
	}
}
