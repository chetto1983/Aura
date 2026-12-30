package crmserver

// The rows of an import, which Aura sends over REST one at a time (internal/agent/mcptools/crm_upsert.go).

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/chetto1983/aura/internal/crm"
)

// addUpsertRoutes answers 201 with the record a row made, 200 with the one it was saved in, 409 with the ids
// of the records that share its value, 422 with what is wrong with it.
func addUpsertRoutes(mux *http.ServeMux, store *crm.Store) {
	for _, entity := range crm.Entities() {
		if entity.Match() == "" {
			continue
		}
		mux.HandleFunc("POST /api/v1/"+entity.Table+"/upsert", func(w http.ResponseWriter, r *http.Request) {
			caller, _ := r.Context().Value(callerKey{}).(crm.Caller)
			saved, err := upsert(r, store, caller, entity)
			switch {
			case err != nil:
				refuseRow(w, r, entity, err)
			case saved.Created:
				writeRow(w, http.StatusCreated, saved.Record)
			default:
				writeRow(w, http.StatusOK, saved.Record)
			}
		})
	}
}

// writeRow answers a record as the route did in Relaticle, without the link that the tools give.
func writeRow(w http.ResponseWriter, status int, saved crm.Record) {
	writeJSON(w, status, map[string]any{"data": map[string]any{"id": saved.ID, "type": saved.Type, "attributes": saved.Attributes}})
}

func upsert(r *http.Request, store *crm.Store, caller crm.Caller, entity crm.Entity) (crm.UpsertResult, error) {
	none := crm.UpsertResult{}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return none, err
	}
	args, err := readArguments(body)
	if err != nil {
		return none, err
	}
	// No import names the colleague responsible, and Relaticle did not read it here.
	accepted := slices.DeleteFunc(append(entity.Accepted(), "match", "merge"), func(name string) bool { return name == "account_owner_id" })
	slices.Sort(accepted)
	if err := args.declaredOnly(accepted); err != nil {
		return none, err
	}
	value, err := args.match(entity.Match())
	if err != nil {
		return none, err
	}
	merge, isSwitch := args["merge"].(bool)
	if args["merge"] != nil && !isSwitch {
		return none, inputError("Il campo merge deve essere true o false.")
	}
	delete(args, "match")
	delete(args, "merge")
	for name, sent := range args {
		args[name] = withoutBlanks(sent)
	}
	write, err := args.written(entity)
	if err != nil {
		return none, err
	}
	return store.Upsert(r.Context(), caller, originOf("api", r.Header), entity, value, merge, write)
}

// match reads {field, value}, where the field is the one the records of the kind do not share.
func (a arguments) match(field string) (string, error) {
	sent, isObject := a["match"].(map[string]any)
	if !isObject {
		return "", inputError("Il campo match deve essere un oggetto con field, %s, e value.", field)
	}
	if err := only(sent, "in match", []string{"field", "value"}); err != nil {
		return "", err
	}
	if sent["field"] != field {
		return "", inputError("In match il campo field deve essere %s.", field)
	}
	value, isText := sent["value"].(string)
	if !isText {
		return "", inputError("In match il campo value deve essere un testo.")
	}
	return value, nil
}

// withoutBlanks is a value of a file: a text without the blanks at its edges, and none when nothing is left,
// as Relaticle's route reads it. The tools take a text as it is written.
func withoutBlanks(sent any) any {
	switch sent := sent.(type) {
	case string:
		if text := strings.TrimSpace(sent); text != "" {
			return text
		}
		return nil
	case []any:
		for i, entry := range sent {
			// An empty entry stays a text, which a list drops; a null is no text.
			if text, isText := entry.(string); isText {
				sent[i] = strings.TrimSpace(text)
			}
		}
	case map[string]any:
		for name, member := range sent {
			sent[name] = withoutBlanks(member)
		}
	}
	return sent
}

// deadlockDetected is Postgres' code for a circle of waits. None is made here: a writer that is not this
// service, as Relaticle until the cutover, could.
const deadlockDetected = "40P01"

func refuseRow(w http.ResponseWriter, r *http.Request, entity crm.Entity, err error) {
	asked := "POST " + entity.Table + "/upsert"
	if shared, ok := errors.AsType[*crm.DuplicatesError](err); ok {
		writeJSON(w, http.StatusConflict, map[string]any{"message": shared.Text, "matches": shared.IDs})
		return
	}
	if waited, ok := errors.AsType[*pgconn.PgError](err); ok && r.Context().Err() == nil &&
		(waited.Code == queryCanceled || waited.Code == deadlockDetected) {
		// A row can be sent again without harm, and Aura's import does it by itself.
		slog.Warn("crm: a row waited too long", "asked", asked, "error", err)
		w.Header().Set("Retry-After", "2")
		writeMessage(w, http.StatusServiceUnavailable, "Il CRM sta salvando altro, riprova tra poco.")
		return
	}
	said, status := toSayOfASave(r.Context(), asked, err), http.StatusInternalServerError
	if _, correctable := errors.AsType[*crm.InputError](said); correctable {
		status = http.StatusUnprocessableEntity
	}
	writeMessage(w, status, said.Error())
}
