package mcptools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/chetto1983/aura/internal/mcp"
)

const (
	crmFieldsRoute = "aura/fields/"
	// crmFieldNameMaxRunes is Relaticle's bound on a choice's name (options.*.name max:255), and a
	// cap on a field's: Relaticle stops a field's own name at 50 (NAME_MAX_LENGTH) and says so in
	// the person's language. crmFieldOptionsMax is chat.max_field_options.
	crmFieldNameMaxRunes = 255
	crmFieldOptionsMax   = 50
)

// crmFieldEntities maps the cockpit's entities to Relaticle's morph aliases: the three whose
// fields the settings edit.
var crmFieldEntities = map[string]string{
	"people":        "people",
	"companies":     "company",
	"opportunities": "opportunity",
}

// crmFieldTypes are the types the settings offer, each one the cockpit's record panel edits;
// crmChoiceTypes, those of them that take choices (a multi-select is the cockpit's tags).
var (
	crmFieldTypes  = []string{"text", "number", "date", "select", "multi-select"}
	crmChoiceTypes = []string{"select", "multi-select"}
)

// crmFieldID is the shape of Relaticle's ids (ULIDs), checked before one goes into a path.
var crmFieldID = regexp.MustCompile(`^[0-9a-z]{1,64}$`)

// CRMFields reads an entity's custom fields and changes them through the overlay's route, which
// runs Relaticle's own CreateCustomField, UpdateCustomField and DeleteCustomField as the identity
// in ctx: only an Admin may change them.
type CRMFields struct {
	rest crmREST
}

// NewCRMFields returns the custom fields of the CRM at baseURL, as NewCRMUpserter signs in.
func NewCRMFields(baseURL, server string, tokens CRMTokens, admins Administrators) CRMFields {
	return CRMFields{rest: newCRMREST(baseURL, server, tokens, admins)}
}

// Fields is every custom field of entity, hidden ones included.
func (f CRMFields) Fields(ctx context.Context, entity string) (mcp.CRMAnswer, error) {
	alias, err := crmFieldEntity(entity)
	if err != nil {
		return mcp.CRMAnswer{}, err
	}
	return f.rest.call(ctx, http.MethodGet, crmFieldsRoute+alias, nil, http.StatusOK, http.StatusTooManyRequests)
}

// CreateField adds a field to entity. Relaticle answers 201 with the field, 403 for a Member, 422
// with its reason (a name already taken, the field cap).
func (f CRMFields) CreateField(ctx context.Context, entity string, field mcp.CRMFieldCreate) (mcp.CRMAnswer, error) {
	alias, err := crmFieldEntity(entity)
	if err != nil {
		return mcp.CRMAnswer{}, err
	}
	if err := checkFieldCreate(&field); err != nil {
		return mcp.CRMAnswer{}, err
	}
	return f.send(ctx, http.MethodPost, crmFieldsRoute+alias, field, http.StatusCreated)
}

// UpdateField renames, hides or shows the field id of entity. Relaticle keeps a system field's
// name and visibility, with a 422.
func (f CRMFields) UpdateField(ctx context.Context, entity, id string, change mcp.CRMFieldUpdate) (mcp.CRMAnswer, error) {
	route, err := crmFieldRoute(entity, id)
	if err != nil {
		return mcp.CRMAnswer{}, err
	}
	if change.Name == nil && change.Active == nil && change.Currency == nil {
		return mcp.CRMAnswer{}, fmt.Errorf("%w: nothing to change", mcp.ErrCRMBadArgument)
	}
	if change.Name != nil {
		name, err := crmFieldName(*change.Name)
		if err != nil {
			return mcp.CRMAnswer{}, err
		}
		change.Name = &name
	}
	return f.send(ctx, http.MethodPatch, route, change, http.StatusOK, http.StatusNotFound)
}

// DeleteField deletes the field id of entity, its choices and its values with it. Relaticle
// answers 204, and a 422 for a system field or a visible one that records still hold a value for.
func (f CRMFields) DeleteField(ctx context.Context, entity, id string) (mcp.CRMAnswer, error) {
	route, err := crmFieldRoute(entity, id)
	if err != nil {
		return mcp.CRMAnswer{}, err
	}
	return f.rest.call(ctx, http.MethodDelete, route, nil, http.StatusNoContent, http.StatusNotFound,
		http.StatusForbidden, http.StatusUnprocessableEntity, http.StatusTooManyRequests)
}

func (f CRMFields) send(ctx context.Context, method, route string, body any, expected ...int) (mcp.CRMAnswer, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return mcp.CRMAnswer{}, fmt.Errorf("%w: %w", mcp.ErrCRMBadArgument, err)
	}
	expected = append(expected, http.StatusForbidden, http.StatusUnprocessableEntity, http.StatusTooManyRequests)
	return f.rest.call(ctx, method, route, payload, expected...)
}

func crmFieldEntity(entity string) (string, error) {
	alias, ok := crmFieldEntities[entity]
	if !ok {
		return "", fmt.Errorf("%w: %s has no field settings", mcp.ErrCRMNoRoute, entity)
	}
	return alias, nil
}

// crmFieldRoute is the overlay's route of one field, its id checked before it goes into the path.
func crmFieldRoute(entity, id string) (string, error) {
	alias, err := crmFieldEntity(entity)
	if err != nil {
		return "", err
	}
	if !crmFieldID.MatchString(id) {
		return "", fmt.Errorf("%w: field id", mcp.ErrCRMBadArgument)
	}
	return crmFieldsRoute + alias + "/" + id, nil
}

func crmFieldName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || utf8.RuneCountInString(name) > crmFieldNameMaxRunes {
		return "", fmt.Errorf("%w: field name", mcp.ErrCRMBadArgument)
	}
	return name, nil
}

// checkFieldCreate bounds the new field and trims its names; a choice takes 1 to 50 choices, any
// other type none. Whether the name is free stays Relaticle's to say.
func checkFieldCreate(field *mcp.CRMFieldCreate) error {
	name, err := crmFieldName(field.Name)
	if err != nil {
		return err
	}
	field.Name = name
	if !slices.Contains(crmFieldTypes, field.Type) {
		return fmt.Errorf("%w: field type %q", mcp.ErrCRMBadArgument, field.Type)
	}
	if slices.Contains(crmChoiceTypes, field.Type) != (len(field.Options) > 0) || len(field.Options) > crmFieldOptionsMax {
		return fmt.Errorf("%w: choices", mcp.ErrCRMBadArgument)
	}
	for i, option := range field.Options {
		if field.Options[i], err = crmFieldName(option); err != nil {
			return fmt.Errorf("%w: choice %d", mcp.ErrCRMBadArgument, i+1)
		}
	}
	return nil
}
