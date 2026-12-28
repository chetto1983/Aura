package agui

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/chetto1983/aura/internal/proposals"
)

// proposals_api.go serves what Aura would start from today to the main chat
// (docs/superpowers/specs/2026-12-27-proposals-design.md). They are the authenticated principal's
// own, so the routes take no identity.

// proposalsService is the seam over one identity's proposals. Read is an opening of the page.
type proposalsService interface {
	Read(ctx context.Context, identityID string) (proposals.Page, error)
	Leave(ctx context.Context, identityID, id string) (bool, error)
}

// SetProposals wires the proposals. Until set, their routes answer 503.
func (s *Server) SetProposals(service proposalsService) { s.proposals = service }

func (s *Server) registerProposalRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/proposals", s.handleListProposals)
	mux.HandleFunc("POST /api/proposals/{id}/leave", s.handleLeaveProposal)
}

type proposalWire struct {
	ID     string `json:"id"`
	Icon   string `json:"icon"`
	Title  string `json:"title"`
	Reason string `json:"reason"`
	Button string `json:"button"`
}

type proposalsWire struct {
	Items []proposalWire `json:"items"`
	// LookedAt is when the look that left them ended: the page folds them once the person has
	// written after it.
	LookedAt time.Time `json:"lookedAt,omitzero"`
}

func (s *Server) handleListProposals(w http.ResponseWriter, r *http.Request) {
	answerService(w, "proposals", s.proposals, func(service proposalsService) (proposalsWire, error) {
		page, err := service.Read(r.Context(), scopedIdentityID(r.Context()))
		out := proposalsWire{Items: make([]proposalWire, 0, len(page.Items)), LookedAt: page.LookedAt}
		for _, i := range page.Items {
			out.Items = append(out.Items, proposalWire{
				ID: i.ID, Icon: i.Icon, Title: SanitizeString(i.Title), Reason: SanitizeString(i.Reason),
				Button: SanitizeString(i.Button),
			})
		}
		return out, err
	})
}

func (s *Server) handleLeaveProposal(w http.ResponseWriter, r *http.Request) {
	if s.proposals == nil {
		http.Error(w, "proposals unavailable", http.StatusServiceUnavailable)
		return
	}
	identityID := scopedIdentityID(r.Context())
	left, err := s.proposals.Leave(r.Context(), identityID, r.PathValue("id"))
	switch {
	case err != nil:
		slog.Warn("agui: a proposal could not be left", "identity_id", identityID, "err", sanitizeErr(err))
		http.Error(w, "proposals failed", http.StatusInternalServerError)
	case !left:
		http.Error(w, "no such proposal", http.StatusNotFound)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
