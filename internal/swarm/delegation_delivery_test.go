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
	"github.com/chetto1983/aura/internal/steer"
)

// recordedDeliveryTurn is one AppendAssistantTurn call fakeConversationRecorder captured.
// identityID is identityctx.IdentityID(ctx) AT CALL TIME, the RLS carrier the real
// conversations.Store.AppendTurn reads.
type recordedDeliveryTurn struct {
	conversationID string
	text           string
	identityID     string
	deliveryKey    string
}

type fakeConversationRecorder struct {
	mu       sync.Mutex // ProcessOnce runs a claimed batch concurrently (finding F)
	appended []recordedDeliveryTurn
	err      error
	keys     map[string]bool
}

func (f *fakeConversationRecorder) AppendAssistantTurn(ctx context.Context, conversationID, deliveryKey, text string) error {
	if f.err != nil {
		return f.err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.keys == nil {
		f.keys = make(map[string]bool)
	}
	key := conversationID + "\x00" + deliveryKey
	if f.keys[key] {
		return nil
	}
	f.keys[key] = true
	f.appended = append(f.appended, recordedDeliveryTurn{
		conversationID: conversationID, text: text, identityID: identityctx.IdentityID(ctx), deliveryKey: deliveryKey,
	})
	return nil
}

// fakeJobResults is the queue of a job's results, idempotent on the delivery key as the real one.
type fakeJobResults struct {
	mu      sync.Mutex // ProcessOnce runs a claimed batch concurrently (finding F)
	results []steer.JobResult
	ended   []steer.EndedJob
	err     error
}

func (f *fakeJobResults) PushJobResult(_ context.Context, result steer.JobResult) error {
	if f.err != nil {
		return f.err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.ContainsFunc(f.results, func(r steer.JobResult) bool { return r.DeliveryKey == result.DeliveryKey }) {
		f.results = append(f.results, result)
	}
	return nil
}

func (f *fakeJobResults) EndedJobs(context.Context, string, int) ([]steer.EndedJob, error) {
	return f.ended, f.err
}

func delivering(results *fakeJobResults) *DelegationDelivery {
	return &DelegationDelivery{Results: results, Recorder: &fakeConversationRecorder{}}
}

func TestAWorkersReportIsQueuedForItsJobAndWrittenNowhere(t *testing.T) {
	store, results, recorder := &fakeDelegationStore{}, &fakeJobResults{}, &fakeConversationRecorder{}
	l := &DelegationClaimLoop{Store: store, Delivery: &DelegationDelivery{Results: results, Recorder: recorder}}
	job := documents.IngestionJob{ID: "j1", IdentityID: "owner"}
	payload := DelegationPayload{Title: "Prezzi", Goal: "compare", ConversationID: "conv-7", ChildID: "w2", GoalIndex: 1, FanoutKey: "f-a"}
	sheet := ReportFile{AssetID: "a-1", FileName: "confronto.xlsx"}
	if err := l.deliverSuccess(t.Context(), job, payload, ChildReport{ChildID: "w2", Status: StatusOK, Summary: "done", Files: []ReportFile{sheet}}); err != nil {
		t.Fatal(err)
	}
	if len(results.results) != 1 || len(recorder.appended) != 0 {
		t.Fatalf("queued %d results and wrote %d turns, want one and none", len(results.results), len(recorder.appended))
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

// A stopped job is not told: its record is there for the model, and no answer is woken.
func TestAStoppedWorkerLeavesARecordAndNoResult(t *testing.T) {
	store, results, recorder := &fakeDelegationStore{}, &fakeJobResults{}, &fakeConversationRecorder{}
	l := &DelegationClaimLoop{Store: store, Delivery: &DelegationDelivery{Results: results, Recorder: recorder}}
	ctx := identityctx.WithIdentityID(t.Context(), "owner")
	job := documents.IngestionJob{ID: "j1", IdentityID: "owner"}
	if err := l.deliverCanceled(ctx, job, DelegationPayload{Title: "Prezzi", Goal: "compare\nthree", ConversationID: "conv-7", ChildID: "w1", FanoutKey: "f-a"}); err != nil {
		t.Fatal(err)
	}
	if len(results.results) != 0 || len(recorder.appended) != 1 {
		t.Fatalf("queued %d results and wrote %d turns, want none and one", len(results.results), len(recorder.appended))
	}
	turn := recorder.appended[0]
	if turn.deliveryKey != "j1:terminal" || turn.identityID != "owner" || strings.Contains(turn.text, "w1") ||
		!strings.Contains(turn.text, `"Prezzi"`) || !strings.Contains(turn.text, `"compare\nthree"`) {
		t.Fatalf("recorded %+v, want the job and the part by their names", turn)
	}
	if tr := store.transitionsSnapshot(); len(tr) != 1 || tr[0].Status != "canceled" {
		t.Fatalf("transitions = %+v, want one canceled", tr)
	}
}

func TestDeliveryWithoutItsStoresIsAWiringError(t *testing.T) {
	var none *DelegationDelivery
	for _, d := range []*DelegationDelivery{none, {}} {
		if err := d.Queue(t.Context(), "owner", "k", DelegationPayload{}, ChildReport{}); err == nil {
			t.Error("Queue without a queue = nil")
		}
		if err := d.RecordStopped(t.Context(), "k", DelegationPayload{}); err == nil {
			t.Error("RecordStopped without a recorder = nil")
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
