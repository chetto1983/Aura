package crmserver

// What an administrator changes from the cockpit's settings (internal/agent/mcptools/crm_fields.go and
// crm_options.go).

import (
	"context"
	"io"
	"net/http"

	"github.com/chetto1983/aura/internal/crm"
)

// fieldChange answers one change of a kind's fields, whose arguments and origin are read.
type fieldChange func(ctx context.Context, caller crm.Caller, origin crm.Origin, entity crm.Entity, r *http.Request, args arguments) (any, error)

func addSettingsRoutes(mux *http.ServeMux, store *crm.Store) {
	handle := func(method, pattern string, status int, change fieldChange) {
		asked := method + " " + pattern
		mux.Handle(asked, served(asked, status, toSayOfASave, func(ctx context.Context, caller crm.Caller, r *http.Request) (any, error) {
			entity := crm.Entity{}
			if name := r.PathValue("entity"); name != "" {
				var known bool
				if entity, known = settled(name); !known {
					return nil, crm.ErrNotFound
				}
			}
			body, err := io.ReadAll(r.Body)
			if err != nil {
				return nil, err
			}
			args, err := readArguments(body)
			if err != nil {
				return nil, err
			}
			return change(ctx, caller, originOf("api", r.Header), entity, r, args)
		}))
	}
	handle(http.MethodPost, "/api/v1/aura/fields/{entity}", http.StatusCreated,
		func(ctx context.Context, caller crm.Caller, origin crm.Origin, entity crm.Entity, _ *http.Request, args arguments) (any, error) {
			return store.CreateField(ctx, caller, origin, entity, crm.ParseNewField(args))
		})
	handle(http.MethodPatch, "/api/v1/aura/fields/{entity}/{field}", http.StatusOK,
		func(ctx context.Context, caller crm.Caller, origin crm.Origin, entity crm.Entity, r *http.Request, args arguments) (any, error) {
			return store.ChangeField(ctx, caller, origin, entity, r.PathValue("field"), crm.ParseFieldChange(args))
		})
	handle(http.MethodDelete, "/api/v1/aura/fields/{entity}/{field}", http.StatusNoContent,
		func(ctx context.Context, caller crm.Caller, origin crm.Origin, entity crm.Entity, r *http.Request, _ arguments) (any, error) {
			return nil, store.DeleteField(ctx, caller, origin, entity, r.PathValue("field"))
		})
	handle(http.MethodPut, "/api/v1/aura/fields/{entity}/{field}/options", http.StatusOK,
		func(ctx context.Context, caller crm.Caller, origin crm.Origin, entity crm.Entity, r *http.Request, args arguments) (any, error) {
			return store.SetOptions(ctx, caller, origin, entity, r.PathValue("field"), crm.ParseOptionsChange(args))
		})
	handle(http.MethodPut, "/api/v1/aura/stages", http.StatusOK,
		func(ctx context.Context, caller crm.Caller, origin crm.Origin, _ crm.Entity, _ *http.Request, args arguments) (any, error) {
			return store.SetStages(ctx, caller, origin, crm.ParseOptionsChange(args))
		})
}
