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
	// crmStageNameMaxRunes is Relaticle's bound on an option's name (CustomFieldOptionPlan).
	crmStageNameMaxRunes = 255
	// crmStagesMax bounds the list well above any pipeline, so a body cannot grow without end;
	// Relaticle applies its own, lower bound (CustomFieldDefinitionValidator::maxOptions).
	crmStagesMax = 100
)

// CRMStages reads and changes the pipeline's stages through the overlay's route, which runs
// Relaticle's own SetCustomFieldOptions as the identity in ctx: only an Admin may change them.
type CRMStages struct {
	rest crmREST
}

// NewCRMStages returns the stages of the CRM at baseURL, as NewCRMUpserter signs in.
func NewCRMStages(baseURL, server string, tokens CRMTokens, admins Administrators) CRMStages {
	return CRMStages{rest: newCRMREST(baseURL, server, tokens, admins)}
}

// Stages is the list of stages, each with the live deals on it.
func (s CRMStages) Stages(ctx context.Context) (mcp.CRMAnswer, error) {
	return s.rest.call(ctx, http.MethodGet, crmStagesRoute, nil, http.StatusOK, http.StatusTooManyRequests)
}

// SetStages sends the whole new list. Relaticle answers 200 with the list as it now is, 403 for a
// Member, 422 with its reason for a change it refuses.
func (s CRMStages) SetStages(ctx context.Context, change mcp.CRMStageChange) (mcp.CRMAnswer, error) {
	if err := checkStageChange(&change); err != nil {
		return mcp.CRMAnswer{}, err
	}
	payload, err := json.Marshal(change)
	if err != nil {
		return mcp.CRMAnswer{}, fmt.Errorf("%w: %w", mcp.ErrCRMBadArgument, err)
	}
	return s.rest.call(ctx, http.MethodPut, crmStagesRoute, payload,
		http.StatusOK, http.StatusForbidden, http.StatusUnprocessableEntity, http.StatusTooManyRequests)
}

// checkStageChange bounds the change and trims its names; what a valid pipeline is stays
// Relaticle's to say. Removed is sent as a list even when empty: Relaticle requires it.
func checkStageChange(change *mcp.CRMStageChange) error {
	if len(change.Options) == 0 || len(change.Options) > crmStagesMax || len(change.Removed) > crmStagesMax {
		return fmt.Errorf("%w: stages", mcp.ErrCRMBadArgument)
	}
	for i := range change.Options {
		option := &change.Options[i]
		option.Name = strings.TrimSpace(option.Name)
		if option.Name == "" || utf8.RuneCountInString(option.Name) > crmStageNameMaxRunes || (option.ID == "") != (option.Was == "") {
			return fmt.Errorf("%w: stage %d", mcp.ErrCRMBadArgument, i+1)
		}
	}
	if change.Removed == nil {
		change.Removed = []string{}
	}
	return nil
}
