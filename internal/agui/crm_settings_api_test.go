package agui

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
)

type stubStages struct {
	answer   mcp.CRMAnswer
	err      error
	changes  []mcp.CRMOptionChange
	identity []string
	fields   []string // entity/id of each field-options call
}

func (s *stubStages) Stages(ctx context.Context) (mcp.CRMAnswer, error) {
	s.identity = append(s.identity, identityctx.IdentityID(ctx))
	return s.answer, s.err
}

func (s *stubStages) SetStages(ctx context.Context, change mcp.CRMOptionChange) (mcp.CRMAnswer, error) {
	s.identity = append(s.identity, identityctx.IdentityID(ctx))
	s.changes = append(s.changes, change)
	return s.answer, s.err
}

func (s *stubStages) FieldOptions(ctx context.Context, entity, id string) (mcp.CRMAnswer, error) {
	s.fields = append(s.fields, entity+"/"+id)
	return s.Stages(ctx)
}

func (s *stubStages) SetFieldOptions(ctx context.Context, entity, id string, change mcp.CRMOptionChange) (mcp.CRMAnswer, error) {
	s.fields = append(s.fields, entity+"/"+id)
	return s.SetStages(ctx, change)
}

func crmStagesServer(stages CRMOptionSettings) http.Handler {
	s := NewServer(&scriptedRunner{}, &fakeConvStore{}, ServerConfig{})
	s.SetCRM(&stubCRM{})
	if stages != nil {
		s.SetCRMOptions(stages)
	}
	return s.Mux()
}

// A choice field's options take the same path as the stages, named by entity and field.
func TestCRMFieldOptionsReadAndChangeAsTheIdentity(t *testing.T) {
	options := &stubStages{answer: mcp.CRMAnswer{Status: http.StatusOK, Body: json.RawMessage(stagesList)}}
	handler := crmStagesServer(options)
	if rec := crmSend(t, handler, http.MethodGet, "/api/crm/settings/fields/people/01f/options", "", ""); rec.Code != http.StatusOK || rec.Body.String() != stagesList {
		t.Fatalf("read: %d %s", rec.Code, rec.Body.String())
	}
	rec := crmSend(t, handler, http.MethodPut, "/api/crm/settings/fields/companies/01f/options", "application/json",
		`{"options":[{"id":"01a","name":"Fiera","was":"Fiera","color":"#ff5454"},{"name":"Web"}],"removed":[]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("change: %d %s", rec.Code, rec.Body.String())
	}
	if strings.Join(options.fields, " ") != "people/01f companies/01f" || strings.Join(options.identity, " ") != "id-1 id-1" {
		t.Fatalf("calls %v as %v", options.fields, options.identity)
	}
	if len(options.changes) != 1 || len(options.changes[0].Options) != 2 || options.changes[0].Options[1].Name != "Web" ||
		options.changes[0].Options[0].Color != "#ff5454" {
		t.Fatalf("change %+v", options.changes)
	}
	if rec := crmSend(t, handler, http.MethodPut, "/api/crm/settings/fields/people/01f/options", "application/json", `{"options":"x"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("a bad body: %d, want 400", rec.Code)
	}
	if rec := crmSend(t, crmStagesServer(nil), http.MethodGet, "/api/crm/settings/fields/people/01f/options", "", ""); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unwired: %d, want 503", rec.Code)
	}
}

const stagesList = `{"data":{"options":[{"id":"01a","name":"Prospezione","color":"#9b69ff","records":3}]}}`

func TestCRMStagesReadAndChangeAsTheIdentity(t *testing.T) {
	stages := &stubStages{answer: mcp.CRMAnswer{Status: http.StatusOK, Body: json.RawMessage(stagesList)}}
	handler := crmStagesServer(stages)
	if rec := crmSend(t, handler, http.MethodGet, "/api/crm/settings/stages", "", ""); rec.Code != http.StatusOK || rec.Body.String() != stagesList {
		t.Fatalf("read: %d %s", rec.Code, rec.Body.String())
	}
	rec := crmSend(t, handler, http.MethodPut, "/api/crm/settings/stages", "application/json",
		`{"options":[{"id":"01a","name":"Contatto","was":"Prospezione","description":"Ricerca di un nuovo cliente."},{"name":"Nuova"}],"removed":["01b"],"replacements":{"01b":"01a"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("change: %d %s", rec.Code, rec.Body.String())
	}
	description := "Ricerca di un nuovo cliente."
	want := mcp.CRMOptionChange{
		Options:      []mcp.CRMOption{{ID: "01a", Name: "Contatto", Was: "Prospezione", Description: &description}, {Name: "Nuova"}},
		Removed:      []string{"01b"},
		Replacements: map[string]string{"01b": "01a"},
	}
	got, _ := json.Marshal(stages.changes[0])
	if wanted, _ := json.Marshal(want); string(got) != string(wanted) {
		t.Fatalf("change sent %s, want %s", got, wanted)
	}
	if stages.identity[0] != "id-1" || stages.identity[1] != "id-1" {
		t.Fatalf("ran as %v", stages.identity)
	}
}

func TestCRMStagesRefusalsKeepTheirMeaning(t *testing.T) {
	const change = `{"options":[{"name":"Nuova"}],"removed":[]}`
	for name, c := range map[string]struct {
		answer mcp.CRMAnswer
		err    error
		status int
		want   string
	}{
		"a Member":          {mcp.CRMAnswer{Status: http.StatusForbidden, Body: json.RawMessage(`{"message":"Only workspace owners and admins"}`)}, nil, http.StatusForbidden, `{"error":"crm_forbidden"}`},
		"Relaticle refuses": {mcp.CRMAnswer{Status: http.StatusUnprocessableEntity, Body: json.RawMessage(`{"message":"Ci sono ancora record su «Prospezione»","errors":{}}`)}, nil, http.StatusUnprocessableEntity, `{"error":"crm_refused","message":"Ci sono ancora record su «Prospezione»"}`},
		"busy":              {mcp.CRMAnswer{Status: http.StatusTooManyRequests, Body: json.RawMessage(`{}`), RetryAfter: "9"}, nil, http.StatusTooManyRequests, `{"error":"crm_busy"}`},
		"a bad list":        {mcp.CRMAnswer{}, mcp.ErrCRMBadArgument, http.StatusBadRequest, ""},
		"no CRM":            {mcp.CRMAnswer{}, mcp.ErrCRMUnavailable, http.StatusServiceUnavailable, `{"error":"crm_unavailable"}`},
	} {
		rec := crmSend(t, crmStagesServer(&stubStages{answer: c.answer, err: c.err}), http.MethodPut, "/api/crm/settings/stages", "application/json", change)
		if rec.Code != c.status {
			t.Errorf("%s: %d, want %d", name, rec.Code, c.status)
		}
		if c.want != "" {
			var got, want any
			_ = json.Unmarshal(rec.Body.Bytes(), &got)
			_ = json.Unmarshal([]byte(c.want), &want)
			if gotJSON, _ := json.Marshal(got); string(gotJSON) != string(mustJSON(t, want)) {
				t.Errorf("%s: %s, want %s", name, rec.Body.String(), c.want)
			}
		}
		if name == "busy" && rec.Header().Get("Retry-After") != "9" {
			t.Errorf("busy: Retry-After %q", rec.Header().Get("Retry-After"))
		}
	}
}

func TestCRMStagesRefuseABodyBeforeTheCRM(t *testing.T) {
	stages := &stubStages{}
	handler := crmStagesServer(stages)
	for _, body := range []string{`{"options":[{"name":"x","celebrate":true}],"removed":[]}`, `[]`, `{"options":"x"}`, `not json`} {
		if rec := crmSend(t, handler, http.MethodPut, "/api/crm/settings/stages", "application/json", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", body, rec.Code)
		}
	}
	if len(stages.changes) != 0 {
		t.Fatalf("%d refused bodies reached the CRM", len(stages.changes))
	}
	if rec := crmSend(t, crmStagesServer(nil), http.MethodGet, "/api/crm/settings/stages", "", ""); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unwired: %d, want 503", rec.Code)
	}
}

type fieldsCall struct {
	identity, entity, id string
	create               mcp.CRMFieldCreate
	update               mcp.CRMFieldUpdate
}

type stubFields struct {
	answer mcp.CRMAnswer
	calls  []fieldsCall
}

func (s *stubFields) Fields(ctx context.Context, entity string) (mcp.CRMAnswer, error) {
	s.calls = append(s.calls, fieldsCall{identity: identityctx.IdentityID(ctx), entity: entity})
	return s.answer, nil
}

func (s *stubFields) CreateField(ctx context.Context, entity string, field mcp.CRMFieldCreate) (mcp.CRMAnswer, error) {
	s.calls = append(s.calls, fieldsCall{identity: identityctx.IdentityID(ctx), entity: entity, create: field})
	return s.answer, nil
}

func (s *stubFields) UpdateField(ctx context.Context, entity, id string, change mcp.CRMFieldUpdate) (mcp.CRMAnswer, error) {
	s.calls = append(s.calls, fieldsCall{identity: identityctx.IdentityID(ctx), entity: entity, id: id, update: change})
	return s.answer, nil
}

func (s *stubFields) DeleteField(ctx context.Context, entity, id string) (mcp.CRMAnswer, error) {
	s.calls = append(s.calls, fieldsCall{identity: identityctx.IdentityID(ctx), entity: entity, id: id})
	return s.answer, nil
}

func crmFieldsServer(fields CRMFieldSettings) http.Handler {
	s := NewServer(&scriptedRunner{}, &fakeConvStore{}, ServerConfig{})
	s.SetCRM(&stubCRM{})
	if fields != nil {
		s.SetCRMFields(fields)
	}
	return s.Mux()
}

func TestCRMFieldsReadCreateAndUpdateAsTheIdentity(t *testing.T) {
	const created = `{"data":{"id":"01f","code":"canale","name":"Canale","type":"select","active":true,"system":false}}`
	fields := &stubFields{answer: mcp.CRMAnswer{Status: http.StatusCreated, Body: json.RawMessage(created)}}
	handler := crmFieldsServer(fields)
	if rec := crmSend(t, handler, http.MethodGet, "/api/crm/settings/fields/companies", "", ""); rec.Code != http.StatusCreated {
		t.Fatalf("read: %d", rec.Code)
	}
	rec := crmSend(t, handler, http.MethodPost, "/api/crm/settings/fields/opportunities", "application/json",
		`{"name":"Canale","type":"select","options":["Fiera","Web"]}`)
	if rec.Code != http.StatusCreated || rec.Body.String() != created {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	if rec := crmSend(t, handler, http.MethodPatch, "/api/crm/settings/fields/people/01f", "application/json", `{"active":false}`); rec.Code != http.StatusCreated {
		t.Fatalf("update: %d", rec.Code)
	}
	if rec := crmSend(t, handler, http.MethodPatch, "/api/crm/settings/fields/opportunities/01a", "application/json", `{"currency":"USD"}`); rec.Code != http.StatusCreated {
		t.Fatalf("currency: %d", rec.Code)
	}
	hidden, dollar := false, "USD"
	want := []fieldsCall{
		{identity: "id-1", entity: "companies"},
		{identity: "id-1", entity: "opportunities", create: mcp.CRMFieldCreate{Name: "Canale", Type: "select", Options: []string{"Fiera", "Web"}}},
		{identity: "id-1", entity: "people", id: "01f", update: mcp.CRMFieldUpdate{Active: &hidden}},
		{identity: "id-1", entity: "opportunities", id: "01a", update: mcp.CRMFieldUpdate{Currency: &dollar}},
	}
	got, _ := json.Marshal(fields.calls)
	if wanted, _ := json.Marshal(want); string(got) != string(wanted) {
		t.Fatalf("calls %s, want %s", got, wanted)
	}
}

func TestCRMFieldsDeleteAsTheIdentity(t *testing.T) {
	fields := &stubFields{answer: mcp.CRMAnswer{Status: http.StatusNoContent}}
	rec := crmSend(t, crmFieldsServer(fields), http.MethodDelete, "/api/crm/settings/fields/people/01f", "", "")
	if rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
		t.Fatalf("delete: %d %q", rec.Code, rec.Body.String())
	}
	if len(fields.calls) != 1 || fields.calls[0].identity != "id-1" || fields.calls[0].entity != "people" || fields.calls[0].id != "01f" {
		t.Fatalf("calls %+v, want one delete of people/01f as id-1", fields.calls)
	}
	fields.answer = mcp.CRMAnswer{Status: http.StatusUnprocessableEntity, Body: json.RawMessage(`{"message":"\"Fonte\" è visibile e alcuni record hanno ancora un valore."}`)}
	rec = crmSend(t, crmFieldsServer(fields), http.MethodDelete, "/api/crm/settings/fields/people/01f", "", "")
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "è visibile") {
		t.Fatalf("refused: %d %s", rec.Code, rec.Body.String())
	}
}

func TestCRMFieldsRefusalsKeepTheirMeaning(t *testing.T) {
	for status, want := range map[int]string{
		http.StatusForbidden:           `{"error":"crm_forbidden"}`,
		http.StatusNotFound:            `{"error":"not_found"}`,
		http.StatusUnprocessableEntity: `{"error":"crm_refused","message":"A field named \"Canale\" already exists on opportunity."}`,
	} {
		fields := &stubFields{answer: mcp.CRMAnswer{Status: status, Body: json.RawMessage(`{"message":"A field named \"Canale\" already exists on opportunity.","errors":{}}`)}}
		rec := crmSend(t, crmFieldsServer(fields), http.MethodPatch, "/api/crm/settings/fields/opportunities/01f", "application/json", `{"name":"Canale"}`)
		if rec.Code != status || strings.TrimSpace(rec.Body.String()) != want {
			t.Errorf("%d: %d %s", status, rec.Code, rec.Body.String())
		}
	}
}

func TestCRMFieldsRefuseABodyBeforeTheCRM(t *testing.T) {
	fields := &stubFields{}
	handler := crmFieldsServer(fields)
	for _, body := range []string{`{"name":"x","type":"text","code":"x"}`, `[]`, `{"options":"x"}`, `not json`} {
		if rec := crmSend(t, handler, http.MethodPost, "/api/crm/settings/fields/people", "application/json", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", body, rec.Code)
		}
	}
	if rec := crmSend(t, handler, http.MethodPatch, "/api/crm/settings/fields/people/01f", "application/json", `{"active":false,"system":false}`); rec.Code != http.StatusBadRequest {
		t.Errorf("an update naming system: %d, want 400", rec.Code)
	}
	if len(fields.calls) != 0 {
		t.Fatalf("%d refused bodies reached the CRM", len(fields.calls))
	}
	if rec := crmSend(t, crmFieldsServer(nil), http.MethodGet, "/api/crm/settings/fields/people", "", ""); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unwired: %d, want 503", rec.Code)
	}
}
