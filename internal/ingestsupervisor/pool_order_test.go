package ingestsupervisor

import (
	"errors"
	"testing"
	"time"
)

// fullPassesDone gives every identity a good full pass, then moves the clock past the interval,
// so each one's only work is its scheduled full pass.
func fullPassesDone(p *poolUnderTest) {
	p.t.Helper()
	p.reconcile()
	for i := 0; i < len(p.ids); i++ {
		p.complete(i, nil)
	}
	if p.starts() != len(p.ids) || p.runningNow() != 0 {
		p.t.Fatalf("starts = %d, running = %d after the first full passes", p.starts(), p.runningNow())
	}
	p.clock.at = p.clock.at.Add(31 * time.Minute)
}

func TestScheduledFullPassesLeaveAWorkerFreeForAnUpload(t *testing.T) {
	p := newPool(t, 5, 3)
	fullPassesDone(p)
	p.reconcile()
	if p.runningNow() != 2 || p.s.scheduledRunning != 2 {
		t.Fatalf("running = %d scheduled full passes, want 2 of 3 workers", p.runningNow())
	}
	var upload string
	for _, id := range p.ids {
		if p.s.identities[id].run == nil {
			upload = id
			break
		}
	}
	p.changes.set(upload, 7)
	p.reconcile()
	if p.runningNow() != 3 || p.launcher.specs[p.starts()-1].IdentityID != upload {
		t.Fatalf("the upload of %s did not take the free worker: running = %d", upload, p.runningNow())
	}
	wantRange(t, p.changesOf(p.starts()-1), 0, 7)
	p.complete(5, nil)
	if p.starts() != 9 || p.changesOf(8) != nil || p.s.scheduledRunning != 2 {
		t.Fatalf("starts = %d, scheduled = %d: want the next scheduled full pass once one ended",
			p.starts(), p.s.scheduledRunning)
	}
}

func TestAnIdentityWithAnUploadRunsBeforeAScheduledFullPass(t *testing.T) {
	p := newPool(t, 3, 1)
	fullPassesDone(p)
	upload := p.ids[2] // its full pass finished last, so it waited least
	p.changes.set(upload, 4)
	p.reconcile()
	if got := p.launcher.specs[3].IdentityID; got != upload {
		t.Fatalf("first launch after the interval = %s, want the identity with an upload %s", got, upload)
	}
	wantRange(t, p.changesOf(3), 0, 4)
}

func TestOneWorkerStillRunsTheScheduledFullPasses(t *testing.T) {
	p := newPool(t, 2, 1)
	fullPassesDone(p)
	p.reconcile()
	p.complete(2, nil)
	if p.starts() != 4 || p.changesOf(2) != nil || p.changesOf(3) != nil {
		t.Fatalf("starts = %d, want both scheduled full passes run one after the other", p.starts())
	}
	p.complete(3, nil)
	if p.s.scheduledRunning != 0 {
		t.Fatalf("scheduledRunning = %d after every run ended", p.s.scheduledRunning)
	}
}

func TestTheScheduledCountFollowsAStoppedRunAndAFailedStart(t *testing.T) {
	p := newPool(t, 2, 3)
	fullPassesDone(p)
	p.reconcile()
	if p.s.scheduledRunning != 2 {
		t.Fatalf("scheduledRunning = %d, want 2", p.s.scheduledRunning)
	}
	p.lister.items = p.lister.items[1:]
	p.reconcile()
	p.receive()
	if p.s.scheduledRunning != 1 || p.runningNow() != 1 {
		t.Fatalf("scheduledRunning = %d, running = %d after a scheduled run was stopped, want 1",
			p.s.scheduledRunning, p.runningNow())
	}

	q := newPool(t, 1, 2)
	fullPassesDone(q)
	q.launcher.err = errors.New("exec: no such file")
	q.reconcile()
	if q.s.scheduledRunning != 0 || q.runningNow() != 0 {
		t.Fatalf("scheduledRunning = %d after a scheduled start failed, want 0", q.s.scheduledRunning)
	}
}

func TestAScheduledOrderThatMeetsANewRowSendsAnUncountedChangesRun(t *testing.T) {
	p := newPool(t, 1, 2)
	fullPassesDone(p)
	p.changes.set(p.ids[0], 5) // committed after the tick: the order still read the old position
	p.s.dispatch(t.Context())
	wantRange(t, p.changesOf(1), 0, 5)
	if p.s.scheduledRunning != 0 {
		t.Fatalf("scheduledRunning = %d for a changes run, want 0", p.s.scheduledRunning)
	}
}

func TestAFullPassAWholeIntervalLateIsNotHeldByTheScheduledCap(t *testing.T) {
	p := newPool(t, 3, 2)
	fullPassesDone(p)
	late := p.ids[2]
	p.s.identities[late].lastFull = p.clock.at.Add(-61 * time.Minute)
	p.reconcile()
	if p.runningNow() != 2 || p.launcher.specs[3].IdentityID != late || p.changesOf(3) != nil {
		t.Fatalf("running = %d, first launch %s, want the late full pass first", p.runningNow(), p.launcher.specs[3].IdentityID)
	}
	if p.s.scheduledRunning != 1 {
		t.Fatalf("scheduledRunning = %d, want only the on-time pass counted", p.s.scheduledRunning)
	}
}

func TestAChangePositionBelowTheCoveredOneRunsAFullPass(t *testing.T) {
	p := newPool(t, 1, 1)
	id := p.ids[0]
	p.changes.set(id, 9)
	p.reconcile()
	p.complete(0, nil)
	p.changes.set(id, 4) // restored from an older backup: the next upload gets seq 5
	p.reconcile()
	if p.starts() != 2 || p.changesOf(1) != nil {
		t.Fatalf("starts = %d, want a full pass once the position fell below the covered one", p.starts())
	}
	p.complete(1, nil)
	p.changes.set(id, 5)
	p.reconcile()
	wantRange(t, p.changesOf(2), 4, 5)
}

func TestAWakeHeldByTheScheduledCapIsNotReadAgainEveryTick(t *testing.T) {
	p := newPool(t, 2, 2)
	fullPassesDone(p)
	p.reconcile()
	if p.s.scheduledRunning != 1 {
		t.Fatalf("scheduledRunning = %d, want 1 of 2 workers", p.s.scheduledRunning)
	}
	var waiting string
	for _, id := range p.ids {
		if p.s.identities[id].run == nil {
			waiting = id
		}
	}
	p.s.identities[waiting].woken = true // a notification for a row its last run covered
	p.s.dispatch(t.Context())
	if p.runningNow() != 1 || p.s.identities[waiting].woken {
		t.Fatalf("running = %d, woken = %v: want the wake consumed and no second scheduled pass",
			p.runningNow(), p.s.identities[waiting].woken)
	}
}
