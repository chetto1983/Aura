package webauth

import (
	"cmp"
	"context"
	"fmt"
)

// The two claims that name the person a token is minted for. Relaticle, the team CRM, signs the person
// in by them and names each record's writer (docs/superpowers/specs/2026-12-05-crm-cockpit-view-design.md
// §2); the other resource servers ignore them.
const (
	mcpEmailClaim = "email"
	mcpNameClaim  = "name"
)

// MCPProfile is what an Aura MCP access token says about its identity: the sign-in email and the
// display name.
type MCPProfile struct {
	Email string
	Name  string
}

// MCPProfileLookup reads an identity's profile for its tokens. An identity that is not a person has
// none: the zero profile, and tokens without the two claims.
type MCPProfileLookup func(ctx context.Context, identityID string) (MCPProfile, error)

// profile is the identity's profile, or the zero one on a server built without a lookup. A lookup
// error mints nothing: a token missing the email is one Relaticle refuses, reported as a bad token.
func (s *OAuthServer) profile(ctx context.Context, identityID string) (MCPProfile, error) {
	if s.profiles == nil {
		return MCPProfile{}, nil
	}
	profile, err := s.profiles(ctx, identityID)
	if err != nil {
		return MCPProfile{}, fmt.Errorf("webauth: read the MCP token profile of %s: %w", identityID, err)
	}
	return profile, nil
}

// addProfileClaims names the person; with no email there is no one to name.
func addProfileClaims(claims map[string]any, profile MCPProfile) {
	if profile.Email == "" {
		return
	}
	claims[mcpEmailClaim] = profile.Email
	claims[mcpNameClaim] = cmp.Or(profile.Name, profile.Email)
}
