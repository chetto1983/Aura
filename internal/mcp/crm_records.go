package mcp

import (
	"encoding/json"
	"errors"
)

// The cockpit's CRM surface reads and writes the team CRM through a fixed table of entities and
// these verbs (internal/agent/mcptools/crm_caller.go).
const (
	CRMList     = "list"
	CRMShow     = "show"
	CRMSchema   = "schema"
	CRMPipeline = "pipeline"
	CRMCreate   = "create"
	CRMUpdate   = "update"
	CRMDelete   = "delete"
	CRMHistory  = "history"
	// CRMSearch searches every entity at once; it takes no entity.
	CRMSearch = "search"
	// CRMAccount is the person's own CRM account, with its time zone, and the workspace's members;
	// it takes no entity.
	CRMAccount = "account"
	// CRMSummary is the workspace's counts, its pipeline by stage and its tasks due, counted by
	// Relaticle in the person's time zone; it takes no entity.
	CRMSummary = "summary"
	// CRMUploadURL is a signed address to PUT a file's bytes to, valid 5 minutes; it takes no
	// entity.
	CRMUploadURL = "upload_url"
	// CRMUploadFile turns the bytes PUT there into a pending file a rich text can reference; it
	// takes no entity.
	CRMUploadFile = "upload_file"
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
	// ErrCRMTooLong: a REST write's body is over the CRM service's limit.
	ErrCRMTooLong = errors.New("the CRM write is too long")
)

// CRMAnswer is Relaticle's answer to a REST call, kept as it came, for the statuses the call
// expects. An upsert (POST /api/v1/{entity}/upsert): 201 created, 200 updated, 409 the value is
// held by several records, 422 refused, 429 or 503 busy with Retry-After. A change to the stages
// or to a custom field (/api/v1/aura/stages, /api/v1/aura/fields): 200 or 201, 403 not an Admin,
// 404 no such field, 422 refused. The route maps each to the cockpit's own words.
type CRMAnswer struct {
	Status     int
	Body       json.RawMessage
	RetryAfter string
}

// CRMOptionChange is a choice field's whole new list of options, in order, for Relaticle's
// SetCustomFieldOptions (docker/aura-crm/overlay/app/Http/Controllers/Aura/OptionsController.php);
// the pipeline's stages are the deals' `stage` field. Removed names the options left out, as read
// before the change: Relaticle refuses the change if the list moved since. Replacements maps a
// removed option that records still hold to the kept option they move to.
type CRMOptionChange struct {
	Options      []CRMOption       `json:"options"`
	Removed      []string          `json:"removed"`
	Replacements map[string]string `json:"replacements,omitempty"`
}

// CRMOption is one option of the new list: an existing one carries its id and the name it had
// when read (Was), a new one only its name. Color, one of Relaticle's OptionColor values, recolours
// it; left out, the option keeps its colour. Relaticle checks it against its palette. Description
// explains the option, at most 500 characters: nil keeps the stored one, an empty string clears it.
type CRMOption struct {
	ID          string  `json:"id,omitempty"`
	Name        string  `json:"name"`
	Was         string  `json:"was,omitempty"`
	Color       string  `json:"color,omitempty"`
	Description *string `json:"description,omitempty"`
}

// CRMFieldCreate is a new custom field for Relaticle's CreateCustomField
// (docker/aura-crm/overlay/app/Http/Controllers/Aura/FieldsController.php): its name, its type
// and, for a choice, the choices in order.
type CRMFieldCreate struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	Options []string `json:"options,omitempty"`
}

// CRMFieldUpdate renames a custom field, hides it (Active false: it leaves the schema the
// cockpit and the agent read), shows it again, or sets a currency field's ISO code, which
// Relaticle checks against the currencies it offers. A nil member is left as it is.
type CRMFieldUpdate struct {
	Name     *string `json:"name,omitempty"`
	Active   *bool   `json:"active,omitempty"`
	Currency *string `json:"currency,omitempty"`
}
