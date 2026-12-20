package agui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/activity"
	"github.com/chetto1983/aura/internal/cron"
)

type fakeActivityReader struct {
	snap activity.Snapshot
	err  error
	got  string
}

func (f *fakeActivityReader) Snapshot(_ context.Context, identityID string) (activity.Snapshot, error) {
	f.got = identityID
	return f.snap, f.err
}

func getActivity(t *testing.T, s *Server, target, identity string) *httptest.ResponseRecorder {
	t.Helper()
	req := withPrincipal(httptest.NewRequest(http.MethodGet, target, nil), identity)
	rec := httptest.NewRecorder()
	s.Mux().ServeHTTP(rec, req)
	return rec
}

func TestActivityAPIUnwired(t *testing.T) {
	rec := getActivity(t, NewServer(nil, nil, ServerConfig{}), "/api/activity", "alice")
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", rec.Code)
	}
}

func TestActivityAPIScopedToCaller(t *testing.T) {
	s := NewServer(nil, nil, ServerConfig{})
	reader := &fakeActivityReader{snap: activity.Snapshot{TimeZone: "UTC"}}
	s.SetActivityReader(reader)
	rec := getActivity(t, s, "/api/activity?identity=bob", "alice")
	if rec.Code != http.StatusOK || reader.got != "alice" {
		t.Errorf("status %d, asked for %q; want 200 and alice", rec.Code, reader.got)
	}
}

func TestActivityAPIStoreErrorIsASanitized502(t *testing.T) {
	s := NewServer(nil, nil, ServerConfig{})
	s.SetActivityReader(&fakeActivityReader{err: errors.New("dial tcp: postgres://aura_app:supersecret@db/aura refused")})
	rec := getActivity(t, s, "/api/activity", "alice")
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", rec.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["days"] != nil || body["error"] == nil {
		t.Errorf("body %q must be an error object with no partial snapshot: %v", rec.Body.String(), err)
	}
	if got := rec.Body.String(); strings.Contains(got, "supersecret") {
		t.Errorf("error leaked a credential: %s", got)
	}
}

func TestActivityAPIShape(t *testing.T) {
	at := time.Date(2026, 12, 20, 9, 30, 0, 0, time.UTC)
	s := NewServer(nil, nil, ServerConfig{})
	s.SetActivityReader(&fakeActivityReader{snap: activity.Snapshot{
		TimeZone: "Europe/Rome",
		Upcoming: []cron.Task{{ID: "t1", Kind: cron.KindReminder, Status: "active", Payload: []byte(`{not json`)}},
		Days: []activity.Day{
			{Date: "2026-12-20", Rows: []activity.Row{{
				At: at, Kind: "run", TaskKind: "agent_job", TaskPayload: []byte(`{"text":"hi"}`),
				Status: "failed", LastError: "boom", Attempts: 3, ConversationID: "c1",
			}}},
			{Date: "2026-12-19", Rows: []activity.Row{}},
		},
	}})
	rec := getActivity(t, s, "/api/activity", "alice")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		TimeZone string `json:"timeZone"`
		Upcoming []map[string]any
		Days     []struct {
			Date      string           `json:"date"`
			Rows      []map[string]any `json:"rows"`
			Omitted   int              `json:"omitted"`
			Approvals []map[string]any `json:"approvals"`
		} `json:"days"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if body.TimeZone != "Europe/Rome" || len(body.Upcoming) != 1 || body.Upcoming[0]["Kind"] != "reminder" {
		t.Errorf("timeZone/upcoming = %q %+v", body.TimeZone, body.Upcoming)
	}
	if _, has := body.Upcoming[0]["Payload"]; has {
		t.Error("a malformed payload must be dropped, not forwarded")
	}
	row := body.Days[0].Rows[0]
	if row["attempts"] != float64(3) || row["kind"] != "run" || row["at"] != "2026-12-20T09:30:00Z" || row["conversationId"] != "c1" {
		t.Errorf("row = %+v", row)
	}
	if payload, ok := row["taskPayload"].(map[string]any); !ok || payload["text"] != "hi" {
		t.Errorf("taskPayload = %#v, want the raw JSON object", row["taskPayload"])
	}
	if _, has := row["summary"]; has {
		t.Errorf("an empty field must be omitted: %+v", row)
	}
	if body.Days[1].Rows == nil || len(body.Days[1].Rows) != 0 || body.Days[1].Approvals == nil || len(body.Days[1].Approvals) != 0 {
		t.Errorf("an empty day must serialize rows and approvals as [], got %#v, %#v", body.Days[1].Rows, body.Days[1].Approvals)
	}
}

// An approval row carries its card's id, words and chat in the day's own approvals list; its free
// text goes through the same redaction as a run's, and markup is left for the cockpit to render
// as text.
func TestActivityAPIApprovalRow(t *testing.T) {
	at := time.Date(2026, 12, 20, 9, 30, 0, 0, time.UTC)
	long := strings.Repeat("x", 2048)
	s := NewServer(nil, nil, ServerConfig{})
	s.SetActivityReader(&fakeActivityReader{snap: activity.Snapshot{
		TimeZone: "UTC",
		Days: []activity.Day{{
			Date: "2026-12-20",
			Rows: []activity.Row{{At: at, Kind: "run", ID: "run1", Status: "completed"}},
			Approvals: []activity.Row{{At: at, Kind: "approval", ID: "ap1", Status: "accepted", Scope: "always", ConversationID: "c1",
				Brief: "<b>send</b> postgres://aura_app:supersecret@db/aura " + long, ToolName: "mail_send postgres://u:toolsecret@db/x",
				Title: "Send a message postgres://u:titlesecret@db/x", Recipients: "me@example.com, ••••"}},
			ApprovalsOmitted: 4,
		}},
	}})
	rec := getActivity(t, s, "/api/activity", "alice")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if body := rec.Body.String(); strings.Contains(body, "supersecret") || strings.Contains(body, "toolsecret") || strings.Contains(body, "titlesecret") {
		t.Errorf("a credential in an approval reached the wire: %s", body)
	}
	var body struct {
		Days []struct {
			Rows             []map[string]any `json:"rows"`
			Approvals        []map[string]any `json:"approvals"`
			ApprovalsOmitted int              `json:"approvalsOmitted"`
		} `json:"days"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if len(body.Days[0].Rows) != 1 || len(body.Days[0].Approvals) != 1 || body.Days[0].ApprovalsOmitted != 4 {
		t.Fatalf("day = %+v, want one run, one approval and 4 approvals left out", body.Days[0])
	}
	approval, run := body.Days[0].Approvals[0], body.Days[0].Rows[0]
	if approval["id"] != "ap1" || approval["kind"] != "approval" || approval["status"] != "accepted" ||
		approval["scope"] != "always" || approval["conversationId"] != "c1" || approval["recipients"] != "me@example.com, ••••" {
		t.Errorf("approval row = %+v", approval)
	}
	if title, _ := approval["title"].(string); !strings.HasPrefix(title, "Send a message ") {
		t.Errorf("title = %q", title)
	}
	if brief, _ := approval["brief"].(string); !strings.HasPrefix(brief, "<b>send</b> postgres://") || !strings.HasSuffix(brief, long) {
		t.Errorf("brief = %.80q…, want the redacted text with its markup and length kept", brief)
	}
	if tool, _ := approval["toolName"].(string); !strings.HasPrefix(tool, "mail_send ") {
		t.Errorf("toolName = %q", tool)
	}
	if run["id"] != "run1" {
		t.Errorf("run row = %+v, want its id on the wire", run)
	}
}

// A failed call and the card's arguments reach the wire: details keeps its lines and its mask,
// and is redacted like the brief; what the card's limit cut travels as counts, for the cockpit to
// say in its own language. A row without them carries none of these fields.
func TestActivityAPIApprovalFailedAndDetails(t *testing.T) {
	at := time.Date(2026, 12, 20, 9, 30, 0, 0, time.UTC)
	details := "to: me@example.com\nbody: ciao\n  dsn postgres://u:detailsecret@db/x\nbcc: ••••"
	s := NewServer(nil, nil, ServerConfig{})
	s.SetActivityReader(&fakeActivityReader{snap: activity.Snapshot{
		TimeZone: "UTC",
		Days: []activity.Day{{Date: "2026-12-20", Approvals: []activity.Row{
			{At: at, Kind: "approval", ID: "failed", Status: "done", Scope: "once", Failed: true, Details: details, OmittedChars: 120, OmittedArgs: 1},
			{At: at, Kind: "approval", ID: "ran", Status: "done", Scope: "once"},
		}}},
	}})
	rec := getActivity(t, s, "/api/activity", "alice")
	if strings.Contains(rec.Body.String(), "detailsecret") {
		t.Errorf("a credential in the details reached the wire: %s", rec.Body.String())
	}
	var body struct {
		Days []struct {
			Approvals []map[string]any `json:"approvals"`
		} `json:"days"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	failed, ran := body.Days[0].Approvals[0], body.Days[0].Approvals[1]
	got, _ := failed["details"].(string)
	if failed["failed"] != true || !strings.HasPrefix(got, "to: me@example.com\nbody: ciao\n  dsn postgres://") || !strings.HasSuffix(got, "\nbcc: ••••") {
		t.Errorf("failed row = %+v", failed)
	}
	if _, has := ran["failed"]; has {
		t.Errorf("a call that ran carries failed: %+v", ran)
	}
	if failed["omittedChars"] != float64(120) || failed["omittedArgs"] != float64(1) {
		t.Errorf("the card's cut did not reach the wire as counts: %+v", failed)
	}
	for _, field := range []string{"details", "omittedChars", "omittedArgs"} {
		if _, has := ran[field]; has {
			t.Errorf("a row with no details carries %s: %+v", field, ran)
		}
	}
}

// A mail alert carries its sender, subject and the person's "not useful" under their camelCase
// names, redacted like a run's text; an outage carries its cause. An empty field is left out.
func TestActivityAPIMailRows(t *testing.T) {
	at := time.Date(2026, 12, 20, 9, 30, 0, 0, time.UTC)
	s := NewServer(nil, nil, ServerConfig{})
	s.SetActivityReader(&fakeActivityReader{snap: activity.Snapshot{
		TimeZone: "UTC",
		Days: []activity.Day{{Date: "2026-12-20", Rows: []activity.Row{
			{At: at, Kind: "mail_alert", ID: "mail-alert-7", From: "Ada <ada@example.com> postgres://u:fromsecret@db/x",
				Subject: "Contratto «firmato» postgres://u:subjectsecret@db/x", NotUseful: true},
			{At: at, Kind: "mail_alert", ID: "mail-alert-8"},
			{At: at, Kind: "mail_alert_down", ID: "mail-alert-down", Cause: "model"},
		}}},
	}})
	rec := getActivity(t, s, "/api/activity", "alice")
	if body := rec.Body.String(); strings.Contains(body, "fromsecret") || strings.Contains(body, "subjectsecret") {
		t.Errorf("a credential in a mail alert reached the wire: %s", body)
	}
	var body struct {
		Days []struct {
			Rows []map[string]any `json:"rows"`
		} `json:"days"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	alert, bare, down := body.Days[0].Rows[0], body.Days[0].Rows[1], body.Days[0].Rows[2]
	from, _ := alert["from"].(string)
	subject, _ := alert["subject"].(string)
	if alert["kind"] != "mail_alert" || alert["notUseful"] != true || !strings.HasPrefix(from, "Ada <ada@example.com> ") ||
		!strings.HasPrefix(subject, "Contratto «firmato» ") {
		t.Errorf("alert row = %+v", alert)
	}
	for _, field := range []string{"from", "subject", "notUseful", "cause"} {
		if _, has := bare[field]; has {
			t.Errorf("an alert with no %s carries the field: %+v", field, bare)
		}
	}
	if down["kind"] != "mail_alert_down" || down["cause"] != "model" || down["id"] != "mail-alert-down" {
		t.Errorf("outage row = %+v", down)
	}
}
