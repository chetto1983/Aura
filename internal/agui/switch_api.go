package agui

import (
	"context"
	"log/slog"
	"net/http"
)

// switch_api.go serves a person's on/off scheduled job to the cockpit: GET reads the switch, PUT
// sets it. The job is the authenticated principal's own, so the routes take no identity.

// switchBodyMaxBytes bounds a body that is one boolean.
const switchBodyMaxBytes = 1 << 10

// switchService is the seam over one identity's job behind a switch; S is what the cockpit shows.
type switchService[S any] interface {
	Status(ctx context.Context, identityID string) (S, error)
	SetEnabled(ctx context.Context, identityID string, on bool) (S, error)
}

// switchStatus and switchSet serve a switch's GET and PUT. The routes are registered with literal
// patterns at each call site, where the unsafe-route sweep (mutation_coverage_test.go) reads them.
// service is read at each request: it is wired after the routes, and until then they answer 503.
func switchStatus[S any](name string, service func() switchService[S]) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		answerService(w, name, service(), func(sv switchService[S]) (S, error) {
			return sv.Status(r.Context(), scopedIdentityID(r.Context()))
		})
	}
}

func switchSet[S any](name string, service func() switchService[S]) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Enabled *bool `json:"enabled"`
		}
		if err := strictDecodeJSON(w, r, &body, decodeOpts{maxBytes: switchBodyMaxBytes}); err != nil || body.Enabled == nil {
			writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "invalid body"})
			return
		}
		answerService(w, name, service(), func(sv switchService[S]) (S, error) {
			return sv.SetEnabled(r.Context(), scopedIdentityID(r.Context()), *body.Enabled)
		})
	}
}

// answerService keeps the wire to fixed words, "<name>_unavailable" and "<name>_failed": a cause can
// name the database or a mail account, so it stays in the log. V is the seam's interface type, so a
// service never wired is a nil interface and answers 503.
func answerService[V any, S any](w http.ResponseWriter, name string, service V, ask func(V) (S, error)) {
	if any(service) == nil {
		writeJSONStatus(w, http.StatusServiceUnavailable, map[string]string{"error": name + "_unavailable"})
		return
	}
	status, err := ask(service)
	if err != nil {
		slog.Warn("agui: setting", "setting", name, "err", sanitizeErr(err))
		writeJSONStatus(w, http.StatusInternalServerError, map[string]string{"error": name + "_failed"})
		return
	}
	writeJSON(w, status)
}
