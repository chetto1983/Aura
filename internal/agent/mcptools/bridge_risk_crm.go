package mcptools

// crmRecipeActions classifies the 39 tools Relaticle serves to an Aura token
// (docs/superpowers/specs/2026-12-05-crm-cockpit-view-design.md §4). Creates, updates, links and
// uploads change the team's own records and run without asking; the five deletes stop the turn for a
// card although Relaticle deletes softly, because nobody can restore a record from MCP or the cockpit.
// The table is authoritative (authoritativeRecipeActions): Relaticle declares its updates and detaches
// destructive, and that hint must not raise them.
var crmRecipeActions = map[string]mcpActionClass{
	"aggregate-opportunities-tool": mcpActionRead,
	"fetch":                        mcpActionRead,
	"get-company-tool":             mcpActionRead,
	"get-crm-schema-tool":          mcpActionRead,
	"get-crm-summary-tool":         mcpActionRead,
	"get-note-tool":                mcpActionRead,
	"get-opportunity-tool":         mcpActionRead,
	"get-people-tool":              mcpActionRead,
	"get-task-tool":                mcpActionRead,
	"list-activity-tool":           mcpActionRead,
	"list-companies-tool":          mcpActionRead,
	"list-custom-fields-tool":      mcpActionRead,
	"list-notes-tool":              mcpActionRead,
	"list-opportunities-tool":      mcpActionRead,
	"list-people-tool":             mcpActionRead,
	"list-tasks-tool":              mcpActionRead,
	"search":                       mcpActionRead,
	"who-ami-tool":                 mcpActionRead,

	"attach-note-to-entities-tool":   mcpActionMutate,
	"attach-task-to-entities-tool":   mcpActionMutate,
	"create-company-tool":            mcpActionMutate,
	"create-note-tool":               mcpActionMutate,
	"create-opportunity-tool":        mcpActionMutate,
	"create-people-tool":             mcpActionMutate,
	"create-task-tool":               mcpActionMutate,
	"create-upload-url":              mcpActionMutate,
	"detach-note-from-entities-tool": mcpActionMutate,
	"detach-task-from-entities-tool": mcpActionMutate,
	"update-company-tool":            mcpActionMutate,
	"update-note-tool":               mcpActionMutate,
	"update-opportunity-tool":        mcpActionMutate,
	"update-people-tool":             mcpActionMutate,
	"update-task-tool":               mcpActionMutate,
	"upload-file":                    mcpActionMutate,

	"delete-company-tool":     mcpActionDestructive,
	"delete-note-tool":        mcpActionDestructive,
	"delete-opportunity-tool": mcpActionDestructive,
	"delete-people-tool":      mcpActionDestructive,
	"delete-task-tool":        mcpActionDestructive,
}

// crmEmailTools are Relaticle's email tools. Without an email grant on the token Relaticle does not
// register them (measured 2026-12-05: "Tool [send-email-tool] not found."); if a grant ever reached an
// Aura token they would be dropped here, not deferred.
var crmEmailTools = []string{
	"list-emails-tool", "get-email-tool", "list-email-accounts-tool", "create-email-draft-tool",
	"update-email-draft-tool", "delete-email-draft-tool", "send-email-tool", "send-email-draft-tool",
	"cancel-email-tool", "reschedule-email-tool", "retry-email-tool",
}
