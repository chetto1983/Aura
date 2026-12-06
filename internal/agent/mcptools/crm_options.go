package mcptools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/chetto1983/aura/internal/mcp"
)

const (
	crmStagesRoute = "aura/stages"
	// crmOptionsMax bounds the list well above any field, so a body cannot grow without end;
	// Relaticle applies its own, lower bound (CustomFieldDefinitionValidator::maxOptions).
	crmOptionsMax = 100
)

// CRMOptions reads and changes a choice field's options through the overlay's routes, which run
// Relaticle's own SetCustomFieldOptions as the identity in ctx: only an Admin may change them. The
// pipeline's stages are the deals' `stage` field, with a route of their own.
type CRMOptions struct {
	rest crmREST
}

// NewCRMOptions returns the options of the CRM at baseURL, as NewCRMUpserter signs in.
func NewCRMOptions(baseURL, server string, tokens CRMTokens, admins Administrators) CRMOptions {
	return CRMOptions{rest: newCRMREST(baseURL, server, tokens, admins)}
}

// Stages is the list of stages, each with the live deals on it.
func (o CRMOptions) Stages(ctx context.Context) (mcp.CRMAnswer, error) {
	return o.read(ctx, crmStagesRoute)
}

// SetStages sends the whole new list of stages.
func (o CRMOptions) SetStages(ctx context.Context, change mcp.CRMOptionChange) (mcp.CRMAnswer, error) {
	return o.set(ctx, crmStagesRoute, change)
}

// FieldOptions is the list of options of the field id of entity, each with its live records.
func (o CRMOptions) FieldOptions(ctx context.Context, entity, id string) (mcp.CRMAnswer, error) {
	route, err := crmFieldRoute(entity, id)
	if err != nil {
		return mcp.CRMAnswer{}, err
	}
	return o.read(ctx, route+"/options", http.StatusNotFound)
}

// SetFieldOptions sends the whole new list of options of the field id of entity.
func (o CRMOptions) SetFieldOptions(ctx context.Context, entity, id string, change mcp.CRMOptionChange) (mcp.CRMAnswer, error) {
	route, err := crmFieldRoute(entity, id)
	if err != nil {
		return mcp.CRMAnswer{}, err
	}
	return o.set(ctx, route+"/options", change, http.StatusNotFound)
}

func (o CRMOptions) read(ctx context.Context, route string, expected ...int) (mcp.CRMAnswer, error) {
	return o.rest.call(ctx, http.MethodGet, route, nil, append(expected, http.StatusOK, http.StatusTooManyRequests)...)
}

// set sends the whole new list. Relaticle answers 200 with the list as it now is, 403 for a
// Member, 422 with its reason for a change it refuses (a stale list, a field with no options).
func (o CRMOptions) set(ctx context.Context, route string, change mcp.CRMOptionChange, expected ...int) (mcp.CRMAnswer, error) {
	if err := checkOptionChange(&change); err != nil {
		return mcp.CRMAnswer{}, err
	}
	payload, err := json.Marshal(change)
	if err != nil {
		return mcp.CRMAnswer{}, fmt.Errorf("%w: %w", mcp.ErrCRMBadArgument, err)
	}
	return o.rest.call(ctx, http.MethodPut, route, payload, append(expected,
		http.StatusOK, http.StatusForbidden, http.StatusUnprocessableEntity, http.StatusTooManyRequests)...)
}

// checkOptionChange bounds the change and trims its names; what a valid list is stays
// Relaticle's to say. Removed is sent as a list even when empty: Relaticle requires it.
func checkOptionChange(change *mcp.CRMOptionChange) error {
	if len(change.Options) == 0 || len(change.Options) > crmOptionsMax || len(change.Removed) > crmOptionsMax {
		return fmt.Errorf("%w: options", mcp.ErrCRMBadArgument)
	}
	for i := range change.Options {
		option := &change.Options[i]
		option.Name = strings.TrimSpace(option.Name)
		if option.Name == "" || utf8.RuneCountInString(option.Name) > crmFieldNameMaxRunes || (option.ID == "") != (option.Was == "") {
			return fmt.Errorf("%w: option %d", mcp.ErrCRMBadArgument, i+1)
		}
	}
	if change.Removed == nil {
		change.Removed = []string{}
	}
	return nil
}
