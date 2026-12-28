package agui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
)

type upsertCall struct {
	identity, entity, value string
	args                    map[string]any
}

type stubUpserts struct {
	answer mcp.CRMAnswer
	err    error
	calls  []upsertCall
}

func (s *stubUpserts) Upsert(ctx context.Context, entity, value string, args map[string]any) (mcp.CRMAnswer, error) {
	s.calls = append(s.calls, upsertCall{identityctx.IdentityID(ctx), entity, value, args})
	return s.answer, s.err
}

func crmImportServer(upserts CRMUpserts) http.Handler {
	s := NewServer(&scriptedRunner{}, &fakeConvStore{}, ServerConfig{})
	s.SetCRM(&stubCRM{})
	if upserts != nil {
		s.SetCRMImport(upserts)
	}
	return s.Mux()
}

func TestCRMUpsertSendsTheRowAsTheIdentity(t *testing.T) {
	upserts := &stubUpserts{answer: mcp.CRMAnswer{Status: http.StatusCreated, Body: json.RawMessage(`{"data":{"id":"01p"}}`)}}
	rec := crmSend(t, crmImportServer(upserts), http.MethodPost, "/api/crm/people/upsert", "application/json",
		`{"match":"grace@navy.mil","name":"Grace Hopper","custom_fields":{"emails":["grace@navy.mil"]}}`)
	if rec.Code != http.StatusCreated || rec.Body.String() != `{"data":{"id":"01p"}}` {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
	call := upserts.calls[0]
	if call.identity != "id-1" || call.entity != "people" || call.value != "grace@navy.mil" {
		t.Fatalf("call = %+v", call)
	}
	if _, kept := call.args["match"]; kept {
		t.Fatal("match reached the write's fields")
	}
	if string(call.args["name"].(json.RawMessage)) != `"Grace Hopper"` {
		t.Fatalf("name = %s", call.args["name"])
	}
}

func TestCRMUpsertRefusesARowWithoutItsMatch(t *testing.T) {
	upserts := &stubUpserts{}
	handler := crmImportServer(upserts)
	for _, body := range []string{`{"name":"x"}`, `{"match":"","name":"x"}`, `{"match":12,"name":"x"}`, `{"match":{"field":"name"}}`} {
		rec := crmSend(t, handler, http.MethodPost, "/api/crm/people/upsert", "application/json", body)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", body, rec.Code)
		}
	}
	if len(upserts.calls) != 0 {
		t.Fatalf("%d refused rows reached the CRM", len(upserts.calls))
	}
	if rec := crmSend(t, crmImportServer(nil), http.MethodPost, "/api/crm/people/upsert", "application/json", `{"match":"a@b.it"}`); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unwired: %d, want 503", rec.Code)
	}
}

func TestCRMUpsertErrorsKeepTheirMeaning(t *testing.T) {
	cases := []struct {
		name      string
		answer    mcp.CRMAnswer
		err       error
		status    int
		code      string
		retry     string
		inMessage string
	}{
		{"updated", mcp.CRMAnswer{Status: 200, Body: json.RawMessage(`{"data":{}}`)}, nil, 200, "", "", ""},
		{"duplicates", mcp.CRMAnswer{Status: 409, Body: json.RawMessage(`{"message":"More than one record holds this emails value.","matches":["a","b"]}`)}, nil, 409, "crm_duplicates", "", "More than one"},
		{"refused", mcp.CRMAnswer{Status: 422, Body: json.RawMessage(`{"message":"Il campo nome è obbligatorio.","errors":{}}`)}, nil, 422, "crm_refused", "", "obbligatorio"},
		{"rate limited", mcp.CRMAnswer{Status: 429, Body: json.RawMessage(`{}`), RetryAfter: "12"}, nil, 429, "crm_busy", "12", ""},
		{"locked", mcp.CRMAnswer{Status: 503, Body: json.RawMessage(`{}`)}, nil, 429, "crm_busy", "1", ""},
		{"no grant", mcp.CRMAnswer{}, mcp.ErrCRMUnavailable, 503, "crm_unavailable", "", ""},
		{"not importable", mcp.CRMAnswer{}, mcp.ErrCRMNoRoute, 404, "not_found", "", ""},
		{"bad field", mcp.CRMAnswer{}, mcp.ErrCRMBadArgument, 400, "invalid_body", "", ""},
		{"too long", mcp.CRMAnswer{}, fmt.Errorf("%w: crm people/upsert", mcp.ErrCRMTooLong), 413, "crm_too_long", "", ""},
	}
	for _, c := range cases {
		rec := crmSend(t, crmImportServer(&stubUpserts{answer: c.answer, err: c.err}), http.MethodPost,
			"/api/crm/people/upsert", "application/json", `{"match":"a@b.it","name":"x"}`)
		if rec.Code != c.status {
			t.Errorf("%s: %d, want %d", c.name, rec.Code, c.status)
			continue
		}
		if got := rec.Header().Get("Retry-After"); got != c.retry {
			t.Errorf("%s: Retry-After %q, want %q", c.name, got, c.retry)
		}
		if c.code == "" {
			continue
		}
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if body["error"] != c.code {
			t.Errorf("%s: error %v, want %s", c.name, body["error"], c.code)
		}
		if msg, _ := body["message"].(string); c.inMessage != "" && !strings.Contains(msg, c.inMessage) {
			t.Errorf("%s: message %q", c.name, msg)
		}
		if c.code == "crm_duplicates" && len(body["matches"].([]any)) != 2 {
			t.Errorf("duplicates: matches %v", body["matches"])
		}
	}
}
