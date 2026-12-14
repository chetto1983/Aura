package agui

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
)

// orderedMailboxes fails its first len(errs) calls with errs, in order, then records the leg.
type orderedMailboxes struct {
	log   *orderLog
	mu    sync.Mutex
	errs  []error
	calls int
}

func (m *orderedMailboxes) PurgeMailboxes(context.Context, string) error {
	m.mu.Lock()
	m.calls++
	var err error
	if len(m.errs) > 0 {
		err, m.errs = m.errs[0], m.errs[1:]
	}
	m.mu.Unlock()
	if err != nil {
		return err
	}
	return m.log.add("mailboxes")
}

// stepJournal records every step the saga journals, done or not.
type stepJournal struct {
	*fakeJournal
	mu    sync.Mutex
	steps []string
}

func (j *stepJournal) Record(ctx context.Context, sagaID, identityID, kind, step, status string) error {
	j.mu.Lock()
	j.steps = append(j.steps, step)
	j.mu.Unlock()
	return j.fakeJournal.Record(ctx, sagaID, identityID, kind, step, status)
}

func (j *stepJournal) recorded(step string) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return slices.Contains(j.steps, step)
}

func mailOrderDeps(log *orderLog, mailboxes MailboxPurger) DeprovisionDeps {
	return DeprovisionDeps{
		Journal:        &stepJournal{fakeJournal: newFakeJournal()},
		ScheduledTasks: orderedTasks{log: log},
		Sandbox:        orderedSandbox{log: log},
		Mailboxes:      mailboxes,
		Conversations:  orderedConv{log: log},
	}
}

// Gofer's user goes once nothing can still send as the identity (the box is gone) and before the
// identity's own data, so a failure leaves the mail reachable to a retry, not orphaned.
func TestPurgeRemovesMailboxesAfterSandbox(t *testing.T) {
	t.Parallel()
	log := &orderLog{}
	deps := mailOrderDeps(log, &orderedMailboxes{log: log})

	if err := NewDeprovisioner(deps).Purge(context.Background(), DeprovisionTarget{IdentityID: testIdentityID}); err != nil {
		t.Fatalf("Purge: %v", err)
	}
	if want := []string{"tasks", "sandbox", "mailboxes", "conversations"}; !slices.Equal(log.order(), want) {
		t.Fatalf("legs ran %v, want %v", log.order(), want)
	}
	if !deps.Journal.(*stepJournal).stepDone(sagaID(sagaKindDeprovision, testIdentityID), sagaStepMailboxes) {
		t.Fatal("the mailboxes step was not journaled done")
	}
}

func TestPurgeMailboxFailureResumes(t *testing.T) {
	t.Parallel()
	log := &orderLog{}
	refused := errors.New("injected: Gofer answered 503")
	mailboxes := &orderedMailboxes{log: log, errs: []error{refused}}
	d := NewDeprovisioner(mailOrderDeps(log, mailboxes))
	target := DeprovisionTarget{IdentityID: testIdentityID}

	if err := d.Purge(context.Background(), target); !errors.Is(err, refused) {
		t.Fatalf("Purge = %v, want the mailbox refusal", err)
	}
	if slices.Contains(log.order(), "conversations") {
		t.Fatalf("legs ran %v: the saga went on past the failed mailbox step", log.order())
	}
	if err := d.Purge(context.Background(), target); err != nil {
		t.Fatalf("resume: %v", err)
	}
	if want := []string{"tasks", "sandbox", "mailboxes", "conversations"}; !slices.Equal(log.order(), want) {
		t.Fatalf("legs ran %v, want %v: the resume skips the done steps", log.order(), want)
	}
	if mailboxes.calls != 2 {
		t.Fatalf("PurgeMailboxes called %d times, want 2", mailboxes.calls)
	}
}

func TestPurgeWithoutMailboxPurgerSkipsStep(t *testing.T) {
	t.Parallel()
	log := &orderLog{}
	deps := mailOrderDeps(log, nil)

	if err := NewDeprovisioner(deps).Purge(context.Background(), DeprovisionTarget{IdentityID: testIdentityID}); err != nil {
		t.Fatalf("Purge: %v", err)
	}
	if deps.Journal.(*stepJournal).recorded(sagaStepMailboxes) {
		t.Fatal("an unwired mailbox purger wrote a journal row")
	}
	if want := []string{"tasks", "sandbox", "conversations"}; !slices.Equal(log.order(), want) {
		t.Fatalf("legs ran %v, want %v", log.order(), want)
	}
}
