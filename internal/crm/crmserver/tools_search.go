package crmserver

import (
	"context"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/crm"
)

func addSearchTool(server *mcp.Server, store *crm.Store) {
	addReadTool(server, &mcp.Tool{
		Name:  "search",
		Title: "Search the CRM",
		Description: "Find companies, people, deals, tasks and notes that hold a piece of text: in their name or title, or in a text, " +
			"email, phone, link, domain or colour field, the body of a note and the description of a task included. The text is " +
			"looked for as one piece, in any letter case, accents counting. A phone number is found with or without " +
			"spaces and punctuation from seven digits on: leave out a leading 00, and a zero in brackets unless it follows +39. To look up a whole " +
			"number, filter list-people-tool by its phone field instead. Choices, tags, numbers and dates are not searched: " +
			"filter a list for those. Example: {\"query\":\"acme\",\"limit\":5}",
		InputSchema: object(map[string]*jsonschema.Schema{
			"query": property("string", "The text, at most 255 characters. One distinctive word finds more than a sentence."),
			"limit": property("integer", "Results of each kind, at most 20; 5 if left out."),
		}, "query"),
	}, func(ctx context.Context, caller crm.Caller, args arguments) (any, error) {
		query, err := args.text("query")
		if err != nil {
			return nil, err
		}
		limit, err := args.number("limit", crm.MaxSearchLimit)
		if err != nil {
			return nil, err
		}
		return store.Search(ctx, caller, query, limit)
	})
}
