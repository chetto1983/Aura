package agui

import (
	"encoding/json"
	"net/http"
)

type seenBody struct {
	Seq int `json:"seq"`
}

// handleSeeConversation records the last turn the person had on screen, which takes the list's dot
// away on every device. Returns 204, also for a turn another device has seen past.
func (s *Server) handleSeeConversation(w http.ResponseWriter, r *http.Request) {
	id, ok := parseConvID(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRunBodyBytes)
	var body seenBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Seq < 1 {
		http.Error(w, "seq must be a turn of the conversation", http.StatusBadRequest)
		return
	}
	affected, err := s.conv.SeeForIdentity(r.Context(), id, scopedIdentityID(r.Context()), body.Seq)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	if affected == 0 {
		s.writeForeignMutateStatus(w, r, id)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
