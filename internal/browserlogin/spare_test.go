package browserlogin

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func prepare(t *testing.T, b *fixtureLogin, owner string) {
	t.Helper()
	if err := b.Prepare(ownerContext(owner), owner); err != nil {
		t.Fatalf("prepare: %v", err)
	}
}

func assertNoOpening(t *testing.T, l *browserLauncherFixture, why string) {
	t.Helper()
	select {
	case <-l.opened:
		t.Fatal(why)
	case <-time.After(50 * time.Millisecond):
	}
}

func assertOpen(t *testing.T, browser *browserFixture, why string) {
	t.Helper()
	select {
	case <-browser.closed:
		t.Fatal(why)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestAPreparedBrowserIsUsedByTheNextStartAndVisitsNothingBeforeIt(t *testing.T) {
	f := newAuthorizerFixture(t)
	l := newBrowserLauncher()
	b := testBrowserLogin(t, f, l)
	prepare(t, b, "alice")
	spare := receiveBrowser(t, l.opened)
	receiveBrowser(t, spare.browser.launched)
	if spare.owner != "alice" {
		t.Fatalf("the spare was opened for %q", spare.owner)
	}
	if b.Owns(ownerContext("alice"), "alice", spare.session) {
		t.Fatal("a browser nobody asked for could be viewed")
	}
	select {
	case <-spare.browser.authorization:
		t.Fatal("the spare opened a page before the press")
	default:
	}
	if status, _ := f.Status(ownerContext("alice"), "alice"); status.Status != "disconnected" {
		t.Fatalf("the spare left a pending authorization: %+v", status)
	}

	flow, err := b.Start(ownerContext("alice"), "alice", "attempt")
	if err != nil || flow.Route != "/browser/"+spare.session {
		t.Fatalf("the start did not take the spare over: %+v %v", flow, err)
	}
	if !b.Owns(ownerContext("alice"), "alice", spare.session) {
		t.Fatal("the browser cannot be viewed after the press")
	}
	assertNoOpening(t, l, "the start opened a second browser")
	spare.browser.callback <- f.callback(t, browserAuthorization(t, spare.browser), "oaiapp_alice")
	receiveBrowser(t, spare.browser.closed)
	if token, err := f.AccessToken(ownerContext("alice")); err != nil || token != "access-oaiapp_alice" {
		t.Fatal("the sign-in did not finish in the prepared browser")
	}
}

func TestAStartDuringAPrepareWaitsForItsBrowser(t *testing.T) {
	l := newBrowserLauncher()
	release := make(chan struct{})
	l.open = func(context.Context, *browserFixture) error { <-release; return nil }
	b := testBrowserLogin(t, newAuthorizerFixture(t), l)
	prepare(t, b, "alice")
	spare := receiveBrowser(t, l.opened)
	result := make(chan Flow, 1)
	go func() {
		flow, err := b.Start(ownerContext("alice"), "alice", "attempt")
		if err != nil {
			t.Error(err)
		}
		result <- flow
	}()
	assertNoOpening(t, l, "the start opened a second browser while the first was starting")
	close(release)
	if flow := receiveBrowser(t, result); flow.Route != "/browser/"+spare.session {
		t.Fatalf("the start did not wait for the spare: %+v", flow)
	}
}

func TestTwoPreparesKeepOneSpare(t *testing.T) {
	l := newBrowserLauncher()
	b := testBrowserLogin(t, newAuthorizerFixture(t), l)
	prepare(t, b, "alice")
	prepare(t, b, "alice")
	receiveBrowser(t, l.opened)
	assertNoOpening(t, l, "a second prepare opened a second browser")
}

func TestAPrepareDuringAnAttemptOpensNothing(t *testing.T) {
	l := newBrowserLauncher()
	b := testBrowserLogin(t, newAuthorizerFixture(t), l)
	if _, err := b.Start(ownerContext("alice"), "alice", "attempt"); err != nil {
		t.Fatal(err)
	}
	current := receiveBrowser(t, l.opened)
	prepare(t, b, "alice")
	assertNoOpening(t, l, "a prepare opened a browser beside the sign-in's")
	if err := b.Leave(ownerContext("alice"), "alice"); err != nil {
		t.Fatal(err)
	}
	assertOpen(t, current.browser, "leaving the page closed a sign-in under way")
}

func TestLeavingThePageClosesTheSpare(t *testing.T) {
	l := newBrowserLauncher()
	b := testBrowserLogin(t, newAuthorizerFixture(t), l)
	if err := b.Leave(ownerContext("alice"), "alice"); err != nil {
		t.Fatalf("a leave with no spare: %v", err)
	}
	prepare(t, b, "alice")
	spare := receiveBrowser(t, l.opened)
	if err := b.Leave(ownerContext("alice"), "alice"); err != nil {
		t.Fatal(err)
	}
	receiveBrowser(t, spare.browser.closed)
	flow, err := b.Start(ownerContext("alice"), "alice", "attempt")
	if err != nil {
		t.Fatal(err)
	}
	if own := receiveBrowser(t, l.opened); flow.Route != "/browser/"+own.session || own.session == spare.session {
		t.Fatal("the start did not open a browser of its own")
	}
}

func TestASpareClosesWhenNobodyUsesIt(t *testing.T) {
	l := newBrowserLauncher()
	b := testBrowserLogin(t, newAuthorizerFixture(t), l)
	b.spareTTL = 150 * time.Millisecond
	prepare(t, b, "alice")
	spare := receiveBrowser(t, l.opened)
	prepare(t, b, "alice")
	receiveBrowser(t, spare.browser.closed)
	if _, err := b.Start(ownerContext("alice"), "alice", "attempt"); err != nil {
		t.Fatal(err)
	}
	receiveBrowser(t, l.opened)
}

func TestASpareTakenInTimeOutlivesItsThreeMinutes(t *testing.T) {
	l := newBrowserLauncher()
	b := testBrowserLogin(t, newAuthorizerFixture(t), l)
	b.spareTTL = 100 * time.Millisecond
	prepare(t, b, "alice")
	spare := receiveBrowser(t, l.opened)
	flow, err := b.Start(ownerContext("alice"), "alice", "attempt")
	if err != nil || flow.Route != "/browser/"+spare.session {
		t.Fatalf("the spare was not taken: %+v %v", flow, err)
	}
	time.Sleep(200 * time.Millisecond)
	assertOpen(t, spare.browser, "the unused time closed a browser in use")
}

func TestShutdownClosesASpare(t *testing.T) {
	l := newBrowserLauncher()
	root, cancel := context.WithCancel(context.Background())
	b := newFixtureLogin(root, newAuthorizerFixture(t), l)
	prepare(t, b, "alice")
	spare := receiveBrowser(t, l.opened)
	cancel()
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	receiveBrowser(t, spare.browser.closed)
	if err := b.Prepare(ownerContext("alice"), "alice"); err == nil {
		t.Fatal("a manager that shut down prepared a browser")
	}
}

func TestASpareWhoseBrowserDiedIsNotHandedOver(t *testing.T) {
	l := newBrowserLauncher()
	b := testBrowserLogin(t, newAuthorizerFixture(t), l)
	prepare(t, b, "alice")
	spare := receiveBrowser(t, l.opened)
	spare.browser.failed <- errors.New("SECRET-helper-output")
	receiveBrowser(t, spare.browser.closed)
	flow, err := b.Start(ownerContext("alice"), "alice", "attempt")
	if err != nil {
		t.Fatal(err)
	}
	if own := receiveBrowser(t, l.opened); flow.Route != "/browser/"+own.session || own.session == spare.session {
		t.Fatal("the start was given a dead browser")
	}
}

// A host with no room for one more browser refuses the spare; the press then says so itself.
func TestAStartAfterARefusedPrepareSaysWhatItSaysToday(t *testing.T) {
	f := newAuthorizerFixture(t)
	l := newBrowserLauncher()
	l.open = func(context.Context, *browserFixture) error { return errors.New("browser capacity") }
	b := testBrowserLogin(t, f, l)
	prepare(t, b, "alice")
	receiveBrowser(t, receiveBrowser(t, l.opened).browser.closed)
	if status, _ := f.Status(ownerContext("alice"), "alice"); status.Status != "disconnected" {
		t.Fatalf("a refused spare showed the person an error: %+v", status)
	}
	if _, err := b.Start(ownerContext("alice"), "alice", "attempt"); err == nil {
		t.Fatal("the start hid the refusal")
	}
	assertBrowserError(t, f, "could not open")
}

func TestASpareIsReachedOnlyByItsOwner(t *testing.T) {
	l := newBrowserLauncher()
	b := testBrowserLogin(t, newAuthorizerFixture(t), l)
	if err := b.Prepare(ownerContext("bob"), "alice"); !errors.Is(err, ErrIdentityRequired) {
		t.Fatalf("prepare for another identity = %v", err)
	}
	prepare(t, b, "alice")
	spare := receiveBrowser(t, l.opened)
	if err := b.Leave(ownerContext("bob"), "alice"); !errors.Is(err, ErrIdentityRequired) {
		t.Fatalf("leave for another identity = %v", err)
	}
	if err := b.Leave(ownerContext("bob"), "bob"); err != nil {
		t.Fatal(err)
	}
	flow, err := b.Start(ownerContext("bob"), "bob", "attempt")
	if err != nil {
		t.Fatal(err)
	}
	if own := receiveBrowser(t, l.opened); own.owner != "bob" || flow.Route != "/browser/"+own.session {
		t.Fatal("one owner's start took another's spare")
	}
	assertOpen(t, spare.browser, "another owner closed the spare")
}

func TestTheRequestThatPreparedDoesNotCarryTheSpare(t *testing.T) {
	l := newBrowserLauncher()
	b := testBrowserLogin(t, newAuthorizerFixture(t), l)
	request, cancel := context.WithCancel(ownerContext("alice"))
	if err := b.Prepare(request, "alice"); err != nil {
		t.Fatal(err)
	}
	cancel()
	assertOpen(t, receiveBrowser(t, l.opened).browser, "the end of the request closed the spare")
}

func TestACancelledStartDoesNotLeaveAnotherWithItsBrowser(t *testing.T) {
	l := newBrowserLauncher()
	first := make(chan struct{}, 1)
	first <- struct{}{}
	l.open = func(ctx context.Context, _ *browserFixture) error {
		select {
		case <-first:
			<-ctx.Done()
			return ctx.Err()
		default:
			return nil
		}
	}
	b := testBrowserLogin(t, newAuthorizerFixture(t), l)
	prepare(t, b, "alice")
	spare := receiveBrowser(t, l.opened)
	request, cancel := context.WithCancel(ownerContext("alice"))
	gone := make(chan error, 1)
	go func() { _, err := b.Start(request, "alice", "attempt"); gone <- err }()
	assertNoOpening(t, l, "the start did not wait for the spare")
	cancel()
	if err := receiveBrowser(t, gone); err == nil {
		t.Fatal("a cancelled start succeeded")
	}
	flow, err := b.Start(ownerContext("alice"), "alice", "another-attempt")
	if err != nil {
		t.Fatal(err)
	}
	receiveBrowser(t, spare.browser.closed)
	if own := receiveBrowser(t, l.opened); flow.Route != "/browser/"+own.session {
		t.Fatal("the second start has no browser of its own")
	}
}

func TestDisconnectClosesTheSpare(t *testing.T) {
	l := newBrowserLauncher()
	l.open = func(_ context.Context, browser *browserFixture) error {
		browser.closeErr = errors.New("SECRET-helper-output")
		return nil
	}
	b := testBrowserLogin(t, newAuthorizerFixture(t), l)
	prepare(t, b, "alice")
	spare := receiveBrowser(t, l.opened)
	receiveBrowser(t, spare.browser.launched)
	if err := b.Cancel(ownerContext("alice"), "alice", "/browser/chatgpt-0123456789abcdef01234567"); err != nil {
		t.Fatal(err)
	}
	assertOpen(t, spare.browser, "a closed window's route closed the spare")
	if err := b.Cancel(ownerContext("alice"), "alice", ""); err == nil {
		t.Fatal("disconnect hid that the browser may still be there")
	}
	receiveBrowser(t, spare.browser.closed)
}

// countingLauncher fails when an owner ever has two browsers at once.
type countingLauncher struct {
	t    *testing.T
	live atomic.Int32
}

type countedBrowser struct {
	*browserFixture
	live *atomic.Int32
	once sync.Once
}

func (c *countedBrowser) Close() error {
	c.once.Do(func() { c.live.Add(-1) })
	return c.browserFixture.Close()
}

func (l *countingLauncher) Open(ctx context.Context, session string, opts LaunchOptions) (Session, error) {
	if l.live.Add(1) > 1 {
		l.t.Error("one owner had two browsers at once")
	}
	browser, err := newBrowserLauncher().Open(ctx, session, opts)
	return &countedBrowser{browserFixture: browser.(*browserFixture), live: &l.live}, err
}

func TestPreparesStartsAndDisconnectsAtOnceLeaveNoBrowserBehind(t *testing.T) {
	l := &countingLauncher{t: t}
	b := newFixtureLogin(context.Background(), newAuthorizerFixture(t), l)
	b.spareTTL = 3 * time.Millisecond
	ctx := ownerContext("alice")
	var racers sync.WaitGroup
	for _, act := range []func(){
		func() { _ = b.Prepare(ctx, "alice") },
		func() { _ = b.Leave(ctx, "alice") },
		func() { _ = b.Cancel(ctx, "alice", "") },
		func() { _, _ = b.Start(ctx, "alice", "tab-a") },
		func() { _, _ = b.Start(ctx, "alice", "tab-b") },
	} {
		racers.Go(func() {
			for range 200 {
				act()
			}
		})
	}
	racers.Wait()
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if live := l.live.Load(); live != 0 {
		t.Fatalf("%d browsers outlived the manager", live)
	}
}
