package swarm

import (
	"context"
	"errors"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/chetto1983/aura/internal/documents"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/locale"
	"github.com/chetto1983/aura/internal/steer"
)

// fakeJobResults is the queue of a job's results, idempotent on the delivery key as the real one.
type fakeJobResults struct {
	mu      sync.Mutex // ProcessOnce runs a claimed batch concurrently (finding F)
	results []steer.JobResult
	ended   []steer.EndedJob
	err     error
	actors  []string // the identity each push ran as
}

func (f *fakeJobResults) PushJobResult(ctx context.Context, result steer.JobResult) error {
	if f.err != nil {
		return f.err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.actors = append(f.actors, identityctx.IdentityID(ctx))
	if !slices.ContainsFunc(f.results, func(r steer.JobResult) bool { return r.DeliveryKey == result.DeliveryKey }) {
		f.results = append(f.results, result)
	}
	return nil
}

func (f *fakeJobResults) EndedJobs(context.Context, string, int) ([]steer.EndedJob, error) {
	return f.ended, f.err
}

func delivering(results *fakeJobResults) *DelegationDelivery {
	return &DelegationDelivery{Results: results}
}

func TestAWorkersReportIsQueuedForItsJob(t *testing.T) {
	store, results := &fakeDelegationStore{}, &fakeJobResults{}
	l := &DelegationClaimLoop{Store: store, Delivery: delivering(results)}
	job := documents.IngestionJob{ID: "j1", IdentityID: "owner"}
	payload := DelegationPayload{Title: "Prezzi", Goal: "compare", ConversationID: "conv-7", ChildID: "w2", GoalIndex: 1, FanoutKey: "f-a"}
	sheet := ReportFile{AssetID: "a-1", FileName: "confronto.xlsx"}
	if err := l.deliverSuccess(t.Context(), job, payload, ChildReport{ChildID: "w2", Status: StatusOK, Summary: "done", Files: []ReportFile{sheet}}); err != nil {
		t.Fatal(err)
	}
	if len(results.results) != 1 {
		t.Fatalf("queued %d results, want one", len(results.results))
	}
	got := results.results[0]
	if got.IdentityID != "owner" || got.ConversationID != "conv-7" || got.FanoutKey != "f-a" || got.DeliveryKey != "j1:terminal" {
		t.Fatalf("queued %+v, want it under its owner, chat, job and worker", got)
	}
	for _, want := range []string{`"title":"Prezzi"`, `"goal":"compare"`, `"goal_index":1`, `"summary":"done"`, `"asset_id":"a-1"`} {
		if !strings.Contains(got.Body, want) {
			t.Errorf("queued body %s lacks %s", got.Body, want)
		}
	}
	if tr := store.transitionsSnapshot(); len(tr) != 1 || tr[0].Status != "succeeded" {
		t.Fatalf("transitions = %+v, want one succeeded", tr)
	}
}

// A question its person cancelled ends its worker: the model does not run, and the part reaches its
// job's answer as what it is, a question closed without an answer.
func TestACancelledQuestionStopsItsWorker(t *testing.T) {
	const owner = "11111111-1111-4111-8111-111111111111"
	store, results := &fakeDelegationStore{}, &fakeJobResults{}
	l := &DelegationClaimLoop{Store: store, Delivery: delivering(results)}
	if err := l.processJob(t.Context(), documents.IngestionJob{ID: "j1", IdentityID: owner, Payload: map[string]any{
		"title": "Prezzi", "goal": "compare", "conversation_id": "conv-7", "child_id": "w1", "fanout_key": "f-a", "operator_cancelled": true,
	}}); err != nil {
		t.Fatal(err)
	}
	if len(results.results) != 1 || results.results[0].DeliveryKey != "j1:terminal" || !strings.Contains(results.results[0].Body, `"status":"canceled"`) || !strings.Contains(results.results[0].Body, `"question_closed":true`) {
		t.Fatalf("queued %+v, want the part whose question was closed", results.results)
	}
	if tr := store.transitionsSnapshot(); len(tr) != 1 || tr[0].Status != "canceled" {
		t.Fatalf("transitions = %+v, want one canceled", tr)
	}
}

// A part that did not work is sent out again from its record: the changes go with it. One that was done
// or that the person ended has none to redo.
func TestAPartThatDidNotWorkKeepsItsChanges(t *testing.T) {
	const asked = "Asked for after it was sent out: "
	payload := DelegationPayload{Title: "Voli", Goal: "voli per Oslo", FanoutKey: "f-a", Corrections: []Correction{{ID: "a", Text: "solo diretti"}, {ID: "b", Text: `"grazie" 🙂`}}}
	for status, kept := range map[string]bool{StatusDeadLetter: true, StatusFailed: true, StatusOK: false, StatusCanceled: false} {
		result, err := WorkerResult("owner", "j1:terminal", payload, ChildReport{Status: status, Error: "x"})
		if err != nil {
			t.Fatal(err)
		}
		answer, err := AnswerJob([]string{result.Body}, locale.LangIT)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(answer.Record, "Asked: voli per Oslo\n"+asked+"solo diretti\n"+asked+`"grazie" 🙂`+"\nOutcome: did not work"); got != kept || strings.Contains(answer.Record, asked) != kept {
			t.Errorf("%s: the record is %s", status, answer.Record)
		}
	}
	raw, err := delegationPayloadMap(payload)
	if err != nil {
		t.Fatal(err)
	}
	if expired, err := ExpiredQuestion("owner", "j1", raw, "nobody answered"); err != nil || !strings.Contains(expired.Body, "solo diretti") {
		t.Errorf("a question that expired: %s, %v", expired.Body, err)
	}
}

func TestDeliveryWithoutItsStoresIsAWiringError(t *testing.T) {
	var none *DelegationDelivery
	for _, d := range []*DelegationDelivery{none, {}} {
		if err := d.Queue(t.Context(), "owner", "k", DelegationPayload{}, ChildReport{}); err == nil {
			t.Error("Queue without a queue = nil")
		}
	}
}

func TestWakeEndedJobsWakesEachJobByItself(t *testing.T) {
	results := &fakeJobResults{ended: []steer.EndedJob{{ConversationID: "c1", FanoutKey: "f-a"}, {ConversationID: "c1", FanoutKey: "f-b"}, {ConversationID: "c2", FanoutKey: "f-c"}}}
	var woken []string
	d := &DelegationDelivery{Results: results, Resume: func(_ context.Context, owner, conv, job string) (bool, error) {
		woken = append(woken, owner+" "+conv+" "+job)
		if job == "f-b" {
			return false, errors.New("store unavailable")
		}
		return job == "f-a", nil
	}}
	n, err := d.WakeEndedJobs(t.Context(), "owner", 20)
	if n != 3 || err == nil || !slices.Equal(woken, []string{"owner c1 f-a", "owner c1 f-b", "owner c2 f-c"}) {
		t.Fatalf("woke %v (%d, %v), want every job tried, the failure told and the busy one still counted", woken, n, err)
	}
	results.err = errors.New("no database")
	if _, err := d.WakeEndedJobs(t.Context(), "owner", 20); !errors.Is(err, results.err) {
		t.Fatalf("lost read error: %v", err)
	}
	if n, err := (*DelegationDelivery)(nil).WakeEndedJobs(t.Context(), "owner", 20); n != 0 || err != nil {
		t.Fatalf("nil delivery = %d, %v", n, err)
	}
}

// TestSwarmPackageImportsNeitherConversationsNorChannels: this package declares its delivery seams as
// consumer-side interfaces so it never needs an import edge into either sibling (D-02). Each file's
// own imports are parsed, and the two fragments are concatenated so this file does not match itself.
func TestSwarmPackageImportsNeitherConversationsNorChannels(t *testing.T) {
	base := "github.com/chetto1983/aura/internal/"
	forbidden := []string{base + "conv" + "ersations", base + "chan" + "nels"}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	fset := token.NewFileSet()
	for _, f := range files {
		astFile, err := parser.ParseFile(fset, f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse imports of %s: %v", f, err)
		}
		for _, imp := range astFile.Imports {
			path, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				t.Fatalf("%s: malformed import path %s: %v", f, imp.Path.Value, err)
			}
			if slices.Contains(forbidden, path) {
				t.Fatalf("%s imports %q -- this package must declare a consumer-side interface instead (D-02)", f, path)
			}
		}
	}
}
