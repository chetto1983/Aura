package crmserver

// The routes Aura asks over REST, at the paths Relaticle served them: here the reads of the settings.

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/chetto1983/aura/internal/crm"
)

// notFound is said of a route, a kind, a field or a method that is not here.
const notFound = "Non trovato."

// settled are the kinds of record whose fields the settings show, as Relaticle's route did.
func settled(name string) (crm.Entity, bool) {
	entity, ok := crm.EntityOf(name)
	return entity, ok && name != "task" && name != "note"
}

type fieldList struct {
	Fields     []crm.FieldSetting `json:"fields"`
	Currencies []crm.Currency     `json:"currencies"`
}

// route answers one GET for a person.
type route func(ctx context.Context, caller crm.Caller, r *http.Request) (any, error)

func restRoutes(store *crm.Store) http.Handler {
	mux := http.NewServeMux()
	get := func(pattern string, answer route) {
		mux.Handle("GET "+pattern, served(pattern, answer))
	}
	get("/api/v1/aura/stages", func(ctx context.Context, caller crm.Caller, _ *http.Request) (any, error) {
		return store.Stages(ctx, caller)
	})
	get("/api/v1/aura/fields/{entity}", func(ctx context.Context, caller crm.Caller, r *http.Request) (any, error) {
		entity, ok := settled(r.PathValue("entity"))
		if !ok {
			return nil, crm.ErrNotFound
		}
		fields, err := store.Fields(ctx, caller, entity)
		if err != nil {
			return nil, err
		}
		return fieldList{Fields: fields, Currencies: crm.Currencies(fields)}, nil
	})
	get("/api/v1/aura/fields/{entity}/{field}/options", func(ctx context.Context, caller crm.Caller, r *http.Request) (any, error) {
		entity, ok := settled(r.PathValue("entity"))
		if !ok {
			return nil, crm.ErrNotFound
		}
		return store.FieldOptions(ctx, caller, entity, r.PathValue("field"))
	})
	addUpsertRoutes(mux, store)
	// Everything else, another method included, is not here.
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		writeMessage(w, http.StatusNotFound, notFound)
	})
	return mux
}

// served writes what a route answers as `data`, and what it refuses as `message`.
func served(pattern string, answer route) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		caller, _ := r.Context().Value(callerKey{}).(crm.Caller)
		data, err := answer(r.Context(), caller, r)
		switch {
		case errors.Is(err, crm.ErrNotFound):
			writeMessage(w, http.StatusNotFound, notFound)
		case err != nil:
			said := toSay(r.Context(), pattern, err)
			status := http.StatusInternalServerError
			if _, correctable := errors.AsType[*crm.InputError](said); correctable {
				status = http.StatusUnprocessableEntity
			}
			writeMessage(w, status, said.Error())
		default:
			writeJSON(w, http.StatusOK, map[string]any{"data": data})
		}
	}
}

func writeMessage(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"message": message})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Warn("crm: an answer was not written", "error", err)
	}
}
