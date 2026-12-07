package main

import (
	"context"
	"errors"
	"testing"

	"github.com/chetto1983/aura/internal/identity"
	"github.com/chetto1983/aura/internal/onboarding"
	"github.com/chetto1983/aura/internal/webauth"
)

type fakeProfileIdentities map[string]identity.Identity

func (f fakeProfileIdentities) GetIdentityByID(_ context.Context, id string) (identity.Identity, error) {
	person, ok := f[id]
	if !ok {
		return identity.Identity{}, identity.ErrIdentityNotFound
	}
	return person, nil
}

type fakeProfileAnswers struct {
	answers map[string]onboarding.Answers
	err     error
}

func (f fakeProfileAnswers) Load(_ context.Context, id string) (onboarding.Answers, bool, error) {
	answers, ok := f.answers[id]
	return answers, ok, f.err
}

func TestMCPTokenProfilesNamesPeopleOnly(t *testing.T) {
	identities := fakeProfileIdentities{
		"ada":     {ID: "ada", Name: "ada@example.test", Kind: "user"},
		"grace":   {ID: "grace", Name: "grace@example.test", Kind: "user"},
		"service": {ID: "service", Name: "scheduler", Kind: "service"},
	}
	answers := fakeProfileAnswers{answers: map[string]onboarding.Answers{"ada": {Name: "Ada Lovelace"}}}
	lookup := mcpTokenProfiles(identities, answers)

	for id, want := range map[string]webauth.MCPProfile{
		"ada":     {Email: "ada@example.test", Name: "Ada Lovelace"},
		"grace":   {Email: "grace@example.test"},
		"service": {},
	} {
		got, err := lookup(t.Context(), id)
		if err != nil || got != want {
			t.Errorf("%s: %+v, %v; want %+v", id, got, err, want)
		}
	}
	if _, err := lookup(t.Context(), "nobody"); !errors.Is(err, identity.ErrIdentityNotFound) {
		t.Errorf("an unknown identity: %v, want ErrIdentityNotFound", err)
	}
	broken := mcpTokenProfiles(identities, fakeProfileAnswers{err: errors.New("database down")})
	if _, err := broken(t.Context(), "ada"); err == nil {
		t.Error("a profile that could not be read named the person anyway")
	}
}
