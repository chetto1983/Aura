package crm

import (
	"context"
	"fmt"
)

// Account is who the caller is: themselves, their workspace with what they may do in it, and their
// colleagues.
type Account struct {
	User           AccountUser      `json:"user"`
	Workspace      AccountWorkspace `json:"workspace"`
	Members        []Member         `json:"workspace_members"`
	TokenAbilities []string         `json:"token_abilities"`
}

// AccountUser is the caller.
type AccountUser struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Timezone string `json:"timezone"`
}

// AccountWorkspace is the team, with the caller's role as people read it.
type AccountWorkspace struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Role         string   `json:"role"`
	Capabilities []string `json:"capabilities"`
}

// Member is one person of the workspace.
type Member struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

// roles is how each role is called and what it may do, in the words the account answer carries.
var roles = map[Role]struct {
	label        string
	capabilities []string
}{
	RoleAdmin: {"Amministratore", []string{
		"records.view", "records.create", "records.update", "records.delete", "records.force_delete",
		"data.import", "data.export", "members.manage", "fields.manage", "email.manage", "email.agent_send", "activity.view",
	}},
	RoleMember: {"Membro", []string{
		"records.view", "records.create", "records.update", "records.delete", "data.import", "data.export", "email.agent_send",
	}},
}

// Account answers who the caller is.
func (s *Store) Account(ctx context.Context, caller Caller) (Account, error) {
	workspace, err := s.queries.WorkspaceName(ctx, caller.WorkspaceID)
	if err != nil {
		return Account{}, fmt.Errorf("read the workspace: %w", err)
	}
	colleagues, err := s.queries.Colleagues(ctx, caller.WorkspaceID)
	if err != nil {
		return Account{}, fmt.Errorf("read the workspace's people: %w", err)
	}
	members := make([]Member, 0, len(colleagues))
	for _, colleague := range colleagues {
		members = append(members, Member(colleague))
	}
	role := roles[caller.Role]
	return Account{
		User:           AccountUser{ID: caller.UserID, Name: caller.Name, Email: caller.Email, Timezone: caller.Timezone},
		Workspace:      AccountWorkspace{ID: caller.WorkspaceID, Name: workspace, Role: role.label, Capabilities: role.capabilities},
		Members:        members,
		TokenAbilities: []string{"read", "create", "update", "delete"},
	}, nil
}
