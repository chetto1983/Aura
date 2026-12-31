package agui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/documents"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/steer"
)

// jobControlCall is what the stored half was asked.
type jobControlCall struct{ what, owner, conv, job, text string }

// fakeJobControls answers with what a test gives it, and records what it was asked. What the real one
// does of it is tested on Postgres (internal/swarm).
type fakeJobControls struct {
	found   []documents.DelegationWorker
	after   []documents.DelegationWorker // the workers as a stop or a correction leaves them
	stopped int
	err     error // of every call
	failed  error // of a stop or a correction alone
	calls   []jobControlCall
}

func (f *fakeJobControls) ChatDelegationWorkers(_ context.Context, owner, conv, job string) ([]documents.DelegationWorker, error) {
	f.calls = append(f.calls, jobControlCall{"find", owner, conv, job, ""})
	return slices.Clone(f.found), f.err
}

func (f *fakeJobControls) StopJob(_ context.Context, owner, conv, job string) ([]documents.DelegationWorker, int, error) {
	f.calls = append(f.calls, jobControlCall{"stop", owner, conv, job, ""})
	return f.after, f.stopped, errors.Join(f.err, f.failed)
}

func (f *fakeJobControls) CorrectJob(ctx context.Context, owner, conv, job, text string) ([]documents.DelegationWorker, error) {
	if identityctx.IdentityID(ctx) != owner {
		return nil, errors.New("not under its owner")
	}
	f.calls = append(f.calls, jobControlCall{"correct", owner, conv, job, text})
	return f.after, errors.Join(f.err, f.failed)
}

func (f *fakeJobControls) StopChat(_ context.Context, owner, conv string) ([]string, error) {
	f.calls = append(f.calls, jobControlCall{"stop chat", owner, conv, "", ""})
	return []string{"w1"}, f.err
}

// asked are the calls that change something.
func (f *fakeJobControls) asked() []jobControlCall {
	return slices.DeleteFunc(slices.Clone(f.calls), func(call jobControlCall) bool { return call.what == "find" })
}

// workerInboxes are the corrections each worker got.
type workerInboxes struct {
	steerPusher
	got  map[string][]string
	errs map[string]error
	as   []string
}

func (w *workerInboxes) PushWorker(ctx context.Context, _, child, _, text string) error {
	w.as = append(w.as, identityctx.IdentityID(ctx))
	if err := w.errs[child]; err != nil {
		return err
	}
	w.got[child] = append(w.got[child], text)
	return nil
}

func worker(job, child, status string) documents.DelegationWorker {
	return documents.DelegationWorker{FanoutKey: job, Title: "Prezzi", ChildID: child, Status: status, Goal: "prezzi di " + child,
		CreatedAt: time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)}
}

func worked(job, child string) documents.DelegationWorker {
	done := worker(job, child, "succeeded")
	done.Worked = true
	return done
}

type jobServer struct {
	*Server
	jobs    *fakeJobControls
	inboxes *workerInboxes
	stops   *atomic.Int32
}

// jobServerWith has a live run for every child in live.
func jobServerWith(t *testing.T, jobs *fakeJobControls, live ...string) jobServer {
	t.Helper()
	s := jobServer{
		Server: NewServer(&scriptedRunner{}, nil, ServerConfig{}), jobs: jobs,
		inboxes: &workerInboxes{got: map[string][]string{}, errs: map[string]error{}}, stops: &atomic.Int32{},
	}
	s.SetJobControls(s.jobs, func(_ context.Context, identityID string) *time.Location {
		if identityID != controlOwner {
			t.Errorf("the zone of %q was read", identityID)
		}
		return time.FixedZone("CET", 3600)
	})
	s.steer = s.inboxes
	s.runs = NewRunRegistry(ServerConfig{})
	t.Cleanup(s.runs.Close)
	for _, child := range live {
		p := registryWorkerParams(child)
		p.Stop = func() { s.stops.Add(1) }
		control, err := s.runs.StartWorker(controlContext(), p)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = control.Finish() })
	}
	return s
}

func (s jobServer) stop(t *testing.T, job string) tools.JobControlResult {
	t.Helper()
	result, err := s.StopJob(t.Context(), controlOwner, controlConversation, job)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func (s jobServer) correct(t *testing.T, job, text string) tools.JobControlResult {
	t.Helper()
	result, err := s.CorrectJob(t.Context(), controlOwner, controlConversation, job, text)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

type workers = []documents.DelegationWorker

func TestStopJobInterruptsTheWorkersItStopped(t *testing.T) {
	left := workers{worked("f-a", "w1"), worker("f-a", "w2", "canceled"), worker("f-a", "w3", "canceled")}
	s := jobServerWith(t, &fakeJobControls{found: workers{worker("f-a", "w2", "running")}, after: left, stopped: 2}, "w1", "w2")
	if got := s.stop(t, "f-a"); got.Outcome != tools.JobStopped || got.Title != "Prezzi" || got.PartsDone != 1 || s.stops.Load() != 1 {
		t.Fatalf("stop = %+v, %d workers interrupted", got, s.stops.Load())
	}
	if want := []jobControlCall{{"stop", controlOwner, controlConversation, "f-a", ""}}; !slices.Equal(s.jobs.asked(), want) {
		t.Fatalf("asked %+v", s.jobs.asked())
	}
	s.jobs.stopped = 0
	if got := s.stop(t, "f-a"); got.Outcome != tools.JobAlreadyStopped || got.PartsDone != 0 {
		t.Fatalf("a second stop = %+v", got)
	}
}

func TestStopJobOfAnEndedJobSaysSo(t *testing.T) {
	delivering := worker("f-a", "w1", "queued")
	delivering.Reported = true
	for name, w := range map[string]documents.DelegationWorker{"done": worked("f-a", "w1"), "failed": worker("f-a", "w1", "dead_letter"), "its report is on its way": delivering} {
		s := jobServerWith(t, &fakeJobControls{found: workers{w}, after: workers{w}}, "w1")
		if got := s.stop(t, "f-a"); got.Outcome != tools.JobEnded || s.stops.Load() != 0 {
			t.Errorf("%s: %+v, %d interrupted", name, got, s.stops.Load())
		}
	}
}

func TestAJobLeftOutIsTheOnlyUnfinishedOne(t *testing.T) {
	delivering := worker("f-d", "w9", "running")
	delivering.Reported = true
	one := workers{worked("f-a", "w1"), worker("f-a", "w2", "running"), delivering}
	s := jobServerWith(t, &fakeJobControls{found: one, after: one})
	s.stop(t, "")
	s.correct(t, "", "x")
	want := []jobControlCall{{"stop", controlOwner, controlConversation, "f-a", ""}, {"correct", controlOwner, controlConversation, "f-a", "x"}}
	if !slices.Equal(s.jobs.asked(), want) {
		t.Fatalf("asked %+v, want the only unfinished job", s.jobs.asked())
	}
	none := jobServerWith(t, &fakeJobControls{found: workers{delivering}})
	if stop, correct := none.stop(t, ""), none.correct(t, "", "x"); stop.Outcome != tools.JobNoneOpen || correct.Outcome != tools.JobNoneOpen {
		t.Fatalf("with none running: %+v, %+v", stop, correct)
	}
	two := jobServerWith(t, &fakeJobControls{found: append(slices.Clone(one), worker("f-b", "w3", "queued"))}, "w2")
	open := []tools.OpenJob{{Job: "f-a", Title: "Prezzi", SentOut: "2026-12-31 10:00"}, {Job: "f-b", Title: "Prezzi", SentOut: "2026-12-31 10:00"}}
	for _, got := range []tools.JobControlResult{two.stop(t, ""), two.correct(t, "", "x")} {
		if got.Outcome != tools.JobAmbiguous || !slices.Equal(got.Jobs, open) {
			t.Fatalf("with two running: %+v, want them as the person's clock shows them", got)
		}
	}
	if two.stops.Load() != 0 || len(two.inboxes.got) != 0 || len(none.jobs.asked())+len(two.jobs.asked()) != 0 {
		t.Fatal("a job was touched without knowing which one was meant")
	}
}

func TestAJobThatIsNotThereIsNotFound(t *testing.T) {
	s := jobServerWith(t, &fakeJobControls{}, "w1")
	for name, at := range map[string][3]string{
		"no such job":     {controlOwner, controlConversation, "f-b"},
		"a NUL in it":     {controlOwner, controlConversation, "f-a\x00"},
		"not a chat's id": {controlOwner, controlConversation + "-swarm-w1", "f-a"},
		"nobody":          {"", controlConversation, "f-a"},
	} {
		stop, stopErr := s.StopJob(t.Context(), at[0], at[1], at[2])
		correct, correctErr := s.CorrectJob(t.Context(), at[0], at[1], at[2], "x")
		if err := errors.Join(stopErr, correctErr); err != nil || stop.Outcome != tools.JobNotFound || correct.Outcome != tools.JobNotFound || stop.Title != "" {
			t.Errorf("%s: %+v, %+v, %v", name, stop, correct, err)
		}
	}
	if s.stops.Load() != 0 || len(s.inboxes.got) != 0 || len(s.jobs.asked()) != 0 {
		t.Fatal("the job was touched")
	}
	for _, call := range s.jobs.calls {
		if call.owner != controlOwner || strings.Contains(call.job, "\x00") {
			t.Errorf("the store was asked %+v", call)
		}
	}
}

// The change is stored with the job first, then sent to the workers that run. Who does not get it that
// way reads it from the job: nothing about the sending is told.
func TestACorrectionIsKeptThenSentToTheRunningWorkers(t *testing.T) {
	const text, safe = "solo sotto i 400 €, \"grazie\" 🙂 \x00fine", "solo sotto i 400 €, \"grazie\" 🙂 [NUL]fine"
	all := workers{worked("f-a", "w0"), worker("f-a", "w1", "running"), worker("f-a", "w2", "running"), worker("f-a", "w3", "awaiting_input"), worker("f-a", "w4", "queued"), worker("f-a", "w5", "dead_letter")}
	s := jobServerWith(t, &fakeJobControls{found: all, after: all}, "w0", "w1", "w2", "w3")
	got := s.correct(t, "f-a", text)
	if got.Outcome != tools.JobCorrected || got.Title != "Prezzi" || got.PartsWaiting != 1 || !slices.Equal(got.PartsWithoutChange, []string{"prezzi di w0"}) {
		t.Fatalf("correct = %+v", got)
	}
	if want := []jobControlCall{{"correct", controlOwner, controlConversation, "f-a", safe}}; !slices.Equal(s.jobs.asked(), want) {
		t.Fatalf("asked %+v, want %+v", s.jobs.asked(), want)
	}
	if len(s.inboxes.got) != 2 || !slices.Equal(s.inboxes.got["w1"], []string{safe}) || !slices.Equal(s.inboxes.got["w2"], []string{safe}) {
		t.Fatalf("corrections went to %q", s.inboxes.got)
	}
	if slices.ContainsFunc(s.inboxes.as, func(id string) bool { return id != controlOwner }) {
		t.Fatalf("corrections went out as %v", s.inboxes.as)
	}
}

// A full queue, a run that ends, a store that fails: the job has the change, whatever becomes of its
// copy, and is neither missed nor ended for it.
func TestACorrectionIsNotLostWithItsCopy(t *testing.T) {
	one := workers{worker("f-a", "w1", "running")}
	for name, failure := range map[string]error{"full": steer.ErrQueueFull, "closed": steer.ErrClosed, "down": errors.New("no database")} {
		s := jobServerWith(t, &fakeJobControls{found: one, after: one}, "w1")
		s.inboxes.errs["w1"] = failure
		if got := s.correct(t, "f-a", "x"); got.Outcome != tools.JobCorrected || got.PartsWaiting != 0 || got.PartsWithoutChange != nil {
			t.Errorf("%s: %+v", name, got)
		}
	}
	unreached := jobServerWith(t, &fakeJobControls{found: one, after: one})
	if got := unreached.correct(t, "f-a", "x"); got.Outcome != tools.JobCorrected {
		t.Errorf("a worker that is only starting: %+v", got)
	}
}

func TestACorrectionOfAJobThatHasEndedSaysWhy(t *testing.T) {
	stopped := worker("f-a", "w1", "canceled")
	for name, c := range map[string]struct {
		after   workers
		failure error
		want    tools.JobOutcome
	}{
		"ended":              {after: workers{worked("f-a", "w1")}, want: tools.JobEnded},
		"failed":             {after: workers{worker("f-a", "w1", "failed")}, want: tools.JobEnded},
		"stopped":            {after: workers{stopped, worked("f-a", "w2")}, want: tools.JobAlreadyStopped},
		"has its eight ones": {failure: fmt.Errorf("correct: %w", steer.ErrTooManyCorrections), want: tools.JobTooManyChanges},
	} {
		t.Run(name, func(t *testing.T) {
			s := jobServerWith(t, &fakeJobControls{found: workers{worker("f-a", "w1", "running")}, after: c.after, failed: c.failure}, "w1")
			if got := s.correct(t, "f-a", "x"); got.Outcome != c.want || got.Title != "Prezzi" || got.PartsWithoutChange != nil || len(s.inboxes.got) != 0 {
				t.Fatalf("correct = %+v with %v sent, want %s", got, s.inboxes.got, c.want)
			}
		})
	}
}

func TestACorrectionThatWasNotKeptIsAnErrorAndGoesToNobody(t *testing.T) {
	for _, failure := range []error{errors.New("no database"), steer.ErrTooLarge} {
		s := jobServerWith(t, &fakeJobControls{found: workers{worker("f-a", "w1", "running")}, failed: failure}, "w1")
		if got, err := s.CorrectJob(t.Context(), controlOwner, controlConversation, "f-a", "x"); !errors.Is(err, failure) || got.Outcome != "" || len(s.inboxes.got) != 0 {
			t.Errorf("correct = %+v, %v with %v sent", got, err, s.inboxes.got)
		}
	}
}

func TestAStopThatWasNotStoredIsAnErrorAndInterruptsNobody(t *testing.T) {
	one := workers{worker("f-a", "w1", "running")}
	s := jobServerWith(t, &fakeJobControls{found: one, after: one, failed: errors.New("no database")}, "w1")
	for _, job := range []string{"", "f-a"} {
		if got, err := s.StopJob(t.Context(), controlOwner, controlConversation, job); err == nil || got.Outcome != "" || s.stops.Load() != 0 {
			t.Fatalf("stop = %+v, %v, %d interrupted", got, err, s.stops.Load())
		}
	}
	bare := NewServer(&scriptedRunner{}, nil, ServerConfig{})
	if _, err := bare.StopJob(t.Context(), controlOwner, controlConversation, "f-a"); err == nil {
		t.Fatal("a server without jobs said that it stopped one")
	}
}

func TestStopJobRoute(t *testing.T) {
	jobs := &fakeJobControls{}
	s := jobServerWith(t, jobs, "w1")
	post := func(conv, job string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(identityctx.WithIdentityID(t.Context(), controlOwner), http.MethodPost, "/api/conversations/"+conv+"/jobs/"+job+"/stop", nil)
		rec := httptest.NewRecorder()
		s.Mux().ServeHTTP(rec, req)
		return rec
	}
	if rec := post(controlConversation, "f-a"); rec.Code != http.StatusNotFound || s.stops.Load() != 0 {
		t.Fatalf("a job that is not there: %d %s", rec.Code, rec.Body)
	}
	if rec := post("not-a-chat", "f-a"); rec.Code != http.StatusNotFound {
		t.Fatalf("a chat that is none: %d", rec.Code)
	}
	jobs.found, jobs.after, jobs.stopped = workers{worker("f-a", "w1", "running")}, workers{worker("f-a", "w1", "canceled")}, 1
	if rec := post(controlConversation, "f-a"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"outcome":"stopped"`) || s.stops.Load() != 1 {
		t.Fatalf("stop: %d %s", rec.Code, rec.Body)
	}
	jobs.err = errors.New("dial tcp 10.0.0.1: refused")
	if rec := post(controlConversation, "f-a"); rec.Code != http.StatusServiceUnavailable || strings.Contains(rec.Body.String(), "10.0.0.1") {
		t.Fatalf("a stop that was not stored: %d %s", rec.Code, rec.Body)
	}
}

func TestADeletedChatInterruptsItsWorkers(t *testing.T) {
	s := jobServerWith(t, &fakeJobControls{}, "w1")
	s.stopChatJobs(t.Context(), controlOwner, controlConversation)
	if want := []jobControlCall{{"stop chat", controlOwner, controlConversation, "", ""}}; s.stops.Load() != 1 || !slices.Equal(s.jobs.calls, want) {
		t.Fatalf("%d interrupted, asked %+v", s.stops.Load(), s.jobs.calls)
	}
}
