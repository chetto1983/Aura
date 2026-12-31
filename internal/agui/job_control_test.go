package agui

import (
	"context"
	"errors"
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

const otherOwner = "33333333-3333-3333-3333-333333333333"

// fakeJobControls holds the jobs of one person's chat, and stops them as the real one does.
type fakeJobControls struct {
	workers  []documents.DelegationWorker
	err      error
	chatGone []string
}

func (f *fakeJobControls) ChatDelegationWorkers(_ context.Context, owner, conv, job string) ([]documents.DelegationWorker, error) {
	if f.err != nil || owner != controlOwner || conv != controlConversation {
		return nil, f.err
	}
	var found []documents.DelegationWorker
	for _, worker := range f.workers {
		if job == worker.FanoutKey || job == "" && slices.ContainsFunc(f.workers, func(w documents.DelegationWorker) bool {
			return w.FanoutKey == worker.FanoutKey && slices.Contains([]string{"queued", "running", "awaiting_input"}, w.Status)
		}) {
			found = append(found, worker)
		}
	}
	return found, nil
}

func (f *fakeJobControls) StopJob(ctx context.Context, owner, conv, job string) ([]documents.DelegationWorker, int, error) {
	stopped := 0
	for i, worker := range f.workers {
		if f.err == nil && worker.FanoutKey == job && unfinished(worker) {
			f.workers[i].Status = "canceled"
			stopped++
		}
	}
	workers, err := f.ChatDelegationWorkers(ctx, owner, conv, job)
	return workers, stopped, err
}

func (f *fakeJobControls) StopChat(_ context.Context, _, conv string) ([]string, error) {
	f.chatGone = append(f.chatGone, conv)
	return []string{"w1"}, f.err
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
	return documents.DelegationWorker{FanoutKey: job, Title: "Prezzi", ChildID: child, Status: status, Worked: status == "succeeded",
		CreatedAt: time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)}
}

type jobServer struct {
	*Server
	jobs    *fakeJobControls
	inboxes *workerInboxes
	stops   *atomic.Int32
}

// jobServerWith has a live run for every child in live.
func jobServerWith(t *testing.T, workers []documents.DelegationWorker, live ...string) jobServer {
	t.Helper()
	s := jobServer{
		Server: NewServer(&scriptedRunner{}, nil, ServerConfig{}), jobs: &fakeJobControls{workers: workers},
		inboxes: &workerInboxes{got: map[string][]string{}, errs: map[string]error{}}, stops: &atomic.Int32{},
	}
	s.SetJobControls(s.jobs)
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

func TestStopJobInterruptsTheWorkersItStopped(t *testing.T) {
	s := jobServerWith(t, []documents.DelegationWorker{worker("f-a", "w1", "succeeded"), worker("f-a", "w2", "running"), worker("f-a", "w3", "awaiting_input")}, "w2")
	got := s.stop(t, "f-a")
	if got.Outcome != tools.JobStopped || got.Title != "Prezzi" || got.PartsDone != 1 || s.stops.Load() != 1 {
		t.Fatalf("stop = %+v, %d workers interrupted", got, s.stops.Load())
	}
	if got := s.stop(t, "f-a"); got.Outcome != tools.JobAlreadyStopped || got.PartsDone != 0 {
		t.Fatalf("a second stop = %+v", got)
	}
}

func TestStopJobOfAnEndedJobSaysSo(t *testing.T) {
	delivering := worker("f-a", "w1", "queued")
	delivering.Reported = true
	for name, w := range map[string]documents.DelegationWorker{"done": worker("f-a", "w1", "succeeded"), "failed": worker("f-a", "w1", "dead_letter"), "its report is on its way": delivering} {
		s := jobServerWith(t, []documents.DelegationWorker{w}, "w1")
		if got := s.stop(t, "f-a"); got.Outcome != tools.JobEnded || s.stops.Load() != 0 {
			t.Errorf("%s: %+v, %d interrupted", name, got, s.stops.Load())
		}
	}
}

func TestAJobLeftOutIsTheOnlyUnfinishedOne(t *testing.T) {
	delivering := worker("f-d", "w9", "running")
	delivering.Reported = true
	one := []documents.DelegationWorker{worker("f-old", "w0", "succeeded"), worker("f-a", "w1", "succeeded"), worker("f-a", "w2", "running"), delivering}
	if s := jobServerWith(t, slices.Clone(one)); s.stop(t, "").Outcome != tools.JobStopped || s.jobs.workers[2].Status != "canceled" || s.jobs.workers[3].Status != "running" {
		t.Fatalf("the only unfinished job was not the one stopped: %+v", s.jobs.workers)
	}
	none := jobServerWith(t, one[:1])
	if stop, correct := none.stop(t, ""), none.correct(t, "", "x"); stop.Outcome != tools.JobNoneOpen || correct.Outcome != tools.JobNoneOpen {
		t.Fatalf("with none running: %+v, %+v", stop, correct)
	}
	two := jobServerWith(t, append(slices.Clone(one), worker("f-b", "w3", "queued")), "w2")
	for _, got := range []tools.JobControlResult{two.stop(t, ""), two.correct(t, "", "x")} {
		if got.Outcome != tools.JobAmbiguous || len(got.Jobs) != 2 || got.Jobs[0].Job != "f-a" || got.Jobs[1].Job != "f-b" || got.Jobs[1].Title != "Prezzi" || got.Jobs[0].SentOut.IsZero() {
			t.Fatalf("with two running: %+v", got)
		}
	}
	if two.stops.Load() != 0 || len(two.inboxes.got) != 0 || two.jobs.workers[2].Status != "running" {
		t.Fatal("a job was touched without knowing which one was meant")
	}
}

func TestAJobOfSomebodyElseOrOfAnotherChatIsNotFound(t *testing.T) {
	s := jobServerWith(t, []documents.DelegationWorker{worker("f-a", "w1", "running")}, "w1")
	for name, at := range map[string][3]string{
		"another person":  {otherOwner, controlConversation, "f-a"},
		"another chat":    {controlOwner, otherOwner, "f-a"},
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
	if s.stops.Load() != 0 || len(s.inboxes.got) != 0 {
		t.Fatal("the job was touched")
	}
}

func TestACorrectionReachesEveryRunningWorker(t *testing.T) {
	const text = "solo sotto i 400 €, \"grazie\" 🙂 \x00fine"
	s := jobServerWith(t, []documents.DelegationWorker{
		worker("f-a", "w0", "succeeded"), worker("f-a", "w1", "running"), worker("f-a", "w2", "running"), worker("f-a", "w3", "awaiting_input"),
	}, "w1", "w2", "w3")
	got := s.correct(t, "f-a", text)
	if got.Outcome != tools.JobCorrected || got.PartsNotReached != 1 {
		t.Fatalf("correct = %+v, want the waiting part told of", got)
	}
	for _, child := range []string{"w1", "w2"} {
		if inbox := s.inboxes.got[child]; len(inbox) != 1 || strings.Contains(inbox[0], "\x00") || !strings.HasPrefix(inbox[0], "solo sotto i 400 €, \"grazie\" 🙂 ") {
			t.Errorf("%s reads %q", child, inbox)
		}
	}
	if len(s.inboxes.got) != 2 || slices.ContainsFunc(s.inboxes.as, func(id string) bool { return id != controlOwner }) {
		t.Fatalf("corrections went to %v as %v", s.inboxes.got, s.inboxes.as)
	}
}

func TestACorrectionThatReachesNobodySaysWhy(t *testing.T) {
	for name, c := range map[string]struct {
		workers []documents.DelegationWorker
		live    []string
		push    error
		want    tools.JobOutcome
	}{
		"not started":            {workers: []documents.DelegationWorker{worker("f-a", "w1", "queued")}, want: tools.JobNotAtWork},
		"only starting":          {workers: []documents.DelegationWorker{worker("f-a", "w1", "running")}, want: tools.JobNotAtWork},
		"waits for an answer":    {workers: []documents.DelegationWorker{worker("f-a", "w1", "awaiting_input")}, want: tools.JobWaiting},
		"ended":                  {workers: []documents.DelegationWorker{worker("f-a", "w1", "succeeded")}, want: tools.JobEnded},
		"stopped":                {workers: []documents.DelegationWorker{worker("f-a", "w1", "canceled"), worker("f-a", "w2", "succeeded")}, want: tools.JobAlreadyStopped},
		"ended a moment ago":     {workers: []documents.DelegationWorker{worker("f-a", "w1", "running")}, live: []string{"w1"}, push: steer.ErrClosed, want: tools.JobEnded},
		"one ended, one to come": {workers: []documents.DelegationWorker{worker("f-a", "w1", "succeeded"), worker("f-a", "w2", "queued")}, want: tools.JobNotAtWork},
	} {
		t.Run(name, func(t *testing.T) {
			s := jobServerWith(t, c.workers, c.live...)
			s.inboxes.errs["w1"] = c.push
			if got := s.correct(t, "f-a", "x"); got.Outcome != c.want {
				t.Fatalf("correct = %+v, want %s", got, c.want)
			}
		})
	}
}

func TestACorrectionThatFailedIsNeverCalledDone(t *testing.T) {
	workers := []documents.DelegationWorker{worker("f-a", "w1", "running"), worker("f-a", "w2", "running")}
	down := errors.New("no database")
	t.Run("one of two", func(t *testing.T) {
		s := jobServerWith(t, workers, "w1", "w2")
		s.inboxes.errs["w1"] = steer.ErrQueueFull
		if got := s.correct(t, "f-a", "x"); got.Outcome != tools.JobCorrected || got.PartsNotReached != 1 {
			t.Fatalf("correct = %+v", got)
		}
	})
	for name, failure := range map[string]error{"both": down, "too long": steer.ErrTooLarge} {
		t.Run(name, func(t *testing.T) {
			s := jobServerWith(t, workers, "w1", "w2")
			s.inboxes.errs["w1"], s.inboxes.errs["w2"] = failure, failure
			if got, err := s.CorrectJob(t.Context(), controlOwner, controlConversation, "f-a", "x"); !errors.Is(err, failure) || got.Outcome != "" {
				t.Fatalf("correct = %+v, %v", got, err)
			}
		})
	}
}

func TestAStopThatWasNotStoredIsAnErrorAndInterruptsNobody(t *testing.T) {
	s := jobServerWith(t, []documents.DelegationWorker{worker("f-a", "w1", "running")}, "w1")
	s.jobs.err = errors.New("no database")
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
	s := jobServerWith(t, []documents.DelegationWorker{worker("f-a", "w1", "running")}, "w1")
	post := func(owner, conv, job string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(identityctx.WithIdentityID(t.Context(), owner), http.MethodPost, "/api/conversations/"+conv+"/jobs/"+job+"/stop", nil)
		rec := httptest.NewRecorder()
		s.Mux().ServeHTTP(rec, req)
		return rec
	}
	if rec := post(otherOwner, controlConversation, "f-a"); rec.Code != http.StatusNotFound || s.stops.Load() != 0 {
		t.Fatalf("another person's stop: %d %s", rec.Code, rec.Body)
	}
	if rec := post(controlOwner, "not-a-chat", "f-a"); rec.Code != http.StatusNotFound {
		t.Fatalf("a chat that is none: %d", rec.Code)
	}
	if rec := post(controlOwner, controlConversation, "f-a"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"outcome":"stopped"`) || s.stops.Load() != 1 {
		t.Fatalf("stop: %d %s", rec.Code, rec.Body)
	}
	s.jobs.err = errors.New("dial tcp 10.0.0.1: refused")
	if rec := post(controlOwner, controlConversation, "f-a"); rec.Code != http.StatusServiceUnavailable || strings.Contains(rec.Body.String(), "10.0.0.1") {
		t.Fatalf("a stop that was not stored: %d %s", rec.Code, rec.Body)
	}
}

func TestADeletedChatInterruptsItsWorkers(t *testing.T) {
	s := jobServerWith(t, nil, "w1")
	s.stopChatJobs(t.Context(), controlOwner, controlConversation)
	if s.stops.Load() != 1 || !slices.Equal(s.jobs.chatGone, []string{controlConversation}) {
		t.Fatalf("%d interrupted, chats %v", s.stops.Load(), s.jobs.chatGone)
	}
}
