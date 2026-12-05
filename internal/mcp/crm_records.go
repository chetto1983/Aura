package mcp

import "errors"

// The cockpit's CRM surface reads and writes the team CRM through a fixed table of entities and
// these verbs (internal/agent/mcptools/crm_caller.go).
const (
	CRMList     = "list"
	CRMShow     = "show"
	CRMSchema   = "schema"
	CRMPipeline = "pipeline"
	CRMCreate   = "create"
	CRMUpdate   = "update"
)

// CRMSearchArg carries a list's search text to the caller, which turns it into a filter on the
// field that names the record. Relaticle never sees it.
const CRMSearchArg = "q"

// The errors the routes tell apart from a tool's own refusal (*ToolCallError) and from a failed
// transport.
var (
	// ErrCRMUnavailable: the `crm` recipe is not installed, or not mounted right now.
	ErrCRMUnavailable = errors.New("the team CRM is not installed or not mounted")
	// ErrCRMNoRoute: the entity or the verb is not in the table.
	ErrCRMNoRoute = errors.New("no such CRM entity or verb")
	// ErrCRMBadArgument: a write names a field the entity does not take, or a value of the wrong
	// JSON kind.
	ErrCRMBadArgument = errors.New("the CRM write carries a field it may not")
)
