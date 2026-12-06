package agui

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
)

type stubStages struct {
	answer   mcp.CRMAnswer
	err      error
	changes  []mcp.CRMStageChange
	identity []string
}

func (s *stubStages) Stages(ctx context.Context) (mcp.CRMAnswer, error) {
	s.identity = append(s.identity, identityctx.IdentityID(ctx))
	return s.answer, s.err
}

func (s *stubStages) SetStages(ctx context.Context, change mcp.CRMStageChange) (mcp.CRMAnswer, error) {
	s.identity = append(s.identity, identityctx.IdentityID(ctx))
	s.changes = append(s.changes, change)
	return s.answer, s.err
}

func crmStagesServer(stages CRMStageSettings) http.Handler {
	s := NewServer(&scriptedRunner{}, &fakeConvStore{}, ServerConfig{})
	s.SetCRM(&stubCRM{})
	if stages != nil {
		s.SetCRMStages(stages)
	}
	return s.Mux()
}

const stagesList = `{"data":{"stages":[{"id":"01a","name":"Prospezione","color":"#9b69ff","deals":3}]}}`

func TestCRMStagesReadAndChangeAsTheIdentity(t *testing.T) {
	stages := &stubStages{answer: mcp.CRMAnswer{Status: http.StatusOK, Body: json.RawMessage(stagesList)}}
	handler := crmStagesServer(stages)
	if rec := crmSend(t, handler, http.MethodGet, "/api/crm/settings/stages", "", ""); rec.Code != http.StatusOK || rec.Body.String() != stagesList {
		t.Fatalf("read: %d %s", rec.Code, rec.Body.String())
	}
	rec := crmSend(t, handler, http.MethodPut, "/api/crm/settings/stages", "application/json",
		`{"options":[{"id":"01a","name":"Contatto","was":"Prospezione"},{"name":"Nuova"}],"removed":["01b"],"replacements":{"01b":"01a"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("change: %d %s", rec.Code, rec.Body.String())
	}
	want := mcp.CRMStageChange{
		Options:      []mcp.CRMStageOption{{ID: "01a", Name: "Contatto", Was: "Prospezione"}, {Name: "Nuova"}},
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
	for _, body := range []string{`{"options":[{"name":"x","color":"red"}],"removed":[]}`, `[]`, `{"options":"x"}`, `not json`} {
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
