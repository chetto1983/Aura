package main

import (
	"context"

	"github.com/chetto1983/aura/internal/identity"
	"github.com/chetto1983/aura/internal/onboarding"
	"github.com/chetto1983/aura/internal/webauth"
)

type mcpProfileIdentities interface {
	GetIdentityByID(ctx context.Context, identityID string) (identity.Identity, error)
}

type mcpProfileAnswers interface {
	Load(ctx context.Context, identityID string) (onboarding.Answers, bool, error)
}

// mcpTokenProfiles names the person each Aura MCP token is minted for. A person is a kind='user'
// identity, whose name is the email it signs in with (identity.CreateUser); the display name is the one
// onboarding stored, if any. Any other kind names nobody.
func mcpTokenProfiles(identities mcpProfileIdentities, answers mcpProfileAnswers) webauth.MCPProfileLookup {
	return func(ctx context.Context, identityID string) (webauth.MCPProfile, error) {
		person, err := identities.GetIdentityByID(ctx, identityID)
		if err != nil || person.Kind != "user" {
			return webauth.MCPProfile{}, err
		}
		profile, _, err := answers.Load(ctx, identityID)
		if err != nil {
			return webauth.MCPProfile{}, err
		}
		return webauth.MCPProfile{Email: person.Name, Name: profile.Name}, nil
	}
}
