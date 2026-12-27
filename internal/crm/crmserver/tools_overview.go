package crmserver

import (
	"context"
	"math"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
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
	addPipelineTool(server, store)
	addSummaryTool(server, store)
	addActivityTool(server, store)
}

func addPipelineTool(server *mcp.Server, store *crm.Store) {
	addReadTool(server, &mcp.Tool{
		Name:  "aggregate-opportunities-tool",
		Title: "Pipeline of the CRM",
		Description: "How many deals there are and what they are worth, by stage or by company, with the total of all: " +
			"summed over the whole CRM, so use it rather than adding up a list. date_from and date_to keep the deals " +
			"made between those days, both included. Example: {\"group_by\":\"stage\"}",
		InputSchema: object(map[string]*jsonschema.Schema{
			"group_by":  property("string", "stage or company."),
			"date_from": property("string", "Deals made from this day, YYYY-MM-DD."),
			"date_to":   property("string", "Deals made up to this day, YYYY-MM-DD."),
		}, "group_by"),
	}, func(ctx context.Context, caller crm.Caller, args arguments) (any, error) {
		by, err := args.text("group_by")
		if err != nil {
			return nil, err
		}
		from, err := args.day("date_from")
		if err != nil {
			return nil, err
		}
		to, err := args.day("date_to")
		if err != nil {
			return nil, err
		}
		return store.Aggregate(ctx, caller, by, from, to)
	})
}

func addSummaryTool(server *mcp.Server, store *crm.Store) {
	addReadTool(server, &mcp.Tool{
		Name:  "get-crm-summary-tool",
		Title: "The CRM at a glance",
		Description: "The CRM at a glance: how many companies, people, deals, tasks and notes, the deals and their value " +
			"by stage, and how many tasks not done are overdue or due within seven days of today.",
		InputSchema: object(nil),
	}, func(ctx context.Context, caller crm.Caller, _ arguments) (any, error) {
		return store.Summary(ctx, caller)
	})
}

func addActivityTool(server *mcp.Server, store *crm.Store) {
	addReadTool(server, &mcp.Tool{
		Name:  "list-activity-tool",
		Title: "History of the CRM",
		Description: "Who changed what in the CRM and when, the newest save first, 25 a page, each with the old and new " +
			"value of every field. With record_type and record_id it is one record's history, all of it unless days says " +
			"otherwise. Without them it is every record's, of the last 7 days unless days says otherwise, and only " +
			"administrators may read it.",
		InputSchema: object(map[string]*jsonschema.Schema{
			"record_type": property("string", "company, people, opportunity, task or note."),
			"record_id":   property("string", "The record's id, with record_type."),
			"days":        property("integer", "How many days back."),
			"page":        property("integer", "Page number, from 1."),
		}),
	}, func(ctx context.Context, caller crm.Caller, args arguments) (any, error) {
		query := crm.ActivityQuery{}
		var err error
		if query.RecordType, err = args.optionalText("record_type"); err != nil {
			return nil, err
		}
		if query.RecordID, err = args.optionalText("record_id"); err != nil {
			return nil, err
		}
		if query.Days, err = args.number("days", math.MaxInt); err != nil {
			return nil, err
		}
		if query.Page, err = args.number("page", crm.MaxPage); err != nil {
			return nil, err
		}
		return store.Activity(ctx, caller, query)
	})
}

// optionalText reads a string that may be left out, which is then empty. One sent empty is refused:
// read as left out it would answer more than was asked.
func (a arguments) optionalText(name string) (string, error) {
	switch a[name] {
	case nil:
		return "", nil
	case "":
		return "", inputError("Il campo %s è vuoto: scrivilo, oppure non mandarlo.", name)
	}
	return a.text(name)
}

// day reads a day that may be left out, which is then nil.
func (a arguments) day(name string) (*time.Time, error) {
	written, err := a.optionalText(name)
	if err != nil || written == "" {
		return nil, err
	}
	day, err := time.Parse(time.DateOnly, written)
	if err != nil {
		return nil, inputError("Il campo %s deve essere un giorno, scritto YYYY-MM-DD.", name)
	}
	return &day, nil
}
