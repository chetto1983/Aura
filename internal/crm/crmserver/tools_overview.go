package crmserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/crm"
)

func addOverviewTools(server *mcp.Server, store *crm.Store) {
	addReadTool(server, &mcp.Tool{
		Name:  "who-ami-tool",
		Title: "Who am I in the CRM",
		Description: "Who is signed in to the team CRM: name, email, time zone, role and what the role allows, " +
			"with the id, name and email of every colleague. Use a colleague's id to assign a record or to filter by owner.",
		InputSchema: object(nil),
	}, func(ctx context.Context, caller crm.Caller, _ arguments) (any, error) {
		return store.Account(ctx, caller)
	})
}
